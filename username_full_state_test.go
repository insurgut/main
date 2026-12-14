package main

import (
	"reflect"
	"testing"
)

func TestCanonicalRenameAfterFullProfileEdit(t *testing.T) {
	f := newChatActionFixture(t)
	owner, secret := f.signup("lira_owner", "")
	peer, _ := f.signup("other_contact", "")
	f.request("PUT", "/v1/me/usernames", owner, map[string][]string{"usernames": {"lira_public", "lira_owner", "second_public"}}, 200, nil)
	f.request("GET", "/v1/me/profile/palette", owner, nil, 200, nil)
	f.request("PUT", "/v1/me/profile/palette", owner, map[string]any{"username": "lira_owner", "colors": []string{"#AABBCC", "#BBCCDD"}}, 204, nil)
	f.request("PUT", "/v1/me/privacy", owner, map[string]string{"avatar": "nobody"}, 200, nil)
	f.request("PUT", "/v1/me/nickname", owner, map[string]string{"nickname": "Own name"}, 200, nil)
	f.request("PUT", "/v1/me/profile/layout", owner, map[string]any{"avatar_radius": 30, "cover_radius": 22, "name_font": 2, "username_font": 1, "username_contrast": 2, "avatar_x": .5, "avatar_y": .34, "name_x": .5, "name_y": .66, "username_x": .5, "username_y": .78}, 200, nil)
	f.request("POST", "/v1/messages", peer, outgoingMessage{Recipient: "lira_owner", ClientID: "rename-full-test-001", Ciphertext: random(32)}, 201, nil)
	for _, q := range []string{
		"INSERT INTO android_keys(owner,encryption,signature) VALUES('lira_owner','test','test')",
		"INSERT INTO android_keys_v3(owner,encryption,signature) VALUES('lira_owner','test','test')",
		"INSERT INTO profile_status(owner,mode) VALUES('lira_owner','dnd')",
		"INSERT INTO files(id,owner,recipient,size,expires) VALUES('rename-file','lira_owner','other_contact',17,2000000000)",
		"INSERT INTO bundles(owner,identity,body) VALUES('lira_owner',x'0102',x'0304')",
		"INSERT INTO prekeys(owner,id,body) VALUES('lira_owner',1,x'05')",
		"INSERT INTO enrollments(ticket,name,secret,expires) VALUES(x'b1','lira_owner',x'dd',2000000000)",
	} {
		if _, e := f.s.db.Exec(q); e != nil {
			t.Fatal(e)
		}
	}
	var before, after profileInfo
	f.request("GET", "/v1/me", owner, nil, 200, &before)
	f.request("PUT", "/v1/me/username", owner, map[string]string{"username": "new_lira"}, 200, nil)
	f.request("GET", "/v1/me", owner, nil, 200, &after)
	if before.ID != after.ID || after.PrimaryUsername != "lira_public" || !reflect.DeepEqual(after.Usernames, []string{"lira_public", "new_lira", "second_public"}) || after.AvatarRadius != 30 || after.NameFont != 2 {
		t.Fatalf("profiles: %+v -> %+v", before, after)
	}
	f.request("PUT", "/v1/me/usernames", owner, map[string][]string{"usernames": {"second_public", "new_lira", "lira_public"}}, 200, nil)
	f.request("GET", "/v1/users/lira_public", peer, nil, 200, nil)
	f.tick.Add(30)
	f.request("POST", "/v1/auth/login", "", map[string]string{"username": "new_lira", "code": totp(secret, f.tick.Load()/30)}, 200, nil)
}
