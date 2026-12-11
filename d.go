package main

import (
	"bytes"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strconv"
)

var messageIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)
var fileIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{22}$`)

type message struct {
	Seq        int64  `json:"seq"`
	Sender     string `json:"sender"`
	Recipient  string `json:"recipient"`
	ClientID   string `json:"client_id"`
	Ciphertext []byte `json:"ciphertext"`
	Attachment string `json:"attachment_id,omitempty"`
	Created    int64  `json:"created_at"`
}

const messageColumns = "seq,sender,recipient,client_id,body,attachment,created"

func (s *service) sendMessage(w http.ResponseWriter, r *http.Request) {
	sender := active(r).owner
	if !s.limit(w, r, "messages:"+sender, 240, 60) {
		return
	}
	var in struct {
		Recipient  string `json:"recipient"`
		ClientID   string `json:"client_id"`
		Ciphertext []byte `json:"ciphertext"`
		Attachment string `json:"attachment_id"`
	}
	if !readJSON(w, r, 100<<10, &in) {
		return
	}
	if !usernamePattern.MatchString(in.Recipient) || sender == in.Recipient || !messageIDPattern.MatchString(in.ClientID) ||
		len(in.Ciphertext) < 16 || len(in.Ciphertext) > 64<<10 || (in.Attachment != "" && !fileIDPattern.MatchString(in.Attachment)) {
		reject(w, 400, "invalid_message")
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	var prior message
	err = tx.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE sender=? AND client_id=?`, sender, in.ClientID).
		Scan(&prior.Seq, &prior.Sender, &prior.Recipient, &prior.ClientID, &prior.Ciphertext, &prior.Attachment, &prior.Created)
	if err == nil {
		if prior.Recipient != in.Recipient || prior.Attachment != in.Attachment || !bytes.Equal(prior.Ciphertext, in.Ciphertext) {
			reject(w, 409, "message_id_conflict")
			return
		}
		write(w, 200, prior)
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internal(w, err)
		return
	}
	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM accounts WHERE name=?`, in.Recipient).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "recipient_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if in.Attachment != "" {
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM files f WHERE f.id=? AND f.owner=? AND f.recipient=? AND f.ready=1 AND f.expires>?
  AND NOT EXISTS(SELECT 1 FROM messages m WHERE m.attachment=f.id)`, in.Attachment, sender, in.Recipient, s.stamp()).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			reject(w, 404, "attachment_unavailable")
			return
		}
		if err != nil {
			internal(w, err)
			return
		}
	}
	created := s.stamp()
	result, err := tx.ExecContext(ctx, `INSERT INTO messages(sender,recipient,client_id,body,attachment,created) VALUES(?,?,?,?,?,?)`, sender, in.Recipient, in.ClientID, in.Ciphertext, in.Attachment, created)
	if err != nil {
		internal(w, err)
		return
	}
	seq, err := result.LastInsertId()
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	s.notify(sender)
	s.notify(in.Recipient)
	write(w, 201, message{Seq: seq, Sender: sender, Recipient: in.Recipient, ClientID: in.ClientID, Ciphertext: in.Ciphertext, Attachment: in.Attachment, Created: created})
}

func (s *service) messages(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	q := r.URL.Query()
	var after int64
	limit := 50
	if q.Has("after") {
		value, err := strconv.ParseInt(q.Get("after"), 10, 64)
		if err != nil || value < 0 {
			reject(w, 400, "invalid_cursor")
			return
		}
		after = value
	}
	if q.Has("limit") {
		value, err := strconv.Atoi(q.Get("limit"))
		if err != nil || value < 1 || value > 100 {
			reject(w, 400, "invalid_limit")
			return
		}
		limit = value
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT `+messageColumns+` FROM messages WHERE sender=? AND seq>?
 UNION ALL SELECT `+messageColumns+` FROM messages WHERE recipient=? AND seq>? ORDER BY seq LIMIT ?`, owner, after, owner, after, limit+1)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	items := make([]message, 0, limit)
	more := false
	for rows.Next() {
		if len(items) == limit {
			more = true
			break
		}
		var item message
		if err := rows.Scan(&item.Seq, &item.Sender, &item.Recipient, &item.ClientID, &item.Ciphertext, &item.Attachment, &item.Created); err != nil {
			internal(w, err)
			return
		}
		after = item.Seq
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		internal(w, err)
		return
	}
	if err := rows.Close(); err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items, "next_after": after, "has_more": more})
}
