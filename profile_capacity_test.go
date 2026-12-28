package main

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func legacyProfileDB(t *testing.T, root string) *sql.DB {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "k"), random(32), 0600); err != nil {
		t.Fatal(err)
	}
	database, err := sql.Open("sqlite", filepath.Join(root, "s"))
	if err != nil {
		t.Fatal(err)
	}
	database.SetMaxOpenConns(1)
	if _, err = database.Exec("PRAGMA foreign_keys=ON;" + strings.Replace(schema, currentProfileCheck, legacyProfileCheck, 1) + spaceSchema + publicProfileIDSchema); err != nil {
		database.Close()
		t.Fatal(err)
	}
	_, err = database.Exec(`
	INSERT INTO accounts(name,secret,last_step) VALUES('legacyalice',X'00',0),('legacybob',X'00',0);
	INSERT INTO profiles(id,owner,show_online) VALUES(100,'legacyalice',1),(999,'legacybob',0);
	INSERT INTO public_profile_ids(profile_id,public_id) VALUES(100,'AB12C'),(999,'XY99Z');
	INSERT INTO username_aliases(alias,profile_id,position,active) VALUES('legacyalias',100,0,1);
	INSERT INTO messages(seq,sender,recipient,client_id,body,attachment,created) VALUES(1,'legacyalice','legacybob','legacy-history',X'0123456789ABCDEF','',1800000000);
	INSERT INTO chat_reads(owner,peer,seq) VALUES(999,100,1);
	INSERT INTO discussion_spaces(id,owner,title,invite_hash,invite_sealed,created) VALUES(7,100,'Old community',X'01',X'02',1800000000);
	INSERT INTO discussion_members(space,member) VALUES(7,100),(7,999);
	INSERT INTO discussion_topics(id,space,title,writer,created) VALUES(9,7,'Old channel',100,1800000000);
	`)
	if err != nil {
		database.Close()
		t.Fatal(err)
	}
	return database
}

func TestProfileCapacityMigrationPreservesLegacyData(t *testing.T) {
	root := t.TempDir()
	legacy := legacyProfileDB(t, root)
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := openService(root, "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, s: s}
	f.tick.Store(time.Now().Unix())
	s.now = func() time.Time { return time.Unix(f.tick.Load(), 0) }
	defer s.close()

	alice := freshCallMediaSession(t, f, "legacyalice")
	var p profileInfo
	f.request("GET", "/v1/users/id/AB12C", alice, nil, 200, &p)
	if p.ID != 100 || p.PublicID != "AB12C" || p.Username != "legacyalice" {
		t.Fatalf("legacy identity changed: %+v", p)
	}
	f.request("GET", "/v1/users/id/999", alice, nil, 200, &p)
	if p.ID != 999 || p.PublicID != "XY99Z" {
		t.Fatalf("legacy peer identity changed: %+v", p)
	}
	var body []byte
	if err := s.db.QueryRow("SELECT body FROM messages WHERE seq=1").Scan(&body); err != nil || !bytes.Equal(body, []byte{1, 35, 69, 103, 137, 171, 205, 239}) {
		t.Fatalf("message changed: %x %v", body, err)
	}
	for _, query := range []string{
		"SELECT COUNT(*) FROM chat_reads WHERE owner=999 AND peer=100 AND seq=1",
		"SELECT COUNT(*) FROM discussion_members WHERE space=7 AND member=999",
		"SELECT COUNT(*) FROM discussion_topics WHERE id=9 AND writer=100",
		"SELECT COUNT(*) FROM username_aliases WHERE alias='legacyalias' AND profile_id=100",
	} {
		var n int
		if err := s.db.QueryRow(query).Scan(&n); err != nil || n != 1 {
			t.Fatalf("preservation check %q: %d %v", query, n, err)
		}
	}
	newToken, _ := f.signup("newcapacity", "")
	p = profileInfo{}
	f.request("GET", "/v1/me", newToken, nil, 200, &p)
	if p.ID != 1000 || p.PublicID == "" {
		t.Fatalf("could not register past 999: %+v", p)
	}
	f.request("GET", "/v1/users/id/1000", alice, nil, 200, &p)
	owner, err := s.publicMediaOwner(context.Background(), "id-"+p.PublicID)
	if err != nil || owner != "newcapacity" {
		t.Fatalf("public media address: %q %v", owner, err)
	}
	if _, err := s.db.Exec("INSERT INTO accounts(name,secret,last_step) VALUES('fiveinternal',X'00',0); INSERT INTO profiles(id,owner) VALUES(12345,'fiveinternal'); INSERT INTO public_profile_ids(profile_id,public_id) VALUES(12345,'Z9A8B')"); err != nil {
		t.Fatal(err)
	}
	f.request("GET", "/v1/users/id/12345", alice, nil, 200, &p)
	if p.ID != 12345 || p.PublicID != "Z9A8B" {
		t.Fatal("five-digit legacy key collided with external ID")
	}
	f.request("PUT", "/v1/me/blocks/Z9A8B", alice, nil, 204, nil)
	if err := migrateProfileCapacity(context.Background(), s.db); err != nil {
		t.Fatal(err)
	}
	var fk int
	if err := s.db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatal("foreign keys not re-enabled")
	}
	if _, err := s.db.Exec("INSERT INTO chat_reads(owner,peer,seq) VALUES(88888888,100,1)"); err == nil {
		t.Fatal("foreign key constraint no longer enforced")
	}
}

func TestProfileCapacityMigrationRollsBackOnForeignKeyViolation(t *testing.T) {
	root := t.TempDir()
	db := legacyProfileDB(t, root)
	defer db.Close()
	if _, err := db.Exec("PRAGMA foreign_keys=OFF; INSERT INTO chat_reads(owner,peer,seq) VALUES(101,100,1); PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	if err := migrateProfileCapacity(context.Background(), db); err == nil {
		t.Fatal("migration accepted legacy orphan")
	}
	var definition string
	if err := db.QueryRow("SELECT sql FROM sqlite_schema WHERE name='profiles'").Scan(&definition); err != nil || !strings.Contains(definition, legacyProfileCheck) {
		t.Fatalf("legacy table not rolled back: %s %v", definition, err)
	}
	var fk int
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatal("foreign keys disabled after rollback")
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM public_profile_ids").Scan(&n); err != nil || n != 2 {
		t.Fatal("existing profile IDs lost on rollback")
	}
	capacity, err := prepareProfileCapacity(context.Background(), db)
	if err != nil || capacity != 999 {
		t.Fatalf("known legacy schema should remain available after rollback: %d %v", capacity, err)
	}
}
