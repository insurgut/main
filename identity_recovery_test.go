package main

import (
	"encoding/base64"
	"testing"
	"time"
)

func TestConfirmedIdentityRecoveryAndStaleRecipientGuard(t *testing.T) {
	s, err := openService(t.TempDir(), "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	f := fixture{t: t, s: s}
	f.tick.Store(1800000000)
	s.now = func() time.Time { return time.Unix(f.tick.Load(), 0) }

	oldToken, totpKey := f.signup("alice", "sample-cloud-password")
	bob, _ := f.signup("bob", "")
	key := func() string { return base64.StdEncoding.EncodeToString(random(48)) }
	old := androidKeyBundle{Encryption: key(), Signature: key()}
	next := androidKeyBundle{Encryption: key(), Signature: key()}
	const recover = "/v1/me/encryption-key/recover"
	f.request("PUT", "/v1/me/encryption-key/v3", oldToken, old, 204, nil)
	f.request("PUT", "/v1/me/encryption-key/v3", oldToken, next, 409, nil)
	oldHash := encryptionFingerprint(old.Encryption)
	body := map[string]any{
		"confirm": true, "previous_key": oldHash, "encryption_key": next.Encryption, "signature_key": next.Signature,
	}
	f.request("POST", recover, bob, body, 403, nil)
	f.request("POST", recover, oldToken, body, 403, nil)
	msg := map[string]any{"recipient": "alice", "client_id": "before-rotation-fixture", "ciphertext": random(32)}
	f.request("POST", "/v1/messages", bob, msg, 201, nil)
	login := func() string {
		var challenge struct{ Ticket string }
		f.request("POST", "/v1/auth/login/start", "", map[string]any{
			"username": "alice", "code": totp(totpKey, f.tick.Load()/30), "key_recovery": true,
		}, 200, &challenge)
		f.request("POST", "/v1/auth/login/password", "", map[string]any{
			"ticket": challenge.Ticket, "password": "incorrect", "key_recovery": true,
		}, 401, nil)
		var renewed struct{ Token string }
		f.request("POST", "/v1/auth/login/password", "", map[string]any{
			"ticket": challenge.Ticket, "password": "sample-cloud-password", "key_recovery": true,
		}, 200, &renewed)
		return renewed.Token
	}
	f.tick.Add(30)
	expired := login()
	f.tick.Add(181)
	f.request("POST", recover, expired, body, 401, nil)
	renewed := login()
	body["confirm"] = false
	f.request("POST", recover, renewed, body, 400, nil)
	body["confirm"] = true
	body["previous_key"] = encryptionFingerprint(key())
	f.request("POST", recover, renewed, body, 409, nil)
	body["previous_key"] = oldHash
	f.request("POST", recover, renewed, body, 204, nil)
	f.request("POST", recover, renewed, body, 403, nil)
	f.request("GET", "/v1/me", oldToken, nil, 401, nil)
	var got androidKeyBundle
	f.request("GET", "/v1/encryption-keys/v3/alice", bob, nil, 200, &got)
	if got != next {
		t.Fatal("new identity was not published")
	}
	msg["client_id"] = "after-rotation-fixture"
	f.request("POST", "/v1/messages", bob, msg, 409, nil)
	msg["recipient_key"] = oldHash
	f.request("POST", "/v1/messages", bob, msg, 409, nil)
	msg["recipient_key"] = encryptionFingerprint(next.Encryption)
	f.request("POST", "/v1/messages", bob, msg, 201, nil)
	var history struct{ Items []message }
	f.tick.Add(181)
	f.request("GET", "/v1/messages", renewed, nil, 200, &history)
	if len(history.Items) != 2 {
		t.Fatal("history rows changed during key recovery")
	}
}
