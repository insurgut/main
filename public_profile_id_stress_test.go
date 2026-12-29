package main

import (
	"context"
	"database/sql"
	"testing"
)

func isolatedPublicIDDatabase(t *testing.T, count int) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil { t.Fatal(err) }
	db.SetMaxOpenConns(1)
	t.Cleanup(func(){ _ = db.Close() })
	if _, err = db.Exec("PRAGMA foreign_keys=ON; CREATE TABLE profiles(id INTEGER PRIMARY KEY);" + publicProfileIDSchema); err != nil { t.Fatal(err) }
	tx, err := db.Begin()
	if err != nil { t.Fatal(err) }
	defer tx.Rollback()
	stmt, err := tx.Prepare("INSERT INTO profiles(id) VALUES(?)")
	if err != nil { t.Fatal(err) }
	for i := 0; i < count; i++ {
		if _, err := stmt.Exec(int64(i+100)); err != nil { t.Fatal(err) }
	}
	if err := stmt.Close(); err != nil { t.Fatal(err) }
	if err := tx.Commit(); err != nil { t.Fatal(err) }
	return db
}

func TestPublicProfileIDOnlyAcceptsFiveASCIICharacters(t *testing.T) {
	for _, raw := range []string{"ſ12A", "ı12A", "K1A", "A1B2é", "ABCDE", "12345", "A1-BC", "A1B2", "A1B2CC", " A1B2"} {
		if got, ok := normalizePublicProfileID(raw); ok { t.Fatalf("accepted invalid address %q as %q", raw, got) }
	}
	if got, ok := normalizePublicProfileID("a1b2c"); !ok || got != "A1B2C" { t.Fatalf("valid ASCII address: %q %v",got,ok) }
	f := newChatActionFixture(t)
	token, _ := f.signup("asciiidtest", "")
	f.request("GET", "/v1/users/id/%C5%BF12A", token, nil, 400, nil)
}

func TestPublicProfileIDDeterministicCollisionAndStableAssignment(t *testing.T) {
	db := isolatedPublicIDDatabase(t, 2)
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil { t.Fatal(err) }
	defer tx.Rollback()
	if _, err := tx.Exec("INSERT INTO public_profile_ids(profile_id,public_id) VALUES(100,'A1B2C')"); err != nil { t.Fatal(err) }
	attempts := 0
	id, err := assignPublicProfileIDWith(context.Background(), tx, 101, func() (string,error) {
		attempts++
		if attempts == 1 { return "A1B2C",nil }
		return "Z9Y8X",nil
	})
	if err != nil || id != "Z9Y8X" || attempts != 2 { t.Fatalf("collision retry: %q %d %v",id,attempts,err) }
	again, err := assignPublicProfileIDWith(context.Background(),tx,101,func()(string,error){ t.Fatal("stable ID regenerated"); return "",nil })
	if err != nil || again != id { t.Fatalf("stable assignment: %q %v",again,err) }
	if err := tx.Commit(); err != nil { t.Fatal(err) }
}

func TestPublicProfileIDMigrationTwentyThousandSyntheticProfiles(t *testing.T) {
	const count = 20000
	db := isolatedPublicIDDatabase(t,count)
	if _,err := db.Exec("INSERT INTO public_profile_ids(profile_id,public_id) VALUES(100,'A1B2C')");err != nil { t.Fatal(err) }
	ctx := context.Background()
	if err := migratePublicProfileIDs(ctx,db);err != nil { t.Fatal(err) }
	read := func() map[int64]string {
		rows,err:=db.Query("SELECT profile_id,public_id FROM public_profile_ids ORDER BY profile_id")
		if err != nil { t.Fatal(err) }
		defer rows.Close()
		all:=make(map[int64]string,count)
		unique:=make(map[string]bool,count)
		for rows.Next(){
			var id int64;var code string
			if err:=rows.Scan(&id,&code);err!=nil {t.Fatal(err)}
			if normalized,ok:=normalizePublicProfileID(code); !ok||normalized!=code||unique[code] {t.Fatalf("invalid or duplicate code %q",code)}
			all[id]=code;unique[code]=true
		}
		if err:=rows.Err();err!=nil {t.Fatal(err)}
		if len(all)!=count||all[100]!="A1B2C" {t.Fatalf("migration count=%d first=%s",len(all),all[100])}
		return all
	}
	before:=read()
	if err:=migratePublicProfileIDs(ctx,db);err!=nil {t.Fatal(err)}
	after:=read()
	for id,code:=range before { if after[id]!=code {t.Fatalf("profile %d changed address",id)} }
}
