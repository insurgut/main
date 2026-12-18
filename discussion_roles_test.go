package main

import (
	"fmt"
	"testing"
)

func TestSharedRoleLifecycle(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("role_owner", "")
	member, _ := f.signup("role_member", "")
	outsider, _ := f.signup("role_other", "")
	var id int
	if err := f.s.db.QueryRow("SELECT id FROM profiles WHERE owner='role_member'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	var room, another discussionSpace
	for _, dest := range []*discussionSpace{&room, &another} {
		f.request("POST", "/v1/spaces", owner, map[string]any{"action": "create", "title": "Studio"}, 201, dest)
		f.request("POST", "/v1/spaces", member, map[string]any{"action": "join", "invite": dest.Invite}, 200, nil)
	}
	path := fmt.Sprintf("/v1/spaces/metadata/%d", room.ID)
	second := fmt.Sprintf("/v1/spaces/metadata/%d", another.ID)
	detail := fmt.Sprintf("/v1/spaces/%d", room.ID)
	type named struct {
		ID, Revision int64
		Title        string
		Assigned     int
		Permissions  discussionCapabilitiesWire
	}
	type roster struct {
		Roles   []named
		Members []struct {
			ID     int
			Name   string `json:"role_name"`
			RoleID int64  `json:"role_id"`
		}
	}
	var response roster
	save := map[string]any{"action": "role_save", "title": "Автор", "permissions": discussionCapCreateTopics.wire()}
	f.request("POST", path, owner, save, 200, &response)
	if len(response.Roles) != 1 || response.Roles[0].Revision != 1 || response.Roles[0].Title != "Автор" {
		t.Fatal("missing saved role")
	}
	rid := response.Roles[0].ID
	f.request("POST", path, member, save, 403, nil)
	f.request("POST", path, outsider, save, 404, nil)
	save["title"] = "аВТОР"
	f.request("POST", path, owner, save, 409, nil)
	save["title"] = "Incorrect"
	save["permissions"] = discussionCapBanMembers.wire()
	f.request("POST", path, owner, save, 400, nil)
	give := map[string]any{"action": "role_assign", "role_id": rid, "revision": 1, "member": id, "permissions": discussionAllCapabilities.wire()}
	f.request("POST", second, owner, give, 404, nil)
	f.request("POST", path, member, give, 403, nil)
	f.request("POST", path, owner, give, 200, nil)
	f.request("GET", path+"?members=1", owner, nil, 200, &response)
	found := false
	for _, m := range response.Members {
		if m.ID == id && m.RoleID == rid && m.Name == "Автор" {
			found = true
		}
	}
	if !found || response.Roles[0].Assigned != 1 {
		t.Fatal("role did not persist")
	}
	var private roster
	f.request("GET", path, member, nil, 200, &private)
	if private.Roles != nil {
		t.Fatal("leaked owner configuration")
	}
	f.request("GET", path+"?members=1", member, nil, 403, nil)
	topic := map[string]any{"action": "topic", "title": "A"}
	f.request("POST", detail, member, topic, 201, nil)
	del := map[string]any{"action": "role_delete", "role_id": rid, "revision": 1}
	f.request("POST", path, owner, del, 409, nil)
	save["permissions"] = discussionCapabilities(0).wire()
	save["title"] = "Читатель"
	save["role_id"] = rid
	save["revision"] = 1
	f.request("POST", path, owner, save, 200, &response)
	if response.Roles[0].Revision != 2 || response.Roles[0].Assigned != 1 {
		t.Fatal("lost assignment")
	}
	f.request("POST", path, member, give, 403, nil)
	f.request("POST", path, owner, give, 409, nil)
	f.request("POST", path, owner, save, 409, nil)
	f.request("POST", detail, member, topic, 403, nil)
	f.request("POST", path, owner, map[string]any{"action": "permissions", "member": id, "permissions": discussionCapCreateTopics.wire()}, 200, nil)
	del["revision"] = 2
	f.request("POST", path, owner, del, 200, &response)
	if len(response.Roles) != 0 {
		t.Fatal("role still present")
	}
	f.request("POST", detail, member, topic, 201, nil)
	save["role_id"] = 0
	save["revision"] = 0
	f.request("POST", path, owner, save, 200, &response)
	give["role_id"] = response.Roles[0].ID
	f.request("POST", path, owner, give, 200, nil)
	f.request("POST", path, owner, map[string]any{"action": "ban", "member": id}, 200, nil)
	f.request("GET", path, owner, nil, 200, &response)
	if response.Roles[0].Assigned != 0 {
		t.Fatal("assignment survived ban")
	}
	f.request("GET", detail, member, nil, 404, nil)
}
