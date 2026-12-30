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
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/coder/websocket"
	"golang.org/x/crypto/argon2"
	_ "modernc.org/sqlite"
)

const serviceVersion = "0.7.32"

const schema = `
CREATE TABLE IF NOT EXISTS accounts (name TEXT PRIMARY KEY, secret BLOB NOT NULL, password BLOB, last_step INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS enrollments (ticket BLOB PRIMARY KEY, name TEXT NOT NULL, secret BLOB NOT NULL, expires INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS enrollments_expiry ON enrollments(expires);
CREATE TABLE IF NOT EXISTS sessions (token BLOB PRIMARY KEY, owner TEXT NOT NULL REFERENCES accounts(name), expires INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS sessions_owner ON sessions(owner, expires);
CREATE INDEX IF NOT EXISTS sessions_expiry ON sessions(expires);
CREATE TABLE IF NOT EXISTS message_hides (
    cursor INTEGER PRIMARY KEY AUTOINCREMENT, owner INTEGER NOT NULL REFERENCES profiles(id),
    seq INTEGER NOT NULL REFERENCES messages(seq), UNIQUE(owner,seq));
CREATE INDEX IF NOT EXISTS message_hides_owner_cursor ON message_hides(owner,cursor);
CREATE TABLE IF NOT EXISTS chat_mutes (
    owner INTEGER NOT NULL REFERENCES profiles(id), peer INTEGER NOT NULL REFERENCES profiles(id),
    until INTEGER NOT NULL, PRIMARY KEY(owner,peer));
CREATE INDEX IF NOT EXISTS accounts_geography_key ON accounts(replace(name,'_',''));
CREATE TABLE IF NOT EXISTS profiles (id INTEGER PRIMARY KEY CHECK(id BETWEEN 100 AND 99999999), owner TEXT NOT NULL UNIQUE REFERENCES accounts(name), show_online INTEGER NOT NULL DEFAULT 0 CHECK(show_online IN (0,1)));
CREATE TABLE IF NOT EXISTS username_aliases (
 alias TEXT PRIMARY KEY, profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
 position INTEGER NOT NULL CHECK(position BETWEEN 0 AND 2), active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0,1)), UNIQUE(profile_id,position)
);
CREATE TABLE IF NOT EXISTS hidden_canonical_usernames (
 profile_id INTEGER PRIMARY KEY REFERENCES profiles(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS username_alias_geography_key ON username_aliases(replace(alias,'_',''));
CREATE TRIGGER IF NOT EXISTS username_alias_unique AFTER INSERT ON username_aliases
 WHEN EXISTS(SELECT 1 FROM accounts WHERE name=NEW.alias)
 BEGIN SELECT RAISE(ABORT,'username unavailable'); END;
CREATE TRIGGER IF NOT EXISTS username_canonical_insert_unique BEFORE INSERT ON accounts
 WHEN EXISTS(SELECT 1 FROM username_aliases WHERE alias=NEW.name)
 BEGIN SELECT RAISE(ABORT,'username unavailable'); END;
CREATE TRIGGER IF NOT EXISTS username_canonical_update_unique BEFORE UPDATE OF name ON accounts
 WHEN EXISTS(SELECT 1 FROM username_aliases WHERE alias=NEW.name)
 BEGIN SELECT RAISE(ABORT,'username unavailable'); END;
CREATE TABLE IF NOT EXISTS android_keys (owner TEXT PRIMARY KEY REFERENCES accounts(name), encryption TEXT NOT NULL, signature TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS login_steps (ticket BLOB PRIMARY KEY, owner TEXT NOT NULL REFERENCES accounts(name), expires INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS login_steps_expiration ON login_steps(expires);
CREATE TABLE IF NOT EXISTS profile_palette (owner TEXT PRIMARY KEY REFERENCES accounts(name) ON DELETE CASCADE, options TEXT NOT NULL DEFAULT '{}', portrait_url TEXT NOT NULL DEFAULT '', expires INTEGER NOT NULL DEFAULT 0, colors TEXT NOT NULL DEFAULT '[]', portrait BLOB, portrait_credit TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS profile_details (owner TEXT PRIMARY KEY REFERENCES accounts(name), nickname TEXT NOT NULL DEFAULT '', avatar BLOB);
CREATE TABLE IF NOT EXISTS profile_appearance (owner TEXT PRIMARY KEY REFERENCES accounts(name), background BLOB, text_x REAL NOT NULL DEFAULT 0.5 CHECK(text_x BETWEEN 0 AND 1), text_y REAL NOT NULL DEFAULT 0.72 CHECK(text_y BETWEEN 0 AND 1));
CREATE TABLE IF NOT EXISTS profile_style (owner TEXT PRIMARY KEY REFERENCES accounts(name) ON UPDATE CASCADE ON DELETE CASCADE, avatar_radius INTEGER NOT NULL DEFAULT 46 CHECK(avatar_radius BETWEEN 0 AND 46), cover_radius INTEGER NOT NULL DEFAULT 36 CHECK(cover_radius BETWEEN 0 AND 36), name_font INTEGER NOT NULL DEFAULT 0 CHECK(name_font BETWEEN 0 AND 2), username_font INTEGER NOT NULL DEFAULT 0 CHECK(username_font BETWEEN 0 AND 2), username_contrast INTEGER NOT NULL DEFAULT 0 CHECK(username_contrast BETWEEN 0 AND 2));
CREATE TABLE IF NOT EXISTS profile_layout (owner TEXT PRIMARY KEY REFERENCES accounts(name), avatar_x REAL NOT NULL DEFAULT 0.5, avatar_y REAL NOT NULL DEFAULT 0.34, name_x REAL NOT NULL DEFAULT 0.5, name_y REAL NOT NULL DEFAULT 0.66, username_x REAL NOT NULL DEFAULT 0.5, username_y REAL NOT NULL DEFAULT 0.78);
CREATE TABLE IF NOT EXISTS service_migrations (id TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS profile_privacy (
 owner TEXT PRIMARY KEY REFERENCES accounts(name), presence TEXT NOT NULL, avatar TEXT NOT NULL, background TEXT NOT NULL,
 status TEXT NOT NULL, bio TEXT NOT NULL, calls TEXT NOT NULL, about TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS profile_blocks (
 owner INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
 blocked INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
 CHECK(owner <> blocked), PRIMARY KEY(owner, blocked)
);
CREATE TABLE IF NOT EXISTS profile_inbound_privacy (
 owner INTEGER PRIMARY KEY REFERENCES profiles(id) ON DELETE CASCADE,
 allow_new_chats INTEGER NOT NULL DEFAULT 1 CHECK(allow_new_chats IN (0,1))
);
CREATE TABLE IF NOT EXISTS profile_status (owner TEXT PRIMARY KEY REFERENCES accounts(name), mode TEXT NOT NULL DEFAULT 'auto', emoji TEXT NOT NULL DEFAULT '', last_active INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS android_keys_v3 (owner TEXT PRIMARY KEY REFERENCES accounts(name), encryption TEXT NOT NULL, signature TEXT NOT NULL);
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
CREATE TABLE IF NOT EXISTS message_versions (seq INTEGER PRIMARY KEY REFERENCES messages(seq), revision INTEGER NOT NULL, deleted INTEGER NOT NULL, changed_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS message_changes (cursor INTEGER PRIMARY KEY AUTOINCREMENT, seq INTEGER NOT NULL REFERENCES messages(seq), sender TEXT NOT NULL, recipient TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS changes_sender ON message_changes(sender,cursor);
CREATE INDEX IF NOT EXISTS changes_recipient ON message_changes(recipient,cursor);
CREATE UNIQUE INDEX IF NOT EXISTS messages_attachment ON messages(attachment) WHERE attachment <> '';
CREATE INDEX IF NOT EXISTS messages_sender ON messages(sender,seq);
CREATE INDEX IF NOT EXISTS messages_recipient ON messages(recipient,seq);
CREATE INDEX IF NOT EXISTS messages_participants ON messages(sender,recipient);
CREATE TABLE IF NOT EXISTS chat_reads (
 owner INTEGER NOT NULL REFERENCES profiles(id), peer INTEGER NOT NULL REFERENCES profiles(id),
 seq INTEGER NOT NULL, PRIMARY KEY(owner,peer)
);
CREATE TABLE IF NOT EXISTS chat_unread (
 owner INTEGER NOT NULL REFERENCES profiles(id), peer INTEGER NOT NULL REFERENCES profiles(id),
 PRIMARY KEY(owner,peer)
);
CREATE TABLE IF NOT EXISTS chat_typing (
 owner INTEGER NOT NULL REFERENCES profiles(id), peer INTEGER NOT NULL REFERENCES profiles(id),
 expires INTEGER NOT NULL, PRIMARY KEY(owner,peer)
);
CREATE INDEX IF NOT EXISTS chat_typing_expiry ON chat_typing(expires);
CREATE INDEX IF NOT EXISTS chat_reads_peer ON chat_reads(peer,owner);
CREATE TABLE IF NOT EXISTS chat_pins (
 owner INTEGER NOT NULL REFERENCES profiles(id), peer INTEGER NOT NULL REFERENCES profiles(id),
 seq INTEGER NOT NULL REFERENCES messages(seq), PRIMARY KEY(owner,peer)
);
CREATE TABLE IF NOT EXISTS chat_reactions (
 seq INTEGER NOT NULL REFERENCES messages(seq), owner INTEGER NOT NULL REFERENCES profiles(id),
 emoji TEXT NOT NULL, PRIMARY KEY(seq,owner)
);
CREATE TABLE IF NOT EXISTS message_replies (
 seq INTEGER PRIMARY KEY REFERENCES messages(seq), target INTEGER NOT NULL REFERENCES messages(seq)
);
CREATE TABLE IF NOT EXISTS chat_folder_settings (
 owner INTEGER PRIMARY KEY REFERENCES profiles(id), revision INTEGER NOT NULL, body BLOB NOT NULL
);
`

type service struct {
	db              *sql.DB
	aead            cipher.AEAD
	domain          string
	origin          string
	files           string
	lock            *os.File
	passwords       chan struct{}
	uploads         chan struct{}
	sockets         chan struct{}
	now             func() time.Time
	mu              sync.Mutex
	listeners       map[string]map[chan struct{}]struct{}
	calls           callBroker
	voiceRooms      communityMixer
	apkCache        apkCache
	profileCapacity int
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
	if _, err = db.Exec(schema + storySchema + identityRecoverySchema + spaceSchema + discussionEncryptedSchema + discussionDirectorySchema + discussionCustomPermissionsSchema + namedRoleSchema + communitySchema + discussionNoticeSchema + paletteSourceSchema + publicProfileIDSchema); err != nil {
		return nil, err
	}
	profileCapacity, err := prepareProfileCapacity(context.Background(), db)
	if err != nil {
		return nil, err
	}
	if err = migrateUsernameAliasState(db); err != nil {
		db.Close()
		return nil, err
	}
	if _, err = db.Exec(`INSERT INTO profiles(id,owner)
        SELECT (SELECT COALESCE(max(id),99) FROM profiles) + row_number() OVER (ORDER BY a.rowid), a.name
        FROM accounts a WHERE NOT EXISTS(SELECT 1 FROM profiles p WHERE p.owner=a.name)`); err != nil {
		return nil, err
	}
	if err = migratePublicProfileIDs(context.Background(), db); err != nil {
		return nil, err
	}
	if err = migrateProfilePrivacy(context.Background(), db); err != nil {
		return nil, err
	}
	if err = os.Chmod(dbPath, 0600); err != nil {
		return nil, err
	}
	s := &service{db: db, aead: aead, domain: domain, origin: origin, files: files, lock: lock, passwords: make(chan struct{}, 2), uploads: make(chan struct{}, 12), sockets: make(chan struct{}, 1024), now: time.Now, listeners: make(map[string]map[chan struct{}]struct{}), profileCapacity: profileCapacity}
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

func (s *service) bindRoutes(route func(string, http.HandlerFunc)) {
	s.bindGIFRoutes(route)
	s.bindStoryRoutes(route)
	s.bindDiscussionRoutes(route)
	s.bindDiscussionEncryptedRoutes(route)
	s.bindDiscussionNoticeRoutes(route)
	s.bindDiscussionDirectoryRoutes(route)
	s.bindCallRoutes(route)
	route("GET /v1/app-update", s.handleAppUpdate)
	route("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.db.PingContext(r.Context()); err != nil {
			reject(w, 503, "unavailable")
			return
		}
		if r.URL.Query().Get("catalog_check") == "1" {
			// Fixed public probes only, with no account or nickname availability data.
			matches := make(map[string]int, 3)
			for _, username := range []string{"warsaw", "moskva", "kuala_lumpur"} {
				options, ok, _ := localGeography(username)
				if ok {
					matches[username] = len(options.Palettes)
				}
			}
			write(w, 200, map[string]any{"status": "ok", "version": serviceVersion, "city_palettes": matches, "profile_id_capacity": s.profileCapacity})
			return
		}
		write(w, 200, map[string]any{"status": "ok", "version": serviceVersion, "profile_id_capacity": s.profileCapacity})
	})
	route("POST /v1/auth/enroll", s.enroll)
	route("POST /v1/auth/activate", s.activate)
	route("POST /v1/auth/login", s.login)
	route("POST /v1/auth/login/start", s.stepLogin)
	route("POST /v1/auth/login/password", s.finishLogin)
	route("GET /v1/avatars/{identifier}", s.avatar)
	route("GET /v1/profile-backgrounds/{identifier}", s.profileBackground)
	route("PUT /v1/me/avatar", s.authorize(s.putAvatar))
	route("DELETE /v1/me/avatar", s.authorize(s.deleteAvatar))
	route("PUT /v1/me/profile/background", s.authorize(s.putProfileBackground))
	route("DELETE /v1/me/profile/background", s.authorize(s.deleteProfileBackground))
	route("PUT /v1/me/profile/layout", s.authorize(s.setProfileLayout))
	route("GET /v1/me/profile/palette", s.authorize(s.profilePaletteEligibility))
	route("POST /v1/me/profile/palette", s.authorize(s.previewProfilePalette))
	route("PUT /v1/me/profile/palette", s.authorize(s.saveProfilePalette))
	route("PUT /v1/me/status", s.authorize(s.setProfileStatus))
	route("PUT /v1/me/username", s.authorize(s.setUsername))
	route("GET /v1/me/usernames", s.authorize(s.getPublicUsernames))
	route("PUT /v1/me/usernames", s.authorize(s.setPublicUsernames))
	route("PUT /v1/me/nickname", s.authorize(s.setNickname))
	route("POST /v1/auth/logout", s.authorize(s.logout))
	route("PUT /v1/auth/password", s.authorize(s.changePassword))
	route("POST /v1/auth/revoke-all", s.authorize(s.revokeAll))
	route("GET /v1/me/sessions", s.authorize(s.listSessions))
	route("DELETE /v1/me/sessions/{id}", s.authorize(s.revokeSession))
	route("POST /v1/me/sessions/revoke-others", s.authorize(s.revokeOtherSessions))
	route("PUT /v1/keys", s.authorize(s.putKeys))
	route("POST /v1/keys/{username}/claim", s.authorize(s.claimKeys))
	route("POST /v1/messages", s.authorize(s.sendMessage))
	route("POST /v1/messages/batch", s.authorize(s.sendMessageBatch))
	route("GET /v1/messages", s.authorize(s.messages))
	route("GET /v1/chats/state", s.authorize(s.chatState))
	route("GET /v1/me/chat-folders", s.authorize(s.getChatFolders))
	route("PUT /v1/me/chat-folders", s.authorize(s.putChatFolders))
	route("PUT /v1/me/chat-reads", s.authorize(s.markManyChatsRead))
	route("PUT /v1/chats/{username}/read", s.authorize(s.markChatRead))
	route("PUT /v1/chats/{username}/unread", s.authorize(s.setChatUnread))
	route("PUT /v1/chats/{username}/typing", s.authorize(s.setChatTyping))
	route("PUT /v1/chats/{username}/mute", s.authorize(s.setChatMute))
	route("GET /v1/me/hidden-messages", s.authorize(s.hiddenMessages))
	route("DELETE /v1/me/messages/{seq}", s.authorize(s.hideMessage))
	route("PUT /v1/messages/{seq}/reaction", s.authorize(s.setReaction))
	route("PUT /v1/messages/{seq}/pin", s.authorize(s.setMessagePin))
	route("GET /v1/messages/changes", s.authorize(s.messageChanges))
	route("PATCH /v1/messages/{seq}", s.authorize(s.changeMessage))
	route("POST /v1/messages/{seq}/edit", s.authorize(s.changeMessage))
	route("DELETE /v1/messages/{seq}", s.authorize(s.changeMessage))
	route("PUT /v1/me/encryption-key/v3", s.authorize(s.putAndroidKey))
	route("POST /v1/me/encryption-key/recover", s.authorize(s.recoverAndroidIdentity))
	route("GET /v1/encryption-keys/v3/{identifier}", s.authorize(s.androidKey))
	route("GET /v1/events", s.authorize(s.events))
	route("GET /v1/me", s.authorize(s.userProfile))
	route("PUT /v1/me/encryption-key", s.authorize(s.putAndroidKey))
	route("GET /v1/encryption-keys/{identifier}", s.authorize(s.androidKey))
	route("GET /v1/users/{identifier}", s.authorize(s.userProfile))
	route("GET /v1/users/id/{identifier}", s.authorize(s.userProfile))
	routingOwnerBlocks(s, route)
	route("GET /v1/me/privacy", s.authorize(s.profilePrivacySettings))
	route("PUT /v1/me/privacy", s.authorize(s.setPrivacy))
	route("POST /v1/me/presence", s.authorize(s.heartbeat))
	route("POST /v1/files/{username}", s.authorize(s.upload))
	route("GET /v1/file/{id}", s.authorize(s.download))
}

// servingOrigin accepts only exact public names routed to this installation.
func (s *service) servingOrigin(host string) string {
	name := strings.TrimSuffix(strings.ToLower(host), ":443")
	if name == s.domain {
		return s.origin
	}
	switch s.domain {
	case "main.ctrlfr.ee", "ye-chat.ru", "api.ye-chat.ru":
		switch name {
		case "main.ctrlfr.ee", "ye-chat.ru", "api.ye-chat.ru":
			return "https://" + name
		}
	}
	return ""
}

func (s *service) routes() http.Handler {
	mux, route := compactRouter()
	s.bindRoutes(route)
	mux.HandleFunc("GET /admin/v1/profiles/{id}", s.profileAdmin)
	mux.HandleFunc("PATCH /admin/v1/profiles/{id}", s.profileAdmin)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		origin := s.servingOrigin(r.Host)
		if origin == "" {
			reject(w, 421, "invalid_host")
			return
		}
		if supplied := r.Header.Get("Origin"); supplied != "" && supplied != origin {
			reject(w, 403, "invalid_origin")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/downloads/") {
			s.apkDownload(w, r)
			return
		}
		if s.publicLink(w, r) {
			return
		}
		mux.ServeHTTP(w, r)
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
				s.calls.sweep(s.stamp())
				if err := s.sweep(ctx, false); err != nil && ctx.Err() == nil {
					log.Print("scheduled cleanup failed")
				}
			}
		}
	}()
	go func() { done <- srv.ListenAndServe() }()
	s.prewarmClientAPK()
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
	const issuer = "yeчат"
	q := url.Values{"secret": {encoded}, "issuer": {issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	uri := url.URL{Scheme: "otpauth", Host: "totp", Path: "/" + issuer + ":" + in.Username, RawQuery: q.Encode()}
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
	if !allowCityClaim(w, r.Context(), tx, name, "") {
		return
	}
	result, err = tx.ExecContext(r.Context(), `INSERT INTO accounts(name,secret,password,last_step) SELECT ?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM username_aliases WHERE alias=?) ON CONFLICT(name) DO NOTHING`, name, encrypted, password, step, name)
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
        SELECT COALESCE(max(id),99)+1,? FROM profiles HAVING COALESCE(max(id),99)<?`, name, s.profileCapacity)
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
	var newProfileID int64
	if err := tx.QueryRowContext(r.Context(), "SELECT id FROM profiles WHERE owner=?", name).Scan(&newProfileID); err != nil {
		internal(w, err)
		return
	}
	if _, err := assignPublicProfileID(r.Context(), tx, newProfileID); err != nil {
		internal(w, err)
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

func (s *service) commitSession(w http.ResponseWriter, r *http.Request, tx *sql.Tx, name string, status int, recovery ...bool) {
	token, digest := mintToken()
	wantsRecovery := len(recovery) == 1 && recovery[0]
	expires := s.stamp() + sessionLifetime
	var err error
	if wantsRecovery {
		expires = s.stamp() + 180
	} else {
		_, err = tx.ExecContext(r.Context(), `DELETE FROM sessions WHERE token IN (SELECT token FROM sessions WHERE owner=? ORDER BY expires DESC, rowid DESC LIMIT -1 OFFSET 7)`, name)
	}
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO sessions(token,owner,expires) VALUES(?,?,?)`, digest, name, expires)
	}
	if err == nil && wantsRecovery {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO identity_recovery_grants(token,expires) VALUES(?,?)`, digest, s.stamp()+180)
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
	if _, err = tx.ExecContext(ctx, `DELETE FROM login_steps WHERE owner=?`, sess.owner); err != nil {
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
	if key.ID <= 0 || key.ID > 2147483647 || len(key.Key) < 16 || len(key.Key) > 4096 {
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
	seen, seenPQ := make(map[int64]bool), make(map[int64]bool)
	for _, pair := range bundle.OneTime {
		if !validKey(pair.Curve, false) || !validKey(pair.PQ, true) || pair.PQ.ID == bundle.LastResort.ID ||
			seen[pair.Curve.ID] || seenPQ[pair.PQ.ID] {
			reject(w, 400, "invalid_prekey")
			return
		}
		seen[pair.Curve.ID] = true
		seenPQ[pair.PQ.ID] = true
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
	owner := active(r).owner
	if !s.limit(w, r, "claims:"+owner, 120, 3600) {
		return
	}
	target, ok := s.resolvePeerAddress(w, r, r.PathValue("username"), "invalid_recipient", "keys_unavailable")
	if !ok {
		return
	}
	if owner == target {
		reject(w, 400, "invalid_recipient")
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
	ReplyTo    int64  `json:"reply_to,omitempty"`
	Revision   int64  `json:"revision,omitempty"`
	EditedAt   int64  `json:"edited_at,omitempty"`
	Deleted    bool   `json:"deleted,omitempty"`
	Created    int64  `json:"created_at"`
}

const messageColumns = "seq,sender,recipient,client_id,body,attachment,created"

func (s *service) chatState(w http.ResponseWriter, r *http.Request) {
	ctx, owner := r.Context(), active(r).owner
	peer := r.URL.Query().Get("peer")
	if peer != "" {
		resolved, ok := s.resolvePeerAddress(w, r, peer, "invalid_peer", "chat_unavailable")
		if !ok {
			return
		}
		peer = resolved
		if peer == owner {
			reject(w, 400, "invalid_peer")
			return
		}
	}
	type readMark struct {
		Peer string `json:"peer"`
		Seq  int64  `json:"seq"`
		Mine bool   `json:"mine"`
	}
	type reaction struct {
		Seq   int64  `json:"seq"`
		Emoji string `json:"emoji"`
		Mine  bool   `json:"mine"`
	}
	reads, reactions := []readMark{}, []reaction{}
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.owner, c.seq, 1 FROM chat_reads c JOIN profiles p ON p.id=c.peer WHERE c.owner=(SELECT id FROM profiles WHERE owner=?)
		UNION ALL
		SELECT p.owner, c.seq, 0 FROM chat_reads c JOIN profiles p ON p.id=c.owner WHERE c.peer=(SELECT id FROM profiles WHERE owner=?)
		AND NOT EXISTS (SELECT 1 FROM profile_blocks b
		  WHERE (b.owner=c.owner AND b.blocked=c.peer) OR (b.owner=c.peer AND b.blocked=c.owner))`, owner, owner)
	if err != nil {
		internal(w, err)
		return
	}
	for rows.Next() {
		var mark readMark
		if err = rows.Scan(&mark.Peer, &mark.Seq, &mark.Mine); err != nil {
			break
		}
		reads = append(reads, mark)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		internal(w, err)
		return
	}
	var pinned int64
	if peer != "" {
		err = s.db.QueryRowContext(ctx, `
			SELECT p.seq FROM chat_pins p
			LEFT JOIN message_versions v ON v.seq=p.seq
			WHERE p.owner=(SELECT id FROM profiles WHERE owner=?) AND p.peer=(SELECT id FROM profiles WHERE owner=?)
			AND coalesce(v.deleted,0)=0`, owner, peer).Scan(&pinned)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			internal(w, err)
			return
		}
		rows, err = s.db.QueryContext(ctx, `
			SELECT m.seq,c.emoji,p.owner=? FROM messages m
			JOIN chat_reactions c ON c.seq=m.seq JOIN profiles p ON p.id=c.owner
			LEFT JOIN message_versions v ON v.seq=m.seq
			WHERE ((m.sender=? AND m.recipient=?) OR (m.sender=? AND m.recipient=?))
			AND coalesce(v.deleted,0)=0 ORDER BY m.seq DESC LIMIT 1000`, owner, owner, peer, peer, owner)
		if err != nil {
			internal(w, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var item reaction
			if err = rows.Scan(&item.Seq, &item.Emoji, &item.Mine); err != nil {
				internal(w, err)
				return
			}
			reactions = append(reactions, item)
		}
		if err = rows.Err(); err != nil {
			internal(w, err)
			return
		}
	}
	peerIDs := map[string]int{}
	peerRows, err := s.db.QueryContext(ctx, `
		SELECT p.owner,p.id FROM profiles p JOIN (
			SELECT recipient AS peer FROM messages WHERE sender=?
			UNION SELECT sender FROM messages WHERE recipient=?
		) visible ON visible.peer=p.owner`, owner, owner)
	if err != nil {
		internal(w, err)
		return
	}
	for peerRows.Next() {
		var handle string
		var id int
		if err = peerRows.Scan(&handle, &id); err != nil {
			break
		}
		peerIDs[handle] = id
	}
	if err == nil {
		err = peerRows.Err()
	}
	peerRows.Close()
	if err != nil {
		internal(w, err)
		return
	}
	folders, err := s.loadChatFolders(ctx, owner)
	if err != nil {
		internal(w, err)
		return
	}
	mutes, err := s.chatMutes(ctx, owner)
	if err != nil {
		internal(w, err)
		return
	}
	unread, typing, err := s.chatActivity(ctx, owner, peer)
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]any{"reads": reads, "reactions": reactions, "pinned": pinned, "chat_folders": folders, "chat_peer_ids": peerIDs, "chat_mutes": mutes, "chat_unread": unread, "typing": typing})
}

type chatFolder struct {
	ID           int    `json:"id"`
	Title        string `json:"title"`
	Icon         string `json:"icon"`
	Color        int    `json:"color"`
	IncludeAll   bool   `json:"include_all"`
	HideRead     bool   `json:"hide_read"`
	HideArchived bool   `json:"hide_archived"`
	Included     []int  `json:"included"`
	Excluded     []int  `json:"excluded"`
	Pinned       []int  `json:"pinned"`
}

type chatFolders struct {
	Revision    int64        `json:"revision"`
	AllPosition int          `json:"all_position"`
	TabStyle    string       `json:"tab_style"`
	Counters    bool         `json:"counters"`
	EditButton  bool         `json:"edit_button"`
	Folders     []chatFolder `json:"folders"`
}

func (s *service) loadChatFolders(ctx context.Context, owner string) (chatFolders, error) {
	result := chatFolders{TabStyle: "text", Counters: true, EditButton: true, Folders: []chatFolder{}}
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT body FROM chat_folder_settings WHERE owner=(SELECT id FROM profiles WHERE owner=?)`, owner).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	err = json.Unmarshal(data, &result)
	return result, err
}

func (s *service) getChatFolders(w http.ResponseWriter, r *http.Request) {
	settings, err := s.loadChatFolders(r.Context(), active(r).owner)
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, settings)
}

func (s *service) markManyChatsRead(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	if !s.limit(w, r, "chat-state:"+owner, 240, 60) {
		return
	}
	var in struct {
		Seqs []int64 `json:"seqs"`
	}
	if !readJSON(w, r, 32<<10, &in) {
		return
	}
	if len(in.Seqs) == 0 || len(in.Seqs) > 900 {
		reject(w, 400, "invalid_read_marker")
		return
	}
	for _, seq := range in.Seqs {
		if seq <= 0 {
			reject(w, 400, "invalid_read_marker")
			return
		}
	}
	data, err := json.Marshal(in.Seqs)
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
	_, err = tx.ExecContext(r.Context(), `INSERT INTO chat_reads(owner,peer,seq)
		SELECT receiver.id,sender.id,max(m.seq) FROM messages m
		JOIN profiles receiver ON receiver.owner=m.recipient JOIN profiles sender ON sender.owner=m.sender
		WHERE m.recipient=? AND m.seq IN (SELECT value FROM json_each(?))
		GROUP BY receiver.id,sender.id
		ON CONFLICT(owner,peer) DO UPDATE SET seq=max(seq,excluded.seq)`, owner, string(data))
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `DELETE FROM chat_unread
			WHERE owner=(SELECT id FROM profiles WHERE owner=?)
			AND peer IN (
				SELECT sender.id FROM messages m JOIN profiles sender ON sender.owner=m.sender
				WHERE m.recipient=? AND m.seq IN (SELECT value FROM json_each(?))
			)`, owner, owner, string(data))
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	s.notify(owner)
	w.WriteHeader(204)
}

func (settings *chatFolders) validate() bool {
	if settings.Revision < 0 || settings.Revision >= 1<<53 || settings.Folders == nil ||
		len(settings.Folders) > 20 || settings.AllPosition < 0 || settings.AllPosition > len(settings.Folders) {
		return false
	}
	switch settings.TabStyle {
	case "text", "icon", "icon_text":
	default:
		return false
	}
	ids := make(map[int]bool, len(settings.Folders))
	for i := range settings.Folders {
		f := &settings.Folders[i]
		f.Title = strings.TrimSpace(f.Title)
		n := len([]rune(f.Title))
		if f.ID <= 0 || f.ID > 2147483647 || ids[f.ID] || n < 1 || n > 12 ||
			strings.ContainsFunc(f.Title, unicode.IsControl) || f.Color < -1 || f.Color > 6 ||
			(!f.IncludeAll && len(f.Included) == 0 && len(f.Pinned) == 0) {
			return false
		}
		ids[f.ID] = true
		switch f.Icon {
		case "Folder", "Work", "Personal", "Unread", "Favorite", "Study", "Games", "Travel":
		default:
			return false
		}
		for _, members := range [][]int{f.Included, f.Excluded, f.Pinned} {
			if len(members) > 200 {
				return false
			}
			seen := make(map[int]bool, len(members))
			for _, id := range members {
				if id < 100 || id > maxInternalProfileID || seen[id] {
					return false
				}
				seen[id] = true
			}
		}
	}
	return true
}

func (s *service) putChatFolders(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	if !s.limit(w, r, "folders:"+owner, 120, 60) {
		return
	}
	var settings chatFolders
	if !readJSON(w, r, 160<<10, &settings) {
		return
	}
	if !settings.validate() {
		reject(w, 400, "invalid_folders")
		return
	}
	expected := settings.Revision
	settings.Revision++
	body, err := json.Marshal(settings)
	if err != nil {
		internal(w, err)
		return
	}
	// Revision zero inserts the first state; later updates only replace the revision the client edited.
	result, err := s.db.ExecContext(r.Context(), `INSERT INTO chat_folder_settings(owner,revision,body)
		SELECT id,?,? FROM profiles WHERE owner=? AND (?=0 OR EXISTS(
			SELECT 1 FROM chat_folder_settings WHERE owner=profiles.id AND revision=?))
		ON CONFLICT(owner) DO UPDATE SET revision=excluded.revision,body=excluded.body
		WHERE chat_folder_settings.revision=?`, settings.Revision, body, owner, expected, expected, expected)
	if err != nil {
		internal(w, err)
		return
	}
	if count, _ := result.RowsAffected(); count != 1 {
		reject(w, 409, "folder_revision_conflict")
		return
	}
	s.notify(owner)
	write(w, 200, settings)
}

func (s *service) markChatRead(w http.ResponseWriter, r *http.Request) {
	owner, peer := active(r).owner, r.PathValue("username")
	if !s.limit(w, r, "chat-state:"+owner, 240, 60) {
		return
	}
	var in struct {
		Seq int64 `json:"seq"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
	resolved, ok := s.resolvePeerAddress(w, r, peer, "invalid_read_marker", "chat_unavailable")
	if !ok {
		return
	}
	peer = resolved
	if in.Seq <= 0 || peer == owner {
		reject(w, 400, "invalid_read_marker")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(r.Context(), `
		INSERT INTO chat_reads(owner,peer,seq)
		SELECT receiver.id,sender.id,m.seq FROM messages m
		JOIN profiles receiver ON receiver.owner=m.recipient JOIN profiles sender ON sender.owner=m.sender
		WHERE m.seq=? AND m.sender=? AND m.recipient=?
		ON CONFLICT(owner,peer) DO UPDATE SET seq=max(seq,excluded.seq)`, in.Seq, peer, owner)
	if err != nil {
		internal(w, err)
		return
	}
	if count, _ := result.RowsAffected(); count == 0 {
		reject(w, 404, "message_unavailable")
		return
	}
	if _, err = tx.ExecContext(r.Context(), `DELETE FROM chat_unread
		WHERE owner=(SELECT id FROM profiles WHERE owner=?)
		AND peer=(SELECT id FROM profiles WHERE owner=?)
	`, owner, peer); err != nil {
		internal(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	s.notify(owner)
	s.notify(peer)
	w.WriteHeader(204)
}

func (s *service) setReaction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Emoji *string `json:"emoji"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
	if in.Emoji == nil {
		reject(w, 400, "invalid_reaction")
		return
	}
	switch *in.Emoji {
	case "", "❤️", "👍", "👎", "🔥", "😂", "😮", "😢", "🎉", "🤔", "👏":
	default:
		reject(w, 400, "invalid_reaction")
		return
	}
	s.changeChatMessageState(w, r, true, func(ctx context.Context, tx *sql.Tx, owner, _ int64, seq int64) error {
		var err error
		if *in.Emoji == "" {
			_, err = tx.ExecContext(ctx, `DELETE FROM chat_reactions WHERE seq=? AND owner=?`, seq, owner)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO chat_reactions(seq,owner,emoji) VALUES(?,?,?)
				ON CONFLICT(seq,owner) DO UPDATE SET emoji=excluded.emoji`, seq, owner, *in.Emoji)
		}
		return err
	})
}

func (s *service) setMessagePin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Pinned *bool `json:"pinned"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
	if in.Pinned == nil {
		reject(w, 400, "invalid_pin")
		return
	}
	s.changeChatMessageState(w, r, false, func(ctx context.Context, tx *sql.Tx, owner, peer, seq int64) error {
		var err error
		if *in.Pinned {
			_, err = tx.ExecContext(ctx, `INSERT INTO chat_pins(owner,peer,seq) VALUES(?,?,?)
				ON CONFLICT(owner,peer) DO UPDATE SET seq=excluded.seq`, owner, peer, seq)
		} else {
			_, err = tx.ExecContext(ctx, `DELETE FROM chat_pins WHERE owner=? AND peer=? AND seq=?`, owner, peer, seq)
		}
		return err
	})
}

func (s *service) changeChatMessageState(w http.ResponseWriter, r *http.Request, shared bool, change func(context.Context, *sql.Tx, int64, int64, int64) error) {
	ctx, owner := r.Context(), active(r).owner
	if !s.limit(w, r, "chat-state:"+owner, 240, 60) {
		return
	}
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil || seq <= 0 {
		reject(w, 400, "invalid_message")
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	var ownerID, peerID int64
	var peer string
	err = tx.QueryRowContext(ctx, `
		SELECT p.id, other.id, other.owner FROM messages m JOIN profiles p ON p.owner=?
		JOIN profiles other ON other.owner=CASE WHEN m.sender=p.owner THEN m.recipient ELSE m.sender END
		LEFT JOIN message_versions v ON v.seq=m.seq
		WHERE m.seq=? AND (m.sender=p.owner OR m.recipient=p.owner) AND coalesce(v.deleted,0)=0`, owner, seq).Scan(&ownerID, &peerID, &peer)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "message_unavailable")
		return
	}
	if err == nil && shared {
		var blocked bool
		blocked, err = profilePairBlocked(ctx, tx, owner, peer)
		if blocked && err == nil {
			reject(w, http.StatusForbidden, "communication_unavailable")
			return
		}
	}
	if err == nil {
		err = change(ctx, tx, ownerID, peerID, seq)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	s.notify(owner)
	if shared {
		s.notify(peer)
	}
	w.WriteHeader(204)
}

type outgoingMessage struct {
	Recipient    string `json:"recipient"`
	RecipientID  string `json:"recipient_id"`
	ClientID     string `json:"client_id"`
	Ciphertext   []byte `json:"ciphertext"`
	Attachment   string `json:"attachment_id"`
	ReplyTo      int64  `json:"reply_to"`
	RecipientKey string `json:"recipient_key"`
}

func (in outgoingMessage) valid(sender string) bool {
	return usernamePattern.MatchString(in.Recipient) && sender != in.Recipient && messageIDPattern.MatchString(in.ClientID) &&
		len(in.Ciphertext) >= 16 && len(in.Ciphertext) <= 64<<10 && in.ReplyTo >= 0 &&
		(in.Attachment == "" || fileIDPattern.MatchString(in.Attachment))
}

func (s *service) sendMessage(w http.ResponseWriter, r *http.Request) {
	sender := active(r).owner
	if !s.limit(w, r, "messages:"+sender, 240, 60) {
		return
	}
	var in outgoingMessage
	if !readJSON(w, r, 100<<10, &in) {
		return
	}
	if !s.resolveMessageRecipient(w, r.Context(), &in) {
		return
	}
	if !in.valid(sender) {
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
	item, created, ok := s.saveOutgoing(w, ctx, tx, sender, in)
	if !ok {
		return
	}
	if err := tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	if created {
		s.notify(sender)
		s.notify(in.Recipient)
		write(w, 201, item)
	} else {
		write(w, 200, item)
	}
}

func (s *service) saveOutgoing(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, sender string, in outgoingMessage) (message, bool, bool) {
	var err error
	var prior message
	err = tx.QueryRowContext(ctx, `SELECT `+messageColumns+`,coalesce((SELECT target FROM message_replies WHERE seq=messages.seq),0)
		FROM messages WHERE sender=? AND client_id=?`, sender, in.ClientID).
		Scan(&prior.Seq, &prior.Sender, &prior.Recipient, &prior.ClientID, &prior.Ciphertext, &prior.Attachment, &prior.Created, &prior.ReplyTo)
	if err == nil {
		if prior.Recipient != in.Recipient || prior.Attachment != in.Attachment || prior.ReplyTo != in.ReplyTo || !bytes.Equal(prior.Ciphertext, in.Ciphertext) {
			reject(w, 409, "message_id_conflict")
			return message{}, false, false
		}
		return prior, false, true
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internal(w, err)
		return message{}, false, false
	}
	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM accounts WHERE name=?`, in.Recipient).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "recipient_unavailable")
		return message{}, false, false
	}
	if err != nil {
		internal(w, err)
		return message{}, false, false
	}
	blocked, err := profilePairBlocked(ctx, tx, sender, in.Recipient)
	if err != nil {
		internal(w, err)
		return message{}, false, false
	}
	if blocked {
		reject(w, http.StatusForbidden, "communication_unavailable")
		return message{}, false, false
	}
	// Match “Кому я писал”: an inbound stranger message never grants caller eligibility.
	var canStart bool
	err = tx.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT ip.allow_new_chats FROM profile_inbound_privacy ip
		   JOIN profiles p ON p.id=ip.owner WHERE p.owner=?),1)
		OR EXISTS(SELECT 1 FROM messages WHERE sender=? AND recipient=?)`,
		in.Recipient, in.Recipient, sender).Scan(&canStart)
	if err != nil {
		internal(w, err)
		return message{}, false, false
	}
	if !canStart {
		reject(w, http.StatusForbidden, "new_chat_privacy")
		return message{}, false, false
	}
	current, err := recipientIdentityCurrent(ctx, tx, in.Recipient, in.RecipientKey)
	if err != nil {
		internal(w, err)
		return message{}, false, false
	}
	if !current {
		reject(w, http.StatusConflict, "peer_key_changed")
		return message{}, false, false
	}
	if in.Attachment != "" {
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM files f WHERE f.id=? AND f.owner=? AND f.recipient=? AND f.ready=1 AND f.expires>?
  AND NOT EXISTS(SELECT 1 FROM messages m WHERE m.attachment=f.id)`, in.Attachment, sender, in.Recipient, s.stamp()).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			reject(w, 404, "attachment_unavailable")
			return message{}, false, false
		}
		if err != nil {
			internal(w, err)
			return message{}, false, false
		}
	}
	if in.ReplyTo > 0 {
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM messages m LEFT JOIN message_versions v ON v.seq=m.seq
			WHERE m.seq=? AND ((m.sender=? AND m.recipient=?) OR (m.sender=? AND m.recipient=?))
			AND coalesce(v.deleted,0)=0`, in.ReplyTo, sender, in.Recipient, in.Recipient, sender).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			reject(w, 404, "message_unavailable")
			return message{}, false, false
		}
		if err != nil {
			internal(w, err)
			return message{}, false, false
		}
	}
	created := s.stamp()
	result, err := tx.ExecContext(ctx, `INSERT INTO messages(sender,recipient,client_id,body,attachment,created) VALUES(?,?,?,?,?,?)`, sender, in.Recipient, in.ClientID, in.Ciphertext, in.Attachment, created)
	if err != nil {
		internal(w, err)
		return message{}, false, false
	}
	seq, err := result.LastInsertId()
	if err == nil && in.ReplyTo > 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO message_replies(seq,target) VALUES(?,?)`, seq, in.ReplyTo)
	}
	if err != nil {
		internal(w, err)
		return message{}, false, false
	}
	return message{Seq: seq, Sender: sender, Recipient: in.Recipient, ClientID: in.ClientID, Ciphertext: in.Ciphertext, Attachment: in.Attachment, Created: created, ReplyTo: in.ReplyTo}, true, true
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
	const fields = `m.seq,m.sender,m.recipient,m.client_id,m.body,m.attachment,m.created,coalesce(v.revision,1),coalesce(v.changed_at,0),
		coalesce((SELECT target FROM message_replies WHERE seq=m.seq),0),
		coalesce((SELECT id FROM profiles WHERE owner=m.sender),0),
		coalesce((SELECT id FROM profiles WHERE owner=m.recipient),0)`
	const visible = ` FROM messages m LEFT JOIN message_versions v ON v.seq=m.seq
		WHERE m.seq>? AND coalesce(v.deleted,0)=0 AND NOT EXISTS (
			SELECT 1 FROM message_hides h WHERE h.seq=m.seq AND h.owner=(SELECT id FROM profiles WHERE owner=?)
		) `
	rows, err := s.db.QueryContext(r.Context(), `SELECT `+fields+visible+` AND m.sender=?
     UNION ALL SELECT `+fields+visible+` AND m.recipient=? ORDER BY 1 LIMIT ?`, after, owner, owner, after, owner, owner, limit+1)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	items := make([]message, 0, limit)
	peerIDs := make(map[string]int64)
	more := false
	for rows.Next() {
		if len(items) == limit {
			more = true
			break
		}
		var item message
		var senderID, recipientID int64
		if err := rows.Scan(&item.Seq, &item.Sender, &item.Recipient, &item.ClientID, &item.Ciphertext, &item.Attachment, &item.Created, &item.Revision, &item.EditedAt, &item.ReplyTo, &senderID, &recipientID); err != nil {
			internal(w, err)
			return
		}
		if item.Sender != owner && senderID > 0 {
			peerIDs[item.Sender] = senderID
		}
		if item.Recipient != owner && recipientID > 0 {
			peerIDs[item.Recipient] = recipientID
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
	write(w, 200, map[string]any{"items": items, "next_after": after, "has_more": more, "peer_ids": peerIDs})
}

const maxFile = 100 << 20
const ownerQuota = 1 << 30
const diskQuota = 16 << 30

func (s *service) upload(w http.ResponseWriter, r *http.Request) {
	sess := active(r)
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
	target, ok := s.resolvePeerAddress(w, r, r.PathValue("username"), "invalid_recipient", "recipient_unavailable")
	if !ok {
		return
	}
	if sess.owner == target {
		reject(w, 400, "invalid_recipient")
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
	blocked, err := profilePairBlocked(ctx, tx, sess.owner, target)
	if err != nil {
		internal(w, err)
		return
	}
	if blocked {
		reject(w, http.StatusForbidden, "communication_unavailable")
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
	if err := s.sweepStories(ctx, now); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM enrollments WHERE expires<=?; DELETE FROM sessions WHERE expires<=?; DELETE FROM limits WHERE expires<=?; DELETE FROM presence_sessions WHERE expires<=?; DELETE FROM login_steps WHERE expires<=?; DELETE FROM chat_typing WHERE expires<=?; DELETE FROM discussion_notices WHERE expires<=?`, now, now, now, now, now, now, now)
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
	UsernameAppearance        *profileAppearanceHint  `json:"username_appearance,omitempty"`
	UsernameAppearanceSources []profileAppearanceHint `json:"username_appearance_sources,omitempty"`
	UsernameAppearanceSource  string                  `json:"username_appearance_source,omitempty"`
	PrimaryUsername           string                  `json:"primary_username"`
	Usernames                 []string                `json:"usernames"`
	AvatarRadius              int                     `json:"avatar_radius"`
	CoverRadius               int                     `json:"cover_radius"`
	NameFont                  int                     `json:"name_font"`
	UsernameFont              int                     `json:"username_font"`
	UsernameContrast          int                     `json:"username_contrast"`
	UsernameColors            []string                `json:"username_colors,omitempty"`
	PortraitDetails           *portraitLicense        `json:"portrait_details,omitempty"`
	StyledPortrait            bool                    `json:"styled_portrait,omitempty"`
	ID                        int                     `json:"id"`
	PublicID                  string                  `json:"public_id"`
	Username                  string                  `json:"username"`
	Online                    *bool                   `json:"online"`
	HasChat                   bool                    `json:"has_chat"`
	KeysReady                 bool                    `json:"keys_ready"`
	ShowOnline                *bool                   `json:"show_online,omitempty"`
	HasPassword               *bool                   `json:"has_password,omitempty"`
	Nickname                  string                  `json:"nickname,omitempty"`
	AvatarURL                 string                  `json:"avatar_url,omitempty"`
	BackgroundURL             string                  `json:"background_url,omitempty"`
	ProfileTextX              *float64                `json:"profile_text_x,omitempty"`
	ProfileTextY              *float64                `json:"profile_text_y,omitempty"`
	AvatarX                   *float64                `json:"avatar_x,omitempty"`
	AvatarY                   *float64                `json:"avatar_y,omitempty"`
	NameX                     *float64                `json:"name_x,omitempty"`
	NameY                     *float64                `json:"name_y,omitempty"`
	UsernameX                 *float64                `json:"username_x,omitempty"`
	UsernameY                 *float64                `json:"username_y,omitempty"`
	Status                    string                  `json:"status,omitempty"`
	StatusPhoto               string                  `json:"status_photo,omitempty"`
	StatusCards               map[string]statusCard   `json:"status_cards,omitempty"`
	StatusMode                string                  `json:"status_mode,omitempty"`
	StatusText                string                  `json:"status_text,omitempty"`
	StatusIcon                string                  `json:"status_icon,omitempty"`
	StatusEmoji               string                  `json:"status_emoji,omitempty"`
	LastSeen                  int64                   `json:"last_seen,omitempty"`
	About                     string                  `json:"about,omitempty"`
	Privacy                   *profilePrivacy         `json:"privacy,omitempty"`
	BlockedByMe               bool                    `json:"blocked_by_me,omitempty"`

	CanonicalUsernameHidden bool `json:"canonical_username_hidden,omitempty"`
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
	const fields = `SELECT p.id,COALESCE((SELECT public_id FROM public_profile_ids WHERE profile_id=p.id),''),p.owner,p.show_online,
        EXISTS(SELECT 1 FROM presence_sessions live JOIN sessions token ON token.token=live.token
            WHERE token.owner=p.owner AND token.expires>? AND live.expires>?),
        EXISTS(SELECT 1 FROM messages WHERE sender=? AND recipient=p.owner) OR
            EXISTS(SELECT 1 FROM messages WHERE sender=p.owner AND recipient=?),
        (EXISTS(SELECT 1 FROM bundles b WHERE b.owner=p.owner) OR EXISTS(SELECT 1 FROM android_keys k WHERE k.owner=p.owner)
            OR EXISTS(SELECT 1 FROM android_keys_v3 k WHERE k.owner=p.owner)),
        COALESCE(d.nickname,''),COALESCE(d.avatar, pp.portrait) IS NOT NULL,a.password IS NOT NULL,COALESCE(pp.colors,'[]'),pp.portrait IS NOT NULL AND d.avatar IS NULL,COALESCE(pp.portrait_credit,''),
        pa.background IS NOT NULL,pa.owner IS NOT NULL,COALESCE(pa.text_x,0.5),COALESCE(pa.text_y,0.72),
        pl.owner IS NOT NULL,ps.owner IS NOT NULL,COALESCE(pl.avatar_x,0.5),COALESCE(pl.avatar_y,0.34),COALESCE(pl.name_x,0.5),COALESCE(pl.name_y,0.66),COALESCE(pl.username_x,0.5),COALESCE(pl.username_y,0.78),
        COALESCE(ps.mode,'auto'),COALESCE(ps.emoji,''),COALESCE(ps.last_active,0),COALESCE(pst.avatar_radius,46),COALESCE(pst.cover_radius,36),COALESCE(pst.name_font,0),COALESCE(pst.username_font,0),COALESCE(pst.username_contrast,0)
        FROM profiles p JOIN accounts a ON a.name=p.owner LEFT JOIN profile_details d ON d.owner=p.owner
        LEFT JOIN profile_style pst ON pst.owner=p.owner LEFT JOIN profile_palette pp ON pp.owner=p.owner LEFT JOIN profile_appearance pa ON pa.owner=p.owner LEFT JOIN profile_layout pl ON pl.owner=p.owner LEFT JOIN profile_status ps ON ps.owner=p.owner WHERE `
	now := s.stamp()
	var row *sql.Row
	id, numericID := parseInternalProfileID(target)
	if strings.HasPrefix(r.Pattern, "GET /v1/users/id/") {
		if publicID, ok := normalizePublicProfileID(target); ok {
			row = s.db.QueryRowContext(r.Context(), fields+"p.id=(SELECT profile_id FROM public_profile_ids WHERE public_id=?)", now, now, owner, owner, publicID)
		} else if numericID {
			row = s.db.QueryRowContext(r.Context(), fields+"p.id=?", now, now, owner, owner, id)
		} else {
			reject(w, 400, "invalid_identifier")
			return
		}
	} else if usernamePattern.MatchString(target) {
		row = s.db.QueryRowContext(r.Context(), fields+`p.owner=COALESCE((SELECT pa.owner FROM username_aliases u JOIN profiles pa ON pa.id=u.profile_id WHERE u.alias=? AND u.active=1),?)
 AND (? OR p.owner<>? OR NOT EXISTS(SELECT 1 FROM hidden_canonical_usernames h WHERE h.profile_id=p.id))`, now, now, owner, owner, target, target, self, target)
	} else {
		reject(w, 400, "invalid_identifier")
		return
	}
	var reply profileInfo
	var visible, online, avatar, password, background, appearance, styledPortrait bool
	var colors, portraitCredit string
	var textX, textY float64
	var mode string
	var lastActive int64
	var layout, statusPresent bool
	var avatarX, avatarY, nameX, nameY, usernameX, usernameY float64
	err := row.Scan(&reply.ID, &reply.PublicID, &reply.Username, &visible, &online, &reply.HasChat, &reply.KeysReady, &reply.Nickname, &avatar, &password, &colors, &styledPortrait, &portraitCredit, &background, &appearance, &textX, &textY,
		&layout, &statusPresent, &avatarX, &avatarY, &nameX, &nameY, &usernameX, &usernameY, &mode, &reply.StatusEmoji, &lastActive, &reply.AvatarRadius, &reply.CoverRadius, &reply.NameFont, &reply.UsernameFont, &reply.UsernameContrast)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "user_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	aliases, err := loadPublicUsernames(r.Context(), s.db, reply.Username)
	if err != nil {
		internal(w, err)
		return
	}
	reply.PrimaryUsername = aliases.PrimaryUsername
	reply.Usernames = aliases.Usernames
	reply.CanonicalUsernameHidden = slices.Contains(aliases.InactiveUsernames, reply.Username)
	mediaIdentifier := reply.Username
	if reply.CanonicalUsernameHidden {
		mediaIdentifier = "id-" + strconv.Itoa(reply.ID)
	}
	prefs, about, err := readPrivacyRow(r.Context(), s.db, reply.Username)
	if err != nil {
		internal(w, err)
		return
	}
	ctx := r.Context()
	if !self && owner != reply.Username {
		reply.BlockedByMe, err = profileBlockedBy(ctx, s.db, owner, reply.Username)
		if err != nil {
			internal(w, err)
			return
		}
	}
	allowed := map[string]bool{}
	for _, audience := range []string{prefs.Presence, prefs.Avatar, prefs.Background, prefs.Status, prefs.Bio} {
		if _, exists := allowed[audience]; exists {
			continue
		}
		yes, err := s.profileAudienceAllows(ctx, reply.Username, owner, audience)
		if err != nil {
			internal(w, err)
			return
		}
		allowed[audience] = yes
	}
	if visible && allowed[prefs.Presence] {
		reply.Online = &online
		reply.LastSeen = lastActive
	}
	if allowed[prefs.Bio] {
		reply.About = about
	}
	_ = json.Unmarshal([]byte(colors), &reply.UsernameColors)
	if avatar && allowed[prefs.Avatar] {
		reply.StyledPortrait = styledPortrait
		if styledPortrait && portraitCredit != "" {
			_ = json.Unmarshal([]byte(portraitCredit), &reply.PortraitDetails)
		}
		reply.AvatarURL = s.servingOrigin(r.Host) + compactResource("/v1/avatars/{identifier}", mediaIdentifier)
	}
	if background && allowed[prefs.Background] {
		reply.BackgroundURL = s.servingOrigin(r.Host) + compactResource("/v1/profile-backgrounds/{identifier}", mediaIdentifier)
	}
	if appearance {
		reply.ProfileTextX = &textX
		reply.ProfileTextY = &textY
	}
	if layout {
		reply.AvatarX = &avatarX
		reply.AvatarY = &avatarY
		reply.NameX = &nameX
		reply.NameY = &nameY
		reply.UsernameX = &usernameX
		reply.UsernameY = &usernameY
	}
	if statusPresent && strings.HasPrefix(mode, "cards:") {
		raw := reply.StatusEmoji
		reply.StatusEmoji = ""
		if allowed[prefs.Status] || reply.Username == owner {
			var cards map[string]statusCard
			if json.Unmarshal([]byte(raw), &cards) == nil {
				key := strings.TrimPrefix(mode, "cards:")
				if reply.Username == owner {
					reply.StatusMode, reply.StatusCards = key, cards
				}
				if key == "auto" {
					key = ""
					if reply.Online != nil {
						key = "offline"
						if *reply.Online {
							key = "online"
						}
					}
				}
				if card, ok := cards[key]; ok {
					reply.StatusIcon, reply.StatusText, reply.StatusPhoto = key, card.Text, card.Photo
					if key == "dnd" {
						reply.Status = "dnd"
					}
				}
			}
		}
		if reply.Status != "dnd" && reply.Online != nil && *reply.Online {
			reply.Status = "online"
		}
	} else if statusPresent && allowed[prefs.Status] && strings.HasPrefix(mode, "card:") {
		reply.StatusText = reply.StatusEmoji
		reply.StatusEmoji = ""
		reply.StatusIcon = strings.TrimPrefix(mode, "card:")
		if reply.StatusIcon == "dnd" {
			reply.Status = "dnd"
		} else if reply.Online != nil && *reply.Online {
			reply.Status = "online"
		}
	} else if statusPresent && allowed[prefs.Status] && mode == "emoji" && reply.StatusEmoji != "" {
		reply.Status = "custom"
	} else {
		reply.StatusEmoji = ""
		if allowed[prefs.Status] && statusPresent && mode == "dnd" {
			reply.Status = "dnd"
		} else if reply.Online != nil && *reply.Online {
			reply.Status = "online"
		}
	}
	if reply.Username == owner {
		reply.UsernameAppearance, reply.UsernameAppearanceSources, reply.UsernameAppearanceSource, err = paletteProfileFields(r.Context(), s.db, owner, aliases)
		if err != nil {
			internal(w, err)
			return
		}
		reply.HasPassword = &password
		reply.ShowOnline = &visible
		reply.Privacy = &prefs
		reply.HasChat = false
	}
	write(w, 200, reply)
}

func (s *service) heartbeat(w http.ResponseWriter, r *http.Request) {
	sess := active(r)
	if !s.limit(w, r, "presence:"+sess.owner, 30, 60) {
		return
	}
	now := s.stamp()
	if _, err := s.db.ExecContext(r.Context(), `INSERT INTO profile_status(owner,last_active) SELECT owner,? FROM profiles WHERE owner=? AND show_online=1 ON CONFLICT(owner) DO UPDATE SET last_active=excluded.last_active`, now, sess.owner); err != nil {
		internal(w, err)
		return
	}
	_, err := s.db.ExecContext(r.Context(), `INSERT INTO presence_sessions(token,expires)
       SELECT token,? FROM sessions s JOIN profiles p ON p.owner=s.owner WHERE s.token=? AND s.expires>? AND p.show_online=1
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
	table := "android_keys"
	if strings.HasSuffix(r.Pattern, "/v3") {
		table = "android_keys_v3"
	}
	result, err := s.db.ExecContext(r.Context(), `INSERT INTO `+table+`(owner,encryption,signature) VALUES(?,?,?)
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
	if !s.limit(w, r, "android_lookup:"+active(r).owner, 240, 60) {
		return
	}
	target, ok := s.resolvePeerAddress(w, r, r.PathValue("identifier"), "invalid_identifier", "keys_unavailable")
	if !ok {
		return
	}
	var key androidKeyBundle
	table := "android_keys"
	if strings.Contains(r.Pattern, "/v3/") {
		table = "android_keys_v3"
	}
	err := s.db.QueryRowContext(r.Context(), `SELECT encryption,signature FROM `+table+` WHERE owner=?`, target).Scan(&key.Encryption, &key.Signature)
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

func (s *service) stepLogin(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "login:"+peerAddress(r), 300, 300) {
		return
	}
	var in struct {
		Username string `json:"username"`
		Code     string `json:"code"`
		Recovery bool   `json:"key_recovery"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
	if !usernamePattern.MatchString(in.Username) {
		reject(w, 401, "invalid_credentials")
		return
	}
	ctx := r.Context()
	var encrypted, password []byte
	var last int64
	err := s.db.QueryRowContext(ctx, `SELECT secret,password,last_step FROM accounts WHERE name=?`, in.Username).Scan(&encrypted, &password, &last)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 401, "invalid_credentials")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if !s.limit(w, r, "user:"+in.Username, 8, 300) {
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
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	row, err := tx.ExecContext(ctx, `UPDATE accounts SET last_step=? WHERE name=? AND last_step<? AND password IS ?`, step, in.Username, step, password)
	if err != nil {
		internal(w, err)
		return
	}
	changed, err := row.RowsAffected()
	if err != nil {
		internal(w, err)
		return
	}
	if changed != 1 {
		reject(w, 401, "invalid_credentials")
		return
	}
	if len(password) == 0 {
		s.commitSession(w, r, tx, in.Username, 200, in.Recovery)
		return
	}
	ticket, digest := mintToken()
	expires := s.stamp() + 180
	if _, err = tx.ExecContext(ctx, `DELETE FROM login_steps WHERE owner=?`, in.Username); err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO login_steps(ticket,owner,expires) VALUES(?,?,?)`, digest, in.Username, expires)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]any{"requires_password": true, "ticket": ticket, "expires_at": expires})
}

func (s *service) finishLogin(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "login:"+peerAddress(r), 300, 300) {
		return
	}
	var in struct {
		Ticket   string `json:"ticket"`
		Password string `json:"password"`
		Recovery bool   `json:"key_recovery"`
	}
	if !readJSON(w, r, 2048, &in) {
		return
	}
	digest, valid := tokenDigest(in.Ticket)
	if !valid || len(in.Password) > 256 {
		reject(w, 401, "invalid_credentials")
		return
	}
	ctx := r.Context()
	var name string
	var password []byte
	err := s.db.QueryRowContext(ctx, `SELECT l.owner,a.password FROM login_steps l JOIN accounts a ON a.name=l.owner WHERE l.ticket=? AND l.expires>?`, digest, s.stamp()).Scan(&name, &password)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 401, "login_step_expired")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if !s.limit(w, r, "password:"+hex.EncodeToString(digest), 5, 180) || !s.reservePassword(w) {
		return
	}
	ok := len(password) > 0 && passwordMatches(in.Password, password)
	<-s.passwords
	if !ok {
		reject(w, 401, "invalid_credentials")
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	row, err := tx.ExecContext(ctx, `DELETE FROM login_steps WHERE ticket=? AND expires>? AND EXISTS(SELECT 1 FROM accounts WHERE name=? AND password IS ?)`, digest, s.stamp(), name, password)
	if err != nil {
		internal(w, err)
		return
	}
	changed, err := row.RowsAffected()
	if err != nil {
		internal(w, err)
		return
	}
	if changed != 1 {
		reject(w, 401, "login_step_expired")
		return
	}
	s.commitSession(w, r, tx, name, 200, in.Recovery)
}

func (s *service) avatar(w http.ResponseWriter, r *http.Request) {
	identifier := r.PathValue("identifier")
	if strings.HasPrefix(identifier, "id-") {
		viewer, err := s.profileMediaViewer(r)
		if err != nil {
			internal(w, err)
			return
		}
		if viewer == "" {
			reject(w, 404, "avatar_unavailable")
			return
		}
	}
	name, err := s.publicMediaOwner(r.Context(), identifier)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "avatar_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if !s.profileMediaAllowed(w, r, name, false) {
		return
	}
	var data []byte
	err = s.db.QueryRowContext(r.Context(), `SELECT COALESCE(d.avatar, pp.portrait) FROM profiles p LEFT JOIN profile_details d ON d.owner=p.owner LEFT JOIN profile_palette pp ON pp.owner=p.owner WHERE p.owner=? AND COALESCE(d.avatar, pp.portrait) IS NOT NULL`, name).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "avatar_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(data)
}

func (s *service) putAvatar(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	if !s.limit(w, r, "avatars:"+owner, 12, 3600) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		reject(w, 413, "avatar_too_large")
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 24 || cfg.Height < 24 || cfg.Width > 512 || cfg.Height > 512 {
		reject(w, 400, "invalid_avatar")
		return
	}
	picture, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		reject(w, 400, "invalid_avatar")
		return
	}
	var pngBytes bytes.Buffer
	if err = png.Encode(&pngBytes, picture); err != nil {
		internal(w, err)
		return
	}
	_, err = s.db.ExecContext(r.Context(), `INSERT INTO profile_details(owner,avatar) VALUES(?,?)
        ON CONFLICT(owner) DO UPDATE SET avatar=excluded.avatar`, owner, pngBytes.Bytes())
	if err != nil {
		internal(w, err)
		return
	}
	mediaIdentifier, err := s.ownMediaIdentifier(r.Context(), owner)
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]string{"avatar_url": s.servingOrigin(r.Host) + compactResource("/v1/avatars/{identifier}", mediaIdentifier)})
}

func (s *service) deleteAvatar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	owner := active(r).owner
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE profile_details SET avatar=NULL WHERE owner=?`, owner); err != nil {
		internal(w, err)
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE profile_palette SET portrait=NULL,portrait_credit='' WHERE owner=?`, owner); err != nil {
		internal(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	w.WriteHeader(204)
}

func (s *service) profileBackground(w http.ResponseWriter, r *http.Request) {
	identifier := r.PathValue("identifier")
	if strings.HasPrefix(identifier, "id-") {
		viewer, err := s.profileMediaViewer(r)
		if err != nil {
			internal(w, err)
			return
		}
		if viewer == "" {
			reject(w, 404, "background_unavailable")
			return
		}
	}
	name, err := s.publicMediaOwner(r.Context(), identifier)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "background_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if !s.profileMediaAllowed(w, r, name, true) {
		return
	}
	var data []byte
	err = s.db.QueryRowContext(r.Context(), `SELECT background FROM profile_appearance WHERE owner=? AND background IS NOT NULL`, name).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "background_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(data)
}

func (s *service) putProfileBackground(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	if !s.limit(w, r, "profile-backgrounds:"+owner, 12, 3600) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		reject(w, 413, "background_too_large")
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 128 || cfg.Height < 128 || cfg.Width > 4096 || cfg.Height > 4096 {
		reject(w, 400, "invalid_background")
		return
	}
	picture, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		reject(w, 400, "invalid_background")
		return
	}
	var encoded bytes.Buffer
	if err = png.Encode(&encoded, picture); err != nil {
		internal(w, err)
		return
	}
	_, err = s.db.ExecContext(r.Context(), `INSERT INTO profile_appearance(owner,background) VALUES(?,?)
        ON CONFLICT(owner) DO UPDATE SET background=excluded.background`, owner, encoded.Bytes())
	if err != nil {
		internal(w, err)
		return
	}
	mediaIdentifier, err := s.ownMediaIdentifier(r.Context(), owner)
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]string{"background_url": s.servingOrigin(r.Host) + compactResource("/v1/profile-backgrounds/{identifier}", mediaIdentifier)})
}

func (s *service) deleteProfileBackground(w http.ResponseWriter, r *http.Request) {
	_, err := s.db.ExecContext(r.Context(), `UPDATE profile_appearance SET background=NULL WHERE owner=?`, active(r).owner)
	if err != nil {
		internal(w, err)
		return
	}
	w.WriteHeader(204)
}

func (s *service) setProfileLayout(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	if !s.limit(w, r, "profile-layout:"+owner, 120, 3600) {
		return
	}
	var in struct {
		AvatarRadius     *int     `json:"avatar_radius"`
		CoverRadius      *int     `json:"cover_radius"`
		NameFont         *int     `json:"name_font"`
		UsernameFont     *int     `json:"username_font"`
		UsernameContrast *int     `json:"username_contrast"`
		AvatarX          *float64 `json:"avatar_x"`
		AvatarY          *float64 `json:"avatar_y"`
		NameX            *float64 `json:"name_x"`
		NameY            *float64 `json:"name_y"`
		UsernameX        *float64 `json:"username_x"`
		UsernameY        *float64 `json:"username_y"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}

	values := []*float64{in.AvatarX, in.AvatarY, in.NameX, in.NameY, in.UsernameX, in.UsernameY}
	hasGeometry := false
	for _, v := range values {
		if v != nil {
			hasGeometry = true
		}
	}
	if hasGeometry {
		for _, v := range values {
			if v == nil || *v != *v || *v < 0.06 || *v > 0.94 {
				reject(w, 400, "invalid_profile_layout")
				return
			}
		}
	}
	choices := []*int{in.AvatarRadius, in.CoverRadius, in.NameFont, in.UsernameFont, in.UsernameContrast}
	limits := []int{46, 36, 2, 2, 2}
	hasStyle := false
	for i, v := range choices {
		if v != nil {
			hasStyle = true
			if *v < 0 || *v > limits[i] {
				reject(w, 400, "invalid_profile_layout")
				return
			}
		}
	}
	if !hasGeometry && !hasStyle {
		reject(w, 400, "invalid_profile_layout")
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	if hasGeometry {
		_, err = tx.ExecContext(ctx, `INSERT INTO profile_layout(owner,avatar_x,avatar_y,name_x,name_y,username_x,username_y) VALUES(?,?,?,?,?,?,?) ON CONFLICT(owner) DO UPDATE SET avatar_x=excluded.avatar_x,avatar_y=excluded.avatar_y,name_x=excluded.name_x,name_y=excluded.name_y,username_x=excluded.username_x,username_y=excluded.username_y`, owner, *in.AvatarX, *in.AvatarY, *in.NameX, *in.NameY, *in.UsernameX, *in.UsernameY)
		if err != nil {
			internal(w, err)
			return
		}
	}
	if hasStyle {
		args := []any{owner}
		for _, v := range choices {
			args = append(args, v)
		}
		for _, v := range choices {
			args = append(args, v)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO profile_style(owner,avatar_radius,cover_radius,name_font,username_font,username_contrast)
        VALUES(?,COALESCE(?,46),COALESCE(?,36),COALESCE(?,0),COALESCE(?,0),COALESCE(?,0))
        ON CONFLICT(owner) DO UPDATE SET avatar_radius=COALESCE(?,avatar_radius),cover_radius=COALESCE(?,cover_radius),name_font=COALESCE(?,name_font),username_font=COALESCE(?,username_font),username_contrast=COALESCE(?,username_contrast)`, args...)
		if err != nil {
			internal(w, err)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	result := map[string]any{}
	if hasGeometry {
		result = map[string]any{"avatar_x": *in.AvatarX, "avatar_y": *in.AvatarY, "name_x": *in.NameX, "name_y": *in.NameY, "username_x": *in.UsernameX, "username_y": *in.UsernameY}
	}
	write(w, 200, result)
}

func (s *service) setProfileStatus(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	var in struct {
		Mode  string                `json:"mode"`
		Text  string                `json:"text"`
		Icon  string                `json:"icon"`
		Emoji string                `json:"emoji"`
		Cards map[string]statusCard `json:"cards"`
	}
	if !readJSON(w, r, 65536, &in) {
		return
	}
	in.Emoji = strings.TrimSpace(in.Emoji)
	if in.Mode == "cards" {
		if !validCardStatus("", in.Icon) || !validStatusCards(in.Cards) {
			reject(w, 400, "invalid_status")
			return
		}
		body, _ := json.Marshal(in.Cards)
		in.Mode = "cards:" + in.Icon
		in.Emoji = string(body)
	} else if in.Mode == "card" {
		if !validCardStatus(in.Text, in.Icon) {
			reject(w, 400, "invalid_status")
			return
		}
		in.Mode = "card:" + in.Icon
		in.Emoji = strings.TrimSpace(in.Text)
	} else if in.Mode != "auto" && in.Mode != "dnd" && in.Mode != "emoji" {
		reject(w, 400, "invalid_status")
		return
	}
	if strings.ContainsFunc(in.Emoji, func(c rune) bool { return unicode.IsControl(c) || unicode.In(c, unicode.Cf) }) {
		reject(w, 400, "invalid_status")
		return
	}
	if strings.HasPrefix(in.Mode, "card:") || strings.HasPrefix(in.Mode, "cards:") {
		// Card text was validated above.
	} else if in.Mode != "emoji" {
		in.Emoji = ""
	} else if in.Emoji == "" || len([]rune(in.Emoji)) > 4 {
		reject(w, 400, "invalid_status")
		return
	}
	_, err := s.db.ExecContext(r.Context(), `INSERT INTO profile_status(owner,mode,emoji) VALUES(?,?,?) ON CONFLICT(owner) DO UPDATE SET mode=excluded.mode,emoji=excluded.emoji`, owner, in.Mode, in.Emoji)
	if err != nil {
		internal(w, err)
		return
	}
	if strings.HasPrefix(in.Mode, "card:") {
		write(w, 200, map[string]string{"status_text": in.Emoji, "status_icon": in.Icon})
		return
	}
	if strings.HasPrefix(in.Mode, "cards:") {
		write(w, 200, map[string]string{"status_mode": in.Icon})
		return
	}
	write(w, 200, map[string]string{"status": in.Mode, "status_emoji": in.Emoji})
}

func (s *service) setUsername(w http.ResponseWriter, r *http.Request) {
	old := active(r).owner
	var in struct {
		Username string `json:"username"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
	next := normalizeASCIIUsername(in.Username)
	if !usernamePattern.MatchString(next) {
		reject(w, 400, "invalid_username")
		return
	}
	if next == old {
		write(w, 200, map[string]string{"username": next})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(r.Context(), `PRAGMA defer_foreign_keys=ON`); err != nil {
		internal(w, err)
		return
	}
	if _, err = tx.ExecContext(r.Context(), `DELETE FROM profile_palette WHERE owner=?`, old); err != nil {
		internal(w, err)
		return
	}
	var oldSecret []byte
	if err = tx.QueryRowContext(r.Context(), `SELECT secret FROM accounts WHERE name=?`, old).Scan(&oldSecret); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			reject(w, 409, "username_changed")
			return
		}
		internal(w, err)
		return
	}
	rawSecret, err := s.openSecret(old, oldSecret)
	if err != nil {
		// Older releases changed the account name without rebinding its authenticator.
		// Keep login and the active session intact. Public names can still be edited.
		reject(w, 409, "legacy_login_name")
		return
	}
	if !allowCityClaim(w, r.Context(), tx, next, old) {
		clear(rawSecret)
		return
	}
	nextSecret := s.sealSecret(next, rawSecret)
	clear(rawSecret)
	res, err := tx.ExecContext(r.Context(), `UPDATE accounts SET name=?,secret=? WHERE name=? AND NOT EXISTS(SELECT 1 FROM accounts WHERE name=?) AND NOT EXISTS(SELECT 1 FROM username_aliases WHERE alias=?)`, next, nextSecret, old, next, next)
	if err != nil {
		internal(w, err)
		return
	}
	changed, _ := res.RowsAffected()
	if changed != 1 {
		reject(w, 409, "username_unavailable")
		return
	}
	updates := []string{"UPDATE profiles SET owner=? WHERE owner=?", "UPDATE enrollments SET name=? WHERE name=?", "UPDATE sessions SET owner=? WHERE owner=?", "UPDATE android_keys SET owner=? WHERE owner=?", "UPDATE login_steps SET owner=? WHERE owner=?", "UPDATE profile_details SET owner=? WHERE owner=?", "UPDATE profile_appearance SET owner=? WHERE owner=?", "UPDATE profile_layout SET owner=? WHERE owner=?", "UPDATE profile_status SET owner=? WHERE owner=?", "UPDATE profile_privacy SET owner=? WHERE owner=?", "UPDATE android_keys_v3 SET owner=? WHERE owner=?", "UPDATE bundles SET owner=? WHERE owner=?", "UPDATE prekeys SET owner=? WHERE owner=?", "UPDATE files SET owner=? WHERE owner=?", "UPDATE files SET recipient=? WHERE recipient=?", "UPDATE messages SET sender=? WHERE sender=?", "UPDATE messages SET recipient=? WHERE recipient=?", "UPDATE message_changes SET sender=? WHERE sender=?", "UPDATE message_changes SET recipient=? WHERE recipient=?"}
	for _, q := range updates {
		if _, err = tx.ExecContext(r.Context(), q, next, old); err != nil {
			internal(w, err)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]string{"username": next})
}

func normalizeProfileNickname(raw string) (string, bool) {
	value := strings.TrimSpace(raw)
	allowed := len([]rune(value)) <= 32 && !strings.ContainsFunc(value, func(c rune) bool {
		return unicode.IsControl(c) || unicode.In(c, unicode.Cf)
	})
	return value, allowed
}

func (s *service) setNickname(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	if !s.limit(w, r, "nickname:"+owner, 30, 3600) {
		return
	}
	var in struct {
		Nickname *string `json:"nickname"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
	if in.Nickname == nil {
		reject(w, 400, "invalid_nickname")
		return
	}
	value, valid := normalizeProfileNickname(*in.Nickname)
	if !valid {
		reject(w, 400, "invalid_nickname")
		return
	}
	_, err := s.db.ExecContext(r.Context(), `INSERT INTO profile_details(owner,nickname) VALUES(?,?) ON CONFLICT(owner) DO UPDATE SET nickname=excluded.nickname`, owner, value)
	if err != nil {
		internal(w, err)
		return
	}
	write(w, 200, map[string]string{"nickname": value})
}

func (s *service) changeMessage(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	if !s.limit(w, r, "messages:"+owner, 240, 60) {
		return
	}
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil || seq < 1 {
		reject(w, 400, "invalid_message")
		return
	}
	removing := r.Method == http.MethodDelete
	var in struct {
		Revision     int64  `json:"revision"`
		Ciphertext   []byte `json:"ciphertext"`
		Caption      bool   `json:"caption"`
		RecipientKey string `json:"recipient_key"`
	}
	if !removing {
		if !readJSON(w, r, 100<<10, &in) {
			return
		}
		if in.Revision < 1 || len(in.Ciphertext) < 16 || len(in.Ciphertext) > 64<<10 {
			reject(w, 400, "invalid_message")
			return
		}
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	item := message{Seq: seq, Sender: owner}
	err = tx.QueryRowContext(ctx, `SELECT m.recipient,m.client_id,m.body,m.attachment,m.created,coalesce(v.revision,1),coalesce(v.changed_at,0),coalesce(v.deleted,0)
         FROM messages m LEFT JOIN message_versions v ON v.seq=m.seq WHERE m.seq=? AND m.sender=?`, seq, owner).
		Scan(&item.Recipient, &item.ClientID, &item.Ciphertext, &item.Attachment, &item.Created, &item.Revision, &item.EditedAt, &item.Deleted)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, 404, "message_unavailable")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if item.Deleted {
		if removing {
			w.WriteHeader(204)
			return
		}
		reject(w, 404, "message_unavailable")
		return
	}
	if !removing {
		if item.Revision == in.Revision+1 && bytes.Equal(item.Ciphertext, in.Ciphertext) {
			write(w, 200, item)
			return
		}
		blocked, err := profilePairBlocked(ctx, tx, owner, item.Recipient)
		if err != nil {
			internal(w, err)
			return
		}
		if blocked {
			reject(w, http.StatusForbidden, "communication_unavailable")
			return
		}
		current, err := recipientIdentityCurrent(ctx, tx, item.Recipient, in.RecipientKey)
		if err != nil {
			internal(w, err)
			return
		}
		if !current {
			reject(w, http.StatusConflict, "peer_key_changed")
			return
		}
		if item.Revision != in.Revision {
			reject(w, 409, "message_revision_conflict")
			return
		}
		if item.Attachment != "" && !in.Caption {
			reject(w, 409, "attachment_edit_unsupported")
			return
		}
		if item.Attachment == "" && in.Caption {
			reject(w, 400, "invalid_message")
			return
		}
	}
	item.Revision++
	item.EditedAt = s.stamp()
	item.Deleted = removing
	if removing {
		item.Ciphertext = []byte{}
	} else {
		item.Ciphertext = in.Ciphertext
	}
	_, err = tx.ExecContext(ctx, `UPDATE messages SET body=? WHERE seq=?`, item.Ciphertext, seq)
	if err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO message_versions(seq,revision,deleted,changed_at) VALUES(?,?,?,?)
            ON CONFLICT(seq) DO UPDATE SET revision=excluded.revision,deleted=excluded.deleted,changed_at=excluded.changed_at`, seq, item.Revision, item.Deleted, item.EditedAt)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO message_changes(seq,sender,recipient) VALUES(?,?,?)`, seq, owner, item.Recipient)
	}
	if err == nil && removing && item.Attachment != "" {
		_, err = tx.ExecContext(ctx, `UPDATE files SET expires=MIN(expires,?) WHERE id=?`, item.EditedAt, item.Attachment)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	s.notify(owner)
	s.notify(item.Recipient)
	if removing {
		w.WriteHeader(204)
		return
	}
	write(w, 200, item)
}

func (s *service) messageChanges(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	cursor := int64(0)
	if value := r.URL.Query().Get("after"); value != "" {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil || parsed < 0 {
			reject(w, 400, "invalid_cursor")
			return
		}
		cursor = parsed
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT c.cursor,m.seq,m.sender,m.recipient,m.client_id,m.body,m.attachment,m.created,v.revision,v.changed_at,v.deleted,
		coalesce((SELECT target FROM message_replies WHERE seq=m.seq),0)
         FROM (SELECT * FROM message_changes WHERE sender=? AND cursor>? UNION ALL
         SELECT * FROM message_changes WHERE recipient=? AND cursor>? ORDER BY cursor LIMIT 51) c
         JOIN messages m ON m.seq=c.seq JOIN message_versions v ON v.seq=c.seq ORDER BY c.cursor`, owner, cursor, owner, cursor)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	items := make([]message, 0, 50)
	more := false
	for rows.Next() {
		if len(items) == 50 {
			more = true
			break
		}
		var item message
		if err = rows.Scan(&cursor, &item.Seq, &item.Sender, &item.Recipient, &item.ClientID, &item.Ciphertext, &item.Attachment, &item.Created, &item.Revision, &item.EditedAt, &item.Deleted, &item.ReplyTo); err != nil {
			internal(w, err)
			return
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		internal(w, err)
		return
	}
	rows.Close()
	write(w, 200, map[string]any{"items": items, "next_after": cursor, "has_more": more})
}

func validCardStatus(text, icon string) bool {
	return (icon == "auto" || icon == "online" || icon == "offline" || icon == "dnd") &&
		len([]rune(text)) <= 64 && !strings.ContainsFunc(text, func(c rune) bool {
		return unicode.IsControl(c) || unicode.In(c, unicode.Cf, unicode.Zl, unicode.Zp)
	})
}
