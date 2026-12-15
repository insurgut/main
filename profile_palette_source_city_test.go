//go:build geodata || catalogtest

package main

import (
	"net/http"
	"reflect"
	"testing"
)

func TestSupplementalCityPaletteSourceUsesPolishColors(t *testing.T) {
	f := newChatActionFixture(t)
	token, _ := f.signup("qz_palette_city", "")
	f.request("PUT", "/v1/me/usernames", token, map[string][]string{"usernames": {"qz_palette_city", "warsaw"}}, 200, nil)
	previous := profileCatalogHTTP
	t.Cleanup(func() { profileCatalogHTTP = previous })
	profileCatalogHTTP = &http.Client{Transport: paletteMockHTTP(func(*http.Request) string { t.Fatal("city lookup made external request"); return "" })}
	path := "/v1/me/profile/palette"
	var hit paletteReply
	f.request("GET", path+"?source=warsaw", token, nil, 200, &hit)
	if hit.Source != "warsaw" || hit.Eligibility != "eligible" || len(hit.Palettes) != 5 || !reflect.DeepEqual(hit.Palettes[0], countryFlagColors["PL"]) {
		t.Fatal(hit)
	}
	f.request("PUT", path, token, map[string]any{"username": "qz_palette_city", "source": "warsaw", "colors": hit.Palettes[0]}, 204, nil)
	var got profileInfo
	f.request("GET", "/v1/me", token, nil, 200, &got)
	if got.PrimaryUsername != "qz_palette_city" || got.UsernameAppearanceSource != "warsaw" || !reflect.DeepEqual(got.UsernameColors, hit.Palettes[0]) {
		t.Fatal(got)
	}
}
