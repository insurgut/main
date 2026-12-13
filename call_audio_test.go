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
	dial := func(token string) (*websocket.Conn, *http.Response, error) {
		path := strings.ReplaceAll(compactPath("/v1/calls/{id}/audio"), "{id}", current.ID)
		header := http.Header{}
		if token != "" {
			header.Set("Authorization", "Bearer "+token)
		}
		return websocket.Dial(ctx, "wss"+strings.TrimPrefix(ts.URL, "https")+path, &websocket.DialOptions{HTTPHeader: header, HTTPClient: ts.Client()})
	}
	blocked := func(token string, want int) {
		t.Helper()
		c, r, e := dial(token)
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
