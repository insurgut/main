package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	audienceEveryone = "everyone"
	audienceMessaged = "messaged"
	audienceNobody   = "nobody"
)

type profilePrivacy struct {
	Presence      string `json:"presence"`
	Avatar        string `json:"avatar"`
	Background    string `json:"background"`
	Status        string `json:"status"`
	Bio           string `json:"bio"`
	Calls         string `json:"calls"`
	AllowNewChats bool   `json:"allow_new_chats"`
}

type privacyUpdate struct {
	ShowOnline    *bool   `json:"show_online"`
	Presence      *string `json:"presence"`
	Avatar        *string `json:"avatar"`
	Background    *string `json:"background"`
	Status        *string `json:"status"`
	Bio           *string `json:"bio"`
	Calls         *string `json:"calls"`
	About         *string `json:"about"`
	AllowNewChats *bool   `json:"allow_new_chats"`
}

type privacyReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readPrivacyRow(ctx context.Context, q privacyReader, owner string) (profilePrivacy, string, error) {
	var p profilePrivacy
	var about string
	err := q.QueryRowContext(ctx, `SELECT
 COALESCE(v.presence,CASE WHEN p.show_online=1 THEN 'everyone' ELSE 'nobody' END),
 COALESCE(v.avatar,'everyone'),COALESCE(v.background,'everyone'),COALESCE(v.status,'everyone'),
 COALESCE(v.bio,'everyone'),COALESCE(v.calls,'messaged'),COALESCE(v.about,''),
 COALESCE(inbound.allow_new_chats,1)
 FROM profiles p LEFT JOIN profile_privacy v ON v.owner=p.owner
 LEFT JOIN profile_inbound_privacy inbound ON inbound.owner=p.id WHERE p.owner=?`, owner).
		Scan(&p.Presence, &p.Avatar, &p.Background, &p.Status, &p.Bio, &p.Calls, &about, &p.AllowNewChats)
	return p, about, err
}

// Old servers recorded heartbeats even while visibility was off, so
// old timestamps must not be reclassified as consented.
func migrateProfilePrivacy(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO service_migrations(id) VALUES('opt-in-last-seen-v1')`)
	if err != nil {
		return err
	}
	first, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if first > 0 {
		if _, err = tx.ExecContext(ctx, `UPDATE profile_status SET last_active=0; DELETE FROM presence_sessions`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *service) readProfilePrivacy(ctx context.Context, owner string) (profilePrivacy, error) {
	p, _, err := readPrivacyRow(ctx, s.db, owner)
	return p, err
}

// A stranger cannot acquire access by sending the owner a first message.
func (s *service) profileAudienceAllows(ctx context.Context, owner, viewer, audience string) (bool, error) {
	if owner != "" && owner == viewer {
		return true, nil
	}
	if viewer != "" {
		blocked, err := profilePairBlocked(ctx, s.db, owner, viewer)
		if err != nil || blocked {
			return false, err
		}
	}
	switch audience {
	case audienceEveryone:
		return true, nil
	case audienceMessaged:
		if viewer == "" {
			return false, nil
		}
		var exists bool
		err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages WHERE sender=? AND recipient=?)`, owner, viewer).Scan(&exists)
		return exists, err
	default:
		return false, nil
	}
}

func (s *service) profilePrivacySettings(w http.ResponseWriter, r *http.Request) {
	p, about, err := readPrivacyRow(r.Context(), s.db, active(r).owner)
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]any{"privacy": p, "about": about, "show_online": p.Presence != audienceNobody})
}

func (s *service) setPrivacy(w http.ResponseWriter, r *http.Request) {
	var in privacyUpdate
	if !readJSON(w, r, 4096, &in) {
		return
	}
	fields := []*string{in.Presence, in.Avatar, in.Background, in.Status, in.Bio, in.Calls}
	provided := in.ShowOnline != nil || in.About != nil || in.AllowNewChats != nil
	for _, v := range fields {
		if v == nil {
			continue
		}
		provided = true
		if *v != audienceEveryone && *v != audienceMessaged && *v != audienceNobody {
			reject(w, 400, "invalid_privacy")
			return
		}
	}
	if !provided || (in.ShowOnline != nil && in.Presence != nil) {
		reject(w, 400, "invalid_privacy")
		return
	}
	if in.About != nil {
		trimmed := strings.TrimSpace(*in.About)
		if utf8.RuneCountInString(trimmed) > 240 || strings.ContainsFunc(trimmed, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) {
			reject(w, 400, "invalid_bio")
			return
		}
		in.About = &trimmed
	}
	owner := active(r).owner
	if !s.limit(w, r, "privacy:"+owner, 30, 60) {
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	p, about, err := readPrivacyRow(ctx, tx, owner)
	if err != nil {
		internal(w, err)
		return
	}
	previousPresence := p.Presence
	if in.ShowOnline != nil {
		if !*in.ShowOnline {
			p.Presence = audienceNobody
		} else if p.Presence == audienceNobody {
			p.Presence = audienceEveryone
		}
	}
	dst := []*string{&p.Presence, &p.Avatar, &p.Background, &p.Status, &p.Bio, &p.Calls}
	for i, v := range fields {
		if v != nil {
			*dst[i] = *v
		}
	}
	if in.About != nil {
		about = *in.About
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO profile_privacy(owner,presence,avatar,background,status,bio,calls,about) VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(owner) DO UPDATE SET presence=excluded.presence,avatar=excluded.avatar,background=excluded.background,
 status=excluded.status,bio=excluded.bio,calls=excluded.calls,about=excluded.about`,
		owner, p.Presence, p.Avatar, p.Background, p.Status, p.Bio, p.Calls, about)
	if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE profiles SET show_online=? WHERE owner=?`, p.Presence != audienceNobody, owner)
	}
	if err == nil && (previousPresence == audienceNobody) != (p.Presence == audienceNobody) {
		_, err = tx.ExecContext(ctx, `DELETE FROM presence_sessions WHERE token IN (SELECT token FROM sessions WHERE owner=?);
   UPDATE profile_status SET last_active=0 WHERE owner=?`, owner, owner)
	}
	if err == nil && in.AllowNewChats != nil {
		p.AllowNewChats = *in.AllowNewChats
		_, err = tx.ExecContext(ctx, `INSERT INTO profile_inbound_privacy(owner,allow_new_chats)
           SELECT id,? FROM profiles WHERE owner=?
           ON CONFLICT(owner) DO UPDATE SET allow_new_chats=excluded.allow_new_chats`, p.AllowNewChats, owner)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]any{"privacy": p, "about": about, "show_online": p.Presence != audienceNobody})
}

func (s *service) profileMediaViewer(r *http.Request) (string, error) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	digest, valid := tokenDigest(raw)
	if !ok || !valid {
		return "", nil
	}
	var viewer string
	err := s.db.QueryRowContext(r.Context(), `SELECT owner FROM sessions WHERE token=? AND expires>?`, digest, s.stamp()).Scan(&viewer)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return viewer, err
}

func (s *service) profileMediaAllowed(w http.ResponseWriter, r *http.Request, owner string, cover bool) bool {
	p, err := s.readProfilePrivacy(r.Context(), owner)
	code := "avatar_unavailable"
	if cover {
		code = "background_unavailable"
	}
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, code)
		return false
	}
	if err != nil {
		internal(w, err)
		return false
	}
	viewer, err := s.profileMediaViewer(r)
	if err != nil {
		internal(w, err)
		return false
	}
	audience := p.Avatar
	if cover {
		audience = p.Background
	}
	allowed, err := s.profileAudienceAllows(r.Context(), owner, viewer, audience)
	if err != nil {
		internal(w, err)
		return false
	}
	if !allowed {
		reject(w, 404, code)
		return false
	}
	return true
}
