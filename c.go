package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

type publicKey struct {
	ID        int64  `json:"id"`
	Key       []byte `json:"key"`
	Signature []byte `json:"signature,omitempty"`
}

type keyPair struct {
	Curve publicKey `json:"curve"`
	PQ    publicKey `json:"pq"`
}

type keyBundle struct {
	Registration uint32    `json:"registration_id"`
	Identity     []byte    `json:"identity"`
	Signed       publicKey `json:"signed_prekey"`
	LastResort   publicKey `json:"pq_last_resort"`
	OneTime      []keyPair `json:"one_time,omitempty"`
}

func validKey(key publicKey, signed bool) bool {
	if key.ID < 0 || key.ID > 2147483647 || len(key.Key) < 16 || len(key.Key) > 4096 {
		return false
	}
	if signed {
		return len(key.Signature) >= 32 && len(key.Signature) <= 512
	}
	return len(key.Signature) == 0
}

func (s *service) putKeys(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	if !s.limit(w, r, "publish:"+owner, 12, 3600) {
		return
	}
	var bundle keyBundle
	if !readJSON(w, r, 512<<10, &bundle) {
		return
	}
	if bundle.Registration == 0 || bundle.Registration > 16383 || len(bundle.Identity) < 32 || len(bundle.Identity) > 128 ||
		!validKey(bundle.Signed, true) || !validKey(bundle.LastResort, true) || len(bundle.OneTime) > 100 {
		reject(w, 400, "invalid_bundle")
		return
	}
	seen := make(map[int64]bool)
	for _, pair := range bundle.OneTime {
		if !validKey(pair.Curve, false) || !validKey(pair.PQ, true) || pair.PQ.ID == bundle.LastResort.ID || seen[pair.Curve.ID] {
			reject(w, 400, "invalid_prekey")
			return
		}
		seen[pair.Curve.ID] = true
	}
	pending := bundle.OneTime
	bundle.OneTime = nil
	body, err := json.Marshal(bundle)
	if err != nil {
		internal(w, err)
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(r.Context(), `INSERT INTO bundles(owner,identity,body) VALUES(?,?,?)
 ON CONFLICT(owner) DO UPDATE SET body=excluded.body WHERE identity=excluded.identity AND
 json_extract(bundles.body,'$.registration_id')=json_extract(excluded.body,'$.registration_id')`, owner, bundle.Identity, body)
	if err != nil {
		internal(w, err)
		return
	}
	n, err := result.RowsAffected()
	if err != nil {
		internal(w, err)
		return
	}
	if n != 1 {
		reject(w, 409, "identity_locked")
		return
	}
	for _, pair := range pending {
		one, err := json.Marshal(pair)
		if err != nil {
			internal(w, err)
			return
		}
		_, err = tx.ExecContext(r.Context(), `INSERT INTO prekeys(owner,id,body) VALUES(?,?,?) ON CONFLICT(owner,id) DO NOTHING`, owner, pair.Curve.ID, one)
		if err != nil {
			internal(w, err)
			return
		}
	}
	var available int
	if err = tx.QueryRowContext(r.Context(), `SELECT count(*) FROM prekeys WHERE owner=? AND body IS NOT NULL`, owner).Scan(&available); err != nil {
		internal(w, err)
		return
	}
	if available > 200 {
		reject(w, 409, "prekey_capacity")
		return
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]int{"one_time_available": available})
}

func (s *service) claimKeys(w http.ResponseWriter, r *http.Request) {
	owner, target := active(r).owner, r.PathValue("username")
	if !usernamePattern.MatchString(target) || owner == target {
		reject(w, 400, "invalid_recipient")
		return
	}
	if !s.limit(w, r, "claims:"+owner, 120, 3600) {
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	var body, one []byte
	err = tx.QueryRowContext(r.Context(), `SELECT body FROM bundles WHERE owner=?`, target).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "keys_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	var id int64
	err = tx.QueryRowContext(r.Context(), `SELECT id,body FROM prekeys WHERE owner=? AND body IS NOT NULL ORDER BY id LIMIT 1`, target).Scan(&id, &one)
	if err == nil {
		if _, err = tx.ExecContext(r.Context(), `UPDATE prekeys SET body=NULL WHERE owner=? AND id=?`, target, id); err != nil {
			internal(w, err)
			return
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		internal(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	reply := struct {
		Bundle  json.RawMessage `json:"bundle"`
		OneTime json.RawMessage `json:"one_time,omitempty"`
	}{body, one}
	write(w, 200, reply)
}

func (s *service) subscribe(owner string) (chan struct{}, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	group := s.listeners[owner]
	if len(group) >= 8 {
		return nil, false
	}
	if group == nil {
		group = make(map[chan struct{}]struct{})
		s.listeners[owner] = group
	}
	wake := make(chan struct{}, 1)
	group[wake] = struct{}{}
	return wake, true
}

func (s *service) unsubscribe(owner string, wake chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	group := s.listeners[owner]
	delete(group, wake)
	if len(group) == 0 {
		delete(s.listeners, owner)
	}
}

func (s *service) notify(owner string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for wake := range s.listeners[owner] {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

func (s *service) liveSession(ctx context.Context, sess session) bool {
	var one int
	return s.db.QueryRowContext(ctx, `SELECT 1 FROM sessions WHERE token=? AND expires>?`, sess.token, s.stamp()).Scan(&one) == nil
}

func (s *service) events(w http.ResponseWriter, r *http.Request) {
	select {
	case s.sockets <- struct{}{}:
		defer func() { <-s.sockets }()
	default:
		reject(w, 503, "connection_capacity")
		return
	}
	sess := active(r)
	wake, ok := s.subscribe(sess.owner)
	if !ok {
		reject(w, 429, "connection_limit")
		return
	}
	defer s.unsubscribe(sess.owner, wake)
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx := conn.CloseRead(r.Context())
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	select {
	case wake <- struct{}{}:
	default:
	}
	for {
		ping := false
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ping = true
		case <-wake:
		}
		op, cancel := context.WithTimeout(ctx, 5*time.Second)
		if !s.liveSession(op, sess) {
			cancel()
			conn.Close(websocket.StatusPolicyViolation, "session expired")
			return
		}
		if ping {
			err = conn.Ping(op)
		} else {
			err = conn.Write(op, websocket.MessageText, []byte(`{"type":"sync"}`))
		}
		cancel()
		if err != nil {
			return
		}
	}
}
