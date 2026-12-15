package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestSupplementalPaletteSourceUsesOwnActiveNameWithoutPromotion(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("qz_palette_owner", "")
	other, _ := f.signup("qz_palette_other", "")
	path := "/v1/me/profile/palette"
	f.request("PUT", "/v1/me/usernames", owner, map[string][]string{"usernames": {"qz_palette_owner", "liqz_secondary", "qz_order_other"}}, 200, nil)
	var public, original profileInfo
	f.request("GET", "/v1/me", owner, nil, 200, &original)
	if len(original.UsernameAppearanceSources) != 3 || original.UsernameAppearanceSources[1].Username != "liqz_secondary" ||
		!original.UsernameAppearanceSources[1].Custom || original.PrimaryUsername != "qz_palette_owner" {
		t.Fatalf("unavailable secondary: %+v", original)
	}
	f.request("GET", "/v1/users/qz_palette_owner", other, nil, 200, &public)
	if len(public.UsernameAppearanceSources) != 0 || public.UsernameAppearanceSource != "" {
		t.Fatal("owner-only style state exposed")
	}
	var choice paletteReply
	f.request("GET", path+"?source=liqz_secondary", owner, nil, 200, &choice)
	if !choice.Custom || choice.Eligibility != "eligible" || choice.Source != "liqz_secondary" || choice.SavedSource != "" {
		t.Fatal(choice)
	}
	f.request("GET", path+"?source=liqz_secondary", other, nil, 409, nil)
	f.request("PUT", path, other, map[string]any{"username": "qz_palette_other", "source": "liqz_secondary", "colors": []string{"#FF00FF"}}, 409, nil)
	f.request("PUT", path, owner, map[string]any{"username": "qz_palette_owner", "source": "liqz_secondary", "colors": []string{"#FF00FF"}}, 204, nil)
	f.request("GET", "/v1/me", owner, nil, 200, &original)
	if original.PrimaryUsername != "qz_palette_owner" || original.UsernameAppearanceSource != "liqz_secondary" ||
		original.UsernameAppearance == nil || original.UsernameAppearance.Username != "liqz_secondary" ||
		!reflect.DeepEqual(original.UsernameColors, []string{"#FF00FF"}) {
		t.Fatalf("style changed primary or lost source: %+v", original)
	}
	f.request("GET", path, owner, nil, 200, &choice)
	if choice.Source != "liqz_secondary" || choice.SavedSource != "liqz_secondary" {
		t.Fatal(choice)
	}
	f.request("PUT", "/v1/me/usernames", owner, map[string]string{"primary_username": "qz_order_other"}, 200, nil)
	f.request("GET", "/v1/me", owner, nil, 200, &original)
	if original.PrimaryUsername != "qz_order_other" || original.UsernameAppearanceSource != "liqz_secondary" ||
		!reflect.DeepEqual(original.UsernameColors, []string{"#FF00FF"}) {
		t.Fatalf("still-active style did not survive promotion: %+v", original)
	}
	f.request("PUT", "/v1/me/usernames", owner, map[string]string{"revoke_username": "liqz_secondary"}, 200, nil)
	f.request("GET", path+"?source=liqz_secondary", owner, nil, 409, nil)
	f.request("PUT", path, owner, map[string]any{"username": "qz_palette_owner", "source": "liqz_secondary", "colors": []string{"#1E69FF"}}, 409, nil)
	// Decode into fresh object because the remaining fields are omitted on purpose.
	original = profileInfo{}
	f.request("GET", "/v1/me", owner, nil, 200, &original)
	if original.UsernameAppearanceSource != "" || len(original.UsernameColors) != 0 {
		t.Fatalf("revoked source survived: %+v", original)
	}
}

func TestSupplementalSourcesDoNotShareArtistCache(t *testing.T) {
	f := newChatActionFixture(t)
	token, _ := f.signup("qz_palette_artist", "")
	f.request("PUT", "/v1/me/usernames", token, map[string][]string{"usernames": {"qz_palette_artist", "qz_fixture_artist", "qz_regular_alias"}}, 200, nil)
	old := profileCatalogHTTP
	t.Cleanup(func() { profileCatalogHTTP = old; styleLookupNext.Store(0) })
	profileCatalogHTTP = &http.Client{Transport: paletteMockHTTP(func(r *http.Request) string {
		if strings.Contains(r.URL.Query().Get("query"), "qz fixture artist") {
			return `{"count":1,"artists":[{"name":"QZ Fixture Artist"}]}`
		}
		return `{"count":0,"artists":[]}`
	})}
	path := "/v1/me/profile/palette"
	styleLookupNext.Store(0)
	var hit paletteReply
	f.request("GET", path+"?source=qz_fixture_artist", token, nil, 200, &hit)
	if hit.Eligibility != "eligible" || len(hit.Palettes) != 5 {
		t.Fatal(hit)
	}
	f.request("PUT", path, token, map[string]any{"username": "qz_palette_artist", "source": "qz_regular_alias", "colors": hit.Palettes[0]}, 400, nil)
	f.request("PUT", path, token, map[string]any{"username": "qz_palette_artist", "source": "qz_fixture_artist", "colors": hit.Palettes[0]}, 204, nil)
	styleLookupNext.Store(0)
	f.request("GET", path+"?source=qz_regular_alias", token, nil, 200, &hit)
	if hit.Eligibility != "ineligible" || hit.Source != "qz_regular_alias" || hit.SavedSource != "qz_fixture_artist" {
		t.Fatal(hit)
	}
	f.request("PUT", "/v1/me/usernames", token, map[string]string{"revoke_username": "qz_fixture_artist"}, 200, nil)
	var left int
	if err := f.s.db.QueryRow("SELECT count(*) FROM profile_palette_source_options WHERE owner='qz_palette_artist' AND source='qz_fixture_artist'").Scan(&left); err != nil || left != 0 {
		t.Fatal(left, err)
	}
}
