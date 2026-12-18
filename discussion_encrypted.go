package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
)

// The service indexes encrypted posts; only the addressed installations receive an HPKE envelope.
const discussionEncryptedSchema = `
CREATE TABLE IF NOT EXISTS discussion_cipher (
 post INTEGER PRIMARY KEY REFERENCES discussion_posts(id) ON DELETE CASCADE,
 ciphertext TEXT NOT NULL,
 writer_key TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS discussion_envelope (
 post INTEGER NOT NULL REFERENCES discussion_cipher(post) ON DELETE CASCADE,
 recipient INTEGER NOT NULL REFERENCES profiles(id),
 key_hash TEXT NOT NULL,
 packet TEXT NOT NULL,
 PRIMARY KEY(post,recipient)
);`

const encryptedDiscussionMaxMembers = 100

type discussionPeerKey struct {
	ID         int64  `json:"id"`
	Encryption string `json:"encryption_key"`
	Signature  string `json:"signature_key"`
}
type discussionKeyPacket struct {
	To          int64  `json:"to"`
	Fingerprint string `json:"recipient_key"`
	Packet      string `json:"packet"`
}
type discussionEncryptedInput struct {
	Topic      int64                 `json:"topic"`
	Nonce      string                `json:"nonce"`
	Ciphertext string                `json:"ciphertext"`
	Packets    []discussionKeyPacket `json:"packets"`
}

func (s *service) bindDiscussionEncryptedRoutes(route func(string, http.HandlerFunc)) {
	route("GET /v1/spaces/{space}/voice", s.authorize(s.roomVoice))
	route("GET /v1/spaces/{space}/sealed", s.authorize(s.discussionRoster))
	route("POST /v1/spaces/{space}/sealed", s.authorize(s.sendSealedDiscussion))
}
func discussionKeys(ctx context.Context, tx *sql.Tx, id int64) ([]discussionPeerKey, error) {
	rows, err := tx.QueryContext(ctx, `SELECT p.id,coalesce(k.encryption,''),coalesce(k.signature,'') FROM discussion_members m
	JOIN profiles p ON p.id=m.member LEFT JOIN android_keys_v3 k ON k.owner=p.owner
	WHERE m.space=? AND NOT EXISTS(SELECT 1 FROM discussion_bans b WHERE b.space=m.space AND b.member=p.id) ORDER BY p.id LIMIT ?`, id, encryptedDiscussionMaxMembers+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []discussionPeerKey{}
	for rows.Next() {
		var peer discussionPeerKey
		if err = rows.Scan(&peer.ID, &peer.Encryption, &peer.Signature); err != nil {
			return nil, err
		}
		result = append(result, peer)
	}
	return result, rows.Err()
}
func (s *service) discussionRoster(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := discussionID(w, r)
	if !ok {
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
	_, actor, _, err := discussionMember(ctx, tx, id, name)
	if err != nil {
		discussionError(w, err)
		return
	}
	topic := int64(0)
	if raw := r.URL.Query().Get("topic"); raw != "" {
		var e error
		topic, e = strconv.ParseInt(raw, 10, 64)
		if e != nil || topic < 0 {
			reject(w, 400, "invalid_space_topic")
			return
		}
	}
	if !channelVisible(tx, id, topic, actor) {
		reject(w, 404, "space_topic_unknown")
		return
	}
	keys, err := discussionKeys(ctx, tx, id)
	keys = topicKeys(tx, id, topic, keys)
	if err != nil {
		internal(w, err)
		return
	}
	if len(keys) > encryptedDiscussionMaxMembers {
		reject(w, 409, "space_member_limit")
		return
	}
	write(w, 200, map[string]any{"keys": keys})
}
func discussionPacketBase64(raw string, low, high int) bool {
	if len(raw) > base64.StdEncoding.EncodedLen(high) || len(raw) < base64.StdEncoding.EncodedLen(low) {
		return false
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(raw)
	return err == nil && len(decoded) >= low && len(decoded) <= high && base64.StdEncoding.EncodeToString(decoded) == raw
}
func (s *service) sendSealedDiscussion(w http.ResponseWriter, r *http.Request) {
	id, ok := discussionID(w, r)
	if !ok {
		return
	}
	name, ctx := active(r).owner, r.Context()
	if !s.limit(w, r, "space-action:"+name, 100, 60) {
		return
	}
	var in discussionEncryptedInput
	if !readJSON(w, r, 208<<10, &in) {
		return
	}
	if in.Topic < 0 || !messageIDPattern.MatchString(in.Nonce) || !discussionPacketBase64(in.Ciphertext, 29, 8220) ||
		len(in.Packets) == 0 || len(in.Packets) > encryptedDiscussionMaxMembers {
		reject(w, 400, "invalid_space_post")
		return
	}
	packetFor := make(map[int64]discussionKeyPacket, len(in.Packets))
	for _, p := range in.Packets {
		if _, exists := packetFor[p.To]; exists || p.To <= 0 || len(p.Fingerprint) != 64 || !discussionPacketBase64(p.Packet, 100, 1280) {
			reject(w, 400, "invalid_space_post")
			return
		}
		packetFor[p.To] = p
	}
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
	if !channelVisible(tx, id, in.Topic, actor) {
		reject(w, 404, "space_topic_unknown")
		return
	}
	required, denial := discussionCapSend, "space_write_forbidden"
	if in.Topic == 0 {
		required, denial = discussionCapAnnouncements, "space_announcement_forbidden"
	}
	if !discussionRequireCapability(w, ctx, tx, id, actor, d.Owner, required, denial) {
		return
	}
	if in.Topic != 0 {
		var one int
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM discussion_topics WHERE space=? AND id=?`, id, in.Topic).Scan(&one)
		if err != nil {
			discussionError(w, err)
			return
		}
	}
	// Retries must not insert the already accepted message twice. They may use the same nonce
	// after a lost HTTP response; validate exact original bundle before answering success.
	var oldID, oldTopic, oldTime int64
	var oldCipher sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT p.id,p.topic,p.created,e.ciphertext FROM discussion_posts p
	LEFT JOIN discussion_cipher e ON e.post=p.id WHERE p.space=? AND p.writer=? AND p.nonce=?`, id, actor, in.Nonce).
		Scan(&oldID, &oldTopic, &oldTime, &oldCipher)
	if err == nil {
		if !oldCipher.Valid || oldTopic != in.Topic || oldCipher.String != in.Ciphertext {
			reject(w, 409, "space_nonce_conflict")
			return
		}
		rows, err := tx.QueryContext(ctx, `SELECT recipient,key_hash,packet FROM discussion_envelope WHERE post=?`, oldID)
		if err != nil {
			internal(w, err)
			return
		}
		n, match := 0, true
		for rows.Next() {
			var stored discussionKeyPacket
			if err = rows.Scan(&stored.To, &stored.Fingerprint, &stored.Packet); err != nil {
				rows.Close()
				internal(w, err)
				return
			}
			n++
			match = match && stored == packetFor[stored.To]
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			internal(w, err)
			return
		}
		if !match || n != len(packetFor) {
			reject(w, 409, "space_nonce_conflict")
			return
		}
		write(w, 200, map[string]any{"id": oldID, "created": oldTime})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internal(w, err)
		return
	}
	var voice bool
	if tx.QueryRow("SELECT EXISTS(SELECT 1 FROM community_channels WHERE topic=? AND kind='voice')", in.Topic).Scan(&voice) != nil || voice {
		reject(w, 403, "voice_only")
		return
	}
	if !permitPost(w, tx, id, actor, s.stamp()) {
		return
	}
	keys, err := discussionKeys(ctx, tx, id)
	keys = topicKeys(tx, id, in.Topic, keys)
	if err != nil {
		internal(w, err)
		return
	}
	if len(keys) > encryptedDiscussionMaxMembers {
		reject(w, 409, "space_member_limit")
		return
	}
	if len(keys) != len(packetFor) {
		reject(w, 409, "space_roster_changed")
		return
	}
	writerKey := ""
	for _, peer := range keys {
		if peer.Encryption == "" || peer.Signature == "" {
			reject(w, 409, "space_keys_missing")
			return
		}
		if packetFor[peer.ID].Fingerprint != encryptionFingerprint(peer.Encryption) {
			reject(w, 409, "space_roster_changed")
			return
		}
		if peer.ID == int64(actor) {
			writerKey = peer.Signature
		}
	}
	if writerKey == "" {
		internal(w, errors.New("discussion sender missing"))
		return
	}
	var count int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM discussion_posts WHERE space=?`, id).Scan(&count); err != nil {
		internal(w, err)
		return
	}
	if count >= 50000 {
		reject(w, 409, "space_posts_limit")
		return
	}
	now := s.stamp()
	res, err := tx.ExecContext(ctx, `INSERT INTO discussion_posts(space,topic,writer,nonce,body,created) VALUES(?,?,?,?,x'',?)`, id, in.Topic, actor, in.Nonce, now)
	if err != nil {
		internal(w, err)
		return
	}
	post, err := res.LastInsertId()
	if err != nil {
		internal(w, err)
		return
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO discussion_cipher(post,ciphertext,writer_key) VALUES(?,?,?)`, post, in.Ciphertext, writerKey); err != nil {
		internal(w, err)
		return
	}
	for _, peer := range keys {
		p := packetFor[peer.ID]
		if _, err = tx.ExecContext(ctx, `INSERT INTO discussion_envelope(post,recipient,key_hash,packet) VALUES(?,?,?,?)`, post, p.To, p.Fingerprint, p.Packet); err != nil {
			internal(w, err)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	write(w, 201, map[string]any{"id": post, "created": now})
}
func discussionSealedQuery(r *http.Request) bool {
	return r.URL.Query().Get("sealed") == strconv.Itoa(1)
}
