package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"math/big"
	"net/http"
	"strings"
)

const publicProfileIDSchema = `
CREATE TABLE IF NOT EXISTS public_profile_ids (
 profile_id INTEGER PRIMARY KEY REFERENCES profiles(id) ON DELETE CASCADE,
 public_id TEXT NOT NULL UNIQUE CHECK(length(public_id)=5 AND public_id NOT GLOB '*[^A-Z0-9]*')
);
`

const publicIDAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func normalizePublicProfileID(raw string) (string, bool) {
	if len(raw) != 5 {
		return "", false
	}
	id := []byte(raw)
	letter, digit := false, false
	for i, ch := range id {
		switch {
		case ch >= 'a' && ch <= 'z':
			id[i] = ch - ('a' - 'A')
			letter = true
		case ch >= 'A' && ch <= 'Z':
			letter = true
		case ch >= '0' && ch <= '9':
			digit = true
		default:
			return "", false
		}
	}
	return string(id), letter && digit
}

func randomPublicProfileID() (string, error) {
	out := make([]byte, 5)
	for {
		letter, digit := false, false
		for i := range out {
			n, err := rand.Int(rand.Reader, big.NewInt(int64(len(publicIDAlphabet))))
			if err != nil {
				return "", err
			}
			out[i] = publicIDAlphabet[n.Int64()]
			letter = letter || out[i] >= 'A'
			digit = digit || out[i] <= '9'
		}
		if letter && digit {
			return string(out), nil
		}
	}
}

func assignPublicProfileID(ctx context.Context, tx *sql.Tx, profileID int64) (string, error) {
	return assignPublicProfileIDWith(ctx, tx, profileID, randomPublicProfileID)
}

func assignPublicProfileIDWith(ctx context.Context, tx *sql.Tx, profileID int64, generate func() (string, error)) (string, error) {
	var existing string
	err := tx.QueryRowContext(ctx, "SELECT public_id FROM public_profile_ids WHERE profile_id=?", profileID).Scan(&existing)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	for i := 0; i < 128; i++ {
		id, err := generate()
		if err != nil {
			return "", err
		}
		if normalized, ok := normalizePublicProfileID(id); !ok || normalized != id {
			return "", errors.New("invalid generated public profile ID")
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO public_profile_ids(profile_id,public_id) VALUES(?,?) ON CONFLICT(public_id) DO NOTHING", profileID, id)
		if err != nil {
			return "", err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return "", err
		}
		if n == 1 {
			return id, nil
		}
	}
	return "", errors.New("public profile ID allocation exhausted")
}

func migratePublicProfileIDs(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT id FROM profiles WHERE NOT EXISTS(SELECT 1 FROM public_profile_ids WHERE profile_id=profiles.id)")
	if err != nil {
		return err
	}
	var missing []int64
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		missing = append(missing, n)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, n := range missing {
		if _, err := assignPublicProfileID(ctx, tx, n); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *service) ownerByPublicProfileID(ctx context.Context, raw string) (string, error) {
	id, ok := normalizePublicProfileID(raw)
	if !ok {
		return "", errInvalidPublicProfileID
	}
	var owner string
	err := s.db.QueryRowContext(ctx, "SELECT p.owner FROM profiles p JOIN public_profile_ids ids ON ids.profile_id=p.id WHERE ids.public_id=?", id).Scan(&owner)
	return owner, err
}

var errInvalidPublicProfileID = errors.New("invalid public profile ID")

func (s *service) resolveMessageRecipient(w http.ResponseWriter, ctx context.Context, in *outgoingMessage) bool {
	if in.RecipientID == "" {
		return true
	}
	resolved, err := s.ownerByPublicProfileID(ctx, in.RecipientID)
	switch {
	case errors.Is(err, errInvalidPublicProfileID):
		reject(w, 400, "invalid_recipient")
	case errors.Is(err, sql.ErrNoRows):
		reject(w, 404, "recipient_unavailable")
	case err != nil:
		internal(w, err)
	case in.Recipient != "" && resolved != in.Recipient:
		reject(w, 400, "invalid_recipient")
	default:
		in.Recipient = resolved
		return true
	}
	return false
}

func (s *service) resolvePeerAddress(w http.ResponseWriter, r *http.Request, raw, invalid, unavailable string) (string, bool) {
	if value, ok := strings.CutPrefix(raw, "id-"); ok {
		owner, err := s.ownerByPublicProfileID(r.Context(), value)
		switch {
		case errors.Is(err, errInvalidPublicProfileID):
			reject(w, 400, invalid)
		case errors.Is(err, sql.ErrNoRows):
			reject(w, 404, unavailable)
		case err != nil:
			internal(w, err)
		default:
			return owner, true
		}
		return "", false
	}
	if !usernamePattern.MatchString(raw) {
		reject(w, 400, invalid)
		return "", false
	}
	return raw, true
}
