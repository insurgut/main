package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStoryActivityPrivatePersistedAndIdempotent(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("storyalice", "")
	bob, _ := f.signup("storybob", "")
	eve, _ := f.signup("storyeve", "")
	var person profileInfo
	f.request("GET", "/v1/me", bob, nil, 200, &person)
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	var story storySummary
	f.request("POST", "/v1/stories", alice, map[string]any{
		"photo": photo.Bytes(), "audience": "selected", "people": []int{person.ID},
	}, 201, &story)
	path := fmt.Sprintf("/v1/stories/%d", story.ID)
	action := func(name string) map[string]any { return map[string]any{"action": name, "owner_id": story.OwnerID} }
	react := func(emoji string) map[string]any { v := action("reaction"); v["emoji"] = emoji; return v }
	f.request("POST", path, "", action("view"), 401, nil)
	f.request("POST", path, eve, action("view"), 404, nil)
	f.request("POST", path, eve, react("🔥"), 404, nil)
	f.request("POST", path, alice, react("🔥"), 403, nil)
	wrong := action("view")
	wrong["owner_id"] = person.ID
	f.request("POST", path, bob, wrong, 404, nil)
	f.request("POST", path, bob, react("🚫"), 400, nil)

	var got storySummary
	f.request("GET", path, bob, nil, 200, &got)
	if got.Read || got.Views != nil || got.Reactions != nil {
		t.Fatalf("unexpected initial view: %+v", got)
	}
	f.request("POST", path, bob, action("view"), 200, &got)
	f.request("POST", path, bob, action("view"), 200, &got)
	if !got.Read || got.Views != nil || got.Reactions != nil {
		t.Fatalf("viewer must only see own state: %+v", got)
	}
	var incoming struct{ Items []storySummary }
	f.request("GET", "/v1/stories", bob, nil, 200, &incoming)
	if len(incoming.Items) != 1 || !incoming.Items[0].Read {
		t.Fatalf("view not synchronized through feed: %+v", incoming)
	}
	f.request("POST", path, bob, react("❤️"), 200, &got)
	if got.OwnReaction != "❤️" || got.Views != nil || got.Reactions != nil {
		t.Fatalf("unexpected outgoing reaction: %+v", got)
	}
	f.request("POST", path, bob, react("👍"), 200, &got)
	f.request("POST", path, bob, action("view"), 200, &got)
	if got.OwnReaction != "👍" {
		t.Fatalf("ordinary view overwrote reaction: %+v", got)
	}
	var author storySummary
	f.request("GET", path, alice, nil, 200, &author)
	if author.Views == nil || *author.Views != 1 || author.Reactions == nil || *author.Reactions != 1 || author.OwnReaction != "" {
		t.Fatalf("incorrect anonymous aggregates: %+v", author)
	}
	req := httptest.NewRequest("GET", "https://relay.example"+testPublicPath(path), nil)
	req.Header.Set("Authorization", "Bearer "+alice)
	rec := httptest.NewRecorder()
	f.s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte("storybob")) ||
		bytes.Contains(rec.Body.Bytes(), []byte("actor")) || bytes.Contains(rec.Body.Bytes(), []byte("viewer")) {
		t.Fatalf("author endpoint disclosed viewer details: status %d, body %s", rec.Code, rec.Body)
	}
	f.request("POST", path, bob, react(""), 200, nil)
	author = storySummary{}
	f.request("GET", path, alice, nil, 200, &author)
	if author.Views == nil || *author.Views != 1 || author.Reactions == nil || *author.Reactions != 0 {
		t.Fatalf("removing reaction lost view: %+v", author)
	}
	f.tick.Add(storyLifetime)
	f.request("POST", path, bob, action("view"), 404, nil)
	if err := f.s.sweepStories(t.Context(), f.tick.Load()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := f.s.db.QueryRow("SELECT COUNT(*) FROM story_activity").Scan(&count); err != nil || count != 0 {
		t.Fatalf("story activity not removed: %d, %v", count, err)
	}
}

func TestStoryPublicIdentityAndAudience(t *testing.T) {
    f:=newChatActionFixture(t)
    alice,_:=f.signup("publicstorya","")
    bob,_:=f.signup("publicstoryb","")
    eve,_:=f.signup("publicstorye","")
    var a,b profileInfo
    f.request("GET","/v1/me",alice,nil,200,&a)
    f.request("GET","/v1/me",bob,nil,200,&b)
    var photo bytes.Buffer
    if err:=jpeg.Encode(&photo,image.NewRGBA(image.Rect(0,0,2,2)),nil);err!=nil{t.Fatal(err)}
    var story storySummary
    f.request("POST","/v1/stories",alice,map[string]any{"photo":photo.Bytes(),"audience":"selected","people_public_ids":[]string{b.PublicID}},201,&story)
    if story.OwnerID!=a.ID||story.OwnerPublicID!=a.PublicID{t.Fatalf("incorrect story identity: %+v",story)}
    var feed struct{Items []storySummary}
    f.request("GET","/v1/stories?owner="+a.PublicID,bob,nil,200,&feed)
    if len(feed.Items)!=1||feed.Items[0].OwnerPublicID!=a.PublicID{t.Fatalf("public profile filter: %+v",feed)}
    f.request("GET","/v1/stories?owner="+a.PublicID,eve,nil,200,&feed)
    if len(feed.Items)!=0{t.Fatal("public ID bypassed story visibility")}
    path:=fmt.Sprintf("/v1/stories/%d",story.ID)
    f.request("POST",path,bob,map[string]any{"action":"view","owner_public_id":a.PublicID},200,nil)
    f.request("POST",path,bob,map[string]any{"action":"view","owner_id":b.ID,"owner_public_id":a.PublicID},404,nil)
    f.request("POST",path,bob,map[string]any{"action":"view","owner_public_id":"AAAAA"},400,nil)
    f.request("POST",path,eve,map[string]any{"action":"view","owner_public_id":a.PublicID},404,nil)
    f.request("POST","/v1/stories",alice,map[string]any{"photo":photo.Bytes(),"audience":"everyone","people_public_ids":[]string{"AAAAA"}},400,nil)
    var excluded storySummary
    f.request("POST","/v1/stories",alice,map[string]any{"photo":photo.Bytes(),"audience":"everyone","people_public_ids":[]string{b.PublicID}},201,&excluded)
    f.request("GET",fmt.Sprintf("/v1/stories/%d",excluded.ID),bob,nil,404,nil)
    f.request("GET",fmt.Sprintf("/v1/stories/%d",excluded.ID),eve,nil,200,nil)
}
