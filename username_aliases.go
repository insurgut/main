package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
)

const maximumPublicUsernames = 3

type publicUsernames struct {
	Username          string   `json:"username"`
	PrimaryUsername   string   `json:"primary_username"`
	Usernames         []string `json:"usernames"`
	InactiveUsernames []string `json:"inactive_usernames"`
}

type aliasQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

const displayUsernameSQL = `COALESCE((SELECT u.alias FROM username_aliases u JOIN profiles p ON p.id=u.profile_id WHERE p.owner=? AND u.position=0 AND u.active=1),?)`

func displayUsername(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, owner string) (string, error) {
	var name string
	err := q.QueryRowContext(ctx, "SELECT "+displayUsernameSQL, owner, owner).Scan(&name)
	return name, err
}

func loadPublicUsernames(ctx context.Context, q aliasQueryer, owner string) (publicUsernames, error) {
	out := publicUsernames{Username: owner, PrimaryUsername: owner, Usernames: []string{owner}, InactiveUsernames: []string{}}
	rows, err := q.QueryContext(ctx, `SELECT u.alias,u.position,u.active FROM username_aliases u JOIN profiles p ON p.id=u.profile_id WHERE p.owner=? ORDER BY u.position`, owner)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var slots [maximumPublicUsernames]string
	for rows.Next() {
		var name string
		var position int
		var active bool
		if err = rows.Scan(&name, &position, &active); err != nil {
			return out, err
		}
		if !active {
			out.InactiveUsernames = append(out.InactiveUsernames, name)
			continue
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
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT p.owner FROM username_aliases u JOIN profiles p ON p.id=u.profile_id WHERE u.alias=? AND u.active=1),?)`, name, name).Scan(&owner)
	return owner, err
}

// Existing aliases remain active when upgrading a database created before revocation.
func migrateUsernameAliasState(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var activeColumn int
	if err = tx.QueryRow(`SELECT count(*) FROM pragma_table_info('username_aliases') WHERE name='active'`).Scan(&activeColumn); err != nil {
		return err
	}
	if activeColumn == 0 {
		if _, err = tx.Exec(`ALTER TABLE username_aliases ADD COLUMN active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0,1))`); err != nil {
			return err
		}
	}
	return tx.Commit()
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
		Usernames        []string `json:"usernames"`
		PrimaryUsername  *string  `json:"primary_username"`
		ReplaceUsername  *string  `json:"replace_username"`
		Nickname         *string  `json:"nickname"`
		RevokeUsername   *string  `json:"revoke_username"`
		ActivateUsername *string  `json:"activate_username"`
		ReleaseUsername  *string  `json:"release_username"`
	}
	if !readJSON(w, r, 1024, &input) {
		return
	}
	mode, actionName := "", ""
	for _, action := range []struct {
		mode string
		name *string
	}{
		{"revoke", input.RevokeUsername}, {"activate", input.ActivateUsername}, {"release", input.ReleaseUsername},
	} {
		if action.name == nil {
			continue
		}
		if mode != "" || input.Usernames != nil || input.PrimaryUsername != nil || input.ReplaceUsername != nil || input.Nickname != nil {
			reject(w, 400, "invalid_username_mode")
			return
		}
		mode = action.mode
		actionName = normalizeASCIIUsername(*action.name)
		if !usernamePattern.MatchString(actionName) {
			reject(w, 400, "invalid_username")
			return
		}
		if actionName == sess.owner {
			reject(w, 400, "canonical_username_required")
			return
		}
	}
	var nickname string
	if input.Nickname != nil {
		var valid bool
		nickname, valid = normalizeProfileNickname(*input.Nickname)
		if !valid {
			reject(w, 400, "invalid_nickname")
			return
		}
	}
	var primary, replace string
	if input.ReplaceUsername != nil {
		replace = normalizeASCIIUsername(*input.ReplaceUsername)
		if input.PrimaryUsername == nil || !usernamePattern.MatchString(replace) || replace == sess.owner {
			reject(w, 400, "invalid_username_replacement")
			return
		}
	}
	if input.PrimaryUsername != nil {
		primary = normalizeASCIIUsername(*input.PrimaryUsername)
		if len(input.Usernames) != 0 || !usernamePattern.MatchString(primary) {
			reject(w, 400, "invalid_usernames")
			return
		}
	} else if mode == "" {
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
	inactive := current.InactiveUsernames
	if mode != "" {
		activeIndex := slices.Index(current.Usernames, actionName)
		inactiveIndex := slices.Index(current.InactiveUsernames, actionName)
		if activeIndex < 0 && inactiveIndex < 0 {
			reject(w, 404, "username_unavailable")
			return
		}
		input.Usernames = slices.Clone(current.Usernames)
		inactive = slices.Clone(inactive)
		switch mode {
		case "revoke":
			if activeIndex < 0 {
				reject(w, 400, "invalid_username_state")
				return
			}
			input.Usernames = slices.Delete(input.Usernames, activeIndex, activeIndex+1)
			inactive = append(inactive, actionName)
		case "activate":
			if inactiveIndex < 0 {
				reject(w, 400, "invalid_username_state")
				return
			}
			inactive = slices.Delete(inactive, inactiveIndex, inactiveIndex+1)
			input.Usernames = append(input.Usernames, actionName)
		case "release":
			if inactiveIndex < 0 {
				reject(w, 400, "invalid_username_state")
				return
			}
			inactive = slices.Delete(inactive, inactiveIndex, inactiveIndex+1)
		}
	}
	previous := current.PrimaryUsername
	if input.PrimaryUsername != nil {
		if slices.Contains(inactive, primary) {
			reject(w, 409, "username_inactive")
			return
		}

		exists, replacementExists := false, false
		for _, username := range current.Usernames {
			exists = exists || primary == username
			replacementExists = replacementExists || replace == username
		}
		if !exists {
			var taken bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE name=?)
         OR EXISTS(SELECT 1 FROM username_aliases WHERE alias=?)`, primary, primary).Scan(&taken)
			if err != nil {
				internal(w, err)
				return
			}
			if taken {
				reject(w, 409, "username_unavailable")
				return
			}
		}
		if replace != "" && (!replacementExists || exists || replace == primary) {
			reject(w, 409, "username_list_changed")
			return
		}
		next := []string{primary}
		for i, username := range current.Usernames {
			if username == primary || username == replace ||
				(replace == "" && !exists && i == 0 && username != sess.owner) {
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
	if mode == "" {
		for _, name := range input.Usernames {
			if slices.Contains(inactive, name) {
				reject(w, 409, "username_inactive")
				return
			}
		}
	}
	if len(input.Usernames)+len(inactive) > maximumPublicUsernames {
		reject(w, 409, "username_slots_full")
		return
	}
	if current.PrimaryUsername == input.Usernames[0] &&
		len(current.Usernames) == len(input.Usernames) {
		same := true
		for i, username := range current.Usernames {
			same = same && username == input.Usernames[i]
		}
		if same && input.Nickname == nil && mode == "" {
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
	all := append(slices.Clone(input.Usernames), inactive...)
	for i, name := range all {
		if name == sess.owner {
			continue
		}
		// Existing names, including legacy collisions, are never stripped or blocked
		// from reordering, revocation/restoration, or unrelated profile edits.
		if !slices.Contains(current.Usernames, name) && !slices.Contains(current.InactiveUsernames, name) &&
			!allowCityClaim(w, ctx, tx, name, sess.owner) {
			return
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO username_aliases(alias,profile_id,position,active)
     SELECT ?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM accounts WHERE name=?)
       ON CONFLICT(alias) DO NOTHING`, name, profileID, i, i < len(input.Usernames), name)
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
	if input.Nickname != nil {
		if _, err = tx.ExecContext(ctx, `INSERT INTO profile_details(owner,nickname) VALUES(?,?)
        ON CONFLICT(owner) DO UPDATE SET nickname=excluded.nickname`, sess.owner, nickname); err != nil {
			internal(w, err)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	write(w, 200, publicUsernames{Username: sess.owner, PrimaryUsername: input.Usernames[0], Usernames: input.Usernames, InactiveUsernames: inactive})
}
