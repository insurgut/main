package main

import (
	"fmt"
	"testing"
)

func TestDiscussionSpaceInviteBroadcastAndTopics(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("spacealice", "")
	bob, _ := f.signup("spacebob", "")
	eve, _ := f.signup("spaceeve", "")
	var d discussionSpace
	create := map[string]any{"action": "create", "title": "Тестовый сервер"}
	f.request("POST", "/v1/spaces", alice, create, 201, &d)
	if !d.Owner || len(d.Invite) != 24 || d.ID < 1 {
		t.Fatalf("bad creator response: %+v", d)
	}
	path := fmt.Sprintf("/v1/spaces/%d", d.ID)

	f.request("GET", path, eve, nil, 404, nil)
	f.request("GET", path, "", nil, 401, nil)
	f.request("POST", path, eve, map[string]any{"action": "topic", "title": "Нет"}, 404, nil)
	f.request("POST", "/v1/spaces", eve, map[string]any{"action": "join", "invite": "bad"}, 404, nil)
	var hidden struct{ Spaces []discussionSpace }
	f.request("GET", "/v1/spaces", eve, nil, 200, &hidden)
	if len(hidden.Spaces) != 0 {
		t.Fatal("disclosed private server to outsider")
	}
	var joined discussionSpace
	join := map[string]any{"action": "join", "invite": d.Invite}
	f.request("POST", "/v1/spaces", bob, join, 200, &joined)
	f.request("POST", "/v1/spaces", bob, join, 200, nil)
	if joined.ID != d.ID || joined.Owner || joined.Invite != "" {
		t.Fatalf("leaked invite or wrong member: %+v", joined)
	}
	var feed struct {
		Space  discussionSpace
		Topics []discussionTopic
		Posts  []discussionPost
	}
	f.request("GET", path, bob, nil, 200, &feed)
	if feed.Space.Invite != "" || feed.Space.ID != d.ID {
		t.Fatalf("bad member detail: %+v", feed.Space)
	}
	var owners struct{ Space discussionSpace }
	f.request("GET", path, alice, nil, 200, &owners)
	if owners.Space.Invite != d.Invite {
		t.Fatal("owner invite did not round-trip under sealing")
	}

	publish := map[string]any{"action": "post", "body": "Объявление", "topic": 0, "nonce": "nonce-abcdefghij"}
	f.request("POST", path, bob, publish, 403, nil)
	var broadcast discussionPost
	f.request("POST", path, alice, publish, 201, &broadcast)
	var again discussionPost
	f.request("POST", path, alice, publish, 200, &again)
	if again.ID != broadcast.ID {
		t.Fatal("replay created duplicate broadcast")
	}
	publish["body"] = "Другая публикация"
	f.request("POST", path, alice, publish, 409, nil)
	f.request("GET", path, bob, nil, 200, &feed)
	if len(feed.Posts) != 1 || feed.Posts[0].Body != "Объявление" {
		t.Fatalf("malformed broadcast: %+v", feed.Posts)
	}

	var topic discussionTopic
	f.request("POST", path, bob, map[string]any{"action": "topic", "title": "Обсуждение"}, 201, &topic)
	question := map[string]any{"action": "post", "body": "Участник пишет", "topic": topic.ID, "nonce": "nonce-0123456789"}
	f.request("POST", path, bob, question, 201, nil)
	f.request("POST", path, eve, question, 404, nil)
	query := path + fmt.Sprintf("?topic=%d", topic.ID)
	f.request("GET", query, alice, nil, 200, &feed)
	if len(feed.Topics) != 1 || len(feed.Posts) != 1 || feed.Posts[0].Username != "spacebob" || feed.Posts[0].Body != "Участник пишет" {
		t.Fatal("topic did not expose correct authorized messages")
	}
	var other discussionSpace
	f.request("POST", "/v1/spaces", alice, create, 201, &other)
	foreign := fmt.Sprintf("/v1/spaces/%d", other.ID)
	f.request("GET", foreign+fmt.Sprintf("?topic=%d", topic.ID), alice, nil, 404, nil)
	f.request("POST", foreign, alice, question, 404, nil)
	if err := f.s.db.QueryRow("SELECT COUNT(*) FROM messages").Scan(new(int)); err != nil {
		t.Fatalf("existing DM schema inaccessible: %v", err)
	}
}
