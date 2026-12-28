package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"testing"
)

func TestProfileBlocksPrivacyAndTwoWayCommunication(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("alice", "")
	bob, _ := f.signup("bob", "")
	evelyn, _ := f.signup("evelyn", "")
	req := f.request
	var a, b profileInfo
	req("GET", "/v1/me", alice, nil, 200, &a)
	req("GET", "/v1/me", bob, nil, 200, &b)
	req("PUT", "/v1/me/privacy", alice, map[string]any{"calls": "everyone", "presence": "everyone", "about": "visible before block"}, 200, nil)
	req("PUT", "/v1/me/privacy", bob, map[string]string{"calls": "everyone"}, 200, nil)
	req("POST", "/v1/me/presence", alice, nil, 204, nil)
	if _, err := f.s.db.Exec("INSERT INTO profile_details(owner,avatar) VALUES('alice',x'0102')"); err != nil {
		t.Fatal(err)
	}
	outgoing := func(recipient, id string) outgoingMessage {
		return outgoingMessage{Recipient: recipient, ClientID: id, Ciphertext: random(32)}
	}
	var msg message
	req("POST", "/v1/messages", bob, outgoing("alice", "block-test-message-0001"), 201, &msg)
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	var story storySummary
	req("POST", "/v1/stories", alice, map[string]any{"photo": photo.Bytes(), "audience": "everyone", "people": []int{}}, 201, &story)
	storyPath := fmt.Sprintf("/v1/stories/%d", story.ID)
	req("GET", storyPath, bob, nil, 200, nil)
	var call rtcCallView
	req("POST", "/v1/calls", bob, map[string]string{"recipient": "alice"}, 201, &call)
	req("POST", "/v1/calls/"+call.ID, alice, map[string]string{"action": "accept"}, 200, nil)
	blockBob := fmt.Sprintf("/v1/me/blocks/%d", b.ID)
	req("PUT", blockBob, "", nil, 401, nil)
	req("PUT", fmt.Sprintf("/v1/me/blocks/%d", a.ID), alice, nil, 400, nil)
	req("PUT", blockBob, alice, nil, 204, nil)
	req("PUT", blockBob, alice, nil, 204, nil)
	var list struct {
		Total int
		Items []map[string]any
	}
	req("GET", "/v1/me/blocks?limit=1", alice, nil, 200, &list)
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0]["username"] != "bob" || len(list.Items[0]) != 3 || list.Items[0]["public_id"] != b.PublicID {
		t.Fatalf("bad block list: %+v", list)
	}
	for _, token := range []string{bob, evelyn} {
		req("GET", "/v1/me/blocks", token, nil, 200, &list)
		if list.Total != 0 || len(list.Items) != 0 {
			t.Fatal("another user's block list was disclosed")
		}
	}
	var profile map[string]any
	req("GET", "/v1/users/alice", bob, nil, 200, &profile)
	if profile["blocked_by_me"] != nil || profile["avatar_url"] != nil || profile["last_seen"] != nil || profile["online"] != nil || profile["about"] != nil {
		t.Fatalf("blocked viewer saw restricted fields: %v", profile)
	}
	profile = nil
	req("GET", "/v1/users/bob", alice, nil, 200, &profile)
	if profile["blocked_by_me"] != true {
		t.Fatalf("owner could not confirm own block: %v", profile)
	}
	req("GET", "/v1/avatars/alice", bob, nil, 404, nil)
	req("GET", "/v1/avatars/alice", evelyn, nil, 200, nil)
	req("GET", storyPath, bob, nil, 404, nil)
	req("GET", storyPath+"/media", bob, nil, 404, nil)
	req("GET", storyPath, evelyn, nil, 200, nil)
	req("POST", "/v1/messages", bob, outgoing("alice", "block-test-message-0002"), 403, nil)
	req("POST", "/v1/messages", alice, outgoing("bob", "block-test-message-0003"), 403, nil)
	item := outgoing("alice", "block-test-message-0004")
	item.Attachment = "kLdyhxah4QbK2HtP2O6GFQ"
	req("POST", "/v1/messages/batch", bob, map[string][]outgoingMessage{"items": {item}}, 403, nil)
	req("POST", "/v1/files/alice", bob, []byte{1, 2, 3}, 403, nil)
	req("POST", fmt.Sprintf("/v1/messages/%d/edit", msg.Seq), bob, map[string]any{"revision": 1, "ciphertext": random(32)}, 403, nil)
	req("PUT", fmt.Sprintf("/v1/messages/%d/reaction", msg.Seq), alice, map[string]string{"emoji": "❤️"}, 403, nil)
	req("PUT", "/v1/chats/alice/typing", bob, map[string]bool{"active": true}, 404, nil)
	var terminal struct{ Call *rtcCallView }
	req("GET", "/v1/calls?id="+call.ID, bob, nil, 200, &terminal)
	if terminal.Call == nil || terminal.Call.State != "ended" {
		t.Fatalf("block did not end call: %+v", terminal.Call)
	}
	req("POST", "/v1/calls", bob, map[string]string{"recipient": "alice"}, 404, nil)
	req("POST", "/v1/calls", alice, map[string]string{"recipient": "bob"}, 404, nil)
	var history struct{ Items []message }
	req("GET", "/v1/messages", bob, nil, 200, &history)
	if len(history.Items) != 1 || history.Items[0].Seq != msg.Seq {
		t.Fatalf("block changed history: %+v", history.Items)
	}
	req("DELETE", blockBob, alice, nil, 204, nil)
	req("POST", "/v1/messages", bob, outgoing("alice", "block-test-message-0005"), 201, nil)
	req("GET", storyPath, bob, nil, 200, nil)
}
