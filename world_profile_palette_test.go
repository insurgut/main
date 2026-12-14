//go:build geodata

package main

import (
	"net/http"
	"testing"
)

func TestWorldPalettesOnAccountEndpoint(t *testing.T) {
	f := newChatActionFixture(t)
	old := profileCatalogHTTP
	t.Cleanup(func() { profileCatalogHTTP = old; styleLookupNext.Store(0) })
	profileCatalogHTTP = &http.Client{Transport: paletteMockHTTP(func(*http.Request) string {
		t.Error("offline city attempted external lookup")
		return ""
	})}
	for _, handle := range []string{"new_york_us", "sapporo_jp", "fort_mcmurray_ca", "buenos_aires_ar", "kuala_lumpur_my", "rio_de_janeiro_br", "lisbon_pt"} {
		token, _ := f.signup(handle, "")
		// Expired or fresh negative caches from the previous provider must not mask known places.
		if _, err := f.s.db.Exec("INSERT INTO profile_palette(owner,options,expires) VALUES(?,?,?)",
			handle, "{}", f.tick.Load()+60*60); err != nil {
			t.Fatal(err)
		}
		var status struct {
			Eligibility string `json:"eligibility"`
			appearanceOptions
		}
		f.request("GET", "/v1/me/profile/palette", token, nil, 200, &status)
		if status.Eligibility != "eligible" || status.Custom || len(status.Palettes) != 5 {
			t.Fatalf("%s: %v", handle, status)
		}
		f.request("PUT", "/v1/me/profile/palette", token, map[string]any{
			"username": handle, "colors": status.Palettes[0],
		}, 204, nil)
	}
}
