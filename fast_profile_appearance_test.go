//go:build geodata || catalogtest

package main

import (
	"net/http"
	"reflect"
	"testing"
)

func TestFastProfileAppearanceForSavedPrimaryCity(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("qz_profile_tester", "")
	viewer, _ := f.signup("qz_profile_viewer", "")
	sample := func() profileInfo { var p profileInfo; f.request("GET", "/v1/me", owner, nil, 200, &p); return p }
	previous := profileCatalogHTTP
	t.Cleanup(func() { profileCatalogHTTP = previous })
	profileCatalogHTTP = &http.Client{Transport: paletteMockHTTP(func(*http.Request) string {
		t.Fatal("opening profile attempted a network lookup")
		return ""
	})}
	f.request("PUT", "/v1/me/usernames", owner, map[string][]string{"usernames": {"qz_profile_tester", "warsaw"}}, 200, nil)
	if p := sample(); p.UsernameAppearance != nil {
		t.Fatalf("a nonprimary alias activated style: %+v", p.UsernameAppearance)
	}
	f.request("PUT", "/v1/me/usernames", owner, map[string]string{"primary_username": "warsaw"}, 200, nil)
	p := sample()
	if p.UsernameAppearance == nil || p.PrimaryUsername != "warsaw" || p.UsernameAppearance.Username != "warsaw" ||
		len(p.UsernameAppearance.Palettes) != 5 || !reflect.DeepEqual(p.UsernameAppearance.Palettes[0], countryFlagColors["PL"]) {
		t.Fatalf("no Warsaw palette immediately after confirmed promotion: %+v", p.UsernameAppearance)
	}
	var public profileInfo
	f.request("GET", "/v1/users/warsaw", viewer, nil, 200, &public)
	if public.UsernameAppearance != nil {
		t.Fatal("own-profile style options exposed to other user")
	}
	for _, colors := range p.UsernameAppearance.Palettes {
		f.request("PUT", "/v1/me/profile/palette", owner, map[string]any{"username": p.Username, "colors": colors}, 204, nil)
	}
	f.request("PUT", "/v1/me/usernames", owner, map[string]string{"primary_username": "qz_profile_tester"}, 200, nil)
	if p := sample(); p.UsernameAppearance != nil {
		t.Fatalf("obsolete Warsaw options persisted: %+v", p.UsernameAppearance)
	}
}

func TestFastCatalogDeploymentProbes(t *testing.T) {
	f := newChatActionFixture(t)
	var health struct {
		Status   string
		Version  string
		Palettes map[string]int `json:"city_palettes"`
	}
	f.request("GET", "/healthz?catalog_check=1", "", nil, 200, &health)
	if health.Status != "ok" || health.Version != serviceVersion || len(health.Palettes) != 3 {
		t.Fatal(health)
	}
	for _, name := range []string{"warsaw", "moskva", "kuala_lumpur"} {
		if health.Palettes[name] != 5 {
			t.Fatal(health)
		}
	}
}

func BenchmarkCityPaletteCold(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_, _, _ = lookupGeography("warsaw", embeddedGeography)
	}
}

func BenchmarkCityPaletteCached(b *testing.B) {
	_, _, _ = localGeography("warsaw")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _ = localGeography("warsaw")
	}
}
