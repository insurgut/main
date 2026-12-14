package main

import (
	"database/sql"
	"reflect"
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
	put(owner, map[string]any{"revoke_username": "test_owner"}, 400)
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
