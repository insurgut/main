package main

import (
	"net/http"
	"testing"
)

func TestProfilePrivacyAndLastSeen(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("alice", "")
	bob, _ := f.signup("bob", "")
	stranger, _ := f.signup("stranger", "")
	req := f.request
	oldTime := f.tick.Load()
	req("POST", "/v1/me/presence", alice, nil, 204, nil)
	var stored int
	if err := f.s.db.QueryRow("SELECT COUNT(*) FROM profile_status WHERE owner='alice' AND last_active>0").Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("opt-out heartbeat persisted last seen: %d %v", stored, err)
	}
	req("PUT", "/v1/me/privacy", alice, map[string]any{"presence": "messaged", "avatar": "nobody", "background": "messaged", "status": "nobody", "bio": "messaged", "about": "hello"}, 200, nil)
	req("PUT", "/v1/me/status", alice, map[string]string{"mode": "emoji", "emoji": "⭐"}, 200, nil)
	if _, err := f.s.db.Exec("INSERT INTO profile_details(owner,avatar) VALUES('alice',x'0102'); INSERT INTO profile_appearance(owner,background) VALUES('alice',x'0304')"); err != nil {
		t.Fatal(err)
	}
	req("POST", "/v1/me/presence", alice, nil, 204, nil)
	req("POST", "/v1/messages", stranger, outgoingMessage{Recipient: "alice", ClientID: "visitor-message-0001", Ciphertext: random(32)}, 201, nil)
	var profile map[string]any
	req("GET", "/v1/users/alice", stranger, nil, 200, &profile)
	if profile["online"] != nil || profile["last_seen"] != nil || profile["about"] != nil || profile["status_emoji"] != nil || profile["avatar_url"] != nil || profile["background_url"] != nil || profile["privacy"] != nil {
		t.Fatalf("non-approved viewer received private profile data: %v", profile)
	}
	req("GET", "/v1/avatars/alice", "", nil, 404, nil)
	req("GET", "/v1/avatars/alice", bob, nil, 404, nil)
	req("GET", "/v1/avatars/alice", alice, nil, 200, nil)
	req("GET", "/v1/profile-backgrounds/alice", bob, nil, 404, nil)
	req("POST", "/v1/messages", alice, outgoingMessage{Recipient: "bob", ClientID: "approved-message-0001", Ciphertext: random(32)}, 201, nil)
	req("GET", "/v1/profile-backgrounds/alice", bob, nil, 200, nil)
	req("GET", "/v1/profile-backgrounds/alice", stranger, nil, 404, nil)
	profile = nil
	req("GET", "/v1/users/alice", bob, nil, 200, &profile)
	if profile["online"] != true || profile["last_seen"] != float64(oldTime) || profile["about"] != "hello" || profile["status_emoji"] != nil {
		t.Fatalf("wrong approved viewer visibility: %v", profile)
	}
	f.tick.Add(presenceLifetime + 1)
	profile = nil
	req("GET", "/v1/users/alice", bob, nil, 200, &profile)
	if profile["online"] != false || profile["last_seen"] != float64(oldTime) {
		t.Fatalf("last seen lost after presence lease: %v", profile)
	}
	req("PUT", "/v1/me/privacy", alice, map[string]string{"presence": "nobody"}, 200, nil)
	profile = nil
	req("GET", "/v1/users/alice", bob, nil, 200, &profile)
	if profile["online"] != nil || profile["last_seen"] != nil {
		t.Fatalf("opt-out leaked activity: %v", profile)
	}
	if err := f.s.db.QueryRow("SELECT last_active FROM profile_status WHERE owner='alice'").Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("old activity not cleared: %d %v", stored, err)
	}
	req("GET", "/v1/me/privacy", "", nil, http.StatusUnauthorized, nil)
	req("GET", "/v1/me/privacy", alice, nil, 200, nil)
	req("PUT", "/v1/me/privacy", alice, map[string]string{"avatar": "bad"}, 400, nil)
}

func TestPrivacyMigrationClearsOnlyLegacyActivity(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("alice", "")
	f.request("PUT", "/v1/me/privacy", alice, map[string]bool{"show_online": true}, 200, nil)
	f.request("POST", "/v1/me/presence", alice, nil, 204, nil)
	if _, err := f.s.db.Exec("DELETE FROM service_migrations WHERE id='opt-in-last-seen-v1'"); err != nil {
		t.Fatal(err)
	}
	if err := migrateProfilePrivacy(t.Context(), f.s.db); err != nil {
		t.Fatal(err)
	}
	var last int64
	read := func() int64 {
		if err := f.s.db.QueryRow("SELECT last_active FROM profile_status WHERE owner='alice'").Scan(&last); err != nil {
			t.Fatal(err)
		}
		return last
	}
	if read() != 0 {
		t.Fatal("legacy last seen exposed")
	}
	f.request("POST", "/v1/me/presence", alice, nil, 204, nil)
	if err := migrateProfilePrivacy(t.Context(), f.s.db); err != nil {
		t.Fatal(err)
	}
	if read() != f.tick.Load() {
		t.Fatal("consented activity lost on restart")
	}
}

func TestNewChatPrivacyChecksDirectAndBatchSends(t *testing.T) {
	f := newChatActionFixture(t)
	alice, _ := f.signup("alice", "")
	bob, _ := f.signup("bob", "")
	stranger, _ := f.signup("stranger", "")
	req := f.request
	msg := func(recipient, id string) outgoingMessage {
		return outgoingMessage{Recipient: recipient, ClientID: id, Ciphertext: random(32)}
	}
	oneSided := msg("alice", "stranger-before-0001")
	req("POST", "/v1/messages", stranger, oneSided, 201, nil)
	req("POST", "/v1/messages", alice, msg("bob", "alice-to-bob-00001"), 201, nil)
	var state struct { Privacy profilePrivacy `json:"privacy"` }
	req("GET", "/v1/me/privacy", alice, nil, 200, &state)
	if !state.Privacy.AllowNewChats { t.Fatal("existing accounts must retain open defaults") }
	req("PUT", "/v1/me/privacy", alice, map[string]bool{"allow_new_chats": false}, 200, &state)
	if state.Privacy.AllowNewChats { t.Fatal("setting was not persisted") }
	var problem map[string]string
	req("POST", "/v1/messages", stranger, msg("alice", "stranger-after-00001"), 403, &problem)
	if problem["error"] != "new_chat_privacy" { t.Fatalf("wrong rejection: %v", problem) }
	item := msg("alice", "stranger-album-00001")
	item.Attachment = "kLdyhxah4QbK2HtP2O6GFQ"
	req("POST", "/v1/messages/batch", stranger, map[string][]outgoingMessage{"items": {item}}, 403, nil)
	req("POST", "/v1/messages", stranger, oneSided, 200, nil)
	req("POST", "/v1/messages", bob, msg("alice", "bob-previously-0001"), 201, nil)
	req("PUT", "/v1/me/privacy", alice, map[string]bool{"allow_new_chats": true}, 200, nil)
	req("POST", "/v1/messages", stranger, msg("alice", "stranger-restored-01"), 201, nil)
}
