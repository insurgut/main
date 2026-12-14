package main

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAutomaticCatalogTracksPublicPrimary(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("route_owner", "")
	old := profileCatalogHTTP
	t.Cleanup(func() { profileCatalogHTTP = old; styleLookupNext.Store(0) })
	var calls atomic.Int32
	profileCatalogHTTP = &http.Client{Transport: paletteMockHTTP(func(r *http.Request) string {
		calls.Add(1)
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || strings.Contains(r.URL.String(), "route_owner") {
			t.Error("private data reached the catalog")
		}
		switch r.URL.Host {
		case "geocoding-api.open-meteo.com":
			return `{"generationtime_ms":1,"results":[{"name":"New York","country_code":"US","feature_code":"PPL","population":8000000}]}`
		case "musicbrainz.org":
			return `{"count":0,"artists":[]}`
		default:
			t.Errorf("unexpected provider: %s", r.URL.Host)
			return ""
		}
	})}
	styleLookupNext.Store(0)
	f.request("PUT", "/v1/me/usernames", owner, map[string][]string{"usernames": {"new_york", "route_owner"}}, 200, nil)
	var set struct {
		Eligibility string `json:"eligibility"`
		appearanceOptions
	}
	f.request("GET", "/v1/me/profile/palette", owner, nil, 200, &set)
	if set.Eligibility != "eligible" || len(set.Palettes) != 5 || calls.Load() != 2 {
		t.Fatalf("automatic classification for selected primary: %+v, calls=%d", set, calls.Load())
	}
	f.request("GET", "/v1/me/profile/palette", owner, nil, 200, &set)
	if calls.Load() != 2 {
		t.Fatalf("cache not used: %d", calls.Load())
	}
	f.request("PUT", "/v1/me/profile/palette", owner, map[string]any{"username": "route_owner", "colors": set.Palettes[0]}, 204, nil)
	f.request("PUT", "/v1/me/usernames", owner, map[string][]string{"usernames": {"lilacs", "route_owner", "new_york"}}, 200, nil)
	set.Eligibility = ""
	set.appearanceOptions = appearanceOptions{}
	f.request("GET", "/v1/me/profile/palette", owner, nil, 200, &set)
	if set.Eligibility != "eligible" || !set.Custom || len(set.Palettes) != 0 || calls.Load() != 2 {
		t.Fatalf("local classification without stale palette or external query: %+v, calls=%d", set, calls.Load())
	}
	var me profileInfo
	f.request("GET", "/v1/me", owner, nil, 200, &me)
	if me.Username != "route_owner" || len(me.UsernameColors) != 0 {
		t.Fatalf("stale style or changed routing identity: %+v", me)
	}
}
