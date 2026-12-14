package main

import (
	"reflect"
	"testing"
)

func TestPublicUsernameAndProfileNameSaveTogether(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("login_name", "")
	_, _ = f.signup("taken_name", "")
	f.request("PUT", "/v1/me/nickname", owner, map[string]string{"nickname": "Original"}, 200, nil)
	f.request("PUT", "/v1/me/usernames", owner, map[string][]string{"usernames": {"login_name", "alias_one", "alias_two"}}, 200, nil)
	check := func(names []string, nick string) {
		t.Helper()
		var p profileInfo
		f.request("GET", "/v1/me", owner, nil, 200, &p)
		if p.Username != "login_name" || p.Nickname != nick || !reflect.DeepEqual(p.Usernames, names) {
			t.Fatal(p)
		}
	}
	check([]string{"login_name", "alias_one", "alias_two"}, "Original")
	set := func(next, replace string, status int, code string) {
		t.Helper()
		arg := map[string]string{"primary_username": next, "nickname": "New display"}
		if replace != "" {
			arg["replace_username"] = replace
		}
		var res map[string]any
		f.request("PUT", "/v1/me/usernames", owner, arg, status, &res)
		if code != "" && res["error"] != code {
			t.Fatal(res)
		}
	}
	set("fresh_name", "", 409, "username_slots_full")
	set("fresh_name", "former_alias", 409, "username_list_changed")
	set("taken_name", "alias_two", 409, "username_unavailable")
	set("taken_name", "", 409, "username_unavailable")
	check([]string{"login_name", "alias_one", "alias_two"}, "Original")
	set("fresh_name", "alias_two", 200, "")
	check([]string{"fresh_name", "login_name", "alias_one"}, "New display")
	set("alias_one", "", 200, "")
	check([]string{"alias_one", "fresh_name", "login_name"}, "New display")
}
