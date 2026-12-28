package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"net/http"
	"strconv"
)

type publicSession struct {
	ID      int64 `json:"id"`
	Expires int64 `json:"expires_at"`
	Current bool  `json:"current"`
	digest  []byte
}

func publicSessionID(digest []byte) int64 {
	namespace := append([]byte("yechat-session-id:"), digest...)
	hashed := sha256.Sum256(namespace)
	return int64(binary.BigEndian.Uint64(hashed[:8]) & 0x7fffffffffffffff)
}

func (s *service) sessionRows(ctx context.Context, current session) ([]publicSession, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT token,expires,token=? FROM sessions
		WHERE owner=? AND expires>? ORDER BY expires DESC, rowid DESC`, current.token, current.owner, s.stamp())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sessions := make([]publicSession, 0)
	for rows.Next() {
		var item publicSession
		if err := rows.Scan(&item.digest, &item.Expires, &item.Current); err != nil {
			return nil, err
		}
		item.ID = publicSessionID(item.digest)
		sessions = append(sessions, item)
	}
	return sessions, rows.Err()
}

func (s *service) listSessions(w http.ResponseWriter, r *http.Request) {
	items, err := s.sessionRows(r.Context(), active(r))
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items})
}

func (s *service) revokeSession(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 0 {
		reject(w, 400, "invalid_session")
		return
	}
	current := active(r)
	items, err := s.sessionRows(r.Context(), current)
	if err != nil {
		internal(w, err)
		return
	}
	for _, item := range items {
		if item.ID != id {
			continue
		}
		if _, err := s.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE owner=? AND token=?", current.owner, item.digest); err != nil {
			internal(w, err)
			return
		}
		s.notify(current.owner)
		w.WriteHeader(204)
		return
	}
	reject(w, 404, "session_unavailable")
}

func (s *service) revokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	current := active(r)
	if _, err := s.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE owner=? AND token<>?", current.owner, current.token); err != nil {
		internal(w, err)
		return
	}
	s.notify(current.owner)
	w.WriteHeader(204)
}

func (s *service) setChatMute(w http.ResponseWriter, r *http.Request) {
	owner, peer := active(r).owner, r.PathValue("username")
	var body struct {
		Until *int64 `json:"until"`
	}
	if !readJSON(w, r, 1024, &body) {
		return
	}
	resolved, ok := s.resolvePeerAddress(w, r, peer, "invalid_chat_mute", "user_unavailable")
	if !ok {
		return
	}
	peer = resolved
	if body.Until == nil || *body.Until < 0 || peer == owner {
		reject(w, 400, "invalid_chat_mute")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `INSERT INTO chat_mutes(owner,peer,until)
		SELECT a.id,b.id,? FROM profiles a, profiles b WHERE a.owner=? AND b.owner=?
		ON CONFLICT(owner,peer) DO UPDATE SET until=excluded.until`, *body.Until, owner, peer)
	if err != nil {
		internal(w, err)
		return
	}
	changed, err := res.RowsAffected()
	if err != nil {
		internal(w, err)
		return
	}
	if changed == 0 {
		reject(w, 404, "user_unavailable")
		return
	}
	s.notify(owner)
	w.WriteHeader(204)
}

func (s *service) chatMutes(ctx context.Context, owner string) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.owner,c.until FROM chat_mutes c
		JOIN profiles p ON p.id=c.peer WHERE c.owner=(SELECT id FROM profiles WHERE owner=?) AND c.until>?`, owner, s.stamp())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make(map[string]int64)
	for rows.Next() {
		var peer string
		var until int64
		if err = rows.Scan(&peer, &until); err != nil {
			return nil, err
		}
		items[peer] = until
	}
	return items, rows.Err()
}

func (s *service) hideMessage(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil || seq <= 0 {
		reject(w, 400, "invalid_message")
		return
	}
	result, err := s.db.ExecContext(r.Context(), `INSERT INTO message_hides(owner,seq)
		SELECT p.id,m.seq FROM profiles p, messages m WHERE p.owner=? AND m.seq=? AND (m.sender=? OR m.recipient=?)
		ON CONFLICT(owner,seq) DO UPDATE SET seq=excluded.seq`, owner, seq, owner, owner)
	if err != nil {
		internal(w, err)
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		internal(w, err)
		return
	}
	if changed == 0 {
		reject(w, 404, "message_unavailable")
		return
	}
	s.notify(owner)
	w.WriteHeader(204)
}

func (s *service) hiddenMessages(w http.ResponseWriter, r *http.Request) {
	after := int64(0)
	if raw := r.URL.Query().Get("after"); raw != "" {
		var err error
		after, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || after < 0 {
			reject(w, 400, "invalid_cursor")
			return
		}
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT cursor,seq FROM message_hides
		WHERE owner=(SELECT id FROM profiles WHERE owner=?) AND cursor>? ORDER BY cursor LIMIT 501`, active(r).owner, after)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	items := make([]int64, 0, 500)
	more := false
	for rows.Next() {
		if len(items) == cap(items) {
			more = true
			break
		}
		var seq int64
		if err = rows.Scan(&after, &seq); err != nil {
			internal(w, err)
			return
		}
		items = append(items, seq)
	}
	if err = rows.Err(); err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items, "next_after": after, "has_more": more})
}
