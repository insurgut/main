package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/coder/websocket"
)

type fixture struct {
	t    *testing.T
	s    *service
	tick atomic.Int64
}

func (f *fixture) request(method, path, token string, body any, status int, out any) {
	f.t.Helper()
	var raw []byte
	var err error
	if b, ok := body.([]byte); ok {
		raw = b
	} else if body != nil {
		raw, err = json.Marshal(body)
	}
	if err != nil {
		f.t.Fatal(err)
	}
	req := httptest.NewRequest(method, "https://relay.example"+path, bytes.NewReader(raw))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	f.s.routes().ServeHTTP(rec, req)
	if rec.Code != status {
		f.t.Fatalf("%s %s: got %d want %d: %s", method, path, rec.Code, status, rec.Body)
	}
	if out != nil {
		if b, ok := out.(*[]byte); ok {
			*b = rec.Body.Bytes()
		} else if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) signup(user, pass string) (string, []byte) {
	f.t.Helper()
	var enrollment struct{ Ticket, Secret string }
	f.request("POST", "/v1/auth/enroll", "", map[string]string{"username": user}, 201, &enrollment)
	secret, err := keyEncoding.DecodeString(enrollment.Secret)
	if err != nil {
		f.t.Fatal(err)
	}
	var session struct{ Token string }
	f.request("POST", "/v1/auth/activate", "", map[string]string{"ticket": enrollment.Ticket, "code": totp(secret, f.tick.Load()/30), "password": pass}, 201, &session)
	f.request("POST", "/v1/auth/activate", "", map[string]string{"ticket": enrollment.Ticket, "code": totp(secret, f.tick.Load()/30)}, 401, nil)
	return session.Token, secret
}

func encrypt(t *testing.T, recipient age.Recipient, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	writer, err := age.Encrypt(&out, recipient)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = writer.Write(data); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func decrypt(t *testing.T, id age.Identity, data []byte) []byte {
	t.Helper()
	reader, err := age.Decrypt(bytes.NewReader(data), id)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return plain
}

func TestRelay(t *testing.T) {
	f := fixture{t: t}
	f.tick.Store(1800000000)
	root := t.TempDir()
	var err error
	f.s, err = openService(root, "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { f.s.close() }()
	clock := func() time.Time { return time.Unix(f.tick.Load(), 0) }
	f.s.now = clock

	req := httptest.NewRequest("GET", "http://127.0.0.1:8000/healthz", nil)
	req.Header.Set("X-Forwarded-Host", "relay.example")
	rec := httptest.NewRecorder()
	f.s.routes().ServeHTTP(rec, req)
	if rec.Code != 421 {
		t.Fatal(rec.Code)
	}

	const password = "long-cloud-password"
	alice, aliceSecret := f.signup("alice", password)
	bob, _ := f.signup("bob", "")
	eve, _ := f.signup("eve", "")
	creds := func(code, pass string) map[string]string {
		return map[string]string{"username": "alice", "code": code, "password": pass}
	}
	f.request("POST", "/v1/auth/login", "", creds(totp(aliceSecret, f.tick.Load()/30), password), 401, nil)
	f.tick.Add(30)
	code := totp(aliceSecret, f.tick.Load()/30)
	f.request("POST", "/v1/auth/login", "", creds(code, "incorrect"), 401, nil)
	var logged struct{ Token string }
	f.request("POST", "/v1/auth/login", "", creds(code, password), 200, &logged)
	f.request("POST", "/v1/auth/login", "", creds(code, password), 401, nil)
	f.request("GET", "/v1/messages", logged.Token, nil, 200, nil)
	f.tick.Add(30)
	f.request("PUT", "/v1/auth/password", logged.Token, map[string]string{
		"code": totp(aliceSecret, f.tick.Load()/30), "current_password": password, "new_password": "",
	}, 200, &logged)
	f.request("GET", "/v1/messages", alice, nil, 401, nil)
	alice = logged.Token

	bundle := keyBundle{
		Registration: 42, Identity: random(33),
		Signed:     publicKey{ID: 1, Key: random(33), Signature: random(64)},
		LastResort: publicKey{ID: 2, Key: random(1185), Signature: random(64)},
		OneTime:    []keyPair{{Curve: publicKey{ID: 3, Key: random(33)}, PQ: publicKey{ID: 4, Key: random(1185), Signature: random(64)}}},
	}
	f.request("PUT", "/v1/keys", bob, bundle, 200, nil)
	var claimed struct {
		OneTime *keyPair `json:"one_time"`
	}
	f.request("POST", "/v1/keys/bob/claim", alice, nil, 200, &claimed)
	if claimed.OneTime == nil || claimed.OneTime.Curve.ID != 3 {
		t.Fatal("missing prekey")
	}
	f.request("PUT", "/v1/keys", bob, bundle, 200, nil)
	claimed.OneTime = nil
	f.request("POST", "/v1/keys/bob/claim", eve, nil, 200, &claimed)
	if claimed.OneTime != nil {
		t.Fatal("prekey reused")
	}
	bundle.Identity = random(33)
	f.request("PUT", "/v1/keys", bob, bundle, 409, nil)

	receiver, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	fileKey, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte{0, 255, 1, 13, 10, 7, 128}
	sealedFile := encrypt(t, fileKey.Recipient(), payload)
	var uploaded struct {
		ID      string `json:"attachment_id"`
		Expires int64  `json:"expires_at"`
	}
	f.request("POST", "/v1/files/bob", alice, sealedFile, 201, &uploaded)
	f.request("GET", "/v1/file/"+uploaded.ID, bob, nil, 404, nil)
	f.request("GET", "/v1/file/"+uploaded.ID, eve, nil, 404, nil)
	send := map[string]any{
		"recipient": "bob", "client_id": "test-client-id-0001", "attachment_id": uploaded.ID,
		"ciphertext": encrypt(t, receiver.Recipient(), []byte(fileKey.String())),
	}
	f.request("POST", "/v1/messages", eve, send, 404, nil)
	var sent, again message
	f.request("POST", "/v1/messages", alice, send, 201, &sent)
	f.request("POST", "/v1/messages", alice, send, 200, &again)
	if sent.Seq != again.Seq {
		t.Fatal("retry wrote twice")
	}
	send["ciphertext"] = base64.StdEncoding.EncodeToString(random(32))
	f.request("POST", "/v1/messages", alice, send, 409, nil)
	var inbox struct{ Items []message }
	f.request("GET", "/v1/messages", eve, nil, 200, &inbox)
	if len(inbox.Items) != 0 {
		t.Fatal("cross-account ciphertext leak")
	}
	f.request("GET", "/v1/messages", bob, nil, 200, &inbox)
	if len(inbox.Items) != 1 {
		t.Fatal("missing delivery")
	}
	parsed, err := age.ParseX25519Identity(string(decrypt(t, receiver, inbox.Items[0].Ciphertext)))
	if err != nil {
		t.Fatal(err)
	}
	var ciphertext []byte
	f.request("GET", "/v1/file/"+uploaded.ID, bob, nil, 200, &ciphertext)
	if !bytes.Equal(decrypt(t, parsed, ciphertext), payload) {
		t.Fatal("invalid decrypted attachment")
	}
	f.request("GET", "/v1/file/"+uploaded.ID, eve, nil, 404, nil)

	sHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "relay.example"
		f.s.routes().ServeHTTP(w, r)
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, strings.Replace(sHTTP.URL, "http", "ws", 1)+"/v1/events", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + bob}}})
	if err != nil {
		sHTTP.Close()
		t.Fatal(err)
	}
	defer sHTTP.Close()
	defer conn.CloseNow()
	if _, msg, err := conn.Read(ctx); err != nil || !bytes.Equal(msg, []byte(`{"type":"sync"}`)) {
		t.Fatalf("sync: %s %v", msg, err)
	}
	send = map[string]any{"recipient": "bob", "client_id": "test-client-id-0002", "ciphertext": encrypt(t, receiver.Recipient(), []byte("another message"))}
	f.request("POST", "/v1/messages", alice, send, 201, nil)
	if _, msg, err := conn.Read(ctx); err != nil || !bytes.Equal(msg, []byte(`{"type":"sync"}`)) {
		t.Fatalf("wake: %s %v", msg, err)
	}
	f.request("POST", "/v1/auth/logout", bob, nil, 204, nil)
	if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("revocation: %v", err)
	}
	conn.CloseNow()
	sHTTP.Close()
	f.request("GET", "/v1/messages", bob, nil, 401, nil)

	f.tick.Store(uploaded.Expires)
	f.request("GET", "/v1/file/"+uploaded.ID, alice, nil, 404, nil)
	s := f.s
	if err := s.sweep(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.files, uploaded.ID)); !os.IsNotExist(err) {
		t.Fatal("expired file retained", err)
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM files").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	f.s.close()
	f.s, err = openService(root, "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	f.s.now = clock
	f.request("GET", "/v1/messages", alice, nil, 200, &inbox)
	if len(inbox.Items) != 2 {
		t.Fatal("messages lost across restart")
	}
	f.request("POST", "/v1/auth/login", "", creds(totp(aliceSecret, f.tick.Load()/30), ""), 200, nil)
}

func TestConcurrentLogin(t *testing.T) {
	f := fixture{t: t}
	f.tick.Store(1800000000)
	s, err := openService(t.TempDir(), "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	f.s = s
	s.now = func() time.Time { return time.Unix(f.tick.Load(), 0) }
	_, secret := f.signup("alice", "")
	f.tick.Add(30)
	body := fmt.Sprintf(`{"username":"alice","code":"%s"}`, totp(secret, f.tick.Load()/30))
	handler := s.routes()
	var wait sync.WaitGroup
	results := make(chan int, 2)
	for range 2 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			req := httptest.NewRequest("POST", "https://relay.example/v1/auth/login", strings.NewReader(body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			results <- rec.Code
		}()
	}
	wait.Wait()
	close(results)
	seen := map[int]int{}
	for code := range results {
		seen[code]++
	}
	if seen[200] != 1 || seen[401] != 1 {
		t.Fatal(seen)
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM sessions").Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
}

func TestExpiryAndPartialRecovery(t *testing.T) {
	root := t.TempDir()
	s, err := openService(root, "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{t: t, s: s}
	f.tick.Store(time.Now().Unix())
	s.now = func() time.Time { return time.Unix(f.tick.Load(), 0) }
	token, _ := f.signup("alice", "")
	f.signup("bob", "")
	f.request("POST", "/v1/auth/enroll", "", map[string]string{"username": "eve"}, 201, nil)
	partialID := opaqueEncoding.EncodeToString(random(16))
	if _, err = s.db.Exec("INSERT INTO files(id,owner,recipient,size,expires) VALUES(?,?,?,?,?)", partialID, "alice", "bob", 100, f.tick.Load()+86400); err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(s.files, partialID+".part")
	if err = os.WriteFile(partial, []byte("ciphertext"), 0600); err != nil {
		t.Fatal(err)
	}
	s.close()
	s, err = openService(root, "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if _, err = os.Stat(partial); !os.IsNotExist(err) {
		t.Fatal("partial file not removed", err)
	}
	f.s = s
	s.now = func() time.Time { return time.Unix(f.tick.Load(), 0) }
	f.tick.Add(sessionLifetime + 1)
	f.request("GET", "/v1/messages", token, nil, 401, nil)
	if err = s.sweep(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"enrollments", "sessions", "limits"} {
		var row string
		err = s.db.QueryRow("SELECT 1 FROM " + table + " LIMIT 1").Scan(&row)
		if err != sql.ErrNoRows {
			t.Fatalf("%s not emptied: %v", table, err)
		}
	}
}

func TestPublicProfiles(t *testing.T) {
	f := fixture{t: t}
	f.tick.Store(1800000000)
	root := t.TempDir()
	s, err := openService(root, "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	f.s = s
	defer func() { f.s.close() }()
	f.s.now = func() time.Time { return time.Unix(f.tick.Load(), 0) }
	alice, _ := f.signup("alice", "")
	bob, _ := f.signup("bob", "")
	eve, _ := f.signup("eve", "")
	f.request("GET", "/v1/me", "", nil, 401, nil)
	f.request("GET", "/v1/users/bob", "", nil, 401, nil)
	f.request("GET", "/v1/users/no_such_user", alice, nil, 404, nil)
	var data map[string]any
	f.request("GET", "/v1/users/bob", alice, nil, 200, &data)
	if data["id"] != float64(101) || data["online"] != nil || data["has_chat"] != false || len(data) != 5 {
		t.Fatal(data)
	}
	f.request("GET", "/v1/users/id/101", alice, nil, 200, &data)
	f.request("POST", "/v1/me/presence", bob, nil, 204, nil)
	f.request("GET", "/v1/users/bob", alice, nil, 200, &data)
	if data["online"] != nil {
		t.Fatal(data)
	}
	f.request("PUT", "/v1/me/privacy", bob, map[string]bool{"show_online": true}, 200, nil)
	f.request("GET", "/v1/users/bob", alice, nil, 200, &data)
	if data["online"] != false {
		t.Fatal(data)
	}
	f.request("POST", "/v1/me/presence", bob, nil, 204, nil)
	f.request("GET", "/v1/users/bob", alice, nil, 200, &data)
	if data["online"] != true {
		t.Fatal(data)
	}
	f.tick.Add(presenceLifetime)
	f.request("GET", "/v1/users/bob", alice, nil, 200, &data)
	if data["online"] != false {
		t.Fatal(data)
	}
	f.request("POST", "/v1/me/presence", bob, nil, 204, nil)
	f.request("PUT", "/v1/me/privacy", bob, map[string]bool{"show_online": false}, 200, nil)
	f.request("GET", "/v1/users/bob", alice, nil, 200, &data)
	if data["online"] != nil {
		t.Fatal(data)
	}
	f.request("POST", "/v1/messages", alice, map[string]any{"recipient": "bob", "client_id": "test-profile-001", "ciphertext": random(32)}, 201, nil)
	f.request("GET", "/v1/users/bob", eve, nil, 200, &data)
	if data["has_chat"] != false {
		t.Fatal(data)
	}
	f.request("GET", "/v1/users/bob", alice, nil, 200, &data)
	if data["has_chat"] != true {
		t.Fatal(data)
	}
	f.request("GET", "/v1/users/alice", bob, nil, 200, &data)
	if data["has_chat"] != true {
		t.Fatal(data)
	}
	f.request("GET", "/v1/me", bob, nil, 200, &data)
	if data["show_online"] != false || data["id"] != float64(101) {
		t.Fatal(data)
	}
	f.request("PUT", "/v1/me/privacy", bob, map[string]bool{"show_online": true}, 200, nil)
	f.request("POST", "/v1/me/presence", bob, nil, 204, nil)
	f.request("POST", "/v1/auth/logout", bob, nil, 204, nil)
	f.request("GET", "/v1/users/bob", alice, nil, 200, &data)
	if data["online"] != false {
		t.Fatal(data)
	}

	if _, err := s.db.Exec("DROP TABLE profiles"); err != nil {
		t.Fatal(err)
	}
	s.close()
	f.s, err = openService(root, "relay.example", "https://relay.example")
	if err != nil {
		t.Fatal(err)
	}
	f.s.now = func() time.Time { return time.Unix(f.tick.Load(), 0) }
	f.request("GET", "/v1/users/bob", alice, nil, 200, &data)
	if data["id"] != float64(101) || data["online"] != nil || data["has_chat"] != true {
		t.Fatal(data)
	}
}
