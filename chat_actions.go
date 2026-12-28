package main

import (
	"context"
	"database/sql"
	"net/http"
)

func (s *service) sendMessageBatch(w http.ResponseWriter, r *http.Request) {
	ctx, sender := r.Context(), active(r).owner
	if !s.limit(w, r, "message-batch:"+sender, 24, 60) {
		return
	}
	var in struct {
		Items []outgoingMessage `json:"items"`
	}
	if !readJSON(w, r, 1<<20, &in) {
		return
	}
	if len(in.Items) == 0 || len(in.Items) > 10 {
		reject(w, 400, "invalid_message_batch")
		return
	}
	for i := range in.Items {
		if !s.resolveMessageRecipient(w, ctx, &in.Items[i]) {
			return
		}
	}
	recipient := in.Items[0].Recipient
	clientIDs := make(map[string]bool, len(in.Items))
	for _, item := range in.Items {
		if !item.valid(sender) || item.Recipient != recipient || item.Attachment == "" || clientIDs[item.ClientID] {
			reject(w, 400, "invalid_message_batch")
			return
		}
		clientIDs[item.ClientID] = true
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	items := make([]message, 0, len(in.Items))
	changed := false
	for _, item := range in.Items {
		saved, created, ok := s.saveOutgoing(w, ctx, tx, sender, item)
		if !ok {
			return
		}
		changed = changed || created
		items = append(items, saved)
	}
	if err := tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	status := http.StatusOK
	if changed {
		status = http.StatusCreated
		s.notify(sender)
		s.notify(recipient)
	}
	write(w, status, map[string]any{"items": items})
}

func (s *service) chatActivity(ctx context.Context, owner, peer string) ([]string, bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.owner
		FROM chat_unread u JOIN profiles p ON p.id=u.peer
		WHERE u.owner=(SELECT id FROM profiles WHERE owner=?) ORDER BY p.owner`, owner)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	unread := []string{}
	for rows.Next() {
		var handle string
		if err := rows.Scan(&handle); err != nil {
			return nil, false, err
		}
		unread = append(unread, handle)
	}
	if err := rows.Err(); err != nil || peer == "" {
		return unread, false, err
	}
	var typing bool
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM chat_typing WHERE owner=(SELECT id FROM profiles WHERE owner=?)
		AND peer=(SELECT id FROM profiles WHERE owner=?) AND expires>?
		AND NOT EXISTS (SELECT 1 FROM profile_blocks b
		  WHERE (b.owner=chat_typing.owner AND b.blocked=chat_typing.peer)
		  OR (b.owner=chat_typing.peer AND b.blocked=chat_typing.owner))
	)`, peer, owner, s.stamp()).Scan(&typing)
	return unread, typing, err
}

func (s *service) setChatUnread(w http.ResponseWriter, r *http.Request) {
	s.setChatActivity(w, r, "unread")
}

func (s *service) setChatTyping(w http.ResponseWriter, r *http.Request) {
	s.setChatActivity(w, r, "typing")
}

func (s *service) setChatActivity(w http.ResponseWriter, r *http.Request, activity string) {
	ctx, owner, peer := r.Context(), active(r).owner, r.PathValue("username")
	if !s.limit(w, r, "chat-activity:"+owner, 120, 60) {
		return
	}
	resolved, ok := s.resolvePeerAddress(w, r, peer, "invalid_peer", "chat_unavailable")
	if !ok {
		return
	}
	peer = resolved
	if peer == owner {
		reject(w, 400, "invalid_peer")
		return
	}
	var in struct {
		Active *bool `json:"active"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
	if in.Active == nil {
		reject(w, 400, "invalid_chat_activity")
		return
	}
	var ownerID, peerID int
	err := s.db.QueryRowContext(ctx, `SELECT own.id,target.id FROM profiles own, profiles target
		WHERE own.owner=? AND target.owner=? AND EXISTS(
			SELECT 1 FROM messages WHERE sender=own.owner AND recipient=target.owner
			UNION ALL SELECT 1 FROM messages WHERE sender=target.owner AND recipient=own.owner
		)`, owner, peer).Scan(&ownerID, &peerID)
	if err == sql.ErrNoRows {
		reject(w, 404, "chat_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if activity == "typing" && *in.Active {
		blocked, err := profilePairBlocked(ctx, s.db, owner, peer)
		if err != nil {
			internal(w, err)
			return
		}
		if blocked {
			reject(w, http.StatusNotFound, "chat_unavailable")
			return
		}
	}
	switch {
	case activity == "typing" && *in.Active:
		_, err = s.db.ExecContext(ctx, `INSERT INTO chat_typing(owner,peer,expires) VALUES(?,?,?)
			ON CONFLICT(owner,peer) DO UPDATE SET expires=excluded.expires`, ownerID, peerID, s.stamp()+9)
	case activity == "typing":
		_, err = s.db.ExecContext(ctx, `DELETE FROM chat_typing WHERE owner=? AND peer=?`, ownerID, peerID)
	case *in.Active:
		_, err = s.db.ExecContext(ctx, `INSERT OR IGNORE INTO chat_unread(owner,peer) VALUES(?,?)`, ownerID, peerID)
	default:
		_, err = s.db.ExecContext(ctx, `DELETE FROM chat_unread WHERE owner=? AND peer=?`, ownerID, peerID)
	}
	if err != nil {
		internal(w, err)
		return
	}
	s.notify(owner)
	s.notify(peer)
	w.WriteHeader(http.StatusNoContent)
}
