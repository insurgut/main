package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testPublicPath(path string) string {
	value, query, _ := strings.Cut(path, "?")
	segments := strings.Split(value, "/")
	alias := ""
	exact := false
	s := &service{}
	s.bindRoutes(func(pattern string, _ http.HandlerFunc) {
		_, template, _ := strings.Cut(pattern, " ")
		if exact && template != value {
			return
		}
		parts := strings.Split(template, "/")
		if len(parts) != len(segments) {
			return
		}
		var values []string
		for i, part := range parts {
			if strings.HasPrefix(part, "{") {
				if segments[i] == "" {
					return
				}
				values = append(values, segments[i])
			} else if part != segments[i] {
				return
			}
		}
		alias, _, _ = strings.Cut(compactPath(template), "/{")
		exact = template == value
		for _, value := range values {
			alias += "/" + value
		}
	})
	if alias == "" {
		return path
	}
	if query != "" {
		alias += "?" + query
	}
	return alias
}

func TestShortRoutes(t *testing.T) {
	s, err := openService(t.TempDir(), "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	handler := s.routes()
	for _, row := range []struct {
		path string
		want int
	}{
		{"/healthz", http.StatusNotFound},
		{"/v1/me", http.StatusNotFound},
		{compactPath("/healthz"), http.StatusOK},
		{compactPath("/v1/me"), http.StatusUnauthorized},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "https://relay.example"+row.path, nil))
		if w.Code != row.want {
			t.Errorf("%s returned %d, want %d", row.path, w.Code, row.want)
		}
	}
}
