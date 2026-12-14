package main

import (
	"bytes"
	"reflect"
	"testing"
)

func TestPrimaryEditKeepsCanonicalAndLegacyAuthenticator(t *testing.T) {
	f := newChatActionFixture(t)
	owner, secret := f.signup("current_owner", "")
	peer, _ := f.signup("other_owner", "")
	// Emulate the old binary's rename: the stored ciphertext still belongs to
	// the former login name even though a session retains current account access.
	original := f.s.sealSecret("former_owner", secret)
	if _, err := f.s.db.Exec("UPDATE accounts SET secret=? WHERE name='current_owner'", original); err != nil {
		t.Fatal(err)
	}
	var failed map[string]string
	f.request("PUT", "/v1/me/username", owner, map[string]string{"username": "never_renamed"}, 409, &failed)
	if failed["error"] != "legacy_login_name" {
		t.Fatal(failed)
	}
	var start profileInfo
	f.request("GET", "/v1/me", owner, nil, 200, &start)
	set := func(name string, status int) publicUsernames {
		t.Helper()
		var result publicUsernames
		f.request("PUT", "/v1/me/usernames", owner, map[string]string{"primary_username": name}, status, &result)
		return result
	}
	if r := set("first_alias", 200); r.Username != "current_owner" || !reflect.DeepEqual(r.Usernames, []string{"first_alias", "current_owner"}) {
		t.Fatal(r)
	}
	f.request("PUT", "/v1/me/usernames", owner, map[string][]string{"usernames": {"current_owner", "first_alias", "second_alias"}}, 200, nil)
	set("third_alias", 409)
	if r := set("first_alias", 200); !reflect.DeepEqual(r.Usernames, []string{"first_alias", "current_owner", "second_alias"}) {
		t.Fatal(r)
	}
	set("other_owner", 409)
	if r := set("other_alias", 200); !reflect.DeepEqual(r.Usernames, []string{"other_alias", "current_owner", "second_alias"}) {
		t.Fatal(r)
	}
	var after profileInfo
	f.request("GET", "/v1/users/other_alias", peer, nil, 200, &after)
	if after.ID != start.ID || after.Username != "current_owner" {
		t.Fatal(after)
	}
	var stored []byte
	if err := f.s.db.QueryRow("SELECT secret FROM accounts WHERE name='current_owner'").Scan(&stored); err != nil || !bytes.Equal(stored, original) {
		t.Fatal("authenticator changed", err)
	}
}
