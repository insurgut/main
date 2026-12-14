package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProductionDomainsAndOrigins(t *testing.T) {
	s, err := openService(t.TempDir(), "main.ctrlfr.ee", "https://main.ctrlfr.ee")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.close)
	for _, tc := range []struct {
		host, origin string
		want         int
	}{
		{"main.ctrlfr.ee", "", http.StatusOK},
		{"ye-chat.ru", "https://ye-chat.ru", http.StatusOK},
		{"api.ye-chat.ru:443", "https://api.ye-chat.ru", http.StatusOK},
		{"ye-chat.ru", "https://main.ctrlfr.ee", http.StatusForbidden},
		{"ye-chat.ru", "http://ye-chat.ru", http.StatusForbidden},
		{"ye-chat.ru.attacker.example", "", http.StatusMisdirectedRequest},
		{"ye-chat.ru:8080", "", http.StatusMisdirectedRequest},
		{"attacker.example", "", http.StatusMisdirectedRequest},
	} {
		req := httptest.NewRequest(http.MethodGet, "/v1/15a9", nil)
		req.Host = tc.host
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("X-Forwarded-Host", "ye-chat.ru")
		got := httptest.NewRecorder()
		s.routes().ServeHTTP(got, req)
		if got.Code != tc.want {
			t.Errorf("%s %q: got %d, want %d", tc.host, tc.origin, got.Code, tc.want)
		}
	}
	if got := s.servingOrigin("YE-CHAT.RU:443"); got != "https://ye-chat.ru" {
		t.Errorf("noncanonical public media base: %q", got)
	}
	staging := service{domain: "staging.example", origin: "https://staging.example"}
	if staging.servingOrigin("ye-chat.ru") != "" {
		t.Fatal("an isolated instance must not accept production domain aliases")
	}
}
