package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGIFProviderFailureAndRetry(t *testing.T) {
	catalog := newGIFCatalog()
	request := func(expected int, code string) {
		t.Helper()
		req := httptest.NewRequest("POST", compactPath(gifSearchOperation), strings.NewReader(`{"query":"sample"}`))
		req = req.WithContext(context.WithValue(req.Context(), accountContext{}, session{owner: "fixture"}))
		w := httptest.NewRecorder()
		catalog.search(w, req)
		var body struct {
			Error   string
			Results []struct{ ID string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != expected || body.Error != code {
			t.Fatalf("status %d/%s, want %d/%s", w.Code, body.Error, expected, code)
		}
		if expected == 200 && body.Results == nil {
			t.Fatal("missing results")
		}
	}
	catalog.discover = func(context.Context, string) ([]gifAsset, bool) { return nil, false }
	request(503, "gif_provider_unavailable")
	for i := 0; i < cap(catalog.searches); i++ {
		catalog.searches <- struct{}{}
	}
	request(503, "gif_search_busy")
	<-catalog.searches
	catalog.discover = func(context.Context, string) ([]gifAsset, bool) { return nil, true }
	request(200, "")
	catalog.discover = func(context.Context, string) ([]gifAsset, bool) {
		t.Fatal("expected cached empty answer")
		return nil, false
	}
	request(200, "")
}
