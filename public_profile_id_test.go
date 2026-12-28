package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"
)

func TestRandomPublicProfileIDAndAddressing(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("alphaid", "")
	bob, _ := f.signup("bettaid", "")
	var a, b profileInfo
	f.request("GET", "/v1/me", alice, nil, 200, &a)
	f.request("GET", "/v1/me", bob, nil, 200, &b)
	if a.PublicID == b.PublicID || a.ID == b.ID || len(a.PublicID) != 5 || len(b.PublicID) != 5 {
		t.Fatalf("public profile IDs: %+v %+v", a, b)
	}
	for _, id := range []string{a.PublicID, b.PublicID} {
		if normalized, ok := normalizePublicProfileID(id); !ok || normalized != id || strings.ContainsAny(id, "abcdefghijklmnopqrstuvwxyz") || !strings.ContainsAny(id, "0123456789") || !strings.ContainsAny(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
			t.Fatalf("invalid public id %s", id)
		}
	}
	var viaID profileInfo
	f.request("GET", "/v1/users/id/"+strings.ToLower(b.PublicID), alice, nil, 200, &viaID)
	if viaID.Username != b.Username || viaID.ID != b.ID || viaID.PublicID != b.PublicID {
		t.Fatal("public ID lookup resolved the wrong account")
	}
	f.request("GET", "/v1/users/id/*****", alice, nil, 400, nil)
	f.request("POST", "/v1/messages", bob, map[string]any{"recipient_id": a.PublicID, "client_id": "public-id-message-01", "ciphertext": random(32)}, 201, nil)
	f.request("POST", "/v1/messages", bob, map[string]any{"recipient_id": a.PublicID, "recipient": "wronguser", "client_id": "public-id-message-02", "ciphertext": random(32)}, 400, nil)
	var call rtcCallView
	f.request("POST", "/v1/calls", alice, map[string]string{"recipient_id": b.PublicID}, 201, &call)
	if call.Peer != b.Username || call.PeerID != int64(b.ID) {
		t.Fatalf("call peer: %+v", call)
	}
	if err := migratePublicProfileIDs(context.Background(), f.s.db); err != nil {
		t.Fatal(err)
	}
	f.request("GET", "/v1/me", alice, nil, 200, &viaID)
	if viaID.PublicID != a.PublicID {
		t.Fatal("id changed after migration rerun")
	}
	if _, err := f.s.db.Exec("DELETE FROM public_profile_ids WHERE profile_id=?", b.ID); err != nil {
		t.Fatal(err)
	}
	if err := migratePublicProfileIDs(context.Background(), f.s.db); err != nil {
		t.Fatal(err)
	}
	f.request("GET", "/v1/me", bob, nil, 200, &viaID)
	if viaID.PublicID == "" || viaID.ID != b.ID {
		t.Fatal("legacy profile backfill did not preserve numeric identity")
	}
}

func TestPublicPeerAddressForDirectOperations(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("addressalice", "")
	bob, _ := f.signup("addressbob", "")
	eve, _ := f.signup("addresseve", "")
	var a, b profileInfo
	f.request("GET", "/v1/me", alice, nil, 200, &a)
	f.request("GET", "/v1/me", bob, nil, 200, &b)
	aliceAddress, bobAddress := "id-"+a.PublicID, "id-"+b.PublicID
	key := androidKeyBundle{Encryption: base64.StdEncoding.EncodeToString(random(64)), Signature: base64.StdEncoding.EncodeToString(random(64))}
	f.request("PUT", "/v1/me/encryption-key/v3", bob, key, 204, nil)
	var fetched androidKeyBundle
	f.request("GET", "/v1/encryption-keys/v3/"+bobAddress, alice, nil, 200, &fetched)
	if fetched != key {
		t.Fatal("wrong key resolved for public peer address")
	}
	f.request("GET", "/v1/encryption-keys/v3/"+bobAddress, "", nil, 401, nil)
	var sent message
	f.request("POST", "/v1/messages", alice, map[string]any{"recipient_id": b.PublicID, "client_id": "address-test-message-01", "ciphertext": random(32)}, 201, &sent)
	f.request("PUT", "/v1/chats/"+aliceAddress+"/read", bob, map[string]int64{"seq": sent.Seq}, 204, nil)
	f.request("PUT", "/v1/chats/"+aliceAddress+"/typing", bob, map[string]bool{"active": true}, 204, nil)
	f.request("GET", "/v1/chats/state?peer="+bobAddress, alice, nil, 200, nil)
	f.request("PUT", "/v1/chats/"+aliceAddress+"/mute", bob, map[string]int64{"until": f.tick.Load() + 60}, 204, nil)
	var upload struct {
		ID string `json:"attachment_id"`
	}
	file := random(128)
	f.request("POST", "/v1/files/"+bobAddress, alice, file, 201, &upload)
	f.request("POST", "/v1/messages", alice, map[string]any{"recipient_id": b.PublicID, "client_id": "address-test-message-02", "attachment_id": upload.ID, "ciphertext": random(32)}, 201, nil)
	var contents []byte
	f.request("GET", "/v1/file/"+upload.ID, bob, nil, 200, &contents)
	if !bytes.Equal(contents, file) {
		t.Fatal("attachment was changed")
	}
	f.request("GET", "/v1/file/"+upload.ID, eve, nil, 404, nil)
	f.request("PUT", "/v1/me/blocks/"+b.PublicID, alice, nil, 204, nil)
	f.request("POST", "/v1/messages", bob, map[string]any{"recipient_id": a.PublicID, "client_id": "blocked-address-message", "ciphertext": random(32)}, 403, nil)
	f.request("GET", "/v1/encryption-keys/v3/id-AAAAA", alice, nil, 400, nil)
}
