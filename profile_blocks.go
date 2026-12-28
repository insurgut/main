package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
)

func routingOwnerBlocks(s *service, route func(string, http.HandlerFunc)) {
	route("GET /v1/me/blocks", s.authorize(s.listBlocks))
	route("PUT /v1/me/blocks/{id}", s.authorize(s.changeBlock))
	route("DELETE /v1/me/blocks/{id}", s.authorize(s.changeBlock))
}

func profilePairBlocked(ctx context.Context, q privacyReader, a, b string) (bool, error) {
	var blocked bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM profile_blocks e JOIN profiles owner ON owner.id=e.owner
		JOIN profiles target ON target.id=e.blocked
		WHERE (owner.owner=? AND target.owner=?) OR (owner.owner=? AND target.owner=?)
	)`, a, b, b, a).Scan(&blocked)
	return blocked, err
}

func profileBlockedBy(ctx context.Context, q privacyReader, owner, viewer string) (bool, error) {
	var blocked bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM profile_blocks e JOIN profiles owner ON owner.id=e.owner
		JOIN profiles target ON target.id=e.blocked WHERE owner.owner=? AND target.owner=?
	)`, owner, viewer).Scan(&blocked)
	return blocked, err
}

func (s *service) listBlocks(w http.ResponseWriter, r *http.Request) {
	ctx, owner := r.Context(), active(r).owner
	q := r.URL.Query()
	offset, limit := 0, 50
	var err error
	if q.Has("offset") {
		offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil || offset < 0 || offset > maxInternalProfileID {
			reject(w, 400, "invalid_offset")
			return
		}
	}
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			reject(w, 400, "invalid_limit")
			return
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM profile_blocks b
		JOIN profiles p ON p.id=b.owner WHERE p.owner=?`, owner).Scan(&total); err != nil {
		internal(w, err)
		return
	}
	type entry struct {
		ID       int    `json:"id"`
		Username string `json:"username"`
		PublicID string `json:"public_id"`
	}
	items := []entry{}
	rows, err := tx.QueryContext(ctx, `SELECT target.id,target.owner,COALESCE((SELECT public_id FROM public_profile_ids WHERE profile_id=target.id),'') FROM profile_blocks b
		JOIN profiles p ON p.id=b.owner JOIN profiles target ON target.id=b.blocked
		WHERE p.owner=? ORDER BY target.id LIMIT ? OFFSET ?`, owner, limit, offset)
	if err != nil {
		internal(w, err)
		return
	}
	for rows.Next() {
		var item entry
		if err = rows.Scan(&item.ID, &item.Username, &item.PublicID); err != nil {
			break
		}
		items = append(items, item)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]any{"total": total, "items": items})
}

func (s *service) changeBlock(w http.ResponseWriter, r *http.Request) {
	ctx, owner := r.Context(), active(r).owner
	target, err := s.profileIDByAddress(ctx, r.PathValue("id"))
	if errors.Is(err, errInvalidPublicProfileID) {
		reject(w, 400, "invalid_identifier")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "user_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if !s.limit(w, r, "profile-blocks:"+owner, 45, 60) {
		return
	}
	// Acquire broker before DB to order this write and live call admission.
	b := &s.calls
	b.mu.Lock()
	defer b.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	var self int64
	var known bool
	err = tx.QueryRowContext(ctx, `SELECT id, EXISTS(SELECT 1 FROM profiles WHERE id=?) FROM profiles WHERE owner=?`, target, owner).Scan(&self, &known)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !known {
		reject(w, 404, "user_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if self == target {
		reject(w, 400, "invalid_identifier")
		return
	}
	if r.Method == http.MethodPut {
		_, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO profile_blocks(owner,blocked) VALUES(?,?)", self, target)
		if err == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM chat_typing WHERE (owner=? AND peer=?) OR (owner=? AND peer=?)", self, target, target, self)
		}
	} else {
		_, err = tx.ExecContext(ctx, "DELETE FROM profile_blocks WHERE owner=? AND blocked=?", self, target)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	if r.Method == http.MethodPut {
		if id := b.current[self]; id != "" && b.current[target] == id {
			if call := b.calls[id]; call != nil {
				now := s.stamp()
				b.finish(call, now)
				b.reap(now)
			}
		}
	}
	s.notify(owner)
	w.WriteHeader(204)
}
