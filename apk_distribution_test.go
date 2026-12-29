package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func testAPKDigest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func testAPKDistribution() (clientReleaseManifest, apkDistributionManifest, map[string][]byte) {
	p1, p2 := []byte("first part of APK"), []byte("second part of APK")
	data := append(append([]byte{}, p1...), p2...)
	release := clientReleaseManifest{Version: "0.7.23", APKCommit: strings.Repeat("a", 64), APKSHA256: testAPKDigest(data), APKSize: int64(len(data))}
	manifest := apkDistributionManifest{Version: release.Version, Size: release.APKSize, SHA256: release.APKSHA256}
	paths := map[string][]byte{}
	for i, chunk := range [][]byte{p1, p2} {
		path := fmt.Sprintf("release/parts/part%03d.bin", i)
		manifest.Parts = append(manifest.Parts, apkDistributionPart{Path: path, Size: int64(len(chunk)), SHA256: testAPKDigest(chunk)})
		paths[path] = chunk
	}
	raw, _ := json.Marshal(manifest)
	paths["release/parts.json"] = raw
	return release, manifest, paths
}

func TestAPKDistributionChecksPartsAndWholeDigest(t *testing.T) {
	r, manifest, paths := testAPKDistribution()
	fetch := func(ctx context.Context, path string, limit int64) ([]byte, error) {
		data, ok := paths[path]
		if !ok || int64(len(data)) > limit {
			return nil, fmt.Errorf("unexpected path %s", path)
		}
		return data, nil
	}
	dir := t.TempDir()
	path, err := prepareAPK(context.Background(), dir, r, fetch)
	if err != nil || !matchesAPK(path, r) {
		t.Fatalf("prepare: %v", err)
	}
	// Cached APK must be reused without remote traffic.
	path2, err := prepareAPK(context.Background(), dir, r, func(context.Context, string, int64) ([]byte, error) { t.Fatal("unnecessary fetch"); return nil, nil })
	if err != nil || path2 != path {
		t.Fatalf("cache: %v", err)
	}
	// Tampered chunk must never be published, even with correct length.
	paths[manifest.Parts[0].Path] = []byte(strings.Repeat("x", int(manifest.Parts[0].Size)))
	if _, err = prepareAPK(context.Background(), t.TempDir(), r, fetch); err == nil {
		t.Fatal("accepted corrupt part")
	}
	// Untrusted paths must be rejected before remote reads.
	manifest.Parts[0].Path = "../private"
	paths["release/parts.json"], _ = json.Marshal(manifest)
	if _, err = prepareAPK(context.Background(), t.TempDir(), r, fetch); err == nil {
		t.Fatal("accepted path traversal")
	}
}

func TestHostedAPKRangeAndBannerBeforeVerification(t *testing.T) {
	f := newChatActionFixture(t)
	r, _, paths := testAPKDistribution()
	t.Setenv("YECHAT_LATEST_VERSION", "")
	t.Setenv("YECHAT_UPDATE_URL", "")
	r.URL = f.s.origin + r.apkPath()
	config := filepath.Join(t.TempDir(), "manifest.json")
	raw, _ := json.Marshal(r)
	if err := os.WriteFile(config, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YECHAT_RELEASE_MANIFEST", config)
	dir := filepath.Join(filepath.Dir(f.s.files), "apk-cache")
	fetch := func(_ context.Context, path string, _ int64) ([]byte, error) { return paths[path], nil }
	path, err := prepareAPK(context.Background(), dir, r, fetch)
	if err != nil {
		t.Fatal(err)
	}
	// A pending verification cannot advertise an update.
	f.s.apkCache.mu.Lock()
	f.s.apkCache.entries = map[string]*apkCacheEntry{r.APKSHA256: {busy: true}}
	f.s.apkCache.mu.Unlock()
	var pending appUpdateReply
	f.request("GET", "/v1/app-update?version=0.7.22", "", nil, 200, &pending)
	if pending.Available {
		t.Fatal("advertised unverified APK")
	}
	// Model a completed verification, not just a filename on disk.
	f.s.apkCache.mu.Lock()
	f.s.apkCache.entries[r.APKSHA256] = &apkCacheEntry{ready: path}
	f.s.apkCache.mu.Unlock()
	var reply appUpdateReply
	f.request("GET", "/v1/app-update?version=0.7.22", "", nil, 200, &reply)
	if !reply.Available || reply.URL != r.URL || reply.SHA256 != r.APKSHA256 {
		t.Fatalf("update banner: %+v", reply)
	}
	f.request("GET", "/v1/app-update?version=0.7.23", "", nil, 200, &reply)
	if reply.Available {
		t.Fatal("advertised same version")
	}
	req := httptest.NewRequest(http.MethodGet, f.s.origin+r.apkPath(), nil)
	req.Header.Set("Range", "bytes=0-4")
	recorder := httptest.NewRecorder()
	f.s.routes().ServeHTTP(recorder, req)
	if recorder.Code != http.StatusPartialContent || recorder.Body.String() != "first" ||
		recorder.Header().Get("Content-Type") != "application/vnd.android.package-archive" {
		t.Fatalf("range response: %d %q", recorder.Code, recorder.Body.String())
	}
	latest := httptest.NewRequest(http.MethodHead, f.s.origin+"/downloads/latest.apk", nil)
	recorder = httptest.NewRecorder()
	f.s.routes().ServeHTTP(recorder, latest)
	if recorder.Code != http.StatusOK || recorder.Body.Len() != 0 ||
		recorder.Header().Get("Content-Disposition") != `attachment; filename="`+r.apkName()+`"` ||
		recorder.Header().Get("Cache-Control") != "no-cache, must-revalidate" ||
		recorder.Header().Get("ETag") != `"`+r.APKSHA256+`"` {
		t.Fatalf("latest alias: %d %v", recorder.Code, recorder.Header())
	}
	latest = httptest.NewRequest(http.MethodGet, f.s.origin+"/downloads/latest.apk", nil)
	latest.Header.Set("Range", "bytes=0-4")
	latest.Header.Set("If-Range", `"`+r.APKSHA256+`"`)
	recorder = httptest.NewRecorder()
	f.s.routes().ServeHTTP(recorder, latest)
	if recorder.Code != http.StatusPartialContent || recorder.Body.String() != "first" {
		t.Fatalf("latest range: %d %q", recorder.Code, recorder.Body.String())
	}
	latest.Header.Set("If-Range", `"old-version"`)
	recorder = httptest.NewRecorder()
	f.s.routes().ServeHTTP(recorder, latest)
	if recorder.Code != http.StatusOK || int64(recorder.Body.Len()) != r.APKSize {
		t.Fatalf("latest changed: %d %q", recorder.Code, recorder.Body.String())
	}
	bad := httptest.NewRequest(http.MethodGet, f.s.origin+"/downloads/other.apk", nil)
	recorder = httptest.NewRecorder()
	f.s.routes().ServeHTTP(recorder, bad)
	if recorder.Code != 404 {
		t.Fatalf("unexpected APK path %d", recorder.Code)
	}
}

func TestPreviousAPKRemainsResumableAfterNewRelease(t *testing.T) {
	f := newChatActionFixture(t)
	current, _, paths := testAPKDistribution()
	current.URL = f.s.origin + current.apkPath()
	priorBytes := []byte("previous signed apk bytes")
	previous := clientReleaseManifest{Version: "0.7.22", APKCommit: strings.Repeat("b", 64), APKSHA256: testAPKDigest(priorBytes), APKSize: int64(len(priorBytes))}
	previous.URL = f.s.origin + previous.apkPath()
	current.Previous = &previous
	config := filepath.Join(t.TempDir(), "manifest.json")
	raw, _ := json.Marshal(current)
	if err := os.WriteFile(config, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YECHAT_RELEASE_MANIFEST", config)
	t.Setenv("YECHAT_LATEST_VERSION", "")
	t.Setenv("YECHAT_UPDATE_URL", "")
	dir := filepath.Join(filepath.Dir(f.s.files), "apk-cache")
	currentPath, err := prepareAPK(context.Background(), dir, current, func(_ context.Context, path string, _ int64) ([]byte, error) { return paths[path], nil })
	if err != nil {
		t.Fatal(err)
	}
	previousPath := filepath.Join(dir, previous.APKSHA256+".apk")
	if err := os.WriteFile(previousPath, priorBytes, 0600); err != nil {
		t.Fatal(err)
	}
	f.s.apkCache.entries = map[string]*apkCacheEntry{current.APKSHA256: {ready: currentPath}, previous.APKSHA256: {ready: previousPath}}
	obsolete := filepath.Join(dir, strings.Repeat("c", 64)+".apk")
	if err := os.WriteFile(obsolete, []byte("obsolete"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{previous.apkPath(), "/downloads/latest.apk", previous.apkPath()} {
		req := httptest.NewRequest(http.MethodGet, f.s.origin+path, nil)
		req.Header.Set("Range", "bytes=0-4")
		w := httptest.NewRecorder()
		f.s.routes().ServeHTTP(w, req)
		want := "first"
		if path == previous.apkPath() {
			want = "previ"
		}
		if w.Code != 206 || w.Body.String() != want {
			t.Fatalf("%s: %d %q", path, w.Code, w.Body.String())
		}
	}
	if !matchesAPK(previousPath, previous) || !matchesAPK(currentPath, current) {
		t.Fatal("active release evicted")
	}
	if _, err := os.Stat(obsolete); !os.IsNotExist(err) {
		t.Fatal("obsolete cache not pruned")
	}
	var reply appUpdateReply
	f.request("GET", "/v1/app-update?version=0.7.22", "", nil, 200, &reply)
	if reply.Version != current.Version || reply.SHA256 != current.APKSHA256 {
		t.Fatalf("old version advertised: %+v", reply)
	}
	previous.URL = "https://untrusted.invalid/" + previous.apkName()
	if current.previousAPK(f.s.origin) != nil {
		t.Fatal("accepted foreign previous URL")
	}
}

func TestAPKDistributionRetriesAndReusesVerifiedPreviousChunk(t *testing.T) {
    r,manifest,paths:=testAPKDistribution()
    priorData:=append(append([]byte{},paths[manifest.Parts[0].Path]...),[]byte("different previous tail")...)
    prior:=clientReleaseManifest{Version:"0.7.22",APKCommit:strings.Repeat("b",64),APKSHA256:testAPKDigest(priorData),APKSize:int64(len(priorData))}
    r.Previous=&prior
    dir:=t.TempDir()
    if err:=os.WriteFile(filepath.Join(dir,prior.APKSHA256+".apk"),priorData,0600);err!=nil{t.Fatal(err)}
    var manifestCalls,tailCalls atomic.Int32
    fetch:=func(_ context.Context,path string,_ int64)([]byte,error){
        switch path{
        case "release/parts.json":
            if manifestCalls.Add(1)==1{return nil,apkSourceHTTPError{503}}
        case manifest.Parts[0].Path:
            t.Error("already verified unchanged chunk was fetched again")
        case manifest.Parts[1].Path:
            if tailCalls.Add(1)==1{return nil,apkSourceHTTPError{429}}
        }
        return paths[path],nil
    }
    path,err:=prepareAPK(context.Background(),dir,r,fetch)
    if err!=nil||!matchesAPK(path,r)||manifestCalls.Load()!=2||tailCalls.Load()!=2{
        t.Fatalf("retry/reuse failed: %v, manifest=%d tail=%d",err,manifestCalls.Load(),tailCalls.Load())
    }
    var permanent atomic.Int32
    _,err=fetchAPKWithRetry(context.Background(),func(context.Context,string,int64)([]byte,error){
        permanent.Add(1);return nil,apkSourceHTTPError{404}
    },"missing",100)
    if err==nil||permanent.Load()!=1{t.Fatal("permanent failure should not be retried")}
}

func TestAPKUpdateOffersVerifiedPreviousWhileLatestPrepares(t *testing.T) {
    f:=newChatActionFixture(t)
    current,_,_:=testAPKDistribution()
    current.URL=f.s.origin+current.apkPath()
    priorData:=[]byte("previous verified bytes")
    previous:=clientReleaseManifest{Version:"0.7.22",APKCommit:strings.Repeat("b",64),APKSHA256:testAPKDigest(priorData),APKSize:int64(len(priorData))}
    previous.URL=f.s.origin+previous.apkPath()
    current.Previous=&previous
    config:=filepath.Join(t.TempDir(),"manifest.json")
    raw,_:=json.Marshal(current)
    if err:=os.WriteFile(config,raw,0600);err!=nil{t.Fatal(err)}
    t.Setenv("YECHAT_RELEASE_MANIFEST",config)
    t.Setenv("YECHAT_LATEST_VERSION","")
    t.Setenv("YECHAT_UPDATE_URL","")
    dir:=filepath.Join(filepath.Dir(f.s.files),"apk-cache")
    if err:=os.MkdirAll(dir,0700);err!=nil{t.Fatal(err)}
    priorPath:=filepath.Join(dir,previous.APKSHA256+".apk")
    if err:=os.WriteFile(priorPath,priorData,0600);err!=nil{t.Fatal(err)}
    f.s.apkCache.entries=map[string]*apkCacheEntry{current.APKSHA256:{busy:true},previous.APKSHA256:{ready:priorPath}}
    var offer appUpdateReply
    f.request("GET","/v1/app-update?version=0.7.21","",nil,200,&offer)
    if !offer.Available||offer.Version!=previous.Version||offer.SHA256!=previous.APKSHA256{t.Fatalf("fallback offer: %+v",offer)}
    offer=appUpdateReply{}
    f.request("GET","/v1/app-update?version=0.7.22","",nil,200,&offer)
    if offer.Available{t.Fatal("offered same version while latest prepares")}
}

func TestAPKPrewarmQueuesBothRetainedLinks(t *testing.T) {
    origin := "https://ye-chat.ru"
    current, _, _ := testAPKDistribution()
    current.URL = origin + current.apkPath()
    previous := current
    previous.Version = "0.7.22"
    previous.URL = origin + previous.apkPath()
    previous.APKSHA256 = testAPKDigest([]byte("different verified earlier APK"))
    current.Previous = &previous
    var seen []string
    request := func(r, retained clientReleaseManifest) string {
        if retained.Version != current.Version || retained.previousAPK(origin) == nil {
            t.Fatal("prewarm lost retained manifest")
        }
        seen = append(seen, r.Version)
        return ""
    }
    prewarmReleaseAPKs(current, origin, request)
    if strings.Join(seen, ",") != "0.7.22,0.7.23" {
        t.Fatalf("both retained versions must prewarm: %v", seen)
    }
    seen = nil
    previous.URL = "https://untrusted.invalid/previous.apk"
    prewarmReleaseAPKs(current, origin, func(r, _ clientReleaseManifest) string { seen = append(seen, r.Version); return "" })
    if strings.Join(seen, ",") != "0.7.23" {
        t.Fatalf("invalid previous must not prewarm: %v", seen)
    }
    current.URL = "https://untrusted.invalid/latest.apk"
    prewarmReleaseAPKs(current, origin, func(_, _ clientReleaseManifest) string { t.Fatal("invalid current prewarmed"); return "" })
}
