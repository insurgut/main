package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestEncryptedYeChatAudioRelay(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("audioalice", "")
	bob, _ := f.signup("audiobob", "")
	eve, _ := f.signup("audioeve", "")
	f.request("POST", "/v1/messages", bob, map[string]any{"recipient": "audioalice", "client_id": "audio-test-msg-01", "ciphertext": random(32)}, 201, nil)
	var current rtcCallView
	f.request("POST", "/v1/calls", alice, map[string]string{"recipient": "audiobob"}, 201, &current)
	actionPath := "/v1/calls/" + current.ID
	f.request("POST", actionPath, bob, map[string]string{"action": "accept"}, 200, nil)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "relay.example"; f.s.routes().ServeHTTP(w, r) }))
	defer origin.Close()
	u, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewTLSServer(httputil.NewSingleHostReverseProxy(u))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dial := func(token string, attempt ...string) (*websocket.Conn, *http.Response, error) {
		path := strings.ReplaceAll(compactPath("/v1/calls/{id}/audio"), "{id}", current.ID)
		header := http.Header{}
		if token != "" {
			header.Set("Authorization", "Bearer "+token)
		}
		if len(attempt) > 0 {
			header.Set(audioAttemptHeader, attempt[0])
		}
		return websocket.Dial(ctx, "wss"+strings.TrimPrefix(ts.URL, "https")+path, &websocket.DialOptions{HTTPHeader: header, HTTPClient: ts.Client()})
	}
	blocked := func(token string, want int, attempt ...string) {
		t.Helper()
		c, r, e := dial(token, attempt...)
		if c != nil {
			c.CloseNow()
		}
		if e == nil || r == nil || r.StatusCode != want {
			t.Fatalf("expected media status %d, got %v %v", want, r, e)
		}
	}
	blocked(alice, 404)
	blocked("", 401)
	encryptedEnvelope, _ := json.Marshal(map[string]string{"v": "yechat-audio-key-v1", "ciphertext": base64.StdEncoding.EncodeToString(random(80)), "signature": base64.StdEncoding.EncodeToString(random(64))})
	packet := base64.StdEncoding.EncodeToString(encryptedEnvelope)
	f.request("POST", actionPath, alice, map[string]string{"action": "signal", "type": "audio_offer", "data": packet}, 200, nil)
	f.request("POST", actionPath, bob, map[string]string{"action": "signal", "type": "answer", "data": "v=0\r\nlegacy"}, 400, nil)
	f.request("POST", actionPath, bob, map[string]string{"action": "signal", "type": "audio_answer", "data": packet}, 200, nil)
	blocked(eve, 404)
	sameAccount := freshCallMediaSession(t, f, "audioalice")
	blocked(sameAccount, 404)
	a, _, err := dial(alice)
	if err != nil {
		t.Fatal(err)
	}
	defer a.CloseNow()
	blocked(alice, 409)
	b, _, err := dial(bob)
	if err != nil {
		t.Fatal(err)
	}
	defer b.CloseNow()
	roundTrip := func(from, to *websocket.Conn, seed byte) {
		t.Helper()
		block, _ := aes.NewCipher(bytes.Repeat([]byte{seed}, 32))
		gcm, _ := cipher.NewGCM(block)
		clear := bytes.Repeat([]byte{seed + 1}, 640)
		header := make([]byte, 8)
		binary.BigEndian.PutUint64(header, 10)
		nonce := append(make([]byte, 4), header...)
		encrypted := append(header, gcm.Seal(nil, nonce, clear, []byte(current.ID))...)
		if err := from.Write(ctx, websocket.MessageBinary, encrypted); err != nil {
			t.Fatal(err)
		}
		typ, got, err := to.Read(ctx)
		if err != nil || typ != websocket.MessageBinary || !bytes.Equal(got, encrypted) || bytes.Contains(got, clear) {
			t.Fatalf("opaque packet did not arrive exactly: %v", err)
		}
		recovered, err := gcm.Open(nil, nonce, got[8:], []byte(current.ID))
		if err != nil || !bytes.Equal(recovered, clear) {
			t.Fatal("authenticated data did not roundtrip")
		}
		got[14] ^= 1
		if _, err := gcm.Open(nil, nonce, got[8:], []byte(current.ID)); err == nil {
			t.Fatal("tampering accepted")
		}
	}
	roundTrip(a, b, 6)
	roundTrip(b, a, 10)
	blocked(sameAccount, 404, "1")
	blocked(eve, 404, "1")
	blocked(alice, 400, "0")
	blocked(alice, 400, "4294967296")
	a2, _, err := dial(alice, "1")
	if err != nil {
		t.Fatal(err)
	}
	defer a2.CloseNow()
	// The old socket must close promptly even if the client didn't close it.
	oldCtx, oldCancel := context.WithTimeout(ctx, time.Second)
	_, _, staleErr := a.Read(oldCtx)
	oldCancel()
	if staleErr == nil || oldCtx.Err() == context.DeadlineExceeded {
		t.Fatalf("old socket not replaced promptly: %v", staleErr)
	}
	blocked(alice, 409, "1")
	blocked(alice, 409)
	roundTrip(a2, b, 11)
	roundTrip(b, a2, 12)
	a2.CloseNow()
	blocked(alice, 409, "1") // old attempt stays stale even with no live socket
	a3, _, err := dial(alice, "2")
	if err != nil {
		t.Fatal(err)
	}
	defer a3.CloseNow()
	roundTrip(a3, b, 13)
	roundTrip(b, a3, 14)
	f.request("POST", actionPath, alice, map[string]string{"action": "end"}, 200, nil)
	if _, _, err := b.Read(ctx); err == nil {
		t.Fatal("finished media connection remained open")
	}
	blocked(alice, 404)
}

func freshCallMediaSession(t *testing.T, f *fixture, owner string) string {
	t.Helper()
	token := base64.RawURLEncoding.EncodeToString(random(32))
	digest, ok := tokenDigest(token)
	if !ok {
		t.Fatal("invalid test token")
	}
	_, err := f.s.db.Exec("INSERT INTO sessions(token,owner,expires) VALUES(?,?,?)", digest, owner, f.s.stamp()+3600)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestEncryptedCallHeartbeatGrace(t *testing.T) {
	newBroker := func(relay, answered bool) (*callBroker, *rtcCall) {
		c := &rtcCall{state: "active", caller: callAccount{ID: 1}, recipient: callAccount{ID: 2}, audioRelay: relay, answer: answered}
		return &callBroker{calls: map[string]*rtcCall{"test": c}, current: map[int64]string{1: "test", 2: "test"}}, c
	}
	b, c := newBroker(true, true)
	b.sweep(90)
	if c.state != "active" {
		t.Fatal("negotiated relay call must survive over 60 seconds of interrupted media")
	}
	b.sweep(120)
	if c.state != "ended" {
		t.Fatal("abandoned relay call must expire")
	}
	b, c = newBroker(false, true)
	b.sweep(75)
	if c.state != "ended" {
		t.Fatal("legacy call expiration changed")
	}
	b, c = newBroker(true, false)
	b.sweep(45)
	if c.state != "ended" {
		t.Fatal("unfinished encrypted handshake deadline changed")
	}
}

func TestRelayAudioFrameFreshness(t *testing.T) {
	now := time.Now()
	frame := relayAudioFrame{payload: []byte{1, 2}, received: now}
	if !frame.fresh(now.Add(20 * time.Millisecond)) {
		t.Fatal("fresh frame dropped")
	}
	if frame.fresh(now.Add(maxRelayFrameAge + time.Millisecond)) {
		t.Fatal("stale frame must not be replayed")
	}
}
