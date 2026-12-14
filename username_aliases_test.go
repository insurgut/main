package main

import (
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestPublicUsernameAliasesKeepRoutingAndOptions(t *testing.T) {
	f := newChatActionFixture(t)
	owner, secret := f.signup("old_owner", "")
	peer, _ := f.signup("other_one", "")
	path := "/v1/me/usernames"
	update := func(token string, values []string, code int) {
		f.request("PUT", path, token, map[string]any{"usernames": values}, code, nil)
	}
	f.request("GET", path, "", nil, 401, nil)
	update(owner, []string{"alias_one", "old_owner", "alias_two"}, 200)
	update(owner, []string{"alias_one", "alias_two"}, 400)
	update(owner, []string{"old_owner", "Alias_one", "alias_one"}, 400)
	update(owner, []string{"old_owner", "alias_one", "alias_two", "alias_three"}, 400)
	update(peer, []string{"other_one", "alias_one"}, 409)
	update(peer, []string{"other_one", "old_owner"}, 409)
	var own publicUsernames
	f.request("GET", path, owner, nil, 200, &own)
	if own.Username != "old_owner" || own.PrimaryUsername != "alias_one" || !reflect.DeepEqual(own.Usernames, []string{"alias_one", "old_owner", "alias_two"}) {
		t.Fatal(own)
	}
	var p, byOld profileInfo
	f.request("GET", "/v1/users/alias_two", peer, nil, 200, &p)
	f.request("GET", "/v1/users/old_owner", peer, nil, 200, &byOld)
	if p.Username != "old_owner" || p.ID != byOld.ID || p.PrimaryUsername != "alias_one" || !reflect.DeepEqual(p.Usernames, own.Usernames) {
		t.Fatal(p, byOld)
	}
	f.request("POST", "/v1/messages", peer, outgoingMessage{Recipient: p.Username, ClientID: "alias-lookup-test-001", Ciphertext: random(32)}, 201, nil)
	// A canonical rename from an old client preserves every separately registered alias.
	f.request("PUT", "/v1/me/username", peer, map[string]string{"username": "alias_one"}, 409, nil)
	f.request("PUT", "/v1/me/username", owner, map[string]string{"username": "renamed_owner"}, 200, nil)
	f.request("GET", "/v1/users/alias_one", peer, nil, 200, &p)
	if p.Username != "renamed_owner" || p.ID != byOld.ID || p.PrimaryUsername != "alias_one" {
		t.Fatal(p)
	}
	f.tick.Add(30)
	f.request("POST", "/v1/auth/login", "", map[string]string{"username": "renamed_owner", "code": totp(secret, f.tick.Load()/30)}, 200, nil)
	update(owner, []string{"renamed_owner", "alias_two"}, 200)
	f.request("GET", "/v1/users/alias_one", peer, nil, 404, nil)
	update(peer, []string{"other_one", "alias_one"}, 200)
}

func TestAliasReservationAndAppearanceInvalidation(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("old_owner", "")
	op := "/v1/me/usernames"
	f.request("PUT", op, owner, map[string]any{"usernames": []string{"old_owner", "alias_one"}}, 200, nil)
	if _, err := f.s.db.Exec("INSERT INTO profile_palette(owner,colors) VALUES('old_owner','[]')"); err != nil {
		t.Fatal(err)
	}
	f.request("PUT", op, owner, map[string]any{"usernames": []string{"old_owner", "alias_one", "alias_two"}}, 200, nil)
	var rows int
	count := func() int {
		if err := f.s.db.QueryRow("SELECT COUNT(*) FROM profile_palette WHERE owner='old_owner'").Scan(&rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if count() != 1 {
		t.Fatal("unchanged display invalidated palette")
	}
	f.request("PUT", op, owner, map[string]any{"usernames": []string{"alias_one", "old_owner", "alias_two"}}, 200, nil)
	if count() != 0 {
		t.Fatal("display change retained stale palette")
	}
	var e struct{ Ticket, Secret string }
	f.request("POST", "/v1/auth/enroll", "", map[string]string{"username": "alias_one"}, 201, &e)
	secret, err := keyEncoding.DecodeString(e.Secret)
	if err != nil {
		t.Fatal(err)
	}
	f.request("POST", "/v1/auth/activate", "", map[string]string{"ticket": e.Ticket, "code": totp(secret, f.tick.Load()/30)}, 409, nil)
}

func TestConcurrentAliasReservation(t *testing.T) {
	f := newChatActionFixture(t)
	a, _ := f.signup("first_owner", "")
	b, _ := f.signup("second_owner", "")
	start := make(chan struct{})
	outcomes := make(chan int, 2)
	handler := f.s.routes()
	for canonical, token := range map[string]string{"first_owner": a, "second_owner": b} {
		go func() {
			<-start
			payload := fmt.Sprintf(`{"usernames":[%q,"shared_alias"]}`, canonical)
			req := httptest.NewRequest("PUT", "https://relay.example/v1/1917", strings.NewReader(payload))
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			outcomes <- rec.Code
		}()
	}
	close(start)
	x, y := <-outcomes, <-outcomes
	if !((x == 200 && y == 409) || (y == 200 && x == 409)) {
		t.Fatalf("reservation race returned %d, %d", x, y)
	}
}
