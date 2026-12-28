package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDirectYeLinks(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("linkowner", "")
	f.request("GET", "/linkowner", "", nil, 200, nil)
	f.request("GET", "/missingaccount", "", nil, 404, nil)
	var publicID string
	if err := f.s.db.QueryRow("SELECT public_id FROM public_profile_ids WHERE profile_id=(SELECT id FROM profiles WHERE owner='linkowner')").Scan(&publicID); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", f.s.origin+"/profile/"+strings.ToLower(publicID), nil)
	response := httptest.NewRecorder()
	f.s.routes().ServeHTTP(response, req)
	if response.Code != 200 || !strings.Contains(response.Body.String(), "yechat://profile/"+publicID) {
		t.Fatalf("public ID link: %d %s", response.Code, response.Body.String())
	}
	missing := "A0000"
	if publicID == missing {
		missing = "B0000"
	}
	f.request("GET", "/profile/"+missing, "", nil, 404, nil)
	f.request("GET", "/profile/ABCDE", "", nil, 404, nil)
	f.request("GET", "/profile/12345", "", nil, 404, nil)
	f.request("PUT", "/v1/me/usernames", owner, map[string]string{"revoke_username": "linkowner"}, 200, nil)
	f.request("GET", "/linkowner", "", nil, 404, nil)
	f.request("GET", "/profile/"+publicID, "", nil, 200, nil)
	var links []map[string]any
	f.request("GET", "/.well-known/assetlinks.json", "", nil, 200, &links)
	ext := links[0]["relation_extensions"].(map[string]any)["delegate_permission/common.handle_all_urls"].(map[string]any)
	rules := ext["dynamic_app_link_components"].([]any)
	if rules[0].(map[string]any)["/"] != "/downloads/*" || rules[0].(map[string]any)["exclude"] != true || rules[1].(map[string]any)["/"] != "*" {
		t.Fatalf("download App Links rules: %+v", rules)
	}

	if strings.Contains(landingPage, "intent:") || strings.Contains(landingPage, "package=") {
		t.Fatal("store fallback")
	}
	for path, want := range map[string]string{
		"profile/345/abc":                 "yechat://profile/345/abc",
		"profile/A1B2C":                   "yechat://profile/A1B2C",
		"i/club":                          "yechat://server/club",
		"i/~aaaaaaaaaaaaaaaaaaaaaaaa":     "yechat://server/aaaaaaaaaaaaaaaaaaaaaaaa",
		"i/4H4sdfxCw09Fx_AxeqKn-QV7":      "yechat://invite/4H4sdfxCw09Fx_AxeqKn-QV7",
		"invite/4H4sdfxCw09Fx_AxeqKn-QV7": "yechat://invite/4H4sdfxCw09Fx_AxeqKn-QV7",
	} {
		if appTarget(path) != want {
			t.Fatal(path)
		}
	}
}
