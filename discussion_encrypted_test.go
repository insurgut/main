package main

import (
	"encoding/base64"
	"fmt"
	"testing"
)

func TestEncryptedDiscussionEnforcesRosterAndProtectsHistory(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("sealedalice", "")
	bob, _ := f.signup("sealedbob", "")
	eve, _ := f.signup("sealedeve", "")
	late, _ := f.signup("sealedlate", "")
	encode := func(size int) string { return base64.StdEncoding.EncodeToString(random(size)) }
	setKeys := func(token string) {
		f.request("PUT", "/v1/me/encryption-key/v3", token, androidKeyBundle{Encryption: encode(40), Signature: encode(40)}, 204, nil)
	}
	for _, token := range []string{alice, bob, late} {
		setKeys(token)
	}
	var room discussionSpace
	f.request("POST", "/v1/spaces", alice, map[string]string{"action": "create", "title": "Cipher room"}, 201, &room)
	join := map[string]string{"action": "join", "invite": room.Invite}
	f.request("POST", "/v1/spaces", bob, join, 200, nil)
	detail := fmt.Sprintf("/v1/spaces/%d", room.ID)
	sealed := detail + "/sealed"
	f.request("GET", sealed, eve, nil, 404, nil)
	var roster struct {
		Keys []discussionPeerKey `json:"keys"`
	}
	f.request("GET", sealed, alice, nil, 200, &roster)
	if len(roster.Keys) != 2 {
		t.Fatalf("wrong roster length %d", len(roster.Keys))
	}
	packets := []discussionKeyPacket{}
	var bobID int64
	if err := f.s.db.QueryRow("SELECT id FROM profiles WHERE owner='sealedbob'").Scan(&bobID); err != nil {
		t.Fatal(err)
	}
	bobPacket := ""
	for _, peer := range roster.Keys {
		packet := encode(150)
		packets = append(packets, discussionKeyPacket{To: peer.ID, Fingerprint: encryptionFingerprint(peer.Encryption), Packet: packet})
		if peer.ID == bobID {
			bobPacket = packet
		}
	}
	in := discussionEncryptedInput{Nonce: "encrypted-first-nonce", Ciphertext: encode(50), Packets: packets}
	var posted struct{ ID int64 }
	f.request("POST", sealed, eve, in, 404, nil)
	f.request("POST", sealed, bob, in, 403, nil) // owner-only announcements
	in.Packets = packets[:1]
	f.request("POST", sealed, alice, in, 409, nil)
	in.Packets = packets
	oldFingerprint := packets[0].Fingerprint
	packets[0].Fingerprint = encryptionFingerprint("old-key")
	f.request("POST", sealed, alice, in, 409, nil)
	packets[0].Fingerprint = oldFingerprint
	f.request("POST", sealed, alice, in, 201, &posted)
	var retried struct{ ID int64 }
	f.request("POST", sealed, alice, in, 200, &retried)
	if retried.ID != posted.ID {
		t.Fatal("duplicate post")
	}
	old := in.Ciphertext
	in.Ciphertext = encode(50)
	f.request("POST", sealed, alice, in, 409, nil)
	var page struct{ Posts []discussionPost }
	f.request("GET", detail, bob, nil, 200, &page)
	if len(page.Posts) != 0 {
		t.Fatal("old client saw sealed post")
	}
	f.request("GET", detail+"?sealed=1", bob, nil, 200, &page)
	if len(page.Posts) != 1 || page.Posts[0].Body != "" || page.Posts[0].Ciphertext != old || page.Posts[0].Packet != bobPacket || bobPacket == "" {
		t.Fatalf("wrong receiver envelope: %+v", page.Posts)
	}
	var storedBytes int
	if err := f.s.db.QueryRow("SELECT length(body) FROM discussion_posts WHERE id=?", posted.ID).Scan(&storedBytes); err != nil || storedBytes != 0 {
		t.Fatalf("plaintext storage is not empty: %d %v", storedBytes, err)
	}
	f.request("POST", "/v1/spaces", late, join, 200, nil)
	f.request("GET", detail+"?sealed=1", late, nil, 200, &page)
	if len(page.Posts) != 0 {
		t.Fatal("new joiner received a past key")
	}
	f.request("GET", detail+"?sealed=1", eve, nil, 404, nil)
	in.Nonce = "encrypted-next-nonce"
	f.request("POST", sealed, alice, in, 409, nil)
	meta := fmt.Sprintf("/v1/spaces/metadata/%d", room.ID)
	f.request("POST", meta, alice, map[string]any{"action": "permissions", "member": bobID, "permissions": (discussionCapabilities(0)).wire()}, 200, nil)
	f.request("POST", detail, bob, map[string]any{"action": "topic", "title": "reader cannot add a topic"}, 403, nil)
	var roomID = room.ID
	f.request("POST", meta, alice, map[string]any{"action": "settings", "slug": "cipher-room", "is_public": true}, 200, nil)
	f.request("POST", meta, bob, map[string]any{"action": "ban", "member": bobID}, 403, nil)
	f.request("POST", meta, alice, map[string]any{"action": "ban", "member": bobID}, 200, nil)
	f.request("GET", detail+"?sealed=1", bob, nil, 404, nil)
	f.request("GET", sealed, bob, nil, 404, nil)
	f.request("POST", "/v1/spaces", bob, join, 403, nil)
	f.request("POST", "/v1/spaces/discovery", bob, map[string]string{"slug": "cipher-room"}, 403, nil)
	f.request("GET", sealed, alice, nil, 200, &roster)
	for _, r := range roster.Keys {
		if r.ID == bobID {
			t.Fatal("banned member still receives subsequent keys")
		}
	}
	f.request("POST", meta, alice, map[string]any{"action": "unban", "member": bobID}, 200, nil)
	f.request("POST", "/v1/spaces", bob, join, 200, nil)
	var poster int64
	if err := f.s.db.QueryRow("SELECT id FROM profiles WHERE owner='sealedalice'").Scan(&poster); err != nil {
		t.Fatal(err)
	}
	legacy, err := f.s.db.Exec(`INSERT INTO discussion_posts(space,topic,writer,nonce,body,created)
	VALUES(?,0,?,'old-before-e2ee-01',x'',0)`, roomID, poster)
	if err != nil {
		t.Fatal(err)
	}
	legacyID, err := legacy.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.s.db.Exec("UPDATE discussion_posts SET body=? WHERE id=?",
		f.s.sealSecret(fmt.Sprintf("discussion-post:%d", legacyID), []byte("legacy visible with its original label")), legacyID)
	if err != nil {
		t.Fatal(err)
	}
	f.request("GET", detail+"?sealed=1", bob, nil, 200, &page)
	if len(page.Posts) != 2 || page.Posts[0].Ciphertext != "" || page.Posts[0].Body != "legacy visible with its original label" ||
		page.Posts[1].Ciphertext == "" {
		t.Fatal("legacy history and ciphertext were not preserved as different kinds")
	}
}
