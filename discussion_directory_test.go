package main

import (
	"fmt"
	"net/url"
	"testing"
)

func TestDiscussionDiscoveryPrivacyAndStableLinks(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("dir_owner", "")
	member, _ := f.signup("dir_member", "")
	stranger, _ := f.signup("dir_stranger", "")
	var publicRoom, hiddenRoom discussionSpace
	f.request("POST", "/v1/spaces", owner, map[string]any{"action": "create", "title": "Заметки"}, 201, &publicRoom)
	f.request("POST", "/v1/spaces", owner, map[string]any{"action": "create", "title": "Непубличный секрет"}, 201, &hiddenRoom)
	base := "/v1/spaces/discovery"
	settings := fmt.Sprintf("/v1/spaces/metadata/%d", publicRoom.ID)
	hidden := fmt.Sprintf("/v1/spaces/metadata/%d", hiddenRoom.ID)
	var out struct{ Spaces []discussionDirectoryRoom }
	f.request("GET", base, "", nil, 401, nil)
	f.request("GET", base, stranger, nil, 200, &out)
	if len(out.Spaces) != 0 {
		t.Fatal("private spaces appeared in discovery")
	}
	f.request("POST", settings, owner, map[string]any{"action": "settings", "is_public": true}, 400, nil)
	config := map[string]any{"action": "settings", "slug": " TEST-NOTES ", "is_public": true}
	var updated discussionDirectoryRoom
	f.request("POST", settings, stranger, config, 404, nil)
	f.request("POST", settings, owner, config, 200, &updated)
	if updated.Slug != "test-notes" || updated.URL != discussionLinkBase+"/test-notes" || updated.Role != "owner" {
		t.Fatalf("bad publication: %+v", updated)
	}
	f.request("POST", hidden, owner, config, 409, nil)
	f.request("GET", base+"?q="+url.QueryEscape("ЗАМЕТКИ"), stranger, nil, 200, &out)
	if len(out.Spaces) != 1 || out.Spaces[0].ID != publicRoom.ID || out.Spaces[0].Joined || !out.Spaces[0].Public {
		t.Fatalf("bad search: %+v", out)
	}
	f.request("GET", base+"?slug=test-notes", stranger, nil, 200, &out)
	if len(out.Spaces) != 1 {
		t.Fatal("public slug lookup failed")
	}
	f.request("GET", settings, stranger, nil, 404, nil)
	f.request("GET", hidden+"?members=1", stranger, nil, 404, nil)
	join := map[string]any{"slug": "test-notes"}
	f.request("POST", base, member, join, 200, &updated)
	f.request("POST", base, member, join, 200, nil)
	if updated.Role != "writer" || !updated.Joined || updated.Owner {
		t.Fatalf("bad membership: %+v", updated)
	}
	f.request("POST", settings, member, config, 403, nil)
	f.request("POST", settings, owner, map[string]any{"action": "settings", "slug": "rewritten"}, 409, nil)
	f.request("POST", settings, owner, map[string]any{"action": "settings", "is_public": false}, 200, &updated)
	if updated.URL != "" || updated.Slug != "test-notes" {
		t.Fatalf("bad unpublish: %+v", updated)
	}
	f.request("GET", base+"?slug=test-notes", stranger, nil, 200, &out)
	if len(out.Spaces) != 0 {
		t.Fatal("unpublished room leaked in directory")
	}
	f.request("POST", base, stranger, join, 404, nil)
	f.request("GET", settings, member, nil, 200, nil)
	f.request("POST", "/v1/spaces", stranger, map[string]any{"action": "join", "invite": publicRoom.Invite}, 200, nil)
}
func TestDiscussionDirectoryOwnerRosterAndModeratorTags(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("roles_owner", "")
	mod, _ := f.signup("roles_mod", "")
	var d, other discussionSpace
	f.request("POST", "/v1/spaces", owner, map[string]any{"action": "create", "title": "Роли"}, 201, &d)
	f.request("POST", "/v1/spaces", owner, map[string]any{"action": "create", "title": "Другой"}, 201, &other)
	f.request("POST", "/v1/spaces", mod, map[string]any{"action": "join", "invite": d.Invite}, 200, nil)
	meta := fmt.Sprintf("/v1/spaces/metadata/%d", d.ID)
	var roster struct {
		Members []discussionDirectoryMember
		Next    int
	}
	f.request("GET", meta+"?members=1", mod, nil, 403, nil)
	f.request("GET", meta+"?members=1", owner, nil, 200, &roster)
	if len(roster.Members) != 2 || roster.Next != 0 {
		t.Fatalf("bad roster size: %+v", roster)
	}
	var moderator, creator discussionDirectoryMember
	for _, m := range roster.Members {
		if m.Username == "roles_mod" {
			moderator = m
		} else {
			creator = m
		}
	}
	if moderator.Role != "writer" || creator.Role != "owner" || moderator.ID == 0 || creator.ID == 0 {
		t.Fatalf("bad default roles: %+v", roster)
	}
	f.request("GET", meta+fmt.Sprintf("?members=1&after=%d", roster.Members[0].ID), owner, nil, 200, &roster)
	if len(roster.Members) != 1 {
		t.Fatal("member cursor did not advance")
	}
	apply := map[string]any{"action": "permissions", "member": moderator.ID, "permissions": discussionLegacyCapabilities("moderator").wire()}
	f.request("POST", meta, mod, apply, 403, nil)
	f.request("POST", meta, owner, apply, 200, &moderator)
	f.request("POST", meta, owner, map[string]any{"action": "permissions", "member": creator.ID, "permissions": discussionCapabilities(0).wire()}, 400, nil)
	var topic discussionTopic
	f.request("POST", fmt.Sprintf("/v1/spaces/%d", d.ID), owner, map[string]any{"action": "topic", "title": "Было"}, 201, &topic)
	tag := map[string]any{"action": "topic", "topic": topic.ID, "title": "Стало", "tag": "Решено"}
	wrongRoom := fmt.Sprintf("/v1/spaces/metadata/%d", other.ID)
	f.request("POST", wrongRoom, owner, tag, 404, nil)
	var renamed discussionDirectoryTopic
	f.request("POST", meta, mod, tag, 200, &renamed)
	if renamed.Title != "Стало" || renamed.Tag != "Решено" {
		t.Fatalf("tag not applied: %+v", renamed)
	}
	apply["permissions"] = discussionCapabilities(0).wire()
	f.request("POST", meta, owner, apply, 200, &moderator)
	f.request("POST", meta, mod, tag, 403, nil)
	var detail struct {
		Space  discussionDirectoryRoom
		Topics []discussionDirectoryTopic
	}
	f.request("GET", meta, mod, nil, 200, &detail)
	if detail.Space.Role != "custom" || detail.Space.Permissions == nil || detail.Space.Permissions.Send || len(detail.Topics) != 1 || detail.Topics[0].Tag != "Решено" {
		t.Fatalf("bad persisted reader view: %+v", detail)
	}
}
func TestDiscussionDirectoryPublicSeatCap(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("seat_owner", "")
	guest, _ := f.signup("seat_guest", "")
	var room discussionSpace
	f.request("POST", "/v1/spaces", owner, map[string]any{"action": "create", "title": "Предел"}, 201, &room)
	meta := fmt.Sprintf("/v1/spaces/metadata/%d", room.ID)
	f.request("POST", meta, owner, map[string]any{"action": "settings", "slug": "seat-limit", "is_public": true}, 200, nil)
	for id := 100; id <= 999; id++ {
		// Existing owner/guest IDs are allocated independently; skip them.
		var existing bool
		if err := f.s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM profiles WHERE id=?)`, id).Scan(&existing); err != nil {
			t.Fatal(err)
		}
		if existing {
			continue
		}
		name := fmt.Sprintf("room_filler_%d", id)
		if _, err := f.s.db.Exec(`INSERT INTO accounts(name,secret,last_step) VALUES(?,x'00',0)`, name); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.db.Exec(`INSERT INTO profiles(id,owner) VALUES(?,?)`, id, name); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.db.Exec(`INSERT INTO discussion_members(space,member) VALUES(?,?)`, room.ID, id); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := f.s.db.QueryRow(`SELECT COUNT(*) FROM discussion_members WHERE space=?`, room.ID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 100 {
			break
		}
	}
	join := map[string]any{"slug": "seat-limit"}
	f.request("POST", "/v1/spaces/discovery", guest, join, 409, nil)
	f.request("POST", "/v1/spaces/discovery", owner, join, 200, nil)
}
