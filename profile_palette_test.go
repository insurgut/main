package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestProfilePaletteOwnerAndReset(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("lina_25", "")
	visitor, _ := f.signup("guest", "")
	op := "/v1/me/profile/palette"
	f.request("POST", op, "", nil, 401, nil)
	var options appearanceOptions
	f.request("POST", op, owner, map[string]any{}, 200, &options)
	if !options.Custom || len(options.Palettes) != 0 || options.Portrait {
		t.Fatal(options)
	}
	pick := map[string]any{"username": "lina_25", "colors": []string{"#ab33cd", "#eeff22"}}
	f.request("PUT", op, visitor, pick, 409, nil)
	f.request("PUT", op, owner, map[string]any{"username": "lina_25", "colors": []string{"#ABCDEF", "#BAD"}}, 400, nil)
	f.request("PUT", op, owner, pick, 204, nil)
	var result profileInfo
	f.request("GET", "/v1/users/lina_25", visitor, nil, 200, &result)
	if strings.Join(result.UsernameColors, ",") != "#AB33CD,#EEFF22" {
		t.Fatal(result)
	}
	f.request("PUT", "/v1/me/username", owner, map[string]string{"username": "LinA_26"}, 200, nil)
	f.request("PUT", op, owner, pick, 409, nil)
	result = profileInfo{}
	f.request("GET", "/v1/users/lina_26", visitor, nil, 200, &result)
	if len(result.UsernameColors) != 0 {
		t.Fatal("old style transferred through rename")
	}
	f.request("PUT", op, owner, map[string]any{"username": "lina_26", "colors": []string{}}, 204, nil)
}

type paletteMockHTTP func(*http.Request) string

func (mock paletteMockHTTP) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(mock(r))), Header: make(http.Header)}, nil
}
func TestCatalogUsesExactNormalizedNames(t *testing.T) {
	old := profileCatalogHTTP
	defer func() { profileCatalogHTTP = old }()
	profileCatalogHTTP = &http.Client{Transport: paletteMockHTTP(func(r *http.Request) string {
		if r.URL.Host != "www.wikidata.org" || r.Header.Get("Authorization") != "" || r.Header.Get("User-Agent") != profileCatalogAgent {
			t.Fatal("unexpected catalog request", r.URL)
		}
		if r.URL.Query().Get("action") == "wbsearchentities" {
			return `{"search":[{"id":"Q1"},{"id":"Q2"}]}`
		}
		return `{"entities":{"Q1":{"labels":{"en":{"value":"New York"}},"claims":{"P31":[{"mainsnak":{"datavalue":{"value":{"id":"Q515"}}}}],"P17":[{"mainsnak":{"datavalue":{"value":{"id":"Q30"}}}}]}},"Q2":{"labels":{"en":{"value":"New York City Game"}},"claims":{"P31":[{"mainsnak":{"datavalue":{"value":{"id":"Q515"}}}}],"P17":[{"mainsnak":{"datavalue":{"value":{"id":"Q30"}}}}]}}}}`
	})}
	a, err := checkAppearance(t.Context(), "new_york")
	if err != nil || len(a.Palettes) != 5 || a.Custom || a.Portrait {
		t.Fatal(a, err)
	}
	a, err = checkAppearance(t.Context(), "york")
	if err != nil || len(a.Palettes) != 0 {
		t.Fatal(a, err)
	}
}

func TestAllowedPortraitFallbackPrivacy(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("sample_artist", "")
	visitor, _ := f.signup("guest", "")
	raw, _ := json.Marshal(appearanceOptions{Portrait: true, Palettes: [][]string{{"#FF0000"}}})
	_, err := f.s.db.Exec("INSERT INTO profile_palette(owner,options,portrait_url,expires,portrait,colors) VALUES(?,?,?,?,?,?)",
		"sample_artist", string(raw), "https://upload.wikimedia.org/wikipedia/commons/thumb/example.jpg/256px-example.jpg", f.tick.Load()+60, []byte{0, 1, 2}, "[]")
	if err != nil {
		t.Fatal(err)
	}
	var p profileInfo
	f.request("GET", "/v1/users/sample_artist", visitor, nil, 200, &p)
	if !p.StyledPortrait || p.AvatarURL == "" {
		t.Fatal(p)
	}
	if !safePortraitURL("https://upload.wikimedia.org/wikipedia/commons/thumb/example.jpg/256px-example.jpg") ||
		safePortraitURL("https://upload.wikimedia.org.example.com/wikipedia/commons/thumb/x") ||
		safePortraitURL("https://upload.wikimedia.org/wikipedia/commons/thumb/x?secret=1") ||
		safePortraitURL("http://upload.wikimedia.org/wikipedia/commons/thumb/x") {
		t.Fatal("unexpected portrait URL acceptance")
	}
	f.request("PUT", "/v1/me/privacy", owner, map[string]string{"avatar": "nobody"}, 200, nil)
	p = profileInfo{}
	f.request("GET", "/v1/users/sample_artist", visitor, nil, 200, &p)
	if p.StyledPortrait || p.AvatarURL != "" {
		t.Fatal("private avatar details leaked")
	}
	f.request("GET", "/v1/avatars/sample_artist", visitor, nil, 404, nil)
	f.request("GET", "/v1/avatars/sample_artist", owner, nil, 200, nil)
	f.request("PUT", "/v1/me/profile/palette", owner, map[string]any{"username": "sample_artist", "colors": []string{"#00FF00"}}, 400, nil)
	f.request("PUT", "/v1/me/profile/palette", owner, map[string]any{"username": "sample_artist", "colors": []string{}}, 204, nil)
	f.request("GET", "/v1/avatars/sample_artist", owner, nil, 404, nil)
}

func TestASCIIUsernameBeforeFolding(t *testing.T) {
	if got := normalizeASCIIUsername(" @ABC_123 "); got != "abc_123" {
		t.Fatal(got)
	}
	for _, raw := range []string{"Karl", "Änne", "тима"} {
		if got := normalizeASCIIUsername(raw); usernamePattern.MatchString(got) {
			t.Errorf("invalid username accepted: %s", got)
		}
	}
}

func TestPortraitCanonicalLicenseAndAttribution(t *testing.T) {
	const url = "https://thumb.wikimedia.org/wikipedia/commons/thumb/a/b/photo.jpg/250px-photo.jpg"
	if canonicalPortraitURL(url+"?utm_source=commons.wikimedia.org&utm_content=thumbnail") != url ||
		canonicalPortraitURL(url+"?other=1") != "" || canonicalPortraitURL("https://thumb.wikimedia.org.example.net/wikipedia/commons/thumb/a") != "" {
		t.Fatal("incorrect host or query allowlist")
	}
	for _, v := range []struct {
		href, name, author, restriction string
		allowed                         bool
	}{
		{"https://creativecommons.org/publicdomain/zero/1.0", "CC0", "", "", true},
		{"https://creativecommons.org/licenses/by/4.0", "CC BY 4.0", "<a>Artist</a>", "", true},
		{"https://creativecommons.org/licenses/by-sa/3.0", "CC BY-SA 3.0", "Artist", "", true},
		{"https://creativecommons.org/licenses/by/4.0", "CC BY 3.0", "Artist", "", false},
		{"https://creativecommons.org/licenses/by/4.0", "CC BY 4.0", "", "", false},
		{"https://creativecommons.org/licenses/by-nc/4.0", "CC BY-NC 4.0", "Artist", "", false},
		{"https://creativecommons.org/licenses/by/4.0", "CC BY 4.0", "Artist", "personality rights", false},
	} {
		mock := commonsImageDetails{Thumburl: url, Extmetadata: map[string]struct{ Value string }{
			"LicenseUrl": {v.href}, "LicenseShortName": {v.name}, "Artist": {v.author}, "Restrictions": {v.restriction},
		}}
		opts := classifyPortraitFile("File:Portrait.jpg", mock)
		if (opts != nil) != v.allowed {
			t.Fatalf("wrong eligibility for %+v", v)
		}
		if opts != nil && (opts.Source != "https://commons.wikimedia.org/wiki/File:Portrait.jpg" || strings.Contains(opts.Author, "<")) {
			t.Fatalf("invalid source or unsafe author: %+v", opts)
		}
	}
}

func TestPortraitSavedWithCredit(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("sample_artist", "")
	viewer, _ := f.signup("guest", "")
	expected := portraitLicense{Title: "Example artist.jpg", Author: "A. Photographer", License: "CC BY-SA 4.0",
		LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/", Source: "https://commons.wikimedia.org/wiki/File:Example_artist.jpg"}
	choices, _ := json.Marshal(appearanceOptions{Portrait: true, PortraitDetails: &expected})
	const cdn = "https://thumb.wikimedia.org/wikipedia/commons/thumb/a/b/Example_artist.jpg/250px-Example_artist.jpg"
	_, err := f.s.db.Exec("INSERT INTO profile_palette(owner,options,portrait_url,expires) VALUES(?,?,?,?)",
		"sample_artist", string(choices), cdn, f.tick.Load()+60)
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err = png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	old := profileCatalogHTTP
	defer func() { profileCatalogHTTP = old }()
	profileCatalogHTTP = &http.Client{Transport: paletteMockHTTP(func(r *http.Request) string {
		if r.URL.String() != cdn || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected portrait request", r.URL)
		}
		return raw.String()
	})}
	f.request("PUT", "/v1/me/profile/palette", owner, map[string]any{"username": "sample_artist", "portrait": true}, 204, nil)
	var p profileInfo
	f.request("GET", "/v1/users/sample_artist", viewer, nil, 200, &p)
	if p.PortraitDetails == nil || *p.PortraitDetails != expected {
		t.Fatal("attribution missing", p.PortraitDetails)
	}
	var data []byte
	if err = f.s.db.QueryRow("SELECT portrait FROM profile_palette WHERE owner='sample_artist'").Scan(&data); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(expected.Author)) || !bytes.Contains(data, []byte(expected.LicenseURL)) {
		t.Fatal("PNG bytes omitted attribution")
	}
	if _, err = png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	f.request("PUT", "/v1/me/privacy", owner, map[string]string{"avatar": "nobody"}, 200, nil)
	p = profileInfo{}
	f.request("GET", "/v1/users/sample_artist", viewer, nil, 200, &p)
	if p.PortraitDetails != nil || p.AvatarURL != "" {
		t.Fatal("private artwork or credit visible")
	}
	f.request("DELETE", "/v1/me/avatar", owner, nil, 204, nil)
	f.request("GET", "/v1/avatars/sample_artist", owner, nil, 404, nil)
	p = profileInfo{}
	f.request("GET", "/v1/me", owner, nil, 200, &p)
	if p.PortraitDetails != nil || p.AvatarURL != "" {
		t.Fatal("removed artwork or credit survived deletion")
	}
}

func TestViewingProfileNeverCallsCatalog(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("sample_artist", "")
	viewer, _ := f.signup("guest", "")
	old := profileCatalogHTTP
	defer func() { profileCatalogHTTP = old }()
	profileCatalogHTTP = &http.Client{Transport: paletteMockHTTP(func(r *http.Request) string {
		t.Fatal("ordinary profile view made an external catalog request")
		return ""
	})}
	f.request("GET", "/v1/users/sample_artist", viewer, nil, 200, nil)
	f.request("GET", "/v1/me", owner, nil, 200, nil)
	f.request("GET", "/v1/avatars/sample_artist", viewer, nil, 404, nil)
}

func TestProfileAppearanceEligibilityUsesOnlyOwnerCache(t *testing.T) {
	f := newChatActionFixture(t)
	person, _ := f.signup("sample_artist", "")
	custom, _ := f.signup("li_owner", "")
	previous := profileCatalogHTTP
	defer func() { profileCatalogHTTP = previous }()
	profileCatalogHTTP = &http.Client{Transport: paletteMockHTTP(func(r *http.Request) string { t.Fatal("eligibility called catalog"); return "" })}
	check := func(token, want string) {
		var answer struct {
			Eligibility string `json:"eligibility"`
			appearanceOptions
		}
		f.request("GET", "/v1/me/profile/palette", token, nil, 200, &answer)
		if answer.Eligibility != want {
			t.Fatalf("got %v, want %s", answer, want)
		}
	}
	f.request("GET", "/v1/me/profile/palette", "", nil, 401, nil)
	check(person, "unknown")
	check(custom, "eligible")
	f.request("PUT", "/v1/me/profile/palette", custom, map[string]any{"username": "li_owner", "colors": []string{"#001122"}}, 204, nil)
	if _, err := f.s.db.Exec("INSERT INTO profile_palette(owner,options,expires) VALUES (?,?,?)", "sample_artist", "{}", f.tick.Load()+2); err != nil {
		t.Fatal(err)
	}
	check(person, "ineligible")
	f.tick.Add(3)
	check(person, "unknown")
	if _, err := f.s.db.Exec("UPDATE profile_palette SET options=? WHERE owner=?",
		`{"palettes":[["#001122"]]}`, "sample_artist"); err != nil {
		t.Fatal(err)
	}
	check(person, "eligible")
	f.request("PUT", "/v1/me/profile/palette", person, map[string]any{"username": "sample_artist", "colors": []string{"#001122"}}, 204, nil)
	f.request("PUT", "/v1/me/username", person, map[string]string{"username": "another_artist"}, 200, nil)
	check(person, "unknown")
}
