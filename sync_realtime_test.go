package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestSyncHintForMessageReadAndReaction(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("alice", "")
	bob, _ := f.signup("bob", "")
	carol, _ := f.signup("carol", "")
	handler := f.s.routes()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "relay.example"
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + testPublicPath("/v1/events")
	connect := func(token string) *websocket.Conn {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		sock, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { sock.CloseNow() })
		return sock
	}
	read := func(c *websocket.Conn) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		kind, value, err := c.Read(ctx)
		if err != nil || kind != websocket.MessageText || string(value) != `{"type":"sync"}` {
			t.Fatalf("missing immediate hint: %s %v", value, err)
		}
	}
	as, bs, cs := connect(alice), connect(bob), connect(carol)
	read(as)
	read(bs)
	read(cs)
	var sent message
	started := time.Now()
	f.request("POST", "/v1/messages", alice, outgoingMessage{Recipient: "bob", ClientID: "realtime-sync-0001", Ciphertext: random(32)}, 201, &sent)
	read(bs)
	read(as)
	t.Logf("local message hint plus commit: %v", time.Since(started))
	f.request("PUT", "/v1/chats/alice/read", bob, map[string]int64{"seq": sent.Seq}, 204, nil)
	read(as)
	read(bs)
	path := "/v1/messages/" + strconv.FormatInt(sent.Seq, 10) + "/reaction"
	f.request("PUT", path, bob, map[string]string{"emoji": "👍"}, 204, nil)
	read(as)
	read(bs)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := cs.Read(ctx); err == nil {
		t.Fatal("an unrelated account received a hint")
	}
}
