package main

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestDiscussionCustomPermissionCeilingAndBans(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("perm_owner", "")
	manager, _ := f.signup("perm_manager", "")
	writer, _ := f.signup("perm_writer", "")
	administrator, _ := f.signup("perm_admin", "")
	stranger, _ := f.signup("perm_stranger", "")
	accountID := func(name string) int {
		t.Helper()
		var result int
		if err := f.s.db.QueryRow("SELECT id FROM profiles WHERE owner=?", name).Scan(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	ownerID, managerID, writerID, adminID := accountID("perm_owner"), accountID("perm_manager"), accountID("perm_writer"), accountID("perm_admin")
	var room discussionSpace
	f.request("POST", "/v1/spaces", owner, map[string]any{"action": "create", "title": "Private permissions"}, 201, &room)
	for _, token := range []string{manager, writer, administrator} {
		f.request("POST", "/v1/spaces", token, map[string]any{"action": "join", "invite": room.Invite}, 200, nil)
	}
	detail := fmt.Sprintf("/v1/spaces/%d", room.ID)
	meta := fmt.Sprintf("/v1/spaces/metadata/%d", room.ID)
	update := func(by string, target int, mask discussionCapabilities, status int) {
		t.Helper()
		f.request("POST", meta, by, map[string]any{
			"action": "permissions", "member": target, "permissions": mask.wire(),
		}, status, nil)
	}
	managerFlags := discussionCapSend | discussionCapCreateTopics | discussionCapListMembers | discussionCapManageMembers | discussionCapBanMembers | discussionCapSettings
	update(stranger, writerID, 0, 404)
	update(writer, managerID, discussionAllCapabilities, 403)
	update(owner, ownerID, 0, 400)
	update(owner, managerID, discussionCapManageMembers, 400)
	update(owner, managerID, managerFlags, 200)
	update(owner, adminID, discussionCapSettings|discussionCapCreateTopics, 200)
	update(manager, managerID, 0, 400)
	update(manager, ownerID, 0, 403)
	update(manager, adminID, 0, 403)
	update(manager, writerID, discussionCapEphemeral, 403)
	update(manager, writerID, discussionCapListMembers|discussionCapManageMembers, 403)
	f.request("POST", meta, owner, map[string]any{"action": "role", "member": writerID, "role": "moderator"}, 409, nil)
	update(manager, writerID, discussionCapCreateTopics, 200)
	var writerMeta struct{ Space discussionDirectoryRoom }
	f.request("GET", meta, writer, nil, 200, &writerMeta)
	if writerMeta.Space.Permissions == nil || writerMeta.Space.Permissions.Send || !writerMeta.Space.Permissions.CreateTopics {
		t.Fatalf("individual bits not independent: %+v", writerMeta)
	}
	f.request("POST", detail, writer, map[string]any{"action": "topic", "title": "Allowed without send"}, 201, nil)
	f.request("GET", meta+"?members=1", writer, nil, 403, nil)
	f.request("GET", meta+"?members=1", manager, nil, 200, nil)
	f.request("GET", meta+"?members=1", stranger, nil, 404, nil)
	f.request("POST", meta, manager, map[string]any{"action": "settings", "title": "Renamed by delegated admin"}, 200, nil)
	f.request("POST", meta, manager, map[string]any{"action": "settings", "is_public": true, "slug": "leaked-unwanted"}, 403, nil)
	f.request("GET", "/v1/spaces/discovery?slug=leaked-unwanted", stranger, nil, 200, nil)
	f.request("POST", meta, manager, map[string]any{"action": "ban", "member": ownerID}, 403, nil)
	f.request("POST", meta, manager, map[string]any{"action": "ban", "member": adminID}, 403, nil)
	f.request("POST", meta, manager, map[string]any{"action": "ban", "member": writerID}, 200, nil)
	f.request("GET", detail, writer, nil, 404, nil)
	f.request("GET", detail+"/sealed", writer, nil, 404, nil)
	update(owner, writerID, discussionAllCapabilities, 404)
	f.request("POST", meta, manager, map[string]any{"action": "unban", "member": writerID}, 403, nil)
	f.request("POST", "/v1/spaces", writer, map[string]any{"action": "join", "invite": room.Invite}, 403, nil)
	f.request("POST", meta, owner, map[string]any{"action": "unban", "member": writerID}, 200, nil)
	f.request("POST", "/v1/spaces", writer, map[string]any{"action": "join", "invite": room.Invite}, 200, nil)
	f.request("GET", meta, writer, nil, 200, &writerMeta)
	if writerMeta.Space.Role != "writer" || !writerMeta.Space.Permissions.Send {
		t.Fatal("rejoining resurrected old custom privilege after ban")
	}
}
func TestDiscussionRecipientListExcludesBlockedAndBanned(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("pick_owner", "")
	sender, _ := f.signup("pick_sender", "")
	recipient, _ := f.signup("pick_target", "")
	blocksSender, _ := f.signup("pick_blocks", "")
	blockedBySender, _ := f.signup("pick_blocked", "")
	banned, _ := f.signup("pick_banned", "")
	outside, _ := f.signup("pick_outside", "")
	id := func(name string) int {
		t.Helper()
		var v int
		if err := f.s.db.QueryRow("SELECT id FROM profiles WHERE owner=?", name).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	var room discussionSpace
	f.request("POST", "/v1/spaces", owner, map[string]any{"action": "create", "title": "Private notice room"}, 201, &room)
	for _, token := range []string{sender, recipient, blocksSender, blockedBySender, banned} {
		f.request("POST", "/v1/spaces", token, map[string]any{"action": "join", "invite": room.Invite}, 200, nil)
	}
	meta := fmt.Sprintf("/v1/spaces/metadata/%d", room.ID)
	picker := meta + "?recipients=1"
	f.request("GET", picker, outside, nil, 404, nil)
	f.request("GET", picker, sender, nil, 403, nil)
	f.request("POST", meta, owner, map[string]any{"action": "permissions", "member": id("pick_sender"),
		"permissions": discussionCapEphemeral.wire()}, 200, nil)
	f.request("POST", meta, owner, map[string]any{"action": "ban", "member": id("pick_banned")}, 200, nil)
	f.request("PUT", fmt.Sprintf("/v1/me/blocks/%d", id("pick_sender")), blocksSender, nil, 204, nil)
	f.request("PUT", fmt.Sprintf("/v1/me/blocks/%d", id("pick_blocked")), sender, nil, 204, nil)
	f.request("GET", meta+"?members=1", sender, nil, 403, nil)
	var picked struct {
		Members []map[string]json.RawMessage
		Next    int
	}
	f.request("GET", picker, sender, nil, 200, &picked)
	if len(picked.Members) != 2 || picked.Next != 0 {
		t.Fatalf("bad recipient set: %+v", picked)
	}
	for _, row := range picked.Members {
		if len(row) != 3 || row["public_id"] == nil || row["id"] == nil || (string(row["username"]) != "\"pick_owner\"" && string(row["username"]) != "\"pick_target\"") {
			t.Fatalf("recipient exposed blocked user or privileged details: %+v", row)
		}
	}
	f.request("GET", picker+"&members=1", sender, nil, 400, nil)
}
