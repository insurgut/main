package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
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

// The canonical account name still occupies a reserved slot, even when it
// stops being public. The two arguments remain the owner and legacy fallback.
const displayUsernameSQL = `COALESCE((SELECT COALESCE(
  (SELECT u.alias FROM username_aliases u WHERE u.profile_id=p.id AND u.active=1
     AND (u.position=0 OR hidden.profile_id IS NOT NULL) ORDER BY u.position LIMIT 1),
  CASE WHEN hidden.profile_id IS NULL THEN p.owner ELSE '' END)
  FROM profiles p LEFT JOIN hidden_canonical_usernames hidden ON hidden.profile_id=p.id WHERE p.owner=?),?)`

func displayUsername(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, owner string) (string, error) {
	var name string
	err := q.QueryRowContext(ctx, "SELECT "+displayUsernameSQL, owner, owner).Scan(&name)
	return name, err
}

func loadPublicUsernames(ctx context.Context, q aliasQueryer, owner string) (publicUsernames, error) {
	out := publicUsernames{Username: owner, Usernames: []string{}, InactiveUsernames: []string{}}
	rows, err := q.QueryContext(ctx, `SELECT u.alias,u.position,u.active FROM username_aliases u JOIN profiles p ON p.id=u.profile_id WHERE p.owner=?
 UNION ALL
 SELECT p.owner,-1,NOT EXISTS(SELECT 1 FROM hidden_canonical_usernames h WHERE h.profile_id=p.id) FROM profiles p WHERE p.owner=?
 ORDER BY 2`, owner, owner)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var slots [maximumPublicUsernames]string
	canonicalVisible := true
	for rows.Next() {
		var name string
		var position int
		var active bool
		if err = rows.Scan(&name, &position, &active); err != nil {
			return out, err
		}
		if position == -1 {
			canonicalVisible = active
			continue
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
	if canonicalVisible {
		for i, name := range slots {
			if name == "" {
				slots[i] = owner
				break
			}
		}
	} else {
		out.InactiveUsernames = append(out.InactiveUsernames, owner)
	}
	for _, name := range slots {
		if name != "" {
			out.Usernames = append(out.Usernames, name)
		}
	}
	if len(out.Usernames) != 0 {
		out.PrimaryUsername = out.Usernames[0]
	}
	return out, nil
}

// Media lookups share the public username rules. An explicit id- prefix keeps
// numeric usernames backward compatible and ID links independent of aliases.
func (s *service) publicMediaOwner(ctx context.Context, target string) (string, error) {
	var owner string
	if raw, ok := strings.CutPrefix(target, "id-"); ok {
		if publicID, ok := normalizePublicProfileID(raw); ok {
			return s.ownerByPublicProfileID(ctx, publicID)
		}
		id, ok := parseInternalProfileID(raw)
		if !ok {
			return "", sql.ErrNoRows
		}
		err := s.db.QueryRowContext(ctx, `SELECT owner FROM profiles WHERE id=?`, id).Scan(&owner)
		return owner, err
	}
	if !usernamePattern.MatchString(target) {
		return "", sql.ErrNoRows
	}
	err := s.db.QueryRowContext(ctx, `SELECT p.owner FROM profiles p
  WHERE p.owner=COALESCE((SELECT pa.owner FROM username_aliases u JOIN profiles pa ON pa.id=u.profile_id WHERE u.alias=? AND u.active=1),?)
    AND (p.owner<>? OR NOT EXISTS(SELECT 1 FROM hidden_canonical_usernames h WHERE h.profile_id=p.id))`, target, target, target).Scan(&owner)
	return owner, err
}

func (s *service) ownMediaIdentifier(ctx context.Context, owner string) (string, error) {
	var id int
	var hidden bool
	err := s.db.QueryRowContext(ctx, `SELECT p.id,EXISTS(SELECT 1 FROM hidden_canonical_usernames h WHERE h.profile_id=p.id) FROM profiles p WHERE p.owner=?`, owner).Scan(&id, &hidden)
	if hidden {
		return "id-" + strconv.Itoa(id), err
	}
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
		if mode == "release" && actionName == sess.owner {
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
		if input.Usernames == nil || len(input.Usernames) > maximumPublicUsernames {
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
	if mode == "" && input.PrimaryUsername == nil && !slices.Contains(inactive, sess.owner) && !slices.Contains(input.Usernames, sess.owner) {
		reject(w, 400, "canonical_username_required")
		return
	}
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
				write(w, 200, current)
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
	if mode == "" && input.Nickname == nil && slices.Equal(current.Usernames, input.Usernames) {
		write(w, 200, current)
		return
	}
	nextPrimary := ""
	if len(input.Usernames) > 0 {
		nextPrimary = input.Usernames[0]
	}
	nextHidden := slices.Contains(inactive, sess.owner)
	if nextHidden {
		_, err = tx.ExecContext(ctx, `INSERT INTO hidden_canonical_usernames(profile_id) VALUES(?) ON CONFLICT DO NOTHING`, profileID)
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM hidden_canonical_usernames WHERE profile_id=?`, profileID)
	}
	if err != nil {
		internal(w, err)
		return
	}
	if err = clearInactivePaletteSource(ctx, tx, sess.owner, input.Usernames, previous != nextPrimary); err != nil {
		internal(w, err)
		return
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
	write(w, 200, publicUsernames{Username: sess.owner, PrimaryUsername: nextPrimary, Usernames: append([]string{}, input.Usernames...), InactiveUsernames: append([]string{}, inactive...)})
}
