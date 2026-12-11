package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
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

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS accounts (name TEXT PRIMARY KEY, secret BLOB NOT NULL, password BLOB, last_step INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS enrollments (ticket BLOB PRIMARY KEY, name TEXT NOT NULL, secret BLOB NOT NULL, expires INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS enrollments_expiry ON enrollments(expires);
CREATE TABLE IF NOT EXISTS sessions (token BLOB PRIMARY KEY, owner TEXT NOT NULL REFERENCES accounts(name), expires INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS sessions_owner ON sessions(owner, expires);
CREATE INDEX IF NOT EXISTS sessions_expiry ON sessions(expires);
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
