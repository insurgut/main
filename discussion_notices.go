package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
)

// The envelope is stored only for the recipient, never in the group transcript.
// Expired rows are filtered at read time and deleted by the regular sweeper.
const discussionNoticeSchema = `
CREATE TABLE IF NOT EXISTS discussion_notices (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 space INTEGER NOT NULL REFERENCES discussion_spaces(id) ON DELETE CASCADE,
 topic INTEGER NOT NULL,
 writer INTEGER NOT NULL REFERENCES profiles(id),
 recipient INTEGER NOT NULL REFERENCES profiles(id),
 nonce TEXT NOT NULL,
 ciphertext TEXT NOT NULL,
 packet TEXT NOT NULL,
 sender_key TEXT NOT NULL,
 recipient_key TEXT NOT NULL,
 created INTEGER NOT NULL,
 expires INTEGER NOT NULL,
 UNIQUE(space,writer,nonce)
);
CREATE INDEX IF NOT EXISTS discussion_notices_inbox ON discussion_notices(space,topic,recipient,expires);
CREATE INDEX IF NOT EXISTS discussion_notices_expiry ON discussion_notices(expires);
`

const noticeMinimumTTL, noticeMaximumTTL = 30, 86400

type discussionNoticeInput struct {
	Topic        int64  `json:"topic"`
	Recipient    int64  `json:"recipient"`
	Nonce        string `json:"nonce"`
	Expires      int64  `json:"expires"`
	Ciphertext   string `json:"ciphertext"`
	Packet       string `json:"packet"`
	RecipientKey string `json:"recipient_key"`
	SenderKey    string `json:"sender_key"`
}
type discussionNoticeRow struct {
	ID            int64  `json:"id"`
	Username      string `json:"username"`
	Writer        int64  `json:"writer"`
	Nonce         string `json:"nonce"`
	Ciphertext    string `json:"ciphertext"`
	Packet        string `json:"packet"`
	WriterKey     string `json:"writer_key"`
	Created       int64  `json:"created"`
	Expires       int64  `json:"expires"`
	PrivateNotice bool   `json:"private_notice"`
}

func (s *service) bindDiscussionNoticeRoutes(route func(string, http.HandlerFunc)) {
	route("GET /v1/spaces/{space}/notices", s.authorize(s.discussionNoticeKey))
	route("POST /v1/spaces/{space}/notices", s.authorize(s.createDiscussionNotice))
}
func discussionNoticePermission(ctx context.Context, tx *sql.Tx, room int64, actor int, owner bool) (bool, error) {
	caps, err := discussionCapabilitiesFor(ctx, tx, room, actor, owner)
	return caps.has(discussionCapEphemeral), err
}
func discussionNoticeCheck(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, room int64, sender string, recipient int64) (int, discussionPeerKey, bool) {
	var peer discussionPeerKey
	d, actor, _, err := discussionMember(ctx, tx, room, sender)
	if err != nil {
		discussionError(w, err)
		return 0, peer, false
	}
	allowed, err := discussionNoticePermission(ctx, tx, room, actor, d.Owner)
	if err != nil {
		internal(w, err)
		return 0, peer, false
	}
	if !allowed {
		reject(w, 403, "space_notice_forbidden")
		return 0, peer, false
	}
	if int64(actor) == recipient || recipient <= 0 {
		reject(w, 400, "invalid_notice_recipient")
		return 0, peer, false
	}
	var username string
	err = tx.QueryRowContext(ctx, `SELECT p.id,p.owner,coalesce(k.encryption,''),coalesce(k.signature,'') FROM discussion_members m
 JOIN profiles p ON p.id=m.member LEFT JOIN android_keys_v3 k ON k.owner=p.owner
 WHERE m.space=? AND m.member=? AND NOT EXISTS(SELECT 1 FROM discussion_bans b WHERE b.space=m.space AND b.member=m.member)`,
		room, recipient).Scan(&peer.ID, &username, &peer.Encryption, &peer.Signature)
	if err != nil {
		discussionError(w, err)
		return 0, peer, false
	}
	blocked, err := profilePairBlocked(ctx, tx, sender, username)
	if err != nil {
		internal(w, err)
		return 0, peer, false
	}
	if blocked {
		reject(w, 403, "communication_unavailable")
		return 0, peer, false
	}
	if !validPublicBundleField(peer.Encryption) || !validPublicBundleField(peer.Signature) {
		reject(w, 409, "space_keys_missing")
		return 0, peer, false
	}
	return actor, peer, true
}
func (s *service) discussionNoticeKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	room, ok := discussionID(w, r)
	if !ok {
		return
	}
	receiver, err := strconv.ParseInt(r.URL.Query().Get("recipient"), 10, 64)
	if err != nil || receiver <= 0 {
		reject(w, 400, "invalid_notice_recipient")
		return
	}
	ctx, name := r.Context(), active(r).owner
	if !s.limit(w, r, "space-roster:"+name, 140, 60) {
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	if _, peer, ok := discussionNoticeCheck(w, ctx, tx, room, name, receiver); ok {
		write(w, 200, map[string]any{"recipient": peer, "server_time": s.stamp()})
	}
}
func (s *service) createDiscussionNotice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	room, ok := discussionID(w, r)
	if !ok {
		return
	}
	ctx, name := r.Context(), active(r).owner
	if !s.limit(w, r, "space-notice:"+name, 25, 60) {
		return
	}
	var in discussionNoticeInput
	if !readJSON(w, r, 12<<10, &in) {
		return
	}
	if in.Topic < 0 || !messageIDPattern.MatchString(in.Nonce) || len(in.RecipientKey) != 64 || len(in.SenderKey) != 64 ||
		!discussionPacketBase64(in.Ciphertext, 29, 4124) || !discussionPacketBase64(in.Packet, 100, 1280) {
		reject(w, 400, "invalid_space_notice")
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	actor, peer, allowed := discussionNoticeCheck(w, ctx, tx, room, name, in.Recipient)
	if !allowed {
		return
	}
	if !channelVisible(tx, room, in.Topic, actor) || !channelVisible(tx, room, in.Topic, int(in.Recipient)) {
		reject(w, 404, "space_topic_unknown")
		return
	}
	if in.Topic > 0 {
		var one int
		if err = tx.QueryRowContext(ctx, `SELECT 1 FROM discussion_topics WHERE space=? AND id=?`, room, in.Topic).Scan(&one); err != nil {
			discussionError(w, err)
			return
		}
	}
	now := s.stamp()
	var oldID int64
	var old discussionNoticeInput
	err = tx.QueryRowContext(ctx, `SELECT id,topic,recipient,nonce,expires,ciphertext,packet,recipient_key,sender_key
 FROM discussion_notices WHERE space=? AND writer=? AND nonce=?`, room, actor, in.Nonce).
		Scan(&oldID, &old.Topic, &old.Recipient, &old.Nonce, &old.Expires, &old.Ciphertext, &old.Packet, &old.RecipientKey, &old.SenderKey)
	if err == nil {
		if old.Expires <= now {
			reject(w, 410, "space_notice_expired")
			return
		}
		if old.Topic != in.Topic || old.Recipient != in.Recipient || old.Expires != in.Expires ||
			old.Ciphertext != in.Ciphertext || old.Packet != in.Packet || old.RecipientKey != in.RecipientKey ||
			encryptionFingerprint(old.SenderKey) != in.SenderKey {
			reject(w, 409, "space_nonce_conflict")
			return
		}
		write(w, 200, map[string]int64{"id": oldID, "expires": old.Expires})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internal(w, err)
		return
	}
	// Five seconds of transport allowance; the signed absolute deadline is never extended.
	if in.Expires-now < noticeMinimumTTL-5 || in.Expires-now > noticeMaximumTTL {
		reject(w, 400, "invalid_notice_expiry")
		return
	}
	var signing string
	err = tx.QueryRowContext(ctx, `SELECT signature FROM android_keys_v3 WHERE owner=?`, name).Scan(&signing)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 409, "space_keys_missing")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if in.SenderKey != encryptionFingerprint(signing) || in.RecipientKey != encryptionFingerprint(peer.Encryption) {
		reject(w, 409, "space_roster_changed")
		return
	}
	var pending int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM discussion_notices WHERE space=? AND recipient=? AND expires>?`, room, in.Recipient, now).Scan(&pending); err != nil {
		internal(w, err)
		return
	}
	// More than this many unread current notices would crowd the private feed.
	if pending >= 60 {
		reject(w, 409, "space_notice_limit")
		return
	}
	if !permitPost(w, tx, room, actor, now) {
		return
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO discussion_notices
 (space,topic,writer,recipient,nonce,ciphertext,packet,sender_key,recipient_key,created,expires)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, room, in.Topic, actor, in.Recipient, in.Nonce, in.Ciphertext, in.Packet, signing, in.RecipientKey, now, in.Expires)
	if err != nil {
		internal(w, err)
		return
	}
	id, err := result.LastInsertId()
	if err != nil {
		internal(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	write(w, 201, map[string]int64{"id": id, "expires": in.Expires})
}
func discussionReadNotices(ctx context.Context, tx *sql.Tx, room, topic int64, actor int, now int64) ([]discussionNoticeRow, error) {
	rows, err := tx.QueryContext(ctx, `SELECT n.id,p.owner,n.writer,n.nonce,n.ciphertext,n.packet,n.sender_key,n.created,n.expires
 FROM discussion_notices n JOIN profiles p ON p.id=n.writer
 WHERE n.space=? AND n.topic=? AND n.recipient=? AND n.expires>?
 AND NOT EXISTS(SELECT 1 FROM profile_blocks b
 WHERE (b.owner=n.writer AND b.blocked=n.recipient) OR (b.owner=n.recipient AND b.blocked=n.writer))
 ORDER BY n.created DESC,n.id DESC LIMIT 60`, room, topic, actor, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []discussionNoticeRow{}
	for rows.Next() {
		item := discussionNoticeRow{PrivateNotice: true}
		if err = rows.Scan(&item.ID, &item.Username, &item.Writer, &item.Nonce, &item.Ciphertext, &item.Packet, &item.WriterKey, &item.Created, &item.Expires); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
