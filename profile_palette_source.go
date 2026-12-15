package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

const paletteSourceSchema = `
CREATE TABLE IF NOT EXISTS profile_palette_source (
 owner TEXT PRIMARY KEY REFERENCES profile_palette(owner) ON DELETE CASCADE,
 source TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS profile_palette_source_options (
 owner TEXT NOT NULL REFERENCES accounts(name) ON DELETE CASCADE ON UPDATE CASCADE,
 source TEXT NOT NULL,
 options TEXT NOT NULL,
 expires INTEGER NOT NULL,
 PRIMARY KEY(owner,source)
);`

type paletteDB interface {
	aliasQueryer
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type paletteSelection struct {
	primary string
	source  string
	saved   string
}

var errInactivePaletteSource = errors.New("inactive palette source")
var errPaletteSession = errors.New("palette session changed")

func savedPaletteSource(ctx context.Context, db paletteDB, owner string) (string, error) {
	var source string
	err := db.QueryRowContext(ctx, "SELECT source FROM profile_palette_source WHERE owner=?", owner).Scan(&source)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return source, err
}

func selectPaletteSource(ctx context.Context, db paletteDB, owner, requested string) (paletteSelection, error) {
	var out paletteSelection
	aliases, err := loadPublicUsernames(ctx, db, owner)
	if err != nil {
		return out, err
	}
	out.primary = aliases.PrimaryUsername
	saved, err := savedPaletteSource(ctx, db, owner)
	if err != nil {
		return out, err
	}
	if saved != "" && slices.Contains(aliases.Usernames, saved) {
		out.saved = saved
	}
	switch {
	case requested != "":
		if !slices.Contains(aliases.Usernames, requested) {
			return out, errInactivePaletteSource
		}
		out.source = requested
	case out.saved != "":
		out.source = out.saved
	default:
		out.source = out.primary
	}
	return out, nil
}

// Authorize the same source again inside the write transaction, after any
// external lookup. This protects revoke/promotion races and old sessions.
func activePaletteSession(ctx context.Context, db paletteDB, sess session, now int64) error {
	var active bool
	err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sessions WHERE token=? AND owner=? AND expires>?)", sess.token, sess.owner, now).Scan(&active)
	if err != nil {
		return err
	}
	if !active {
		return errPaletteSession
	}
	return nil
}

// Alias mutations invoke this in the same commit, after determining the new
// public state. An explicitly chosen, still-active style survives promotion.
func clearInactivePaletteSource(ctx context.Context, tx *sql.Tx, owner string, active []string, primaryChanged bool) error {
	saved, err := savedPaletteSource(ctx, tx, owner)
	if err != nil {
		return err
	}
	if len(active) == 0 || saved != "" && !slices.Contains(active, saved) ||
		saved == "" && primaryChanged {
		if _, err = tx.ExecContext(ctx, "DELETE FROM profile_palette WHERE owner=?", owner); err != nil {
			return err
		}
	} else if primaryChanged {
		// The legacy, per-owner catalog response was keyed to the old primary.
		if _, err = tx.ExecContext(ctx, "UPDATE profile_palette SET options='{}',expires=0,portrait_url='' WHERE owner=?", owner); err != nil {
			return err
		}
	}
	query := "DELETE FROM profile_palette_source_options WHERE owner=?"
	args := []any{owner}
	if len(active) > 0 {
		query += " AND source NOT IN (" + strings.TrimSuffix(strings.Repeat("?,", len(active)), ",") + ")"
		for _, source := range active {
			args = append(args, source)
		}
	}
	_, err = tx.ExecContext(ctx, query, args...)
	return err
}

func paletteProfileFields(ctx context.Context, db paletteDB, owner string, aliases publicUsernames) (*profileAppearanceHint, []profileAppearanceHint, string, error) {
	choices := make([]profileAppearanceHint, 0, len(aliases.Usernames))
	saved, err := savedPaletteSource(ctx, db, owner)
	if err != nil {
		return nil, nil, "", err
	}
	if !slices.Contains(aliases.Usernames, saved) {
		saved = ""
	}
	selected := saved
	if selected == "" {
		selected = aliases.PrimaryUsername
	}
	var hint *profileAppearanceHint
	for _, source := range aliases.Usernames {
		known := fastProfileAppearance(source)
		if known == nil {
			choices = append(choices, profileAppearanceHint{Username: source})
		} else {
			choices = append(choices, *known)
			if source == selected {
				hint = known
			}
		}
	}
	return hint, choices, saved, nil
}

func readSourceOptions(ctx context.Context, db paletteDB, owner string, choice paletteSelection) (appearanceOptions, int64, error) {
	if choice.source == "" {
		return appearanceOptions{}, 0, nil
	}
	if picked := fastProfileAppearance(choice.source); picked != nil {
		return picked.appearanceOptions, 0, nil
	}
	var raw string
	var expires int64
	err := db.QueryRowContext(ctx, "SELECT options,expires FROM profile_palette_source_options WHERE owner=? AND source=?", owner, choice.source).Scan(&raw, &expires)
	if errors.Is(err, sql.ErrNoRows) && choice.source == choice.primary {
		err = db.QueryRowContext(ctx, "SELECT options,expires FROM profile_palette WHERE owner=?", owner).Scan(&raw, &expires)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return appearanceOptions{}, 0, nil
	}
	if err != nil {
		return appearanceOptions{}, 0, err
	}
	var options appearanceOptions
	if json.Unmarshal([]byte(raw), &options) != nil {
		return appearanceOptions{}, 0, nil
	}
	// Only the stored, attributed portrait can be reused. Catalog options cannot
	// advertise or authorize pictures before this account has actually saved one.
	options.Portrait = false
	options.PortraitDetails = nil
	return options, expires, nil
}

func (s *service) refreshSourceOptions(ctx context.Context, sess session, source string) (appearanceOptions, error) {
	ctxLookup, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	options, err := checkAppearance(ctxLookup, source)
	if err != nil {
		return appearanceOptions{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return appearanceOptions{}, err
	}
	defer tx.Rollback()
	if err = activePaletteSession(ctx, tx, sess, s.stamp()); err != nil {
		return appearanceOptions{}, err
	}
	if _, err = selectPaletteSource(ctx, tx, sess.owner, source); err != nil {
		return appearanceOptions{}, err
	}
	raw, _ := json.Marshal(options)
	_, err = tx.ExecContext(ctx, "INSERT INTO profile_palette_source_options(owner,source,options,expires) VALUES (?,?,?,?) ON CONFLICT(owner,source) DO UPDATE SET options=excluded.options,expires=excluded.expires", sess.owner, source, string(raw), s.stamp()+86400)
	if err != nil {
		return appearanceOptions{}, err
	}
	return options, tx.Commit()
}

type paletteReply struct {
	Eligibility string `json:"eligibility"`
	Source      string `json:"source"`
	SavedSource string `json:"saved_source"`
	appearanceOptions
}

func rejectPaletteSource(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errInactivePaletteSource):
		reject(w, 409, "palette_source_inactive")
	case errors.Is(err, errPaletteSession):
		reject(w, 409, "username_changed")
	default:
		internal(w, err)
	}
}

func (s *service) sourcedPaletteEligibility(w http.ResponseWriter, r *http.Request) {
	sess := active(r)
	owner := sess.owner
	if !s.limit(w, r, "profile-style-eligibility:"+owner, 120, 3600) {
		return
	}
	rawSource := r.URL.Query().Get("source")
	requested := normalizeASCIIUsername(rawSource)
	if rawSource != "" && !usernamePattern.MatchString(requested) {
		reject(w, 400, "invalid_username")
		return
	}
	choice, err := selectPaletteSource(r.Context(), s.db, owner, requested)
	if err != nil {
		rejectPaletteSource(w, err)
		return
	}
	reply := paletteReply{Eligibility: "ineligible", Source: choice.source, SavedSource: choice.saved}
	if choice.source == "" {
		write(w, 200, reply)
		return
	}
	reply.Eligibility = "unknown"
	options, expires, err := readSourceOptions(r.Context(), s.db, owner, choice)
	if err != nil {
		internal(w, err)
		return
	}
	if fastProfileAppearance(choice.source) == nil && expires <= s.stamp() {
		if fresh, e := s.refreshSourceOptions(r.Context(), sess, choice.source); e == nil {
			options, expires = fresh, s.stamp()+86400
		}
	}
	// Re-authorize after a possibly slow artist lookup. Avoid reusing the old
	// name if another client promoted, revoked or selected a different source.
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	if err = activePaletteSession(r.Context(), tx, sess, s.stamp()); err != nil {
		rejectPaletteSource(w, err)
		return
	}
	now, err := selectPaletteSource(r.Context(), tx, owner, requested)
	if err != nil {
		rejectPaletteSource(w, err)
		return
	}
	if now.source != choice.source {
		reject(w, 409, "username_changed")
		return
	}
	reply.SavedSource = now.saved
	portraitSource := now.saved
	if portraitSource == "" {
		portraitSource = now.primary
	}
	if now.source == portraitSource {
		var raw string
		err = tx.QueryRowContext(r.Context(), "SELECT CASE WHEN portrait IS NOT NULL THEN portrait_credit ELSE '' END FROM profile_palette WHERE owner=?", owner).Scan(&raw)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			internal(w, err)
			return
		}
		var details portraitLicense
		if raw != "" && json.Unmarshal([]byte(raw), &details) == nil {
			options.Portrait = true
			options.PortraitDetails = &details
		}
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	if options.Custom || len(options.Palettes) > 0 || options.Portrait {
		reply.Eligibility = "eligible"
	} else if expires > s.stamp() {
		reply.Eligibility = "ineligible"
	}
	reply.appearanceOptions = options
	write(w, 200, reply)
}

func (s *service) saveSourcedProfilePalette(w http.ResponseWriter, r *http.Request) {
	sess := active(r)
	ctx, owner := r.Context(), sess.owner
	if !s.limit(w, r, "profile-style-save:"+owner, 20, 3600) {
		return
	}
	var input struct {
		Username string
		Source   string
		Colors   []string
		Portrait bool
	}
	if !readJSON(w, r, 1024, &input) {
		return
	}
	if input.Username != owner {
		reject(w, 409, "username_changed")
		return
	}
	requested := normalizeASCIIUsername(input.Source)
	if input.Source != "" && !usernamePattern.MatchString(requested) {
		reject(w, 400, "invalid_username")
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	if err = activePaletteSession(ctx, tx, sess, s.stamp()); err != nil {
		rejectPaletteSource(w, err)
		return
	}
	choice, err := selectPaletteSource(ctx, tx, owner, requested)
	if err != nil {
		rejectPaletteSource(w, err)
		return
	}
	styled := len(input.Colors) > 0 || input.Portrait
	if styled && choice.source == "" {
		reject(w, 409, "palette_source_inactive")
		return
	}
	options, _, err := readSourceOptions(ctx, tx, owner, choice)
	if err != nil {
		internal(w, err)
		return
	}
	var credit string
	var portrait []byte
	if input.Portrait {
		portraitSource := choice.saved
		if portraitSource == "" {
			portraitSource = choice.primary
		}
		if choice.source == portraitSource {
			err = tx.QueryRowContext(ctx, "SELECT portrait,portrait_credit FROM profile_palette WHERE owner=?", owner).Scan(&portrait, &credit)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				internal(w, err)
				return
			}
		}
	}
	if !acceptedProfilePalette(input.Colors, options) || input.Portrait && (len(portrait) == 0 || credit == "") {
		reject(w, 400, "invalid_appearance")
		return
	}
	raw, _ := json.Marshal(input.Colors)
	_, err = tx.ExecContext(ctx, "INSERT INTO profile_palette(owner,colors,portrait,portrait_credit) VALUES(?,?,?,?) ON CONFLICT(owner) DO UPDATE SET colors=excluded.colors,portrait=excluded.portrait,portrait_credit=excluded.portrait_credit", owner, string(raw), portrait, credit)
	if err != nil {
		internal(w, err)
		return
	}
	if styled && (requested != "" || choice.saved != "") {
		_, err = tx.ExecContext(ctx, "INSERT INTO profile_palette_source(owner,source) VALUES(?,?) ON CONFLICT(owner) DO UPDATE SET source=excluded.source", owner, choice.source)
	} else {
		_, err = tx.ExecContext(ctx, "DELETE FROM profile_palette_source WHERE owner=?", owner)
	}
	if err != nil {
		internal(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	w.WriteHeader(204)
}
