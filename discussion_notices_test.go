package main

import (
	"encoding/base64"
	"fmt"
	"testing"
)

func TestOnlyNoticeRecipientCanReadUntilSignedExpiry(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("noticetestowner", "")
	user, _ := f.signup("noticetestuser", "")
	other, _ := f.signup("noticetestother", "")
	encoded := func(n int) string { return base64.StdEncoding.EncodeToString(random(n)) }
	register := func(token string) androidKeyBundle {
		key := androidKeyBundle{Encryption: encoded(40), Signature: encoded(40)}
		f.request("PUT", "/v1/me/encryption-key/v3", token, key, 204, nil)
		return key
	}
	ownerKey, userKey := register(owner), register(user)
	register(other)
	var room discussionSpace
	f.request("POST", "/v1/spaces", owner, map[string]string{"action": "create", "title": "Notices"}, 201, &room)
	join := map[string]string{"action": "join", "invite": room.Invite}
	f.request("POST", "/v1/spaces", user, join, 200, nil)
	f.request("POST", "/v1/spaces", other, join, 200, nil)
	var uid, oid int64
	for n, v := range map[string]*int64{"noticetestuser": &uid, "noticetestowner": &oid} {
		if err := f.s.db.QueryRow("SELECT id FROM profiles WHERE owner=?", n).Scan(v); err != nil {
			t.Fatal(err)
		}
	}
	url := fmt.Sprintf("/v1/spaces/%d", room.ID)
	notices := url + "/notices"
	keys := fmt.Sprintf("%s?recipient=%d", notices, uid)
	view := url + "?sealed=1&notices=1"
	f.request("GET", keys, other, nil, 403, nil)
	var offer struct {
		Peer discussionPeerKey `json:"recipient"`
		Now  int64             `json:"server_time"`
	}
	f.request("GET", keys, owner, nil, 200, &offer)
	if offer.Peer.ID != uid || offer.Peer.Encryption != userKey.Encryption {
		t.Fatal("wrong recipient key")
	}
	in := discussionNoticeInput{
		Recipient: uid, Nonce: "secure-notice00001", Expires: offer.Now + 60, Ciphertext: encoded(59),
		Packet: encoded(140), RecipientKey: encryptionFingerprint(userKey.Encryption), SenderKey: encryptionFingerprint(ownerKey.Signature),
	}
	var receipt struct {
		ID      int64
		Expires int64
	}
	f.request("POST", notices, owner, in, 201, &receipt)
	var retry struct{ ID int64 }
	f.request("POST", notices, owner, in, 200, &retry)
	if retry.ID != receipt.ID || receipt.Expires != in.Expires {
		t.Fatal("receipt retry differs")
	}
	different := in
	different.Packet = encoded(140)
	f.request("POST", notices, owner, different, 409, nil)
	type inbox struct {
		Notices []discussionNoticeRow
		Posts   []discussionPost
		Allowed bool `json:"can_send_notice"`
	}
	var got inbox
	f.request("GET", view, user, nil, 200, &got)
	if len(got.Posts) != 0 || len(got.Notices) != 1 || got.Notices[0].Packet != in.Packet || !got.Notices[0].PrivateNotice {
		t.Fatalf("bad isolated recipient notice: %+v", got)
	}
	for _, tkn := range []string{owner, other} {
		f.request("GET", view, tkn, nil, 200, &got)
		if len(got.Notices) != 0 || len(got.Posts) != 0 {
			t.Fatal("notice leaked outside recipient")
		}
	}
	// A block takes effect on both subsequent reads and new send attempts.
	if _, err := f.s.db.Exec("INSERT INTO profile_blocks(owner,blocked) VALUES(?,?)", uid, oid); err != nil {
		t.Fatal(err)
	}
	f.request("GET", view, user, nil, 200, &got)
	if len(got.Notices) != 0 {
		t.Fatal("blocked sender's notices not hidden")
	}
	f.request("POST", notices, owner, in, 403, nil)
	if _, err := f.s.db.Exec("DELETE FROM profile_blocks"); err != nil {
		t.Fatal(err)
	}
	f.tick.Add(60)
	f.request("GET", view, user, nil, 200, &got)
	if len(got.Notices) != 0 {
		t.Fatal("expired envelope exposed")
	}
	f.request("POST", notices, owner, in, 410, nil)
}
