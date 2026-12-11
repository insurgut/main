package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

const sessionLifetime = int64(30 * 24 * time.Hour / time.Second)

var usernamePattern = regexp.MustCompile(`^[a-z0-9_]{3,32}$`)
var keyEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)
var opaqueEncoding = base64.RawURLEncoding

func peerAddress(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func (s *service) limit(w http.ResponseWriter, r *http.Request, key string, max int, seconds int64) bool {
	now := s.stamp()
	var hits int
	var expires int64
	err := s.db.QueryRowContext(r.Context(), `INSERT INTO limits(id,hits,expires) VALUES(?,1,?)
 ON CONFLICT(id) DO UPDATE SET hits=CASE WHEN expires<=? THEN 1 ELSE min(hits+1,?) END,
 expires=CASE WHEN expires<=? THEN excluded.expires ELSE expires END RETURNING hits,expires`,
		key, now+seconds, now, max+1, now).Scan(&hits, &expires)
	if err != nil {
		internal(w, err)
		return false
	}
	if hits > max {
		w.Header().Set("Retry-After", strconv.FormatInt(expires-now, 10))
		reject(w, 429, "rate_limited")
		return false
	}
	return true
}

func (s *service) sealSecret(name string, secret []byte) []byte {
	nonce := random(s.aead.NonceSize())
	return s.aead.Seal(nonce, nonce, secret, []byte(name))
}

func (s *service) openSecret(name string, sealed []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("invalid account secret")
	}
	return s.aead.Open(nil, sealed[:n], sealed[n:], []byte(name))
}

func totp(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(counter[:])
	digest := mac.Sum(nil)
	offset := digest[len(digest)-1] & 15
	code := (binary.BigEndian.Uint32(digest[offset:]) & 0x7fffffff) % 1000000
	return fmt.Sprintf("%06d", code)
}

func verifyTOTP(secret []byte, code string, now, last int64) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	current := now / 30
	for _, delta := range []int64{0, -1, 1} {
		candidate := current + delta
		if candidate > last && subtle.ConstantTimeCompare([]byte(totp(secret, candidate)), []byte(code)) == 1 {
			return candidate, true
		}
	}
	return 0, false
}

func validPassword(password string) bool {
	return len(password) <= 256 && (password == "" || len([]rune(password)) >= 12)
}

func newPassword(password string) []byte {
	if password == "" {
		return nil
	}
	salt := random(16)
	return append(salt, hashPassword(password, salt)...)
}

func passwordMatches(password string, stored []byte) bool {
	salt := make([]byte, 16)
	if len(stored) == 48 {
		salt = stored[:16]
	}
	derived := hashPassword(password, salt)
	defer clear(derived)
	if len(stored) == 48 {
		return subtle.ConstantTimeCompare(derived, stored[16:]) == 1
	}
	return len(stored) == 0 && password == ""
}

func hashPassword(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
}

func (s *service) reservePassword(w http.ResponseWriter) bool {
	select {
	case s.passwords <- struct{}{}:
		return true
	default:
		w.Header().Set("Retry-After", "1")
		reject(w, 503, "try_again")
		return false
	}
}

func mintToken() (string, []byte) {
	raw := random(32)
	digest := sha256.Sum256(raw)
	return opaqueEncoding.EncodeToString(raw), digest[:]
}

func tokenDigest(text string) ([]byte, bool) {
	if len(text) != 43 {
		return nil, false
	}
	raw, err := opaqueEncoding.Strict().DecodeString(text)
	if err != nil || len(raw) != 32 {
		return nil, false
	}
	digest := sha256.Sum256(raw)
	return digest[:], true
}

func (s *service) enroll(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "enroll:"+peerAddress(r), 60, 600) {
		return
	}
	var in struct {
		Username string `json:"username"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
	if !usernamePattern.MatchString(in.Username) {
		reject(w, 400, "invalid_username")
		return
	}
	secret := random(20)
	encoded := keyEncoding.EncodeToString(secret)
	ticket, digest := mintToken()
	expires := s.stamp() + 600
	_, err := s.db.ExecContext(r.Context(), `INSERT INTO enrollments(ticket,name,secret,expires) VALUES(?,?,?,?)`, digest, in.Username, s.sealSecret(in.Username, secret), expires)
	clear(secret)
	if err != nil {
		internal(w, err)
		return
	}
	q := url.Values{"secret": {encoded}, "issuer": {s.domain}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	uri := url.URL{Scheme: "otpauth", Host: "totp", Path: "/" + s.domain + ":" + in.Username, RawQuery: q.Encode()}
	write(w, 201, map[string]any{"ticket": ticket, "secret": encoded, "otpauth_uri": uri.String(), "expires_at": expires})
}

func (s *service) activate(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "activate:"+peerAddress(r), 120, 600) {
		return
	}
	var in struct {
		Ticket   string `json:"ticket"`
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, 2048, &in) {
		return
	}
	if !validPassword(in.Password) {
		reject(w, 400, "invalid_password_length")
		return
	}
	digest, ok := tokenDigest(in.Ticket)
	if !ok {
		reject(w, 401, "invalid_credentials")
		return
	}
	var name string
	var encrypted []byte
	err := s.db.QueryRowContext(r.Context(), `SELECT name,secret FROM enrollments WHERE ticket=? AND expires>?`, digest, s.stamp()).Scan(&name, &encrypted)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 401, "invalid_credentials")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if !s.limit(w, r, "ticket:"+hex.EncodeToString(digest), 8, 600) {
		return
	}
	secret, err := s.openSecret(name, encrypted)
	if err != nil {
		internal(w, err)
		return
	}
	step, valid := verifyTOTP(secret, in.Code, s.stamp(), -1)
	clear(secret)
	if !valid {
		reject(w, 401, "invalid_credentials")
		return
	}
	var password []byte
	if in.Password != "" {
		if !s.reservePassword(w) {
			return
		}
		password = newPassword(in.Password)
		<-s.passwords
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(r.Context(), `DELETE FROM enrollments WHERE ticket=? AND expires>?`, digest, s.stamp())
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
		reject(w, 401, "invalid_credentials")
		return
	}
	result, err = tx.ExecContext(r.Context(), `INSERT INTO accounts(name,secret,password,last_step) VALUES(?,?,?,?) ON CONFLICT(name) DO NOTHING`, name, encrypted, password, step)
	if err != nil {
		internal(w, err)
		return
	}
	changed, err = result.RowsAffected()
	if err != nil {
		internal(w, err)
		return
	}
	if changed != 1 {
		reject(w, 409, "username_unavailable")
		return
	}
	s.commitSession(w, r, tx, name, 201)
}

func (s *service) login(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "login:"+peerAddress(r), 300, 300) {
		return
	}
	var in struct {
		Username string `json:"username"`
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, 2048, &in) {
		return
	}
	if !usernamePattern.MatchString(in.Username) || len(in.Password) > 256 {
		reject(w, 401, "invalid_credentials")
		return
	}
	var encrypted, password []byte
	var last int64
	err := s.db.QueryRowContext(r.Context(), `SELECT secret,password,last_step FROM accounts WHERE name=?`, in.Username).Scan(&encrypted, &password, &last)
	found := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		internal(w, err)
		return
	}
	if found && !s.limit(w, r, "user:"+in.Username, 8, 300) {
		return
	}
	if !s.reservePassword(w) {
		return
	}
	passOK := passwordMatches(in.Password, password)
	<-s.passwords
	if !found || !passOK {
		reject(w, 401, "invalid_credentials")
		return
	}
	secret, err := s.openSecret(in.Username, encrypted)
	if err != nil {
		internal(w, err)
		return
	}
	step, valid := verifyTOTP(secret, in.Code, s.stamp(), last)
	clear(secret)
	if !valid {
		reject(w, 401, "invalid_credentials")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(r.Context(), `UPDATE accounts SET last_step=? WHERE name=? AND last_step<? AND password IS ?`, step, in.Username, step, password)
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
		reject(w, 401, "invalid_credentials")
		return
	}
	s.commitSession(w, r, tx, in.Username, 200)
}

func (s *service) commitSession(w http.ResponseWriter, r *http.Request, tx *sql.Tx, name string, status int) {
	token, digest := mintToken()
	expires := s.stamp() + sessionLifetime
	_, err := tx.ExecContext(r.Context(), `DELETE FROM sessions WHERE token IN (SELECT token FROM sessions WHERE owner=? ORDER BY expires DESC, rowid DESC LIMIT -1 OFFSET 7)`, name)
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO sessions(token,owner,expires) VALUES(?,?,?)`, digest, name, expires)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	write(w, status, map[string]any{"username": name, "token": token, "expires_at": expires})
}

func (s *service) authorize(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		digest, valid := tokenDigest(raw)
		if !ok || !valid {
			w.Header().Set("WWW-Authenticate", "Bearer")
			reject(w, 401, "invalid_token")
			return
		}
		sess := session{token: digest}
		err := s.db.QueryRowContext(r.Context(), `SELECT owner,expires FROM sessions WHERE token=? AND expires>?`, digest, s.stamp()).Scan(&sess.owner, &sess.expires)
		if errors.Is(err, sql.ErrNoRows) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			reject(w, 401, "invalid_token")
			return
		}
		if err != nil {
			internal(w, err)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), accountContext{}, sess)))
	}
}

func active(r *http.Request) session { return r.Context().Value(accountContext{}).(session) }

func (s *service) logout(w http.ResponseWriter, r *http.Request) {
	sess := active(r)
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE token=?`, sess.token); err != nil {
		internal(w, err)
		return
	}
	s.notify(sess.owner)
	w.WriteHeader(204)
}

func (s *service) revokeAll(w http.ResponseWriter, r *http.Request) {
	sess := active(r)
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE owner=?`, sess.owner); err != nil {
		internal(w, err)
		return
	}
	s.notify(sess.owner)
	w.WriteHeader(204)
}

func (s *service) changePassword(w http.ResponseWriter, r *http.Request) {
	sess := active(r)
	if !s.limit(w, r, "user:"+sess.owner, 8, 300) {
		return
	}
	var in struct {
		Code    string  `json:"code"`
		Current string  `json:"current_password"`
		New     *string `json:"new_password"`
	}
	if !readJSON(w, r, 4096, &in) {
		return
	}
	if in.New == nil || !validPassword(*in.New) || len(in.Current) > 256 {
		reject(w, 400, "invalid_password_length")
		return
	}
	ctx := r.Context()
	var encrypted, password []byte
	var last int64
	err := s.db.QueryRowContext(ctx, `SELECT secret,password,last_step FROM accounts WHERE name=?`, sess.owner).Scan(&encrypted, &password, &last)
	if err != nil {
		internal(w, err)
		return
	}
	if !s.reservePassword(w) {
		return
	}
	ok := passwordMatches(in.Current, password)
	<-s.passwords
	if !ok {
		reject(w, 401, "invalid_credentials")
		return
	}
	secret, err := s.openSecret(sess.owner, encrypted)
	if err != nil {
		internal(w, err)
		return
	}
	step, valid := verifyTOTP(secret, in.Code, s.stamp(), last)
	clear(secret)
	if !valid {
		reject(w, 401, "invalid_credentials")
		return
	}
	if !s.reservePassword(w) {
		return
	}
	updated := newPassword(*in.New)
	<-s.passwords
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE accounts SET password=?,last_step=? WHERE name=? AND last_step<? AND password IS ?
 AND EXISTS(SELECT 1 FROM sessions WHERE token=? AND expires>?)`, updated, step, sess.owner, step, password, sess.token, s.stamp())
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
		reject(w, 401, "invalid_credentials")
		return
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE owner=?`, sess.owner); err != nil {
		internal(w, err)
		return
	}
	s.commitSession(w, r, tx, sess.owner, 200)
	s.notify(sess.owner)
}
