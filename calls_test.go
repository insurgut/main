package main

import (
	"fmt"
	"testing"
)

func TestYeChatCallsQueueMediaAndPrivacy(t *testing.T) {
	f := newChatActionFixture(t)
	callee, _ := f.signup("calleez", "")
	outsider, _ := f.signup("outsiderr", "")
	callers := make([]string, 7)
	callees := make([]string, 7)
	result := make([]rtcCallView, 7)
	poll := func(token, id string) *rtcCallView {
		t.Helper()
		var r struct{ Call *rtcCallView }
		f.request("GET", "/v1/calls?id="+id, token, nil, 200, &r)
		return r.Call
	}
	action := func(token string, index int, a, kind, data string, status int) {
		t.Helper()
		f.request("POST", "/v1/calls/"+result[index].ID, token, map[string]string{"action": a, "type": kind, "data": data}, status, nil)
	}
	for i := range callers {
		caller := fmt.Sprintf("caller%d", i)
		callee := fmt.Sprintf("receiv%d", i)
		callers[i], _ = f.signup(caller, "")
		callees[i], _ = f.signup(callee, "")
		if i == 0 {
			f.request("POST", "/v1/calls", callers[i], map[string]string{"recipient": callee}, 404, nil)
		}
		f.request("POST", "/v1/messages", callees[i], map[string]any{"recipient": caller, "client_id": fmt.Sprintf("calls-test-message-%d", i), "ciphertext": random(32)}, 201, nil)
		f.request("POST", "/v1/calls", callers[i], map[string]string{"recipient": callee}, 201, &result[i])
		if i < 5 && result[i].State != "ringing" {
			t.Fatalf("slot %d: %+v", i, result[i])
		}
		if i >= 5 && (result[i].State != "queued" || result[i].Position != i-4) {
			t.Fatalf("queue %d: %+v", i, result[i])
		}
	}
	if poll(callees[5], result[5].ID) != nil {
		t.Fatal("queued offer was visible to callee")
	}
	if poll(outsider, result[0].ID) != nil {
		t.Fatal("outside account observed call")
	}
	if poll(callee, result[0].ID) != nil {
		t.Fatal("unrelated person observed call")
	}
	action(callers[0], 0, "accept", "", "", 409)
	action(outsider, 0, "end", "", "", 404)
	action(callees[0], 0, "accept", "", "", 200)
	action(callees[0], 0, "accept", "", "", 200)
	action(callers[0], 0, "accept", "", "", 409)
	f.request("POST", "/v1/calls/"+result[0].ID, freshCallMediaSession(t, f, "receiv0"), map[string]string{"action": "accept"}, 404, nil)
	action(callees[0], 0, "signal", "answer", "v=0\r\ncallee", 400)
	action(callers[0], 0, "signal", "offer", "v=0\r\ncaller", 200)
	action(callers[0], 0, "signal", "offer", "v=0\r\ncaller", 200)
	action(callees[0], 0, "signal", "answer", "v=0\r\ncallee", 200)
	if got := poll(callers[0], result[0].ID); got.State != "active" || len(got.Signals) != 1 || got.Signals[0].Type != "answer" {
		t.Fatalf("answer visibility: %+v", got)
	}
	if got := poll(callees[0], result[0].ID); got.State != "active" || len(got.Signals) != 1 || got.Signals[0].Type != "offer" {
		t.Fatalf("offer retry must be idempotent: %+v", got)
	}
	action(callers[1], 1, "end", "", "", 200)
	if got := poll(callees[5], result[5].ID); got == nil || got.State != "ringing" {
		t.Fatalf("first waiting call not promoted: %+v", got)
	}
	if got := poll(callers[6], result[6].ID); got == nil || got.Position != 1 {
		t.Fatalf("FIFO remaining order: %+v", got)
	}
	for range 20 {
		f.tick.Add(50)
		if got := poll(callers[0], result[0].ID); got == nil || got.State != "active" {
			t.Fatalf("connected call should not have duration limit: %+v", got)
		}
		poll(callees[0], result[0].ID)
	}
	f.tick.Add(76)
	if got := poll(callers[0], result[0].ID); got == nil || got.State != "ended" {
		t.Fatalf("half-open call slot not recovered: %+v", got)
	}
}
