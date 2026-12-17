package main

import (
	"testing"
	"time"
)

func TestLoginExpiredThenNewCode(t *testing.T) {
	f := fixture{t: t}
	f.tick.Store(1800000000)
	s, e := openService(t.TempDir(), "relay.example", "https://relay.example")
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	s.now = func() time.Time { return time.Unix(f.tick.Load(), 0) }
	f.s = s
	_, secret := f.signup("testexpiry", "cloud password long")
	var flow struct{ Ticket, Token string }
	start := func() {
		f.tick.Add(30)
		f.request("POST", "/v1/auth/login/start", "", map[string]string{"username": "testexpiry", "code": totp(secret, f.tick.Load()/30)}, 200, &flow)
	}
	finish := func(status int, out any) {
		f.request("POST", "/v1/auth/login/password", "", map[string]string{"ticket": flow.Ticket, "password": "cloud password long"}, status, out)
	}
	start()
	f.tick.Add(600)
	var failure struct{ Error string }
	finish(401, &failure)
	if failure.Error != "login_step_expired" {
		t.Fatal("expected expired challenge")
	}
	t.Log("POST /v1/59fe -> 401 login_step_expired")
	start()
	finish(200, &flow)
	if flow.Token == "" {
		t.Fatal("no session")
	}
}
func TestFirstReplyAndLostAck(t *testing.T) {
	f := newChatActionFixture(t)
	a, _ := f.signup("alfa", "")
	b, _ := f.signup("beta", "")
	outsider, _ := f.signup("gamma", "")
	first := outgoingMessage{Recipient: "beta", ClientID: "first-message-00001", Ciphertext: random(32)}
	var m, dup, reply message
	f.request("POST", "/v1/messages", a, first, 201, &m)
	f.request("POST", "/v1/messages", a, first, 200, &dup)
	if dup.Seq != m.Seq || dup.Seq <= 0 {
		t.Fatal("different receipt")
	}
	f.request("POST", "/v1/messages", b, outgoingMessage{Recipient: "alfa", ClientID: "reply-message-00001", Ciphertext: random(32), ReplyTo: m.Seq}, 201, &reply)
	for _, v := range []struct {
		token string
		want  int
	}{{a, 2}, {b, 2}, {outsider, 0}} {
		var got struct{ Items []message }
		f.request("GET", "/v1/messages?after=0", v.token, nil, 200, &got)
		if len(got.Items) != v.want || v.want == 2 && (got.Items[0].Seq != m.Seq || got.Items[1].ReplyTo != m.Seq) {
			t.Fatal("delivery mismatch")
		}
	}
}
