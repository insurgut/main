package main

import (
	"net/http"
	"net/url"
	"testing"
)

func TestFirstMessageProvidesPeerWithoutChatState(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("alice", "")
	bob, _ := f.signup("bob", "")
	chloe, _ := f.signup("chloe", "")
	var sent message
	f.request("POST", "/v1/messages", alice, outgoingMessage{Recipient: "bob", ClientID: "first-message-00001", Ciphertext: random(32)}, http.StatusCreated, &sent)
	type feed struct {
		Items []message        `json:"items"`
		Peers map[string]int64 `json:"peer_ids"`
	}
	for _, tc := range []struct{ token, peer string }{{bob, "alice"}, {alice, "bob"}, {chloe, ""}} {
		var got feed
		f.request("GET", "/v1/messages?after=0", tc.token, nil, 200, &got)
		if tc.peer == "" {
			if len(got.Items) != 0 || len(got.Peers) != 0 {
				t.Fatalf("unrelated account saw messages or peer IDs: %+v", got)
			}
			continue
		}
		var peerID int64
		if err := f.s.db.QueryRow("SELECT id FROM profiles WHERE owner=?", tc.peer).Scan(&peerID); err != nil {
			t.Fatal(err)
		}
		if len(got.Items) != 1 || got.Items[0].Seq != sent.Seq || len(got.Peers) != 1 || got.Peers[tc.peer] != peerID {
			t.Fatalf("missing first message/peer: want seq=%d peer=%s:%d, got %+v", sent.Seq, tc.peer, peerID, got)
		}
	}
}

func TestEnrollmentLabelsAuthenticatorAsYeChat(t *testing.T) {
	f := newChatActionFixture(t)
	var setup struct {
		URI    string `json:"otpauth_uri"`
		Secret string `json:"secret"`
	}
	f.request("POST", "/v1/auth/enroll", "", map[string]string{"username": "rain"}, 201, &setup)
	u, err := url.Parse(setup.URI)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/yeчат:rain" ||
		u.Query().Get("issuer") != "yeчат" || u.Query().Get("secret") != setup.Secret ||
		setup.Secret == "" || u.Query().Get("period") != "30" {
		t.Fatal("invalid yeчат Authenticator URI")
	}
}
