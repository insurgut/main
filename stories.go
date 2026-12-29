package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"
)

const storyLifetime = 86400
const storyMaxPhoto = 5 << 20
const maxActiveStories = 5

var storyUploads = make(chan struct{}, 2)

const storySchema = `
CREATE TABLE IF NOT EXISTS stories (
 id INTEGER PRIMARY KEY AUTOINCREMENT CHECK(id <= 2147483647),
 owner INTEGER NOT NULL REFERENCES profiles(id),
 created INTEGER NOT NULL, expires INTEGER NOT NULL,
 audience TEXT NOT NULL CHECK(audience IN ('everyone','contacts','selected')),
 caption BLOB NOT NULL, media BLOB NOT NULL, mime TEXT NOT NULL,
 width INTEGER NOT NULL CHECK(width > 0), height INTEGER NOT NULL CHECK(height > 0),
 bytes INTEGER NOT NULL CHECK(bytes > 0)
);
CREATE INDEX IF NOT EXISTS stories_expiry ON stories(expires);
CREATE INDEX IF NOT EXISTS stories_owner ON stories(owner, expires, id);
CREATE TABLE IF NOT EXISTS story_audience (
 story INTEGER NOT NULL REFERENCES stories(id) ON DELETE CASCADE,
 viewer INTEGER NOT NULL REFERENCES profiles(id),
 PRIMARY KEY(story,viewer)
);
` + storyActivitySchema

// 'contacts' is a send-time snapshot of people with whom the author has
// exchanged messages both ways. A public story is still visible only to
// signed-in accounts, and its author can explicitly exclude people.
const storyVisible = `(st.owner = me.id OR (NOT EXISTS(
 SELECT 1 FROM profile_blocks b WHERE (b.owner=st.owner AND b.blocked=me.id) OR (b.owner=me.id AND b.blocked=st.owner))
 AND CASE WHEN st.audience = 'everyone' THEN NOT EXISTS(
 SELECT 1 FROM story_audience a WHERE a.story=st.id AND a.viewer=me.id)
 ELSE EXISTS(SELECT 1 FROM story_audience a WHERE a.story=st.id AND a.viewer=me.id) END))`
const storyFrom = ` FROM stories st JOIN profiles p ON st.owner=p.id
 JOIN profiles me ON me.owner=? WHERE st.expires>? AND ` + storyVisible
const storyFields = `st.id, p.id, COALESCE((SELECT public_id FROM public_profile_ids WHERE profile_id=p.id),''), p.owner, st.created, st.expires, st.audience, st.caption, st.width, st.height, st.bytes` + storyActivityFields

type storySummary struct {
	ID          int    `json:"id"`
	OwnerID     int    `json:"owner_id"`
	OwnerPublicID string `json:"owner_public_id,omitempty"`
	Username    string `json:"username"`
	Created     int64  `json:"created"`
	Expires     int64  `json:"expires"`
	Audience    string `json:"audience"`
	Caption     string `json:"caption"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Size        int64  `json:"size"`
	Read        bool   `json:"is_read"`
	OwnReaction string `json:"own_reaction,omitempty"`
	Views       *int   `json:"views,omitempty"`
	Reactions   *int   `json:"reactions,omitempty"`
}

func (s *service) bindStoryRoutes(route func(string, http.HandlerFunc)) {
	route("GET /v1/stories", s.authorize(s.listStories))
	route("POST /v1/stories", s.authorize(s.postStory))
	route("GET /v1/stories/{story}", s.authorize(s.getStory))
	route("POST /v1/stories/{story}", s.authorize(s.changeStoryActivity))
	route("DELETE /v1/stories/{story}", s.authorize(s.deleteStory))
	route("GET /v1/stories/{story}/media", s.authorize(s.getStoryMedia))
}

func (s *service) sweepStories(ctx context.Context, now int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM stories WHERE expires <= ?`, now)
	return err
}

func (s *service) postStory(w http.ResponseWriter, r *http.Request) {
	username := active(r).owner
	if !s.limit(w, r, "story-write:"+username, 12, 3600) {
		return
	}
	select {
	case storyUploads <- struct{}{}:
		defer func() { <-storyUploads }()
	default:
		reject(w, 503, "uploads_busy")
		return
	}
	var in struct {
		Caption  string `json:"caption"`
		Photo    []byte `json:"photo"`
		Audience string `json:"audience"`
		People   []int  `json:"people"`
		PeoplePublicIDs []string `json:"people_public_ids"`
	}
	if !readJSON(w, r, ((storyMaxPhoto+2)/3)*4+8192, &in) {
		return
	}
	if len(in.Photo) == 0 || len(in.Photo) > storyMaxPhoto || !utf8.ValidString(in.Caption) || utf8.RuneCountInString(in.Caption) > 512 || len(in.People)+len(in.PeoplePublicIDs) > 100 {
		reject(w, 400, "invalid_story")
		return
	}
	if in.Audience != "everyone" && in.Audience != "contacts" && in.Audience != "selected" {
		reject(w, 400, "invalid_story_audience")
		return
	}
	config, kind, err := image.DecodeConfig(bytes.NewReader(in.Photo))
	if err != nil || (kind != "jpeg" && kind != "png") || config.Width < 1 || config.Height < 1 ||
		config.Width > 4096 || config.Height > 4096 || config.Width*config.Height > 6_000_000 {
		reject(w, 415, "story_photo_format")
		return
	}
	// Decode once, with the dimensions above checked, so truncated uploads do
	// not turn into stories that fail when opened. Re-encoding also strips EXIF.
	decoded, _, err := image.Decode(bytes.NewReader(in.Photo))
	if err != nil || decoded.Bounds().Dx() != config.Width || decoded.Bounds().Dy() != config.Height {
		reject(w, 415, "story_photo_format")
		return
	}
	// Stories are a separate service feature; DM encryption is unchanged.
	var stripped bytes.Buffer
	if err := jpeg.Encode(&stripped, decoded, &jpeg.Options{Quality: 86}); err != nil || stripped.Len() > storyMaxPhoto {
		reject(w, 415, "story_photo_format")
		return
	}
	if err := storeValidatedStory(s, w, r, username, in.Audience, in.People, in.PeoplePublicIDs, in.Caption, stripped.Bytes(), "image/jpeg", config); err != nil {
		internal(w, err)
	}
}

func storeValidatedStory(s *service, w http.ResponseWriter, r *http.Request, username, audience string, people []int, peoplePublicIDs []string, caption string, photo []byte, mime string, config image.Config) error {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var owner, count int
	var ownerPublicID string
	if err = tx.QueryRowContext(ctx, `SELECT p.id, COALESCE(ids.public_id,'') FROM profiles p LEFT JOIN public_profile_ids ids ON ids.profile_id=p.id WHERE p.owner=?`, username).Scan(&owner,&ownerPublicID); err != nil {
		return err
	}
	now := s.stamp()
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM stories WHERE owner=? AND expires>?`, owner, now).Scan(&count); err != nil {
		return err
	}
	if count >= maxActiveStories {
		reject(w, 429, "story_limit")
		return nil
	}
	listed := map[int]bool{}
	for _, id := range people {
		if id < 100 || id > maxInternalProfileID {
			reject(w, 400, "invalid_story_audience")
			return nil
		}
		if id != owner {
			listed[id] = true
		}
	}
    for _, raw := range peoplePublicIDs {
        publicID, ok := normalizePublicProfileID(raw)
        if !ok {
            reject(w,400,"invalid_story_audience")
            return nil
        }
        var viewer int
        err := tx.QueryRowContext(ctx,"SELECT profile_id FROM public_profile_ids WHERE public_id=?",publicID).Scan(&viewer)
        if errors.Is(err,sql.ErrNoRows) {
            reject(w,400,"invalid_story_audience")
            return nil
        }
        if err != nil { return err }
        if viewer != owner { listed[viewer] = true }
    }
	if audience == "contacts" {
		// Explicit excludes remain valid regardless of when a contact wrote.
		rs, err := tx.QueryContext(ctx, `SELECT p.id FROM profiles p WHERE EXISTS(
   SELECT 1 FROM messages WHERE sender=? AND recipient=p.owner) AND EXISTS(
   SELECT 1 FROM messages WHERE sender=p.owner AND recipient=?)`, username, username)
		if err != nil {
			return err
		}
		contacts := map[int]bool{}
		for rs.Next() {
			var id int
			if err := rs.Scan(&id); err != nil {
				rs.Close()
				return err
			}
			if !listed[id] {
				contacts[id] = true
			}
		}
		if err := rs.Err(); err != nil {
			rs.Close()
			return err
		}
		rs.Close()
		listed = contacts
	}
	expires := now + storyLifetime
	// The distinct associated data prevent caption/media substitution without
	// using the username, which can change.
	res, err := tx.ExecContext(ctx, `INSERT INTO stories(owner,created,expires,audience,caption,media,mime,width,height,bytes)
 VALUES(?,?,?,?,x'',x'',?,?,?,?)`, owner, now, expires, audience, mime, config.Width, config.Height, len(photo))
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	sealedCaption := s.sealSecret(fmt.Sprintf("story:%d:caption", id), []byte(caption))
	sealedMedia := s.sealSecret(fmt.Sprintf("story:%d:media", id), photo)
	if _, err = tx.ExecContext(ctx, `UPDATE stories SET caption=?,media=? WHERE id=?`, sealedCaption, sealedMedia, id); err != nil {
		return err
	}
	for viewer := range listed {
		res, err = tx.ExecContext(ctx, `INSERT INTO story_audience(story,viewer)
   SELECT ?,id FROM profiles WHERE id=?`, id, viewer)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 && audience == "selected" {
			reject(w, 400, "invalid_story_audience")
			return nil
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	write(w, http.StatusCreated, storySummary{ID: int(id), OwnerID: owner, OwnerPublicID:ownerPublicID, Username: username, Created: now, Expires: expires, Audience: audience, Caption: caption, Width: config.Width, Height: config.Height, Size: int64(len(photo)), Read: true})
	return nil
}

type storyRow interface{ Scan(...any) error }

func (s *service) scanStory(row storyRow) (storySummary, error) {
	var st storySummary
	var sealed []byte
	err := row.Scan(&st.ID, &st.OwnerID, &st.OwnerPublicID, &st.Username, &st.Created, &st.Expires, &st.Audience, &sealed, &st.Width, &st.Height, &st.Size, &st.Read, &st.OwnReaction, &st.Views, &st.Reactions)
	if err != nil {
		return st, err
	}
	caption, err := s.openSecret(fmt.Sprintf("story:%d:caption", st.ID), sealed)
	st.Caption = string(caption)
	return st, err
}

func (s *service) listStories(w http.ResponseWriter, r *http.Request) {
	owner, now := active(r).owner, s.stamp()
	before := int64(2147483648)
	if v := r.URL.Query().Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			reject(w, 400, "invalid_story_cursor")
			return
		}
		before = n
	}
	query := `SELECT ` + storyFields + storyFrom + ` AND st.id<? `
	args := []any{owner, now, before}
    if v := r.URL.Query().Get("owner"); v != "" {
        if publicID, ok := normalizePublicProfileID(v); ok {
            query += ` AND st.owner=(SELECT profile_id FROM public_profile_ids WHERE public_id=?) `
            args = append(args,publicID)
        } else {
            id, err := strconv.Atoi(v)
            if err != nil || id < 100 || id > maxInternalProfileID {
                reject(w,400,"invalid_story_owner")
                return
            }
            query += ` AND st.owner=? `
            args = append(args,id)
        }
    }
	rs, err := s.db.QueryContext(r.Context(), query+` ORDER BY st.id DESC LIMIT 201`, args...)
	if err != nil {
		internal(w, err)
		return
	}
	defer rs.Close()
	items := make([]storySummary, 0)
	for rs.Next() {
		st, err := s.scanStory(rs)
		if err != nil {
			internal(w, err)
			return
		}
		items = append(items, st)
	}
	if err = rs.Err(); err != nil {
		internal(w, err)
		return
	}
	next := 0
	if len(items) > 200 {
		items = items[:200]
		next = items[len(items)-1].ID
	}
	write(w, 200, map[string]any{"items": items, "next": next})
}

func storyID(w http.ResponseWriter, r *http.Request) (int, bool) {
	n, e := strconv.ParseInt(r.PathValue("story"), 10, 32)
	if e != nil || n < 1 {
		reject(w, 404, "story_unavailable")
		return 0, false
	}
	return int(n), true
}
func (s *service) getStory(w http.ResponseWriter, r *http.Request) {
	id, ok := storyID(w, r)
	if !ok {
		return
	}
	st, err := s.scanStory(s.db.QueryRowContext(r.Context(), `SELECT `+storyFields+storyFrom+` AND st.id=?`, active(r).owner, s.stamp(), id))
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "story_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, st)
}
func (s *service) getStoryMedia(w http.ResponseWriter, r *http.Request) {
	id, ok := storyID(w, r)
	if !ok {
		return
	}
	var sealed []byte
	var mime string
	err := s.db.QueryRowContext(r.Context(), `SELECT st.media,st.mime`+storyFrom+` AND st.id=?`, active(r).owner, s.stamp(), id).Scan(&sealed, &mime)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "story_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	photo, err := s.openSecret(fmt.Sprintf("story:%d:media", id), sealed)
	if err != nil {
		internal(w, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "story", time.Time{}, bytes.NewReader(photo))
}
func (s *service) deleteStory(w http.ResponseWriter, r *http.Request) {
	id, ok := storyID(w, r)
	if !ok {
		return
	}
	q, err := s.db.ExecContext(r.Context(), `DELETE FROM stories WHERE id=? AND owner=(SELECT id FROM profiles WHERE owner=?)`, id, active(r).owner)
	if err != nil {
		internal(w, err)
		return
	}
	if n, err := q.RowsAffected(); err != nil {
		internal(w, err)
		return
	} else if n == 0 {
		reject(w, 404, "story_unavailable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
