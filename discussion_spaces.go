package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const spaceSchema = `
CREATE TABLE IF NOT EXISTS discussion_spaces (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 owner INTEGER NOT NULL REFERENCES profiles(id),
 title TEXT NOT NULL,
 invite_hash BLOB NOT NULL UNIQUE,
 invite_sealed BLOB NOT NULL,
 created INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS discussion_spaces_owner ON discussion_spaces(owner);
CREATE TABLE IF NOT EXISTS discussion_members (
 space INTEGER NOT NULL REFERENCES discussion_spaces(id),
 member INTEGER NOT NULL REFERENCES profiles(id),
 PRIMARY KEY(space,member)
);
CREATE INDEX IF NOT EXISTS discussion_members_by_member ON discussion_members(member,space);
CREATE TABLE IF NOT EXISTS discussion_topics (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 space INTEGER NOT NULL REFERENCES discussion_spaces(id),
 title TEXT NOT NULL,
 writer INTEGER NOT NULL REFERENCES profiles(id),
 created INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS discussion_topics_by_space ON discussion_topics(space,id);
CREATE TABLE IF NOT EXISTS discussion_posts (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 space INTEGER NOT NULL REFERENCES discussion_spaces(id),
 topic INTEGER NOT NULL,
 writer INTEGER NOT NULL REFERENCES profiles(id),
 nonce TEXT NOT NULL,
 body BLOB NOT NULL,
 created INTEGER NOT NULL,
 UNIQUE(space,writer,nonce)
);
CREATE INDEX IF NOT EXISTS discussion_posts_conversation ON discussion_posts(space,topic,id);
`

type discussionSpace struct {
	ID     int64  `json:"id"`
	Title  string `json:"title"`
	Owner  bool   `json:"is_owner"`
	Invite string `json:"invite,omitempty"`
}
type discussionTopic struct {
	Parent     int64  `json:"parent,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Private    bool   `json:"private,omitempty"`
	VoiceCount int    `json:"voice_count,omitempty"`
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	Tag        string `json:"tag,omitempty"`
}
type discussionPost struct {
	ID         int64  `json:"id"`
	Username   string `json:"username"`
	Body       string `json:"body,omitempty"`
	Created    int64  `json:"created"`
	Writer     int64  `json:"writer,omitempty"`
	Nonce      string `json:"nonce,omitempty"`
	Ciphertext string `json:"ciphertext,omitempty"`
	Packet     string `json:"packet,omitempty"`
	WriterKey  string `json:"writer_key,omitempty"`
}

func (s *service) bindDiscussionRoutes(route func(string, http.HandlerFunc)) {
	route("GET /v1/spaces", s.authorize(s.listDiscussionSpaces))
	route("POST /v1/spaces", s.authorize(s.changeDiscussionSpaces))
	route("GET /v1/spaces/{space}", s.authorize(s.readDiscussionSpace))
	route("POST /v1/spaces/{space}", s.authorize(s.changeDiscussionSpace))
}
func discussionText(value string, maxRunes, maxBytes int, paragraph bool) (string, bool) {
	value = strings.TrimSpace(value)
	if !utf8.ValidString(value) || len(value) > maxBytes || utf8.RuneCountInString(value) < 1 || utf8.RuneCountInString(value) > maxRunes {
		return "", false
	}
	for _, r := range value {
		if unicode.IsControl(r) && !(paragraph && (r == '\n' || r == '\t')) {
			return "", false
		}
		if (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return "", false
		}
	}
	return value, true
}
func (s *service) listDiscussionSpaces(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT d.id,d.title,d.owner=p.id FROM discussion_spaces d
 JOIN discussion_members m ON m.space=d.id JOIN profiles p ON p.id=m.member
 WHERE p.owner=? ORDER BY d.id DESC LIMIT 200`, active(r).owner)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	spaces := []discussionSpace{}
	for rows.Next() {
		var d discussionSpace
		if err := rows.Scan(&d.ID, &d.Title, &d.Owner); err != nil {
			internal(w, err)
			return
		}
		spaces = append(spaces, d)
	}
	if err = rows.Err(); err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]any{"spaces": spaces})
}
func (s *service) changeDiscussionSpaces(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
		Title  string `json:"title"`
		Invite string `json:"invite"`
		Icon   string `json:"icon"`
	}
	if !readJSON(w, r, 72<<10, &in) {
		return
	}
	owner := active(r).owner
	if !s.limit(w, r, "space-create-join:"+owner, 30, 3600) {
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	var actor int
	if err = tx.QueryRowContext(ctx, `SELECT id FROM profiles WHERE owner=?`, owner).Scan(&actor); err != nil {
		internal(w, err)
		return
	}
	var out discussionSpace
	status := http.StatusCreated
	switch in.Action {
	case "create":
		title, ok := discussionText(in.Title, 64, 256, false)
		if !ok {
			reject(w, 400, "invalid_space_title")
			return
		}
		var count int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM discussion_spaces WHERE owner=?`, actor).Scan(&count); err != nil {
			internal(w, err)
			return
		}
		if count >= 20 {
			reject(w, 409, "space_limit")
			return
		}
		code := base64.RawURLEncoding.EncodeToString(random(18))
		digest := sha256.Sum256([]byte(code))
		result, err := tx.ExecContext(ctx, `INSERT INTO discussion_spaces(owner,title,invite_hash,invite_sealed,created) VALUES(?,?,?,x'',?)`, actor, title, digest[:], s.stamp())
		if err != nil {
			internal(w, err)
			return
		}
		id, err := result.LastInsertId()
		if err != nil {
			internal(w, err)
			return
		}
		sealed := s.sealSecret(fmt.Sprintf("discussion-invite:%d", id), []byte(code))
		if _, err = tx.ExecContext(ctx, `UPDATE discussion_spaces SET invite_sealed=? WHERE id=?`, sealed, id); err != nil {
			internal(w, err)
			return
		}
		if in.Icon != "" {
			if !validIcon(in.Icon) {
				reject(w, 400, "invalid_icon")
				return
			}
			if _, err = tx.Exec("INSERT INTO community_config(space,icon) VALUES(?,?)", id, in.Icon); err != nil {
				internal(w, err)
				return
			}
		}
		out = discussionSpace{ID: id, Title: title, Owner: true, Invite: code}
	case "join":
		code := strings.TrimSpace(in.Invite)
		raw, e := base64.RawURLEncoding.Strict().DecodeString(code)
		if e != nil || len(raw) != 18 || len(code) != 24 {
			reject(w, 404, "space_invite_invalid")
			return
		}
		digest := sha256.Sum256([]byte(code))
		err = tx.QueryRowContext(ctx, `SELECT id,title,owner=? FROM discussion_spaces WHERE invite_hash=?`, actor, digest[:]).Scan(&out.ID, &out.Title, &out.Owner)
		if errors.Is(err, sql.ErrNoRows) {
			var key int64
			var joined bool
			err = tx.QueryRow(`SELECT d.id,d.title,d.owner=?,l.id,EXISTS(SELECT 1 FROM discussion_members WHERE space=d.id AND member=?) FROM community_links l JOIN discussion_spaces d ON d.id=l.space WHERE l.digest=? AND l.expires>? AND (l.quota=0 OR l.used<l.quota OR EXISTS(SELECT 1 FROM discussion_members WHERE space=d.id AND member=?))`, actor, actor, digest[:], s.stamp(), actor).Scan(&out.ID, &out.Title, &out.Owner, &key, &joined)
			if err == nil && !joined {
				_, err = tx.Exec("UPDATE community_links SET used=used+1 WHERE id=?", key)
			}
		}
		if errors.Is(err, sql.ErrNoRows) {
			reject(w, 404, "space_invite_invalid")
			return
		}
		if err != nil {
			internal(w, err)
			return
		}
		status = http.StatusOK
		if !discussionJoinAllowed(w, ctx, tx, out.ID, actor) {
			return
		}
		seat, err := discussionRoomHasSeat(ctx, tx, out.ID, actor)
		if err != nil {
			internal(w, err)
			return
		}
		if !seat {
			reject(w, 409, "space_member_cap")
			return
		}
	default:
		reject(w, 400, "invalid_space_action")
		return
	}
	var memberships int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM discussion_members WHERE member=? AND space<>?`, actor, out.ID).Scan(&memberships); err != nil {
		internal(w, err)
		return
	}
	if memberships >= 200 {
		reject(w, 409, "space_membership_limit")
		return
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO discussion_members(space,member) VALUES(?,?) ON CONFLICT DO NOTHING`, out.ID, actor); err != nil {
		internal(w, err)
		return
	}
	if err = audit(tx, out.ID, actor, in.Action, 0, s.stamp()); err != nil {
		internal(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	write(w, status, out)
}

type discussionQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func discussionMember(ctx context.Context, q discussionQuery, space int64, username string) (discussionSpace, int, []byte, error) {
	var d discussionSpace
	var actor int
	var invite []byte
	err := q.QueryRowContext(ctx, `SELECT d.id,d.title,d.owner=p.id,p.id,d.invite_sealed FROM discussion_spaces d
 JOIN discussion_members m ON d.id=m.space JOIN profiles p ON p.id=m.member
 WHERE d.id=? AND p.owner=? AND NOT EXISTS(SELECT 1 FROM discussion_bans b WHERE b.space=d.id AND b.member=p.id)`, space, username).Scan(&d.ID, &d.Title, &d.Owner, &actor, &invite)
	return d, actor, invite, err
}
func discussionID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("space"), 10, 64)
	if err != nil || id < 1 {
		reject(w, 404, "space_unavailable")
		return 0, false
	}
	return id, true
}
func discussionError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "space_unavailable")
		return
	}
	internal(w, err)
}
func (s *service) readDiscussionSpace(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := discussionID(w, r)
	if !ok {
		return
	}
	topic, before := int64(0), int64(0)
	for name, dst := range map[string]*int64{"topic": &topic, "before": &before} {
		if v := r.URL.Query().Get(name); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 0 {
				reject(w, 400, "invalid_space_page")
				return
			}
			*dst = n
		}
	}
	directoryOnly := r.URL.Query().Get("directory") == "1"
	if directoryOnly && (topic != 0 || before != 0) {
		reject(w, 400, "invalid_space_page")
		return
	}
	ctx := r.Context()
	// A single snapshot prevents access and pagination from racing.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	d, actor, invite, err := discussionMember(ctx, tx, id, active(r).owner)
	if err != nil {
		discussionError(w, err)
		return
	}
	if !channelVisible(tx, id, topic, actor) {
		reject(w, 404, "space_topic_unknown")
		return
	}
	role, caps, err := discussionRoomPermissions(ctx, tx, id, actor, d.Owner)
	if err != nil {
		internal(w, err)
		return
	}
	if d.Owner {
		value, err := s.openSecret(fmt.Sprintf("discussion-invite:%d", id), invite)
		if err != nil {
			internal(w, err)
			return
		}
		d.Invite = string(value)
	}
	if topic > 0 {
		var one int
		if err = tx.QueryRowContext(ctx, `SELECT 1 FROM discussion_topics WHERE space=? AND id=?`, id, topic).Scan(&one); err != nil {
			discussionError(w, err)
			return
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT t.id,t.title,COALESCE(g.tag,'') FROM discussion_topics t LEFT JOIN discussion_topic_tags g ON g.topic=t.id WHERE t.space=? ORDER BY coalesce((SELECT pos FROM category_positions WHERE space=t.space AND title=coalesce(g.tag,'')),999),coalesce((SELECT pos FROM channel_positions WHERE topic=t.id),999),t.id LIMIT 50`, id)
	if err != nil {
		internal(w, err)
		return
	}
	topics := []discussionTopic{}
	for rows.Next() {
		var item discussionTopic
		if err = rows.Scan(&item.ID, &item.Title, &item.Tag); err != nil {
			rows.Close()
			internal(w, err)
			return
		}
		if channelVisible(tx, id, item.ID, actor) {
			if e := tx.QueryRow("SELECT kind,hidden,parent FROM community_channels WHERE topic=?", item.ID).Scan(&item.Kind, &item.Private, &item.Parent); e != nil && !errors.Is(e, sql.ErrNoRows) {
				internal(w, e)
				return
			}
			if item.Kind == "voice" {
				item.VoiceCount = s.voiceRooms.count(item.ID)
			}
			topics = append(topics, item)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		internal(w, err)
		return
	}
	flags := []string{}
	for _, k := range extraNames {
		if d.Owner || granted(tx, id, actor, k) {
			flags = append(flags, k)
		}
	}
	var icon string
	if e := tx.QueryRow("SELECT icon FROM community_config WHERE space=?", id).Scan(&icon); e != nil && !errors.Is(e, sql.ErrNoRows) {
		internal(w, e)
		return
	}
	categories, err := discussionVisibleCategories(tx, id, d.Owner || granted(tx, id, actor, "manage_categories"), topics)
	if err != nil {
		internal(w, err)
		return
	}
	feed := map[string]any{"icon": icon, "extras": flags, "space": d, "topics": topics, "categories": categories, "posts": []discussionPost{}, "next": 0, "sealed": true, "role": role, "permissions": caps.wire()}
	if directoryOnly {
		feed["directory"] = true
		if err = tx.Commit(); err != nil {
			internal(w, err)
			return
		}
		write(w, 200, feed)
		return
	}
	sealedOK := discussionSealedQuery(r)
	rows, err = tx.QueryContext(ctx, `SELECT a.id,p.owner,a.body,a.created,a.writer,a.nonce,
 COALESCE(c.ciphertext,''), COALESCE(c.writer_key,''), COALESCE(e.packet,'')
 FROM discussion_posts a JOIN profiles p ON p.id=a.writer
 LEFT JOIN discussion_cipher c ON c.post=a.id
 LEFT JOIN discussion_envelope e ON e.post=a.id AND e.recipient=?
 WHERE NOT EXISTS(SELECT 1 FROM community_removed WHERE post=a.id) AND a.space=? AND a.topic=? AND (?=0 OR a.id<?) AND (c.post IS NULL OR (? AND e.post IS NOT NULL))
 ORDER BY a.id DESC LIMIT 51`, actor, id, topic, before, before, sealedOK)
	if err != nil {
		internal(w, err)
		return
	}
	posts := []discussionPost{}
	for rows.Next() {
		var item discussionPost
		var sealed []byte
		if err = rows.Scan(&item.ID, &item.Username, &sealed, &item.Created, &item.Writer, &item.Nonce,
			&item.Ciphertext, &item.WriterKey, &item.Packet); err != nil {
			rows.Close()
			internal(w, err)
			return
		}
		if item.Ciphertext == "" {
			raw, err := s.openSecret(fmt.Sprintf("discussion-post:%d", item.ID), sealed)
			if err != nil {
				rows.Close()
				internal(w, err)
				return
			}
			item.Body = string(raw)
			item.Writer, item.Nonce = 0, ""
		}
		posts = append(posts, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		internal(w, err)
		return
	}
	var next int64
	if len(posts) > 50 {
		posts = posts[:50]
		next = posts[len(posts)-1].ID
	}
	feed["posts"], feed["next"] = posts, next
	if r.URL.Query().Get("notices") == "1" && sealedOK && before == 0 {
		now := s.stamp()
		notices, err := discussionReadNotices(ctx, tx, id, topic, actor, now)
		if err != nil {
			internal(w, err)
			return
		}
		feed["server_time"], feed["notices"], feed["can_send_notice"] = now, notices, caps.has(discussionCapEphemeral)
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	write(w, 200, feed)
}
func discussionVisibleCategories(tx *sql.Tx, id int64, manage bool, topics []discussionTopic) ([]string, error) {
	visible := map[string]bool{}
	for _, topic := range topics {
		if topic.Parent == 0 {
			visible[topic.Tag] = true
		}
	}
	rows, err := tx.Query(`SELECT c.title FROM (SELECT space,title,rowid AS seq FROM community_categories WHERE space=?1 UNION ALL SELECT space,title,9999 FROM category_positions WHERE space=?1 AND title='') c LEFT JOIN category_positions p USING(space,title) ORDER BY coalesce(p.pos,999),c.seq`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []string{}
	seen := map[string]bool{}
	appendCategory := func(title string) {
		if !seen[title] {
			seen[title] = true
			result = append(result, title)
		}
	}
	for rows.Next() {
		var title string
		if err = rows.Scan(&title); err != nil {
			return nil, err
		}
		if manage || visible[title] {
			appendCategory(title)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, topic := range topics {
		if topic.Parent == 0 {
			appendCategory(topic.Tag)
		}
	}
	return result, nil
}

func (s *service) changeDiscussionSpace(w http.ResponseWriter, r *http.Request) {
	id, ok := discussionID(w, r)
	if !ok {
		return
	}
	var in struct {
		Action string `json:"action"`
		Title  string `json:"title"`
		Topic  int64  `json:"topic"`
		Body   string `json:"body"`
		Nonce  string `json:"nonce"`
	}
	if !readJSON(w, r, 32<<10, &in) {
		return
	}
	name := active(r).owner
	if !s.limit(w, r, "space-action:"+name, 100, 60) {
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	d, actor, _, err := discussionMember(ctx, tx, id, name)
	if err != nil {
		discussionError(w, err)
		return
	}
	now := s.stamp()
	var result any
	status := http.StatusCreated
	switch in.Action {
	case "topic":
		if muted(tx, id, actor, now) {
			reject(w, 403, "member_restricted")
			return
		}
		if !discussionRequireCapability(w, ctx, tx, id, actor, d.Owner, discussionCapCreateTopics, "space_topic_create_forbidden") {
			return
		}
		title, ok := discussionText(in.Title, 80, 320, false)
		if !ok {
			reject(w, 400, "invalid_space_title")
			return
		}
		var count int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM discussion_topics WHERE space=?`, id).Scan(&count); err != nil {
			internal(w, err)
			return
		}
		if count >= 50 {
			reject(w, 409, "space_topics_limit")
			return
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO discussion_topics(space,title,writer,created) VALUES(?,?,?,?)`, id, title, actor, now)
		if err != nil {
			internal(w, err)
			return
		}
		child, err := res.LastInsertId()
		if err != nil {
			internal(w, err)
			return
		}
		if err = audit(tx, id, actor, "channel", child, now); err != nil {
			internal(w, err)
			return
		}
		result = discussionTopic{ID: child, Title: title}
	case "post":
		// Do not allow outdated clients to downgrade new content to server-readable text.
		reject(w, http.StatusUpgradeRequired, "space_sealed_required")
		return
	default:
		reject(w, 400, "invalid_space_action")
		return
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	write(w, status, result)
}
