package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
)

const identityRecoverySchema = `
CREATE TABLE IF NOT EXISTS identity_recovery_grants (
 token BLOB PRIMARY KEY REFERENCES sessions(token) ON DELETE CASCADE,
 expires INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS recovered_identity (
 owner INTEGER PRIMARY KEY REFERENCES profiles(id) ON DELETE CASCADE,
 changed INTEGER NOT NULL
);`

func encryptionFingerprint(publicKey string) string {
	sum := sha256.Sum256([]byte(publicKey))
	return hex.EncodeToString(sum[:])
}

// Recovery is a single, separately confirmed operation, never an implicit side effect of login.
func (s *service) recoverAndroidIdentity(w http.ResponseWriter, r *http.Request) {
	sess := active(r)
	if !s.limit(w, r, "key_recovery:"+sess.owner, 8, 900) {
		return
	}
	var in struct {
		androidKeyBundle
		Previous string `json:"previous_key"`
		Confirm  bool   `json:"confirm"`
	}
	if !readJSON(w, r, 12<<10, &in) {
		return
	}
	if !in.Confirm || len(in.Previous) != 64 ||
		!validPublicBundleField(in.Encryption) || !validPublicBundleField(in.Signature) {
		reject(w, 400, "invalid_bundle")
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()

	// Issued only by the interactive authenticator flow, after all configured factors pass.
	var allowed int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM identity_recovery_grants g JOIN sessions s USING(token)
		WHERE g.token=? AND s.owner=? AND g.expires>? AND s.expires>?`, sess.token, sess.owner, s.stamp(), s.stamp()).Scan(&allowed)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 403, "recovery_requires_login")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	var current androidKeyBundle
	err = tx.QueryRowContext(ctx, `SELECT encryption,signature FROM android_keys_v3 WHERE owner=?`, sess.owner).Scan(&current.Encryption, &current.Signature)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 409, "identity_changed")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if encryptionFingerprint(current.Encryption) != in.Previous ||
		current.Encryption == in.Encryption || current.Signature == in.Signature {
		reject(w, 409, "identity_changed")
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE android_keys_v3 SET encryption=?,signature=? WHERE owner=?`, in.Encryption, in.Signature, sess.owner); err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO recovered_identity(owner,changed) SELECT id,? FROM profiles WHERE owner=?
			ON CONFLICT(owner) DO UPDATE SET changed=excluded.changed`, s.stamp(), sess.owner)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE owner=? AND token<>?`, sess.owner, sess.token)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE sessions SET expires=? WHERE token=?`, s.stamp()+sessionLifetime, sess.token)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM login_steps WHERE owner=?`, sess.owner)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM identity_recovery_grants WHERE token=?`, sess.token)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	s.notify(sess.owner)
	w.WriteHeader(http.StatusNoContent)
}

// Legacy clients cannot accidentally submit ciphertext to a missing, pre-recovery installation key.
func recipientIdentityCurrent(ctx context.Context, tx *sql.Tx, recipient, fingerprint string) (bool, error) {
	var key string
	err := tx.QueryRowContext(ctx, `SELECT k.encryption FROM profiles p JOIN recovered_identity r ON r.owner=p.id
		JOIN android_keys_v3 k ON k.owner=p.owner WHERE p.owner=?`, recipient).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return err == nil && encryptionFingerprint(key) == fingerprint, err
}
