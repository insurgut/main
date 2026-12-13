package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestPersonalActionsAndSessions(t *testing.T) {
	s, err := openService(t.TempDir(), "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	f := fixture{t: t, s: s}
	f.tick.Store(1800000000)
	s.now = func() time.Time { return time.Unix(f.tick.Load(), 0) }
	alice, secret := f.signup("alice", "")
	bob, _ := f.signup("bob", "")
	eve, _ := f.signup("eve", "")
	f.tick.Add(30)
	var other struct{ Token string }
	f.request("POST", "/v1/auth/login", "", map[string]string{
		"username": "alice", "code": totp(secret, f.tick.Load()/30),
	}, 200, &other)
	var sessions struct{ Items []publicSession }
	f.request("GET", "/v1/me/sessions", alice, nil, 200, &sessions)
	if len(sessions.Items) != 2 || sessions.Items[0].Current || !sessions.Items[1].Current {
		t.Fatalf("wrong sessions: %+v", sessions.Items)
	}
	revoke := fmt.Sprintf("/v1/me/sessions/%d", sessions.Items[0].ID)
	f.request("DELETE", revoke, bob, nil, http.StatusNotFound, nil)
	f.request("DELETE", revoke, alice, nil, http.StatusNoContent, nil)
	f.request("GET", "/v1/me", other.Token, nil, http.StatusUnauthorized, nil)

	f.request("PUT", "/v1/chats/bob/mute", alice, map[string]int64{"until": f.tick.Load() + 60}, 204, nil)
	var state struct {
		Mutes map[string]int64 `json:"chat_mutes"`
	}
	f.request("GET", "/v1/chats/state", alice, nil, 200, &state)
	if state.Mutes["bob"] != f.tick.Load()+60 {
		t.Fatal("mute missing")
	}
	f.request("GET", "/v1/chats/state", bob, nil, 200, &state)
	if _, leaked := state.Mutes["alice"]; leaked {
		t.Fatal("mute leaked")
	}
	var sent message
	f.request("POST", "/v1/messages", alice, map[string]any{
		"recipient": "bob", "client_id": "2753779a-df80-4c24-9eaf-f53cf963b4ce",
		"ciphertext": []byte("encrypted test fixture"),
	}, 201, &sent)
	hide := fmt.Sprintf("/v1/me/messages/%d", sent.Seq)
	f.request("DELETE", hide, eve, nil, 404, nil)
	f.request("DELETE", hide, bob, nil, 204, nil)
	var hidden struct{ Items []int64 }
	f.request("GET", "/v1/me/hidden-messages", bob, nil, 200, &hidden)
	if len(hidden.Items) != 1 || hidden.Items[0] != sent.Seq {
		t.Fatalf("wrong hidden messages: %v", hidden.Items)
	}
	var visible struct{ Items []message }
	f.request("GET", "/v1/messages", bob, nil, 200, &visible)
	if len(visible.Items) != 0 {
		t.Fatal("hidden message still visible")
	}
	f.request("GET", "/v1/messages", alice, nil, 200, &visible)
	if len(visible.Items) != 1 {
		t.Fatal("hide affected the other participant")
	}
}
