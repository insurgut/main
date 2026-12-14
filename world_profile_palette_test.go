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
	for handle, country := range map[string]string{
		"new_york": "US", "sapporo": "JP", "fort_mcmurray": "CA", "buenosaires": "AR", "kuala_lumpur": "MY",
		"rio_de_janeiro": "BR", "lisbon": "PT", "lima": "PE", "accra": "GH", "gimmelwald": "CH", "new_zealand": "NZ",
	} {
		test := func(t *testing.T) {
			p, ok, err := findCatalogPlace(catalogKey(handle), "", embeddedGeography)
			if !ok || err != nil || p.country != country {
				t.Fatalf("%s: %+v %v %v", handle, p, ok, err)
			}
			token, _ := f.signup(handle, "")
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
			f.request("PUT", "/v1/me/profile/palette", token, map[string]any{"username": handle, "colors": status.Palettes[0]}, 204, nil)
		}
		t.Run(handle, test)
	}
}

func TestWorldCityAliasReservation(t *testing.T) {
	f := newChatActionFixture(t)
	a, _ := f.signup("qz_city_owner", "")
	b, _ := f.signup("qz_city_visitor", "")
	route := "/v1/me/usernames"
	f.request("PUT", route, a, map[string]string{"primary_username": "mos_cow"}, 200, nil)
	checkBlocked := func(payload any) {
		var e map[string]string
		f.request("PUT", route, b, payload, 409, &e)
		if e["reason"] != "city_username_taken" || e["message"] != "Имя этого города уже занято." {
			t.Fatal(e)
		}
	}
	checkBlocked(map[string]string{"primary_username": "moskva", "nickname": "Must roll back"})
	checkBlocked(map[string]any{"usernames": []string{"moscou", "qz_city_visitor"}})
	f.request("PUT", route, a, map[string]string{"revoke_username": "mos_cow"}, 200, nil)
	checkBlocked(map[string]string{"primary_username": "mosca"})
	var enrollment struct{ Ticket, Secret string }
	f.request("POST", "/v1/auth/enroll", "", map[string]string{"username": "moskwa"}, 201, &enrollment)
	secret, err := keyEncoding.DecodeString(enrollment.Secret)
	if err != nil {
		t.Fatal(err)
	}
	var e map[string]string
	f.request("POST", "/v1/auth/activate", "", map[string]string{"ticket": enrollment.Ticket, "code": totp(secret, f.tick.Load()/30)}, 409, &e)
	if e["reason"] != "city_username_taken" {
		t.Fatal(e)
	}
	f.request("PUT", route, a, map[string]string{"release_username": "mos_cow"}, 200, nil)
	f.request("PUT", route, b, map[string]string{"primary_username": "moskva"}, 200, nil)
}
