package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStoryVisibilityExpiryAndDeletion(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("alice", "")
	bob, _ := f.signup("bob", "")
	evelyn, _ := f.signup("evelyn", "")
	var me profileInfo
	f.request("GET", "/v1/me", bob, nil, http.StatusOK, &me)
	if me.ID < 100 {
		t.Fatal("profile fixture missing")
	}
	var file bytes.Buffer
	photo := image.NewRGBA(image.Rect(0, 0, 2, 3))
	photo.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := jpeg.Encode(&file, photo, nil); err != nil {
		t.Fatal(err)
	}
	create := func(audience string, viewers []int) storySummary {
		var st storySummary
		f.request("POST", "/v1/stories", alice, map[string]any{"photo": file.Bytes(), "caption": "caption", "audience": audience, "people": viewers}, http.StatusCreated, &st)
		if st.ID < 1 || st.Width != 2 || st.Height != 3 || st.Expires-st.Created != storyLifetime {
			t.Fatalf("wrong story %+v", st)
		}
		return st
	}
	selected := create("selected", []int{me.ID})
	selectedPath := fmt.Sprintf("/v1/stories/%d", selected.ID)
	f.request("GET", selectedPath, bob, nil, 200, nil)
	f.request("GET", selectedPath, evelyn, nil, 404, nil)
	f.request("GET", selectedPath+"/media", evelyn, nil, 404, nil)
	f.request("DELETE", selectedPath, bob, nil, 404, nil)
	f.request("GET", selectedPath+"/media", bob, nil, 200, nil)
	f.request("GET", selectedPath, alice, nil, 200, nil)

	public := create("everyone", []int{me.ID})
	publicPath := fmt.Sprintf("/v1/stories/%d", public.ID)
	f.request("GET", publicPath, bob, nil, 404, nil)
	f.request("GET", publicPath, evelyn, nil, 200, nil)
	w := httptest.NewRecorder()
	f.s.routes().ServeHTTP(w, httptest.NewRequest("GET", "https://relay.example"+testPublicPath(publicPath+"/media"), nil))
	if w.Code != 401 {
		t.Fatalf("unauthenticated media request: %d", w.Code)
	}
	var feed struct{ Items []storySummary }
	f.request("GET", "/v1/stories", evelyn, nil, 200, &feed)
	if len(feed.Items) != 1 || feed.Items[0].ID != public.ID {
		t.Fatalf("wrong feed %+v", feed)
	}
	f.request("DELETE", publicPath, alice, nil, 204, nil)
	f.request("GET", publicPath, evelyn, nil, 404, nil)
	f.tick.Add(storyLifetime)
	f.request("GET", selectedPath, bob, nil, 404, nil)
	f.request("GET", selectedPath+"/media", alice, nil, 404, nil)
	if err := f.s.sweepStories(t.Context(), f.tick.Load()); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := f.s.db.QueryRow("SELECT COUNT(*) FROM story_audience").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("expired audiences remained: %d %v", remaining, err)
	}
}

func TestStoryRejectsInvalidMedia(t *testing.T) {
	f := newChatActionFixture(t)
	own, _ := f.signup("owner", "")
	f.request("POST", "/v1/stories", own, map[string]any{"photo": []byte("not a photo"), "caption": "bad", "audience": "selected", "people": []int{}}, 415, nil)
}
