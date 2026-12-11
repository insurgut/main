package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/argon2"
	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS accounts (name TEXT PRIMARY KEY, secret BLOB NOT NULL, password BLOB, last_step INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS enrollments (ticket BLOB PRIMARY KEY, name TEXT NOT NULL, secret BLOB NOT NULL, expires INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS enrollments_expiry ON enrollments(expires);
CREATE TABLE IF NOT EXISTS sessions (token BLOB PRIMARY KEY, owner TEXT NOT NULL REFERENCES accounts(name), expires INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS sessions_owner ON sessions(owner, expires);
CREATE INDEX IF NOT EXISTS sessions_expiry ON sessions(expires);
CREATE TABLE IF NOT EXISTS profiles (id INTEGER PRIMARY KEY CHECK(id BETWEEN 100 AND 999), owner TEXT NOT NULL UNIQUE REFERENCES accounts(name), show_online INTEGER NOT NULL DEFAULT 0 CHECK(show_online IN (0,1)));
CREATE TABLE IF NOT EXISTS android_keys (owner TEXT PRIMARY KEY REFERENCES accounts(name), encryption TEXT NOT NULL, signature TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS presence_sessions (token BLOB PRIMARY KEY REFERENCES sessions(token) ON DELETE CASCADE, expires INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS presence_expiry ON presence_sessions(expires);
CREATE TABLE IF NOT EXISTS limits (id TEXT PRIMARY KEY, hits INTEGER NOT NULL, expires INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS limits_expiry ON limits(expires);
CREATE TABLE IF NOT EXISTS bundles (owner TEXT PRIMARY KEY REFERENCES accounts(name), identity BLOB NOT NULL, body BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS prekeys (owner TEXT NOT NULL REFERENCES accounts(name), id INTEGER NOT NULL, body BLOB, PRIMARY KEY(owner,id));
CREATE INDEX IF NOT EXISTS available_prekeys ON prekeys(owner,id) WHERE body IS NOT NULL;
CREATE TABLE IF NOT EXISTS files (id TEXT PRIMARY KEY, owner TEXT NOT NULL REFERENCES accounts(name), recipient TEXT NOT NULL REFERENCES accounts(name), size INTEGER NOT NULL, expires INTEGER NOT NULL, ready INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS files_expiry ON files(expires);
CREATE INDEX IF NOT EXISTS files_owner ON files(owner,expires);
CREATE TABLE IF NOT EXISTS messages (seq INTEGER PRIMARY KEY AUTOINCREMENT, sender TEXT NOT NULL REFERENCES accounts(name), recipient TEXT NOT NULL REFERENCES accounts(name), client_id TEXT NOT NULL, body BLOB NOT NULL, attachment TEXT NOT NULL, created INTEGER NOT NULL, UNIQUE(sender,client_id));
CREATE UNIQUE INDEX IF NOT EXISTS messages_attachment ON messages(attachment) WHERE attachment <> '';
CREATE INDEX IF NOT EXISTS messages_sender ON messages(sender,seq);
CREATE INDEX IF NOT EXISTS messages_recipient ON messages(recipient,seq);
CREATE INDEX IF NOT EXISTS messages_participants ON messages(sender,recipient);
`

type service struct {
	db        *sql.DB
	aead      cipher.AEAD
	domain    string
	origin    string
	files     string
	lock      *os.File
	passwords chan struct{}
	uploads   chan struct{}
	sockets   chan struct{}
	now       func() time.Time
	mu        sync.Mutex
	listeners map[string]map[chan struct{}]struct{}
}

type accountContext struct{}
type session struct {
	owner   string
	token   []byte
	expires int64
}

var domainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

func configuration() (string, string, string, error) {
	domain := strings.ToLower(strings.TrimSpace(os.Getenv("CTRLFREE_DOMAIN")))
	origin := strings.TrimRight(strings.TrimSpace(os.Getenv("CTRLFREE_URL")), "/")
	port := os.Getenv("CTRLFREE_PORT")
	if port == "" {
		port = "8000"
	}
	if domain == "" && origin != "" {
		parsed, err := url.Parse(origin)
		if err == nil {
			domain = strings.ToLower(parsed.Hostname())
		}
	}
	if origin == "" {
		origin = "https://" + domain
	}
	parsed, err := url.Parse(origin)
	if err != nil || len(domain) > 253 || !domainPattern.MatchString(domain) || net.ParseIP(domain) != nil ||
		parsed.Scheme != "https" || !strings.EqualFold(parsed.Host, domain) || parsed.User != nil ||
		parsed.Path != "" || parsed.ForceQuery || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", "", errors.New("set CTRLFREE_DOMAIN and CTRLFREE_URL to the same public HTTPS domain")
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return "", "", "", errors.New("invalid CTRLFREE_PORT")
	}
	return domain, "https://" + domain, strconv.Itoa(number), nil
}

func openService(root, domain, origin string) (*service, error) {
	files := filepath.Join(root, "b")
	if err := os.MkdirAll(files, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(root, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(files, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(root, "l"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			lock.Close()
		}
	}()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.New("data directory already in use")
	}
	keyPath := filepath.Join(root, "k")
	dbPath := filepath.Join(root, "s")
	key, err := os.ReadFile(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		if _, statErr := os.Stat(dbPath); !errors.Is(statErr, os.ErrNotExist) {
			return nil, errors.New("account encryption key is missing")
		}
		key = random(32)
		tmp, createErr := os.CreateTemp(root, ".key-")
		if createErr != nil {
			return nil, createErr
		}
		defer os.Remove(tmp.Name())
		_, err = tmp.Write(key)
		if err == nil {
			err = tmp.Sync()
		}
		closeErr := tmp.Close()
		if err == nil {
			err = closeErr
		}
		if err == nil {
			err = os.Rename(tmp.Name(), keyPath)
		}
		if err == nil {
			err = syncDir(root)
		}
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("invalid account encryption key")
	}
	block, err := aes.NewCipher(key)
	clear(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	dsn := (&url.URL{Scheme: "file", Path: dbPath, RawQuery: "_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=busy_timeout(5000)"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	defer func() {
		if !success {
			db.Close()
		}
	}()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(schema); err != nil {
		return nil, err
	}
	if _, err = db.Exec(`INSERT INTO profiles(id,owner)
        SELECT (SELECT COALESCE(max(id),99) FROM profiles) + row_number() OVER (ORDER BY a.rowid), a.name
        FROM accounts a WHERE NOT EXISTS(SELECT 1 FROM profiles p WHERE p.owner=a.name)`); err != nil {
		return nil, err
	}
	if err = os.Chmod(dbPath, 0600); err != nil {
		return nil, err
	}
	s := &service{db: db, aead: aead, domain: domain, origin: origin, files: files, lock: lock, passwords: make(chan struct{}, 2), uploads: make(chan struct{}, 12), sockets: make(chan struct{}, 1024), now: time.Now, listeners: make(map[string]map[chan struct{}]struct{})}
	if err := s.sweep(context.Background(), true); err != nil {
		return nil, err
	}
	success = true
	return s, nil
}

func (s *service) close()       { s.db.Close(); s.lock.Close() }
func (s *service) stamp() int64 { return s.now().Unix() }
func random(n int) []byte       { b := make([]byte, n); rand.Read(b); return b }
func syncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func reject(w http.ResponseWriter, status int, code string) {
	write(w, status, map[string]string{"error": code})
}

func readJSON(w http.ResponseWriter, r *http.Request, max int64, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, max)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	err := d.Decode(v)
	if err == nil {
		if tail := d.Decode(new(any)); tail == io.EOF {
			return true
		} else {
			err = tail
		}
	}
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		reject(w, 413, "too_large")
	} else {
		reject(w, 400, "invalid_json")
	}
	return false
}

func internal(w http.ResponseWriter, err error) {
	if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		log.Print("request operation failed")
	}
	reject(w, 500, "internal_error")
}

func (s *service) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.db.PingContext(r.Context()); err != nil {
			reject(w, 503, "unavailable")
			return
		}
		write(w, 200, map[string]string{"status": "ok"})
	})
	m.HandleFunc("POST /v1/auth/enroll", s.enroll)
	m.HandleFunc("POST /v1/auth/activate", s.activate)
	m.HandleFunc("POST /v1/auth/login", s.login)
	m.HandleFunc("POST /v1/auth/logout", s.authorize(s.logout))
	m.HandleFunc("PUT /v1/auth/password", s.authorize(s.changePassword))
	m.HandleFunc("POST /v1/auth/revoke-all", s.authorize(s.revokeAll))
	m.HandleFunc("PUT /v1/keys", s.authorize(s.putKeys))
	m.HandleFunc("POST /v1/keys/{username}/claim", s.authorize(s.claimKeys))
	m.HandleFunc("POST /v1/messages", s.authorize(s.sendMessage))
	m.HandleFunc("GET /v1/messages", s.authorize(s.messages))
	m.HandleFunc("GET /v1/events", s.authorize(s.events))
	m.HandleFunc("GET /v1/me", s.authorize(s.userProfile))
	m.HandleFunc("PUT /v1/me/encryption-key", s.authorize(s.putAndroidKey))
	m.HandleFunc("GET /v1/encryption-keys/{identifier}", s.authorize(s.androidKey))
	m.HandleFunc("GET /v1/users/{identifier}", s.authorize(s.userProfile))
	m.HandleFunc("GET /v1/users/id/{identifier}", s.authorize(s.userProfile))
	m.HandleFunc("PUT /v1/me/privacy", s.authorize(s.setPrivacy))
	m.HandleFunc("POST /v1/me/presence", s.authorize(s.heartbeat))
	m.HandleFunc("POST /v1/files/{username}", s.authorize(s.upload))
	m.HandleFunc("GET /v1/file/{id}", s.authorize(s.download))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		if !strings.EqualFold(r.Host, s.domain) && !strings.EqualFold(r.Host, s.domain+":443") {
			reject(w, 421, "invalid_host")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != s.origin {
			reject(w, 403, "invalid_origin")
			return
		}
		m.ServeHTTP(w, r)
	})
}

func main() {
	syscall.Umask(0077)
	domain, origin, port, err := configuration()
	if err != nil {
		log.Fatal(err)
	}
	root := os.Getenv("DATA_DIR")
	if root == "" {
		root = "d"
	}
	root, err = filepath.Abs(root)
	if err != nil {
		log.Fatal(err)
	}
	s, err := openService(root, domain, origin)
	if err != nil {
		log.Fatal(err)
	}
	defer s.close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{Addr: "0.0.0.0:" + port, Handler: s.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 3 * time.Minute, WriteTimeout: 3 * time.Minute, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10, BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan error, 1)
	cleaned := make(chan struct{})
	go func() {
		defer close(cleaned)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := s.sweep(ctx, false); err != nil && ctx.Err() == nil {
					log.Print("scheduled cleanup failed")
				}
			}
		}
	}()
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		stop()
		if !errors.Is(err, http.ErrServerClosed) {
			log.Printf("listener failed: %v", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			srv.Close()
		}
	}
	<-cleaned
}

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
	result, err = tx.ExecContext(r.Context(), `INSERT INTO profiles(id,owner)
        SELECT COALESCE(max(id),99)+1,? FROM profiles HAVING COALESCE(max(id),99)<999`, name)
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
		reject(w, 409, "account_id_capacity")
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
	_, err := s.db.ExecContext(ctx, `DELETE FROM enrollments WHERE expires<=?; DELETE FROM sessions WHERE expires<=?; DELETE FROM limits WHERE expires<=?; DELETE FROM presence_sessions WHERE expires<=?`, now, now, now, now)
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

type profileInfo struct {
	ID         int    `json:"id"`
	Username   string `json:"username"`
	Online     *bool  `json:"online"`
	HasChat    bool   `json:"has_chat"`
	KeysReady  bool   `json:"keys_ready"`
	ShowOnline *bool  `json:"show_online,omitempty"`
}

const presenceLifetime = 45

func (s *service) userProfile(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	target := r.PathValue("identifier")
	self := target == ""
	if self {
		target = owner
	}
	if !s.limit(w, r, "profiles:"+owner, 180, 60) {
		return
	}
	const fields = `SELECT p.id,p.owner,p.show_online,
        EXISTS(SELECT 1 FROM presence_sessions live JOIN sessions token ON token.token=live.token
            WHERE token.owner=p.owner AND token.expires>? AND live.expires>?),
        EXISTS(SELECT 1 FROM messages WHERE sender=? AND recipient=p.owner) OR
            EXISTS(SELECT 1 FROM messages WHERE sender=p.owner AND recipient=?),
        (EXISTS(SELECT 1 FROM bundles b WHERE b.owner=p.owner) OR EXISTS(SELECT 1 FROM android_keys k WHERE k.owner=p.owner))
        FROM profiles p WHERE `
	now := s.stamp()
	var row *sql.Row
	id, parseErr := strconv.Atoi(target)
	if strings.HasPrefix(r.Pattern, "GET /v1/users/id/") {
		if len(target) != 3 || parseErr != nil || id < 100 || id > 999 {
			reject(w, 400, "invalid_identifier")
			return
		}
		row = s.db.QueryRowContext(r.Context(), fields+"p.id=?", now, now, owner, owner, id)
	} else if usernamePattern.MatchString(target) {
		row = s.db.QueryRowContext(r.Context(), fields+"p.owner=?", now, now, owner, owner, target)
	} else {
		reject(w, 400, "invalid_identifier")
		return
	}
	var reply profileInfo
	var visible, online bool
	err := row.Scan(&reply.ID, &reply.Username, &visible, &online, &reply.HasChat, &reply.KeysReady)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "user_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if visible {
		reply.Online = &online
	}
	if reply.Username == owner {
		reply.ShowOnline = &visible
		reply.HasChat = false
	}
	write(w, 200, reply)
}

func (s *service) setPrivacy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ShowOnline *bool `json:"show_online"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
	if in.ShowOnline == nil {
		reject(w, 400, "invalid_privacy")
		return
	}
	sess := active(r)
	if !s.limit(w, r, "privacy:"+sess.owner, 30, 60) {
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `UPDATE profiles SET show_online=? WHERE owner=?`, *in.ShowOnline, sess.owner)
	if err == nil && !*in.ShowOnline {
		_, err = tx.ExecContext(ctx, `DELETE FROM presence_sessions WHERE token IN (SELECT token FROM sessions WHERE owner=?)`, sess.owner)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]bool{"show_online": *in.ShowOnline})
}

func (s *service) heartbeat(w http.ResponseWriter, r *http.Request) {
	sess := active(r)
	if !s.limit(w, r, "presence:"+sess.owner, 30, 60) {
		return
	}
	now := s.stamp()
	_, err := s.db.ExecContext(r.Context(), `INSERT INTO presence_sessions(token,expires)
       SELECT token,? FROM sessions s JOIN profiles p ON p.owner=s.owner
       WHERE s.token=? AND s.expires>? AND p.show_online=1
       ON CONFLICT(token) DO UPDATE SET expires=excluded.expires`, now+presenceLifetime, sess.token, now)
	if err != nil {
		internal(w, err)
		return
	}
	w.WriteHeader(204)
}

type androidKeyBundle struct {
	Encryption string `json:"encryption_key"`
	Signature  string `json:"signature_key"`
}

func validPublicBundleField(v string) bool {
	if len(v) < 32 || len(v) > 4096 {
		return false
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(v)
	return err == nil && len(decoded) >= 32 && base64.StdEncoding.EncodeToString(decoded) == v
}

func (s *service) putAndroidKey(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	if !s.limit(w, r, "android_key:"+owner, 15, 3600) {
		return
	}
	var key androidKeyBundle
	if !readJSON(w, r, 9<<10, &key) {
		return
	}
	if !validPublicBundleField(key.Encryption) || !validPublicBundleField(key.Signature) {
		reject(w, 400, "invalid_bundle")
		return
	}
	result, err := s.db.ExecContext(r.Context(), `INSERT INTO android_keys(owner,encryption,signature) VALUES(?,?,?)
        ON CONFLICT(owner) DO UPDATE SET owner=excluded.owner
        WHERE encryption=excluded.encryption AND signature=excluded.signature`, owner, key.Encryption, key.Signature)
	if err != nil {
		internal(w, err)
		return
	}
	n, err := result.RowsAffected()
	if err != nil {
		internal(w, err)
		return
	}
	if n == 0 {
		reject(w, 409, "identity_locked")
		return
	}
	w.WriteHeader(204)
}

func (s *service) androidKey(w http.ResponseWriter, r *http.Request) {
	target := r.PathValue("identifier")
	if !usernamePattern.MatchString(target) {
		reject(w, 400, "invalid_identifier")
		return
	}
	if !s.limit(w, r, "android_lookup:"+active(r).owner, 240, 60) {
		return
	}
	var key androidKeyBundle
	err := s.db.QueryRowContext(r.Context(), `SELECT encryption,signature FROM android_keys WHERE owner=?`, target).Scan(&key.Encryption, &key.Signature)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "keys_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, key)
}
