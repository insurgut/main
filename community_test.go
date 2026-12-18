package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"github.com/coder/websocket"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCommunityAccess(t *testing.T) {
	f := newChatActionFixture(t)
	a, _ := f.signup("ownerx", "")
	b, _ := f.signup("speakerx", "")
	c, _ := f.signup("readerx", "")
	var room discussionSpace
	f.request("POST", "/v1/spaces", a, obj{"action": "create", "title": "QA"}, 201, &room)
	path := fmt.Sprintf("/v1/spaces/metadata/%d", room.ID)
	detail := fmt.Sprintf("/v1/spaces/%d", room.ID)
	update := func(tok string, data obj, status int) obj {
		var x obj
		f.request("POST", path, tok, data, status, &x)
		return x
	}
	update(b, obj{"action": "invite_create", "seconds": 3600}, 404)
	link := update(a, obj{"action": "invite_create", "seconds": 3600, "quota": 1}, 200)
	join := obj{"action": "join", "invite": link["invite"]}
	f.request("POST", "/v1/spaces", b, join, 200, nil)
	f.request("POST", "/v1/spaces", b, join, 200, nil)
	f.request("POST", "/v1/spaces", c, join, 404, nil)
	join["invite"] = room.Invite
	update(a, obj{"action": "automod", "enabled": true, "quota": 4}, 200)
	f.request("POST", "/v1/spaces", c, join, 403, nil)
	update(a, obj{"action": "automod", "quota": 4}, 200)
	f.request("POST", "/v1/spaces", c, join, 200, nil)
	var member int
	if err := f.s.db.QueryRow("SELECT id FROM profiles WHERE owner='speakerx'").Scan(&member); err != nil {
		t.Fatal(err)
	}
	update(b, obj{"action": "automod", "enabled": true}, 403)
	update(a, obj{"action": "category", "title": "Работа"}, 200)
	makeRole := func(name string, flags []string, mask discussionCapabilities) int64 {
		roles := update(a, obj{"action": "role_save", "title": name, "color": "#12a4eb", "permissions": mask.wire(), "extras": flags}, 200)["roles"].([]any)
		row := roles[len(roles)-1].(obj)
		if row["color"] != "#12a4eb" {
			t.Fatal("color")
		}
		return int64(row["id"].(float64))
	}
	r := makeRole("Team", []string{"create_invites", "view_audit"}, discussionCapSend)
	r2 := makeRole("Posts", []string{}, discussionCapCreateTopics)
	private := update(a, obj{"action": "channel", "kind": "forum", "tag": "Работа", "title": "Планы", "private": true, "roles": []int64{r}}, 200)
	topic := int64(private["id"].(float64))
	url := fmt.Sprintf("?topic=%d", topic)
	f.request("GET", detail+url, b, nil, 404, nil)
	assign := obj{"action": "role_members", "role_id": r, "revision": 1, "enabled": true, "members": []int{member}}
	update(b, assign, 403)
	update(a, assign, 200)
	assign["role_id"] = r2
	update(a, assign, 200)
	update(b, obj{"action": "invite_create", "seconds": 3600}, 200)
	var root struct {
		Permissions discussionCapabilitiesWire
		Topics      []discussionTopic
	}
	f.request("GET", detail+url, b, nil, 200, &root)
	if len(root.Topics) != 1 || !root.Permissions.Send || !root.Permissions.CreateTopics {
		t.Fatal("combined permissions")
	}
	var panel obj
	f.request("GET", path, b, nil, 200, &panel)
	if panel["audit"] == nil || panel["assignments"] != nil {
		t.Fatal("audit access")
	}
	var outsider obj
	f.request("GET", path, c, nil, 200, &outsider)
	if outsider["audit"] != nil || len(outsider["topics"].([]any)) != 0 {
		t.Fatal("private channel disclosed")
	}
	child := update(b, obj{"action": "channel", "title": "Задача", "kind": "text", "parent": topic}, 200)
	f.request("GET", detail+fmt.Sprintf("?topic=%.0f", child["id"]), c, nil, 404, nil)
	for _, tok := range []string{a, b, c} {
		f.request("PUT", "/v1/me/encryption-key/v3", tok, androidKeyBundle{Encryption: base64.StdEncoding.EncodeToString(random(40)), Signature: base64.StdEncoding.EncodeToString(random(40))}, 204, nil)
	}
	var roster struct{ Keys []discussionPeerKey }
	f.request("GET", detail+"/sealed"+url, b, nil, 200, &roster)
	if len(roster.Keys) != 2 {
		t.Fatal("wrong recipients")
	}
	f.request("GET", detail+"/sealed"+url, c, nil, 404, nil)
	pkt := func() discussionEncryptedInput {
		in := discussionEncryptedInput{Topic: topic, Nonce: base64.RawURLEncoding.EncodeToString(random(20)), Ciphertext: base64.StdEncoding.EncodeToString(random(50))}
		for _, p := range roster.Keys {
			in.Packets = append(in.Packets, discussionKeyPacket{To: p.ID, Fingerprint: encryptionFingerprint(p.Encryption), Packet: base64.StdEncoding.EncodeToString(random(150))})
		}
		return in
	}
	first := pkt()
	update(a, obj{"action": "slowmode", "seconds": 15}, 200)
	f.request("POST", detail+"/sealed", b, first, 201, nil)
	f.request("POST", detail+"/sealed", b, first, 200, nil)
	f.request("POST", detail+"/sealed", b, pkt(), 429, nil)
	update(a, obj{"action": "restrict", "member": member, "seconds": 60}, 200)
	f.request("POST", detail+"/sealed", b, pkt(), 403, nil)
	update(a, obj{"action": "restrict", "member": member, "seconds": 0}, 200)
	update(a, obj{"action": "role_save", "role_id": r2, "revision": 1, "title": "Edit", "permissions": discussionCapEditTopics.wire()}, 200)
	f.request("GET", detail+url, b, nil, 200, &root)
	if !root.Permissions.Send || !root.Permissions.EditTopics || root.Permissions.CreateTopics {
		t.Fatal("role propagation")
	}
	assign["role_id"] = r
	assign["enabled"] = false
	update(a, assign, 200)
	f.request("GET", detail+url, b, nil, 404, nil)
	update(a, obj{"action": "archive", "topic": topic, "enabled": true}, 200)
	f.request("GET", detail+url, a, nil, 404, nil)
	update(a, obj{"action": "archive", "topic": topic, "enabled": false}, 200)
	update(a, obj{"action": "kick", "member": member}, 200)
	f.request("GET", detail, b, nil, 404, nil)
}
func TestCommunityVoice(t *testing.T) {
	f := newChatActionFixture(t)
	a, _ := f.signup("voiceaa", "")
	b, _ := f.signup("voicebb", "")
	c, _ := f.signup("voicecc", "")
	var room discussionSpace
	f.request("POST", "/v1/spaces", a, obj{"action": "create", "title": "QA"}, 201, &room)
	f.request("POST", "/v1/spaces", b, obj{"action": "join", "invite": room.Invite}, 200, nil)
	var ch struct{ ID int }
	f.request("POST", fmt.Sprintf("/v1/spaces/metadata/%d", room.ID), a, obj{"action": "channel", "kind": "voice", "title": "Голос"}, 200, &ch)
	path := testPublicPath(fmt.Sprintf("/v1/spaces/%d/voice?topic=%d", room.ID, ch.ID))
	f.request("GET", path, c, nil, 403, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "relay.example"; f.s.routes().ServeHTTP(w, r) }))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	dial := func(tok string) *websocket.Conn {
		conn, _, e := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+path, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + tok}}})
		if e != nil {
			t.Fatal(e)
		}
		_, v, e := conn.Read(ctx)
		if e != nil || string(v) != "speak" {
			t.Fatal("mode", e)
		}
		return conn
	}
	x, y := dial(a), dial(b)
	defer x.CloseNow()
	defer y.CloseNow()
	send := func(a, b *websocket.Conn) {
		audio := random(640)
		if e := a.Write(ctx, websocket.MessageBinary, audio); e != nil {
			t.Fatal(e)
		}
		_, got, e := b.Read(ctx)
		if e != nil || !bytes.Equal(audio, got) {
			t.Fatal("lost frame", e)
		}
	}
	send(x, y)
	send(y, x)
}
func TestAppLinkPaths(t *testing.T) {
	f := newChatActionFixture(t)
	for _, p := range []string{"/.well-known/assetlinks.json", "/invite/abcabcabcabcabcabcabcabc", "/profile/123/abc", "/server/room"} {
		f.request("GET", p, "", nil, 200, nil)
	}
	for _, p := range []string{"/invite/x", "/profile/123/abc?token=x", "/server/abc%2Fdef"} {
		f.request("GET", p, "", nil, 404, nil)
	}
}
