package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const maxFile = 100 << 20
const ownerQuota = 1 << 30
const diskQuota = 16 << 30

func (s *service) upload(w http.ResponseWriter, r *http.Request) {
	sess := active(r)
	target := r.PathValue("username")
	if !usernamePattern.MatchString(target) || sess.owner == target {
		reject(w, 400, "invalid_recipient")
		return
	}
	if r.ContentLength < 0 {
		reject(w, 411, "content_length_required")
		return
	}
	if r.ContentLength == 0 {
		reject(w, 400, "empty_file")
		return
	}
	if r.ContentLength > maxFile {
		reject(w, 413, "file_too_large")
		return
	}
	select {
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	default:
		reject(w, 503, "upload_capacity")
		return
	}
	if !s.limit(w, r, "uploads:"+sess.owner, 40, 3600) {
		return
	}
	id := opaqueEncoding.EncodeToString(random(16))
	expires := s.stamp() + 86400
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM accounts WHERE name=?`, target).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "recipient_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	var ownerBytes, diskBytes int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(sum(size),0) FROM files WHERE owner=?`, sess.owner).Scan(&ownerBytes)
	if err == nil {
		err = tx.QueryRowContext(ctx, `SELECT COALESCE(sum(size),0) FROM files`).Scan(&diskBytes)
	}
	if err != nil {
		internal(w, err)
		return
	}
	if r.ContentLength+ownerBytes > ownerQuota || r.ContentLength+diskBytes > diskQuota {
		reject(w, 413, "storage_quota")
		return
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO files(id,owner,recipient,size,expires) VALUES(?,?,?,?,?)`, id, sess.owner, target, r.ContentLength, expires)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	keep := false
	defer func() {
		if !keep {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			s.removeFiles(cleanup, []string{id})
		}
	}()
	path := filepath.Join(s.files, id)
	file, err := os.OpenFile(path+".part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		internal(w, err)
		return
	}
	n, copyErr := io.Copy(file, http.MaxBytesReader(w, r.Body, r.ContentLength))
	if copyErr != nil || n != r.ContentLength {
		file.Close()
		var pathErr *os.PathError
		if errors.As(copyErr, &pathErr) {
			internal(w, copyErr)
		} else {
			reject(w, 400, "incomplete_upload")
		}
		return
	}
	err = file.Sync()
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(path+".part", path)
	}
	if err == nil {
		err = syncDir(s.files)
	}
	if err != nil {
		internal(w, err)
		return
	}
	expires = s.stamp() + 86400
	result, err := s.db.ExecContext(ctx, `UPDATE files SET ready=1,expires=? WHERE id=? AND
 EXISTS(SELECT 1 FROM sessions WHERE token=? AND expires>?)`, expires, id, sess.token, s.stamp())
	if err != nil {
		internal(w, err)
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		internal(w, err)
		return
	}
	if changed != 1 {
		reject(w, 401, "invalid_token")
		return
	}
	keep = true
	write(w, 201, map[string]any{"attachment_id": id, "size": n, "expires_at": expires})
}

func (s *service) download(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !fileIDPattern.MatchString(id) {
		reject(w, 404, "attachment_unavailable")
		return
	}
	owner := active(r).owner
	var expires int64
	err := s.db.QueryRowContext(r.Context(), `SELECT expires FROM files f WHERE f.id=? AND f.ready=1 AND f.expires>? AND
 (f.owner=? OR (f.recipient=? AND EXISTS(SELECT 1 FROM messages m WHERE m.attachment=f.id)))`, id, s.stamp(), owner, owner).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "attachment_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	f, err := os.Open(filepath.Join(s.files, id))
	if errors.Is(err, os.ErrNotExist) {
		reject(w, 404, "attachment_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	defer f.Close()
	remaining := time.Duration(expires-s.stamp()) * time.Second
	if remaining <= 0 {
		reject(w, 404, "attachment_unavailable")
		return
	}
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(min(remaining, 3*time.Minute)))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeContent(w, r, "", time.Time{}, f)
}

func (s *service) removeFiles(ctx context.Context, ids []string) error {
	removed := make([]string, 0, len(ids))
	var firstErr error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !fileIDPattern.MatchString(id) {
			return errors.New("invalid stored file ID")
		}
		path := filepath.Join(s.files, id)
		complete := true
		for _, name := range []string{path, path + ".part"} {
			if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
				if firstErr == nil {
					firstErr = err
				}
				complete = false
			}
		}
		if complete {
			removed = append(removed, id)
		}
	}
	if len(removed) == 0 {
		return firstErr
	}
	if err := syncDir(s.files); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range removed {
		if _, err := tx.ExecContext(ctx, `DELETE FROM files WHERE id=?`, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return firstErr
}

func (s *service) sweep(ctx context.Context, startup bool) error {
	now := s.stamp()
	_, err := s.db.ExecContext(ctx, `DELETE FROM enrollments WHERE expires<=?; DELETE FROM sessions WHERE expires<=?; DELETE FROM limits WHERE expires<=?`, now, now, now)
	if err != nil {
		return err
	}
	for {
		rows, err := s.db.QueryContext(ctx, `SELECT id FROM files WHERE expires<=? OR (? AND ready=0) LIMIT 512`, now, startup)
		if err != nil {
			return err
		}
		ids := make([]string, 0)
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if err = s.removeFiles(ctx, ids); err != nil {
			return err
		}
		if len(ids) < 512 || !startup {
			return nil
		}
	}
}
