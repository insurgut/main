package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const maxDistributedAPK = 100 << 20
const maxAPKPart = 2 << 20

var apkHashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var apkCommitPattern = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)

type apkDistributionPart struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type apkDistributionManifest struct {
	Version string                `json:"version"`
	Size    int64                 `json:"size"`
	SHA256  string                `json:"sha256"`
	Parts   []apkDistributionPart `json:"parts"`
}

func (r clientReleaseManifest) hasAPKParts() bool {
	return appVersionPattern.MatchString(r.Version) && apkCommitPattern.MatchString(r.APKCommit) &&
		apkHashPattern.MatchString(r.APKSHA256) && r.APKSize > 0 && r.APKSize <= maxDistributedAPK
}
func (r clientReleaseManifest) apkName() string { return "yechat-" + r.Version + "-arm64.apk" }
func (r clientReleaseManifest) apkPath() string { return "/downloads/" + r.apkName() }

type apkFetch func(context.Context, string, int64) ([]byte, error)

func githubAPKFetcher(commit string) apkFetch {
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context, path string, limit int64) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://raw.githubusercontent.com/insurgut/main/"+commit+"/"+path, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("distribution source HTTP %d", resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > limit {
			return nil, errors.New("distribution source too large")
		}
		return data, nil
	}
}

func matchesAPK(path string, r clientReleaseManifest) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != r.APKSize {
		return false
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, r.APKSize+1))
	return err == nil && n == r.APKSize && hex.EncodeToString(h.Sum(nil)) == r.APKSHA256
}

func prepareAPK(ctx context.Context, dir string, r clientReleaseManifest, fetch apkFetch) (string, error) {
	if !r.hasAPKParts() {
		return "", errors.New("invalid distribution")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	target := filepath.Join(dir, r.APKSHA256+".apk")
	if matchesAPK(target, r) {
		return target, nil
	}
	raw, err := fetch(ctx, "release/parts.json", 64<<10)
	if err != nil {
		return "", err
	}
	var manifest apkDistributionManifest
	if json.Unmarshal(raw, &manifest) != nil || manifest.Version != r.Version || manifest.Size != r.APKSize ||
		manifest.SHA256 != r.APKSHA256 || len(manifest.Parts) == 0 || len(manifest.Parts) > 128 {
		return "", errors.New("bad distribution manifest")
	}
	type piece struct {
		part   apkDistributionPart
		offset int64
	}
	pieces := make([]piece, 0, len(manifest.Parts))
	var total int64
	for i, part := range manifest.Parts {
		if part.Path != fmt.Sprintf("release/parts/part%03d.bin", i) || part.Size <= 0 || part.Size > maxAPKPart ||
			!apkHashPattern.MatchString(part.SHA256) || total+part.Size > r.APKSize {
			return "", errors.New("bad distribution part")
		}
		pieces = append(pieces, piece{part, total})
		total += part.Size
	}
	if total != r.APKSize {
		return "", errors.New("bad distribution size")
	}
	tmp, err := os.CreateTemp(dir, ".apk-partial-*")
	if err != nil {
		return "", err
	}
	defer func() { tmp.Close(); os.Remove(tmp.Name()) }()
	if err = tmp.Truncate(r.APKSize); err != nil {
		return "", err
	}
	work := make(chan piece, len(pieces))
	for _, p := range pieces {
		work <- p
	}
	close(work)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var firstErr error
	var once sync.Once
	fail := func(err error) { once.Do(func() { firstErr = err; cancel() }) }
	for i := 0; i < min(4, len(pieces)); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range work {
				if ctx.Err() != nil {
					return
				}
				data, err := fetch(ctx, p.part.Path, p.part.Size)
				if err != nil {
					fail(err)
					return
				}
				sum := sha256.Sum256(data)
				if int64(len(data)) != p.part.Size || hex.EncodeToString(sum[:]) != p.part.SHA256 {
					fail(errors.New("distribution part hash mismatch"))
					return
				}
				n, err := tmp.WriteAt(data, p.offset)
				if err != nil || n != len(data) {
					fail(errors.New("distribution write failed"))
					return
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return "", firstErr
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = tmp.Sync(); err != nil {
		return "", err
	}
	if err = tmp.Close(); err != nil {
		return "", err
	}
	if !matchesAPK(tmp.Name(), r) {
		return "", errors.New("distribution APK hash mismatch")
	}
	if err = os.Rename(tmp.Name(), target); err != nil {
		return "", err
	}
	return target, nil
}

type apkCacheEntry struct {
	ready   string
	busy    bool
	retryAt time.Time
}

type apkCache struct {
	mu        sync.Mutex
	entries   map[string]*apkCacheEntry
	retained  map[string]bool
	preparing int
	streams   chan struct{}
}

func (r clientReleaseManifest) previousAPK(origin string) *clientReleaseManifest {
	p := r.Previous
	if p == nil || !p.hasAPKParts() || p.URL != origin+p.apkPath() ||
		p.APKSHA256 == r.APKSHA256 || compareAppVersion(p.Version, r.Version) >= 0 {
		return nil
	}
	return p
}

func (c *apkCache) pruneLocked(dir string) {
	for digest, entry := range c.entries {
		if !c.retained[digest] && !entry.busy {
			delete(c.entries, digest)
		}
	}
	if files, err := os.ReadDir(dir); err == nil {
		for _, f := range files {
			name := f.Name()
			digest := strings.TrimSuffix(name, ".apk")
			if f.IsDir() || !strings.HasSuffix(name, ".apk") || !apkHashPattern.MatchString(digest) || c.retained[digest] {
				continue
			}
			if entry := c.entries[digest]; entry == nil || !entry.busy {
				_ = os.Remove(filepath.Join(dir, name))
			}
		}
	}
}

func (c *apkCache) request(dir string, r clientReleaseManifest, retained map[string]bool) string {
	if !r.hasAPKParts() || !retained[r.APKSHA256] {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]*apkCacheEntry)
	}
	c.retained = retained
	c.pruneLocked(dir)
	entry := c.entries[r.APKSHA256]
	if entry == nil {
		entry = &apkCacheEntry{}
		c.entries[r.APKSHA256] = entry
	}
	if entry.ready != "" {
		if info, err := os.Stat(entry.ready); err == nil && info.Size() == r.APKSize {
			return entry.ready
		}
		entry.ready = ""
	}
	if entry.busy || c.preparing >= 2 || time.Now().Before(entry.retryAt) {
		return ""
	}
	entry.busy = true
	c.preparing++
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		path, err := prepareAPK(ctx, dir, r, githubAPKFetcher(r.APKCommit))
		c.mu.Lock()
		defer c.mu.Unlock()
		entry.busy = false
		c.preparing--
		if err != nil {
			entry.retryAt = time.Now().Add(time.Minute)
		} else {
			entry.ready = path
			entry.retryAt = time.Time{}
		}
		c.pruneLocked(dir)
	}()
	return ""
}

func (s *service) hostedAPK(r, current clientReleaseManifest) string {
	retained := map[string]bool{current.APKSHA256: true}
	if previous := current.previousAPK(s.origin); previous != nil {
		retained[previous.APKSHA256] = true
	}
	return s.apkCache.request(filepath.Join(filepath.Dir(s.files), "apk-cache"), r, retained)
}

func (s *service) apkDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		reject(w, 405, "method_not_allowed")
		return
	}
	current := configuredClientRelease()
	release := current
	latest := r.URL.Path == "/downloads/latest.apk"
	if !current.hasAPKParts() || current.URL != s.origin+current.apkPath() {
		reject(w, 404, "download_not_found")
		return
	}
	if !latest && r.URL.Path != current.apkPath() {
		previous := current.previousAPK(s.origin)
		if previous == nil || r.URL.Path != previous.apkPath() {
			reject(w, 404, "download_not_found")
			return
		}
		release = *previous
	}
	path := s.hostedAPK(release, current)
	if path == "" {
		w.Header().Set("Retry-After", "15")
		w.Header().Set("Cache-Control", "no-store")
		reject(w, 503, "download_preparing")
		return
	}
	s.apkCache.mu.Lock()
	if s.apkCache.streams == nil {
		s.apkCache.streams = make(chan struct{}, 6)
	}
	streams := s.apkCache.streams
	s.apkCache.mu.Unlock()
	select {
	case streams <- struct{}{}:
		defer func() { <-streams }()
	default:
		w.Header().Set("Retry-After", "15")
		reject(w, 503, "download_busy")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		reject(w, 503, "download_preparing")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() != release.APKSize {
		reject(w, 503, "download_preparing")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", `attachment; filename="`+release.apkName()+`"`)
	w.Header().Set("ETag", `"`+release.APKSHA256+`"`)
	if latest {
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	http.ServeContent(w, r, release.apkName(), info.ModTime(), f)
}
