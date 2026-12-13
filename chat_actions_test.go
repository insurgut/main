package main

import (
	"net/http"
	"testing"
	"time"
)

func newChatActionFixture(t *testing.T) *fixture {
	t.Helper()
	s, err := openService(t.TempDir(), "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.close)
	f := &fixture{t: t, s: s}
	f.tick.Store(1800000000)
	s.now = func() time.Time { return time.Unix(f.tick.Load(), 0) }
	return f
}

func TestChatActivityIsPrivateAndExpires(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("alice", "")
	bob, _ := f.signup("bob", "")
	eve, _ := f.signup("evelyn", "")
	var sent message
	f.request("POST", "/v1/messages", alice, outgoingMessage{
		Recipient: "bob", ClientID: "2753779a-df80-4c24-9eaf-f53cf963b4ce", Ciphertext: []byte("encrypted fixture"),
	}, http.StatusCreated, &sent)
	f.request("PUT", "/v1/chats/alice/typing", eve, map[string]bool{"active": true}, http.StatusNotFound, nil)
	f.request("PUT", "/v1/chats/alice/unread", bob, map[string]bool{"active": true}, http.StatusNoContent, nil)
	f.request("PUT", "/v1/chats/bob/typing", alice, map[string]bool{"active": true}, http.StatusNoContent, nil)
	type activity struct {
		Unread []string `json:"chat_unread"`
		Typing bool     `json:"typing"`
	}
	var recipient, sender activity
	f.request("GET", "/v1/chats/state?peer=alice", bob, nil, 200, &recipient)
	f.request("GET", "/v1/chats/state?peer=bob", alice, nil, 200, &sender)
	if !recipient.Typing || len(recipient.Unread) != 1 || recipient.Unread[0] != "alice" ||
		sender.Typing || len(sender.Unread) != 0 {
		t.Fatalf("recipient=%+v sender=%+v", recipient, sender)
	}
	f.request("PUT", "/v1/chats/alice/read", bob, map[string]int64{"seq": sent.Seq}, http.StatusNoContent, nil)
	f.request("GET", "/v1/chats/state?peer=alice", bob, nil, 200, &recipient)
	if len(recipient.Unread) != 0 {
		t.Fatalf("marking read did not clear unread: %+v", recipient)
	}
	f.tick.Add(10)
	f.request("PUT", "/v1/chats/alice/unread", bob, map[string]bool{"active": false}, http.StatusNoContent, nil)
	f.request("GET", "/v1/chats/state?peer=alice", bob, nil, 200, &recipient)
	if recipient.Typing || len(recipient.Unread) != 0 {
		t.Fatalf("activity did not clear: %+v", recipient)
	}
}

func TestMessageBatchIsAtomicAndIdempotent(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("alice", "")
	bob, _ := f.signup("bob", "")
	first := outgoingMessage{
		Recipient: "bob", ClientID: "2753779a-df80-4c24-9eaf-f53cf963b4ce", Ciphertext: []byte("first encrypted fixture"),
		Attachment: "kLdyhxah4QbK2HtP2O6GFQ",
	}
	second := outgoingMessage{
		Recipient: "bob", ClientID: "2753779a-df80-4c24-9eaf-f53cf963b4cf", Ciphertext: []byte("second encrypted fixture"),
		Attachment: "gLdyhxah4QbK2HtP2O6GFQ",
	}
	addFile := func(id string) {
		t.Helper()
		if _, err := f.s.db.Exec(`INSERT INTO files(id,owner,recipient,size,expires,ready) VALUES(?,'alice','bob',1,?,1)`, id, f.tick.Load()+60); err != nil {
			t.Fatal(err)
		}
	}
	addFile(first.Attachment)
	batch := map[string][]outgoingMessage{"items": {first, second}}
	f.request("POST", "/v1/messages/batch", alice, batch, http.StatusNotFound, nil)
	var visible struct{ Items []message }
	f.request("GET", "/v1/messages", bob, nil, 200, &visible)
	if len(visible.Items) != 0 {
		t.Fatal("the batch partially committed")
	}
	addFile(second.Attachment)
	var accepted, repeated struct{ Items []message }
	f.request("POST", "/v1/messages/batch", alice, batch, http.StatusCreated, &accepted)
	f.request("POST", "/v1/messages/batch", alice, batch, http.StatusOK, &repeated)
	if len(accepted.Items) != 2 || len(repeated.Items) != 2 || accepted.Items[0].Seq != repeated.Items[0].Seq ||
		accepted.Items[1].Seq != repeated.Items[1].Seq {
		t.Fatalf("batch was duplicated: initial=%+v repeated=%+v", accepted, repeated)
	}
}
