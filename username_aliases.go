package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
)

const maximumPublicUsernames = 3

type publicUsernames struct {
	Username        string   `json:"username"`
	PrimaryUsername string   `json:"primary_username"`
	Usernames       []string `json:"usernames"`
}

type aliasQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

const displayUsernameSQL = `COALESCE((SELECT u.alias FROM username_aliases u JOIN profiles p ON p.id=u.profile_id WHERE p.owner=? AND u.position=0),?)`

func displayUsername(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, owner string) (string, error) {
	var name string
	err := q.QueryRowContext(ctx, "SELECT "+displayUsernameSQL, owner, owner).Scan(&name)
	return name, err
}

func loadPublicUsernames(ctx context.Context, q aliasQueryer, owner string) (publicUsernames, error) {
	out := publicUsernames{Username: owner, PrimaryUsername: owner, Usernames: []string{owner}}
	rows, err := q.QueryContext(ctx, `SELECT u.alias,u.position FROM username_aliases u JOIN profiles p ON p.id=u.profile_id WHERE p.owner=? ORDER BY u.position`, owner)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var slots [maximumPublicUsernames]string
	for rows.Next() {
		var name string
		var position int
		if err = rows.Scan(&name, &position); err != nil {
			return out, err
		}
		if position < 0 || position >= len(slots) || slots[position] != "" {
			return out, errors.New("invalid alias position")
		}
		slots[position] = name
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	for i, s := range slots {
		if s == "" {
			slots[i] = owner
			break
		}
	}
	out.Usernames = make([]string, 0, maximumPublicUsernames)
	for _, s := range slots {
		if s != "" {
			out.Usernames = append(out.Usernames, s)
		}
	}
	out.PrimaryUsername = out.Usernames[0]
	return out, nil
}

func (s *service) canonicalPublicUsername(ctx context.Context, name string) (string, error) {
	var owner string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT p.owner FROM username_aliases u JOIN profiles p ON p.id=u.profile_id WHERE u.alias=?),?)`, name, name).Scan(&owner)
	return owner, err
}

func (s *service) getPublicUsernames(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	if !s.limit(w, r, "public-usernames-read:"+owner, 120, 60) {
		return
	}
	out, err := loadPublicUsernames(r.Context(), s.db, owner)
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, out)
}

func (s *service) setPublicUsernames(w http.ResponseWriter, r *http.Request) {
	sess := active(r)
	if !s.limit(w, r, "public-usernames-write:"+sess.owner, 30, 3600) {
		return
	}
	var input struct {
		Usernames       []string `json:"usernames"`
		PrimaryUsername *string  `json:"primary_username"`
	}
	if !readJSON(w, r, 1024, &input) {
		return
	}
	var primary string
	if input.PrimaryUsername != nil {
		primary = normalizeASCIIUsername(*input.PrimaryUsername)
		if len(input.Usernames) != 0 || !usernamePattern.MatchString(primary) {
			reject(w, 400, "invalid_usernames")
			return
		}
	} else {
		if len(input.Usernames) < 1 || len(input.Usernames) > maximumPublicUsernames {
			reject(w, 400, "invalid_usernames")
			return
		}
		seen := map[string]bool{}
		for i, raw := range input.Usernames {
			name := normalizeASCIIUsername(raw)
			if !usernamePattern.MatchString(name) || seen[name] {
				reject(w, 400, "invalid_usernames")
				return
			}
			seen[name] = true
			input.Usernames[i] = name
		}
		if !seen[sess.owner] {
			reject(w, 400, "canonical_username_required")
			return
		}
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	var profileID int
	err = tx.QueryRowContext(ctx, `SELECT p.id FROM profiles p JOIN sessions s ON s.owner=p.owner WHERE p.owner=? AND s.token=? AND s.expires>?`, sess.owner, sess.token, s.stamp()).Scan(&profileID)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 409, "username_changed")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	current, err := loadPublicUsernames(ctx, tx, sess.owner)
	if err != nil {
		internal(w, err)
		return
	}
	previous := current.PrimaryUsername
	if input.PrimaryUsername != nil {
		exists := false
		for _, username := range current.Usernames {
			exists = exists || primary == username
		}
		next := []string{primary}
		for i, username := range current.Usernames {
			if username == primary || (!exists && i == 0 && username != sess.owner) {
				continue
			}
			next = append(next, username)
		}
		if len(next) > maximumPublicUsernames {
			reject(w, 409, "username_slots_full")
			return
		}
		input.Usernames = next
	}
	if current.PrimaryUsername == input.Usernames[0] &&
		len(current.Usernames) == len(input.Usernames) {
		same := true
		for i, username := range current.Usernames {
			same = same && username == input.Usernames[i]
		}
		if same {
			write(w, 200, current)
			return
		}
	}
	if previous != input.Usernames[0] {
		if _, err = tx.ExecContext(ctx, `DELETE FROM profile_palette WHERE owner=?`, sess.owner); err != nil {
			internal(w, err)
			return
		}
	}
	// Clear only this owner's old public aliases inside the transaction; on any
	// unavailable name the transaction is rolled back and the old list stays.
	if _, err = tx.ExecContext(ctx, `DELETE FROM username_aliases WHERE profile_id=?`, profileID); err != nil {
		internal(w, err)
		return
	}
	for i, name := range input.Usernames {
		if name == sess.owner {
			continue
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO username_aliases(alias,profile_id,position)
     SELECT ?,?,? WHERE NOT EXISTS(SELECT 1 FROM accounts WHERE name=?)
       ON CONFLICT(alias) DO NOTHING`, name, profileID, i, name)
		if err != nil {
			internal(w, err)
			return
		}
		changed, err := res.RowsAffected()
		if err != nil {
			internal(w, err)
			return
		}
		if changed != 1 {
			reject(w, 409, "username_unavailable")
			return
		}
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	write(w, 200, publicUsernames{Username: sess.owner, PrimaryUsername: input.Usernames[0], Usernames: input.Usernames})
}
