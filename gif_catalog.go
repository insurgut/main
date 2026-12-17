package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image/gif"
	"image/png"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	gifMaxBytes        = 4 << 20
	gifMaxMeta         = 1 << 20
	gifMaxCache        = 40 << 20
	gifMaxEdge         = 1280
	gifMaxResults      = 6
	gifCacheTTL        = 15 * time.Minute
	gifSearchTTL       = 3 * time.Minute
	gifSearchOperation = "/v1/gifs/search"
	gifAssetOperation  = "/v1/gifs/{id}"
)

type gifAsset struct {
	key    string
	body   []byte
	poster []byte
	width  int
	height int
	ends   time.Time
}

type gifQueryReply struct {
	keys []string
	ends time.Time
}

type gifCatalog struct {
	mu       sync.Mutex
	secret   [32]byte
	assets   map[string]gifAsset
	queries  map[string]gifQueryReply
	usage    int
	searches chan struct{}
	outbound *http.Client
	discover func(context.Context, string) ([]gifAsset, bool)
}

func newGIFCatalog() *gifCatalog {
	c := &gifCatalog{
		assets: map[string]gifAsset{}, queries: map[string]gifQueryReply{}, searches: make(chan struct{}, 3),
		outbound: &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone(), Timeout: 5 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }},
	}
	if _, err := rand.Read(c.secret[:]); err != nil {
		panic("GIF signing secret unavailable")
	}
	c.discover = c.discoverGIFs
	return c
}

func (s *service) bindGIFRoutes(route func(string, http.HandlerFunc)) {
	c := newGIFCatalog()
	route("POST "+gifSearchOperation, s.authorize(func(w http.ResponseWriter, r *http.Request) {
		if !s.limit(w, r, "gif-search:"+active(r).owner, 24, 60) {
			return
		}
		c.search(w, r)
	}))
	route("GET "+gifAssetOperation, s.authorize(c.serveAsset))
}

func normalizeGIFQuery(text string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return unicode.ToLower(r)
	}, text)
	words := strings.Fields(cleaned)
	runes := []rune(strings.Join(words, " "))
	if len(runes) > 96 {
		runes = runes[:96]
	}
	return strings.TrimSpace(string(runes))
}

func (c *gifCatalog) search(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query string `json:"query"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.Decode(new(any)) != io.EOF {
		reject(w, 400, "invalid_gif_query")
		return
	}
	query := normalizeGIFQuery(in.Query)
	now := time.Now()
	results, cached := c.lookupQuery(query, now)
	if !cached {
		if len([]rune(query)) >= 2 {
			select {
			case c.searches <- struct{}{}:
				selected, reached := c.discover(r.Context(), query)
				<-c.searches
				if !reached && len(selected) == 0 {
					w.Header().Set("Retry-After", "3")
					reject(w, http.StatusServiceUnavailable, "gif_provider_unavailable")
					return
				}
				results = c.remember(query, selected, reached, time.Now())
			default:
				w.Header().Set("Retry-After", "1")
				reject(w, http.StatusServiceUnavailable, "gif_search_busy")
				return
			}
		}
	}
	type item struct {
		ID     string `json:"id"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	rows := make([]item, 0, len(results))
	sess := active(r)
	for _, g := range results {
		exp := time.Now().Add(gifSearchTTL).Unix()
		if exp > g.ends.Unix() {
			exp = g.ends.Unix()
		}
		rows = append(rows, item{c.issue(sess, g.key, exp), g.width, g.height})
	}
	write(w, 200, map[string]any{"results": rows})
}

func (c *gifCatalog) issue(sess session, key string, expires int64) string {
	payload := key + "." + strconv.FormatInt(expires, 10)
	mac := hmac.New(sha256.New, c.secret[:])
	mac.Write([]byte("yechat-gif-v1\x00"))
	mac.Write(sess.token)
	mac.Write([]byte(payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (c *gifCatalog) serveAsset(w http.ResponseWriter, r *http.Request) {
	raw := r.PathValue("id")
	key, rest, present := strings.Cut(raw, ".")
	exp, sig, two := strings.Cut(rest, ".")
	expiry, e := strconv.ParseInt(exp, 10, 64)
	now := time.Now()
	if !present || !two || len(key) != 48 || len(sig) != 43 || e != nil || expiry <= now.Unix() ||
		expiry > now.Add(gifSearchTTL+time.Second).Unix() || !hmac.Equal([]byte(raw), []byte(c.issue(active(r), key, expiry))) {
		reject(w, 404, "gif_unavailable")
		return
	}
	c.mu.Lock()
	row, ok := c.assets[key]
	c.mu.Unlock()
	if !ok || !row.ends.After(now) {
		reject(w, 404, "gif_unavailable")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Query().Get("preview") == "1" {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", strconv.Itoa(len(row.poster)))
		_, _ = w.Write(row.poster)
	} else {
		w.Header().Set("Content-Type", "image/gif")
		w.Header().Set("Content-Length", strconv.Itoa(len(row.body)))
		_, _ = w.Write(row.body)
	}
}

func (c *gifCatalog) lookupQuery(query string, now time.Time) ([]gifAsset, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	reply, ok := c.queries[query]
	if !ok || !reply.ends.After(now) {
		return nil, false
	}
	var rows []gifAsset
	for _, key := range reply.keys {
		if row, found := c.assets[key]; found && row.ends.After(now) {
			rows = append(rows, row)
		}
	}
	return rows, len(rows) > 0 || len(reply.keys) == 0
}

func (c *gifCatalog) remember(query string, rows []gifAsset, sourcesReached bool, now time.Time) []gifAsset {
	if len(rows) == 0 && !sourcesReached {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, row := range c.assets {
		if !row.ends.After(now) {
			c.usage -= len(row.body) + len(row.poster)
			delete(c.assets, key)
		}
	}
	reply := gifQueryReply{ends: now.Add(gifSearchTTL)}
	if len(rows) == 0 {
		reply.ends = now.Add(20 * time.Second)
	}
	for i, row := range rows {
		row.ends = now.Add(gifCacheTTL)
		cost := len(row.body) + len(row.poster)
		if old, ok := c.assets[row.key]; ok {
			c.usage -= len(old.body) + len(old.poster)
			delete(c.assets, row.key)
		}
		for c.usage+cost > gifMaxCache {
			var oldest gifAsset
			for _, it := range c.assets {
				if oldest.key == "" || it.ends.Before(oldest.ends) {
					oldest = it
				}
			}
			if oldest.key == "" {
				break
			}
			c.usage -= len(oldest.body) + len(oldest.poster)
			delete(c.assets, oldest.key)
		}
		c.assets[row.key] = row
		c.usage += cost
		rows[i] = row
		reply.keys = append(reply.keys, row.key)
	}
	for k, v := range c.queries {
		if !v.ends.After(now) {
			delete(c.queries, k)
		}
	}
	if len(c.queries) >= 160 {
		oldest := query
		exp := reply.ends
		for k, v := range c.queries {
			if v.ends.Before(exp) {
				oldest = k
				exp = v.ends
			}
		}
		if oldest != query {
			delete(c.queries, oldest)
		} else {
			return rows
		}
	}
	c.queries[query] = reply
	return rows
}

var gifCDN = map[string]bool{
	"upload.wikimedia.org": true, "live.staticflickr.com": true, "images.metmuseum.org": true,
	"cdn.loc.gov": true, "inaturalist-open-data.s3.amazonaws.com": true,
}

func allowGIFURL(u *url.URL, hosts map[string]bool) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	return hosts[strings.ToLower(u.Hostname())]
}

func (c *gifCatalog) readGIFURL(ctx context.Context, u *url.URL, hosts map[string]bool, want string, max int) ([]byte, error) {
	for redirects := 0; redirects <= 2; redirects++ {
		if !allowGIFURL(u, hosts) {
			return nil, errors.New("GIF host rejected")
		}
		q, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		q.Header.Set("Accept", want)
		q.Header.Set("User-Agent", "yechat/0.5.4 (public-domain image search; messenger backend)")
		response, err := c.outbound.Do(q)
		if err != nil {
			return nil, err
		}
		if response.StatusCode == 301 || response.StatusCode == 302 || response.StatusCode == 303 || response.StatusCode == 307 || response.StatusCode == 308 {
			target, e := response.Location()
			response.Body.Close()
			if e != nil {
				return nil, e
			}
			u = target
			continue
		}
		provided, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
		compatible := provided == want || (want == "image/gif" && (provided == "" || provided == "application/octet-stream" || provided == "binary/octet-stream"))
		if response.StatusCode != 200 || !compatible || response.ContentLength > int64(max) {
			response.Body.Close()
			return nil, errors.New("GIF provider response rejected")
		}
		body, err := io.ReadAll(io.LimitReader(response.Body, int64(max)+1))
		response.Body.Close()
		if err != nil || len(body) > max {
			return nil, errors.New("GIF provider response too large")
		}
		return body, nil
	}
	return nil, errors.New("GIF redirect limit")
}

func allowedGIFLicense(license string) bool {
	switch strings.ToLower(license) {
	case "pd", "pdm", "cc0":
		return true
	}
	return false
}

type gifCandidate struct{ URL *url.URL }

func normalizeGIFCandidate(raw string, size int64, width, height int) (gifCandidate, bool) {
	u, err := url.Parse(raw)
	if err != nil || !allowGIFURL(u, gifCDN) || !strings.HasSuffix(strings.ToLower(u.Path), ".gif") ||
		size < 0 || size > gifMaxBytes || width < 0 || height < 0 || width > gifMaxEdge || height > gifMaxEdge {
		return gifCandidate{}, false
	}
	q := u.Query()
	for _, k := range []string{"utm_source", "utm_campaign", "utm_content", "utm_medium"} {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	u.Fragment = ""
	return gifCandidate{u}, true
}

func (c *gifCatalog) findCommons(ctx context.Context, term string) ([]gifCandidate, error) {
	u := &url.URL{Scheme: "https", Host: "commons.wikimedia.org", Path: "/w/api.php"}
	q := url.Values{"action": {"query"}, "generator": {"search"}, "gsrnamespace": {"6"},
		"gsrsearch": {strings.ReplaceAll(term, "\"", " ") + " filemime:image/gif"}, "gsrlimit": {"18"}, "prop": {"imageinfo"},
		"iiprop": {"url|mime|size|extmetadata"}, "iiextmetadatafilter": {"License|Restrictions"}, "format": {"json"}, "formatversion": {"2"}}
	u.RawQuery = q.Encode()
	body, err := c.readGIFURL(ctx, u, map[string]bool{u.Host: true}, "application/json", gifMaxMeta)
	if err != nil {
		return nil, err
	}
	var response struct {
		Query struct {
			Pages []struct {
				Index int `json:"index"`
				Info  []struct {
					URL    string `json:"url"`
					MIME   string `json:"mime"`
					Width  int    `json:"width"`
					Height int    `json:"height"`
					Size   int64  `json:"size"`
					Meta   map[string]struct {
						Value string `json:"value"`
					} `json:"extmetadata"`
				} `json:"imageinfo"`
			} `json:"pages"`
		} `json:"query"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &response); err != nil || len(response.Error) > 0 {
		return nil, errors.New("invalid commons search response")
	}
	sort.SliceStable(response.Query.Pages, func(i, j int) bool { return response.Query.Pages[i].Index < response.Query.Pages[j].Index })
	var rows []gifCandidate
	for _, page := range response.Query.Pages {
		if len(page.Info) == 0 {
			continue
		}
		v := page.Info[0]
		parsed, err := url.Parse(v.URL)
		if err != nil || !allowGIFURL(parsed, map[string]bool{"upload.wikimedia.org": true}) || v.MIME != "image/gif" ||
			!allowedGIFLicense(v.Meta["License"].Value) || strings.TrimSpace(v.Meta["Restrictions"].Value) != "" {
			continue
		}
		if candidate, ok := normalizeGIFCandidate(v.URL, v.Size, v.Width, v.Height); ok {
			rows = append(rows, candidate)
		}
	}
	return rows, nil
}

func (c *gifCatalog) findOpenverse(ctx context.Context, term string) ([]gifCandidate, error) {
	u := &url.URL{Scheme: "https", Host: "api.openverse.org", Path: "/v1/images/"}
	u.RawQuery = url.Values{"q": {term}, "extension": {"gif"}, "license": {"cc0,pdm"}, "mature": {"false"}, "page_size": {"18"}}.Encode()
	body, err := c.readGIFURL(ctx, u, map[string]bool{u.Host: true}, "application/json", gifMaxMeta)
	if err != nil {
		return nil, err
	}
	var response struct {
		Results []struct {
			URL     string `json:"url"`
			License string `json:"license"`
			Mature  *bool  `json:"mature"`
			Width   int    `json:"width"`
			Height  int    `json:"height"`
			Size    int64  `json:"filesize"`
		} `json:"results"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(body, &response); err != nil || response.Detail != "" {
		return nil, errors.New("invalid openverse search response")
	}
	var rows []gifCandidate
	for _, v := range response.Results {
		if !allowedGIFLicense(v.License) || v.Mature == nil || *v.Mature {
			continue
		}
		if candidate, ok := normalizeGIFCandidate(v.URL, v.Size, v.Width, v.Height); ok {
			rows = append(rows, candidate)
		}
	}
	return rows, nil
}

func (c *gifCatalog) discoverGIFs(ctx context.Context, term string) ([]gifAsset, bool) {
	discovery, cancel := context.WithTimeout(ctx, 2300*time.Millisecond)
	defer cancel()
	type page struct {
		rows []gifCandidate
		err  error
	}
	pages := make(chan page, 2)
	for _, read := range []func(context.Context, string) ([]gifCandidate, error){c.findCommons, c.findOpenverse} {
		go func(f func(context.Context, string) ([]gifCandidate, error)) {
			rows, err := f(discovery, term)
			pages <- page{rows, err}
		}(read)
	}
	var sources [][]gifCandidate
	for i := 0; i < 2; i++ {
		select {
		case p := <-pages:
			if p.err == nil {
				sources = append(sources, p.rows)
			}
		case <-discovery.Done():
			i = 2
		}
	}
	if len(sources) == 0 {
		return nil, false
	}
	var candidates []gifCandidate
	seen := map[string]bool{}
	for i := 0; i < 18; i++ {
		for _, source := range sources {
			if i >= len(source) {
				continue
			}
			candidate := source[i]
			if !seen[candidate.URL.String()] {
				seen[candidate.URL.String()] = true
				candidates = append(candidates, candidate)
			}
		}
	}
	if len(candidates) > 15 {
		candidates = candidates[:15]
	}
	download, stop := context.WithTimeout(ctx, 4*time.Second)
	defer stop()
	jobs := make(chan gifCandidate, len(candidates))
	out := make(chan gifAsset, len(candidates))
	for _, v := range candidates {
		jobs <- v
	}
	close(jobs)
	for i := 0; i < 4; i++ {
		go func() {
			for job := range jobs {
				if download.Err() != nil {
					return
				}
				data, err := c.readGIFURL(download, job.URL, gifCDN, "image/gif", gifMaxBytes)
				if err != nil {
					out <- gifAsset{}
					continue
				}
				asset, ok := decodeGIFAsset(data)
				if !ok {
					out <- gifAsset{}
					continue
				}
				out <- asset
			}
		}()
	}
	var results []gifAsset
	dedup := map[string]bool{}
	total := 0
	for i := 0; i < len(candidates); i++ {
		select {
		case asset := <-out:
			count := len(asset.body) + len(asset.poster)
			if asset.key != "" && !dedup[asset.key] && total+count <= 12<<20 {
				dedup[asset.key] = true
				total += count
				results = append(results, asset)
				if len(results) >= gifMaxResults {
					return results, true
				}
			}
		case <-download.Done():
			return results, true
		}
	}
	return results, true
}

func decodeGIFAsset(data []byte) (gifAsset, bool) {
	w, h, valid := safeGIFStructure(data)
	if !valid {
		return gifAsset{}, false
	}
	frames, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil || len(frames.Image) < 2 {
		return gifAsset{}, false
	}
	var preview bytes.Buffer
	if err := png.Encode(&preview, frames.Image[0]); err != nil || preview.Len() > gifMaxMeta {
		return gifAsset{}, false
	}
	fp := sha256.Sum256(data)
	return gifAsset{key: hex.EncodeToString(fp[:24]), body: data, poster: preview.Bytes(), width: w, height: h}, true
}

// Scan bounded GIF blocks before allocating untrusted frame streams in the decoder.
func safeGIFStructure(p []byte) (int, int, bool) {
	if len(p) < 15 || len(p) > gifMaxBytes || p[len(p)-1] != 0x3b || (string(p[:6]) != "GIF87a" && string(p[:6]) != "GIF89a") {
		return 0, 0, false
	}
	le := func(i int) int { return int(binary.LittleEndian.Uint16(p[i : i+2])) }
	w, h := le(6), le(8)
	if w < 1 || h < 1 || w > gifMaxEdge || h > gifMaxEdge {
		return 0, 0, false
	}
	i, frames := 13, 0
	if p[10]&128 != 0 {
		i += 3 * (2 << uint(p[10]&7))
	}
	for i < len(p) {
		op := p[i]
		i++
		switch op {
		case 0x3b:
			return w, h, i == len(p) && frames >= 2
		case 0x21:
			i++
			if i >= len(p) {
				return 0, 0, false
			}
		case 0x2c:
			if i+9 >= len(p) {
				return 0, 0, false
			}
			x, y, fw, fh := le(i), le(i+2), le(i+4), le(i+6)
			frames++
			if fw < 1 || fh < 1 || x+fw > w || y+fh > h || frames > 160 || int64(frames)*int64(w)*int64(h) > 36_000_000 {
				return 0, 0, false
			}
			flags := p[i+8]
			i += 9
			if flags&128 != 0 {
				i += 3 * (2 << uint(flags&7))
			}
			if i >= len(p) || p[i] < 2 || p[i] > 8 {
				return 0, 0, false
			}
			i++
		default:
			return 0, 0, false
		}
		for i < len(p) {
			n := int(p[i])
			i++
			if n == 0 {
				break
			}
			i += n
		}
	}
	return 0, 0, false
}
