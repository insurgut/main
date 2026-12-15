package main

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestUsernameRevocationPreservesReservationAndOldClients(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("test_owner", "")
	visitor, _ := f.signup("visitor", "")
	op := "/v1/me/usernames"
	put := func(token string, payload map[string]any, status int) {
		f.request("PUT", op, token, payload, status, nil)
	}
	expect := func(primary string, active, inactive []string) {
		var got publicUsernames
		f.request("GET", op, owner, nil, 200, &got)
		if got.Username != "test_owner" || got.PrimaryUsername != primary || !reflect.DeepEqual(got.Usernames, active) || !reflect.DeepEqual(got.InactiveUsernames, inactive) {
			t.Fatalf("wrong aliases: %+v", got)
		}
	}
	put(owner, map[string]any{"usernames": []string{"hidden_name", "extra_name", "test_owner"}}, 200)
	if _, err := f.s.db.Exec(`INSERT INTO profile_palette(owner) VALUES('test_owner'); INSERT INTO profile_details(owner,avatar) VALUES('test_owner',x'00'); INSERT INTO profile_appearance(owner,background) VALUES('test_owner',x'00')`); err != nil {
		t.Fatal(err)
	}
	f.request("GET", "/v1/users/hidden_name", visitor, nil, 200, nil)
	f.request("GET", "/v1/avatars/hidden_name", visitor, nil, 200, nil)
	f.request("GET", "/v1/profile-backgrounds/hidden_name", visitor, nil, 200, nil)
	put(visitor, map[string]any{"revoke_username": "hidden_name"}, 404)
	put(owner, map[string]any{"revoke_username": "hidden_name", "primary_username": "extra_name"}, 400)
	put(owner, map[string]any{"revoke_username": "hidden_name"}, 200)
	expect("extra_name", []string{"extra_name", "test_owner"}, []string{"hidden_name"})
	var palettes int
	if err := f.s.db.QueryRow("SELECT count(*) FROM profile_palette WHERE owner='test_owner'").Scan(&palettes); err != nil || palettes != 0 {
		t.Fatal(palettes, err)
	}
	for _, prefix := range []string{"/v1/users/", "/v1/avatars/", "/v1/profile-backgrounds/"} {
		f.request("GET", prefix+"hidden_name", visitor, nil, 404, nil)
	}
	var p map[string]any
	f.request("GET", "/v1/users/test_owner", visitor, nil, 200, &p)
	if _, ok := p["inactive_usernames"]; ok {
		t.Fatal("private aliases leaked")
	}
	if exposed, ok := p["usernames"].([]any); !ok || len(exposed) != 2 {
		t.Fatal(p)
	}
	put(visitor, map[string]any{"usernames": []string{"visitor", "hidden_name"}}, 409)
	put(owner, map[string]any{"usernames": []string{"hidden_name", "extra_name", "test_owner"}}, 409)
	put(owner, map[string]any{"primary_username": "hidden_name", "nickname": "No change"}, 409)
	put(owner, map[string]any{"usernames": []string{"extra_name", "another_name", "test_owner"}}, 409)
	put(owner, map[string]any{"primary_username": "new_alias", "replace_username": "extra_name", "nickname": "Changed"}, 200)
	expect("new_alias", []string{"new_alias", "test_owner"}, []string{"hidden_name"})
	put(owner, map[string]any{"usernames": []string{"test_owner", "new_alias"}}, 200)
	expect("test_owner", []string{"test_owner", "new_alias"}, []string{"hidden_name"})
	put(owner, map[string]any{"release_username": "new_alias"}, 400)
	put(owner, map[string]any{"activate_username": "hidden_name"}, 200)
	expect("test_owner", []string{"test_owner", "new_alias", "hidden_name"}, []string{})
	f.request("GET", "/v1/users/hidden_name", visitor, nil, 200, nil)
	put(owner, map[string]any{"revoke_username": "hidden_name"}, 200)
	put(owner, map[string]any{"release_username": "hidden_name"}, 200)
	f.request("GET", "/v1/users/hidden_name", visitor, nil, 404, nil)
	put(visitor, map[string]any{"usernames": []string{"visitor", "hidden_name"}}, 200)
}

func TestUsernameAliasStateMigratesExistingRows(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`CREATE TABLE username_aliases(alias TEXT PRIMARY KEY,profile_id INTEGER NOT NULL,position INTEGER NOT NULL);
 INSERT INTO username_aliases VALUES('original_alias',100,0)`); err != nil {
		t.Fatal(err)
	}
	if err = migrateUsernameAliasState(db); err != nil {
		t.Fatal(err)
	}
	if err = migrateUsernameAliasState(db); err != nil {
		t.Fatal(err)
	}
	var active bool
	if err = db.QueryRow("SELECT active FROM username_aliases WHERE alias='original_alias'").Scan(&active); err != nil || !active {
		t.Fatal(active, err)
	}
}

func TestCanonicalRevokeKeepsLoginAndChatsAndHidesAllPublicNames(t *testing.T) {
	f := newChatActionFixture(t)
	owner, secret := f.signup("owner_login", "")
	viewer, _ := f.signup("revocation_viewer", "")
	path := "/v1/me/usernames"
	f.request("PUT", path, owner, map[string][]string{"usernames": {"added_alias", "owner_login", "alt_alias"}}, 200, nil)
	var original profileInfo
	f.request("GET", "/v1/me", owner, nil, 200, &original)
	if _, err := f.s.db.Exec(`INSERT INTO profile_details(owner,avatar) VALUES('owner_login',x'00'); INSERT INTO profile_appearance(owner,background) VALUES('owner_login',x'00');`); err != nil {
		t.Fatal(err)
	}
	f.request("POST", "/v1/messages", viewer, outgoingMessage{Recipient: "owner_login", ClientID: "2753779a-df80-4c24-9eaf-f53cf963b4ce", Ciphertext: []byte("chat before revoke")}, 201, nil)
	check := func(primary string, active, inactive []string) {
		t.Helper()
		var state publicUsernames
		f.request("GET", path, owner, nil, 200, &state)
		if state.Username != "owner_login" || state.PrimaryUsername != primary || !reflect.DeepEqual(state.Usernames, active) || !reflect.DeepEqual(state.InactiveUsernames, inactive) {
			t.Fatalf("public state %+v", state)
		}
		if got, err := displayUsername(context.Background(), f.s.db, "owner_login"); err != nil || got != primary {
			t.Fatalf("display projection %q, %v", got, err)
		}
	}
	do := func(key, name string, status int) {
		t.Helper()
		f.request("PUT", path, owner, map[string]string{key: name}, status, nil)
	}
	do("revoke_username", "owner_login", 200)
	do("revoke_username", "owner_login", 200)
	check("added_alias", []string{"added_alias", "alt_alias"}, []string{"owner_login"})
	f.request("GET", "/v1/users/owner_login", viewer, nil, 404, nil)
	f.request("GET", "/v1/users/owner_login", owner, nil, 404, nil)
	for _, p := range []string{"/v1/avatars/", "/v1/profile-backgrounds/"} {
		f.request("GET", p+"owner_login", viewer, nil, 404, nil)
		f.request("GET", p+"added_alias", viewer, nil, 200, nil)
		f.request("GET", p+fmt.Sprintf("id-%d", original.ID), "", nil, 404, nil)
		f.request("GET", p+fmt.Sprintf("id-%d", original.ID), viewer, nil, 200, nil)
	}
	f.request("PUT", path, viewer, map[string][]string{"usernames": {"revocation_viewer", "owner_login"}}, 409, nil)
	do("release_username", "owner_login", 400)
	do("revoke_username", "added_alias", 200)
	check("alt_alias", []string{"alt_alias"}, []string{"added_alias", "owner_login"})
	do("revoke_username", "alt_alias", 200)
	check("", []string{}, []string{"added_alias", "alt_alias", "owner_login"})
	f.request("PUT", path, owner, map[string]any{"usernames": []string{}, "nickname": "Name by ID"}, 200, nil)
	var byID profileInfo
	f.request("GET", fmt.Sprintf("/v1/users/id/%d", original.ID), viewer, nil, 200, &byID)
	if byID.ID != original.ID || !byID.CanonicalUsernameHidden || byID.Usernames == nil || len(byID.Usernames) != 0 || byID.PrimaryUsername != "" || byID.Nickname != "Name by ID" || !strings.HasSuffix(byID.AvatarURL, fmt.Sprintf("/id-%d", original.ID)) {
		t.Fatalf("public id projection %+v", byID)
	}
	f.request("POST", "/v1/messages", viewer, outgoingMessage{Recipient: "owner_login", ClientID: "2753779a-df80-4c24-9eaf-f53cf963b4cf", Ciphertext: []byte("chat after revoke")}, 201, nil)
	f.tick.Add(30)
	var login struct{ Token string }
	f.request("POST", "/v1/auth/login", "", map[string]string{"username": "owner_login", "code": totp(secret, f.tick.Load()/30)}, 200, &login)
	if login.Token == "" {
		t.Fatal("missing login token")
	}
	f.request("GET", "/v1/me", login.Token, nil, 200, nil)
	do("activate_username", "owner_login", 200)
	check("owner_login", []string{"owner_login"}, []string{"added_alias", "alt_alias"})
	f.request("GET", "/v1/users/owner_login", viewer, nil, 200, nil)
}
