package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

const (
	maxCallSlots              = 5
	maxCallQueue              = 100
	maxCallSignals            = 200
	callQueueSeconds          = 120
	callRingSeconds           = 45
	callHeartbeatSeconds      = 75
	callAudioHeartbeatSeconds = 120
	callTerminalSeconds       = 20
)

type callAccount struct {
	ID   int64
	Name string
	Key  string
}
type rtcCallSignal struct {
	Cursor int64  `json:"cursor"`
	Type   string `json:"type"`
	Data   string `json:"data"`
	from   int64
}
type rtcCall struct {
	id, state                 string
	caller, recipient         callAccount
	created, changed          int64
	callerSeen, recipientSeen int64
	offer, answer             bool
	audioRelay                bool
	audioPeers                map[int64]*callAudioPipe
	audioDone                 chan struct{}
	audioAttempts             map[int64]uint32
	signals                   []rtcCallSignal
}
type rtcCallView struct {
	ID         string          `json:"id"`
	State      string          `json:"state"`
	Peer       string          `json:"peer"`
	PeerID     int64           `json:"peer_id"`
	Incoming   bool            `json:"incoming"`
	Position   int             `json:"position,omitempty"`
	IceServers []rtcIceServer  `json:"ice_servers,omitempty"`
	Signals    []rtcCallSignal `json:"signals"`
}
type callBroker struct {
	mu      sync.Mutex
	calls   map[string]*rtcCall
	queue   []string
	current map[int64]string
}

func (s *service) bindCallRoutes(route func(string, http.HandlerFunc)) {
	route("GET /v1/calls", s.authorize(s.handleCallPoll))
	route("POST /v1/calls", s.authorize(s.handleCallStart))
	route("POST /v1/calls/{id}", s.authorize(s.handleCallAction))
	route("GET /v1/calls/{id}/audio", s.authorize(s.handleCallAudio))
}
func (s *service) rtcAccount(r *http.Request) (callAccount, error) {
	sess := active(r)
	var p callAccount
	p.Name, p.Key = sess.owner, string(sess.token)
	err := s.db.QueryRowContext(r.Context(), "SELECT id FROM profiles WHERE owner=?", p.Name).Scan(&p.ID)
	return p, err
}

func (c *rtcCall) finish(now int64) {
	c.stopAudio()
	c.state, c.changed, c.signals = "ended", now, nil
}
func (b *callBroker) finish(c *rtcCall, now int64) {
	c.finish(now)
	delete(b.current, c.caller.ID)
	delete(b.current, c.recipient.ID)
}
func (b *callBroker) reap(now int64) {
	activeSlots := 0
	for id, c := range b.calls {
		switch c.state {
		case "queued":
			if now-c.created >= callQueueSeconds || now-c.callerSeen >= callHeartbeatSeconds {
				b.finish(c, now)
			}
		case "ringing":
			if now-c.changed >= callRingSeconds || now-c.callerSeen >= callHeartbeatSeconds {
				b.finish(c, now)
			} else {
				activeSlots++
			}
		case "active":
			heartbeat := int64(callHeartbeatSeconds)
			if c.audioRelay && c.answer {
				heartbeat = callAudioHeartbeatSeconds
			}
			if (!c.answer && now-c.changed >= callRingSeconds) || now-c.callerSeen >= heartbeat || now-c.recipientSeen >= heartbeat {
				b.finish(c, now)
			} else {
				activeSlots++
			}
		case "ended":
			if now-c.changed >= callTerminalSeconds {
				delete(b.calls, id)
			}
		}
	}
	i := 0
	for _, id := range b.queue {
		c := b.calls[id]
		if c == nil || c.state != "queued" {
			continue
		}
		if activeSlots < maxCallSlots {
			c.state, c.changed = "ringing", now
			activeSlots++
		} else {
			b.queue[i] = id
			i++
		}
	}
	b.queue = b.queue[:i]
}
func (b *callBroker) sweep(now int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reap(now)
}
func (c *rtcCall) allowed(p callAccount) bool {
	if p.ID == c.caller.ID {
		return p.Key == c.caller.Key
	}
	return p.ID == c.recipient.ID && (c.recipient.Key == "" || c.recipient.Key == p.Key)
}
func (c *rtcCall) touch(p callAccount, now int64) {
	if p.ID == c.caller.ID {
		c.callerSeen = now
	} else if c.recipient.Key == p.Key {
		c.recipientSeen = now
	}
}
func (b *callBroker) view(c *rtcCall, p callAccount, after, now int64) rtcCallView {
	in := p.ID == c.recipient.ID
	peer := c.recipient
	if in {
		peer = c.caller
	}
	v := rtcCallView{ID: c.id, State: c.state, Peer: peer.Name, PeerID: peer.ID, Incoming: in, Signals: []rtcCallSignal{}}
	if c.state == "active" && !c.answer {
		v.IceServers = rtcICEFor(now, p.ID, c.id)
	}
	if c.state == "queued" {
		for i, id := range b.queue {
			if id == c.id {
				v.Position = i + 1
				break
			}
		}
	}
	for _, sig := range c.signals {
		if sig.from != p.ID && sig.Cursor > after {
			v.Signals = append(v.Signals, sig)
		}
	}
	return v
}

func (s *service) handleCallStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Recipient   string `json:"recipient"`
		RecipientID string `json:"recipient_id"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
	caller, err := s.rtcAccount(r)
	if err != nil {
		internal(w, err)
		return
	}
	if !s.limit(w, r, "call-start:"+caller.Name, 15, 60) {
		return
	}
	if in.RecipientID != "" {
		resolved, err := s.ownerByPublicProfileID(r.Context(), in.RecipientID)
		switch {
		case errors.Is(err, errInvalidPublicProfileID):
			reject(w, 400, "invalid_recipient")
			return
		case errors.Is(err, sql.ErrNoRows):
			reject(w, 404, "call_unavailable")
			return
		case err != nil:
			internal(w, err)
			return
		case in.Recipient != "" && resolved != in.Recipient:
			reject(w, 400, "invalid_recipient")
			return
		}
		in.Recipient = resolved
	}
	if !usernamePattern.MatchString(in.Recipient) || in.Recipient == caller.Name {
		reject(w, 400, "invalid_recipient")
		return
	}
	peer := callAccount{Name: in.Recipient}
	err = s.db.QueryRowContext(r.Context(), "SELECT id FROM profiles WHERE owner=?", peer.Name).Scan(&peer.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			reject(w, 404, "call_unavailable")
		} else {
			internal(w, err)
		}
		return
	}
	// Serialize admission with the block operation, which also ends live calls.
	b := &s.calls
	b.mu.Lock()
	defer b.mu.Unlock()
	allowed, err := s.callAudienceAllows(r, peer.Name, caller.Name)
	if err != nil {
		internal(w, err)
		return
	}
	if !allowed {
		reject(w, 404, "call_unavailable")
		return
	}
	now := s.stamp()
	b.reap(now)
	if b.current[caller.ID] != "" || b.current[peer.ID] != "" {
		reject(w, 409, "call_busy")
		return
	}
	if len(b.queue) >= maxCallQueue || len(b.calls) >= maxCallQueue+maxCallSlots+500 {
		reject(w, 429, "call_queue_full")
		return
	}
	var idBytes [16]byte
	if _, err = rand.Read(idBytes[:]); err != nil {
		internal(w, err)
		return
	}
	id := hex.EncodeToString(idBytes[:])
	c := &rtcCall{id: id, state: "queued", caller: caller, recipient: peer, created: now, changed: now, callerSeen: now}
	if b.calls == nil {
		b.calls = make(map[string]*rtcCall)
		b.current = make(map[int64]string)
	}
	b.calls[id] = c
	b.current[caller.ID], b.current[peer.ID] = id, id
	b.queue = append(b.queue, id)
	b.reap(now)
	write(w, 201, b.view(c, caller, 0, now))
}

func (s *service) handleCallPoll(w http.ResponseWriter, r *http.Request) {
	p, err := s.rtcAccount(r)
	if err != nil {
		internal(w, err)
		return
	}
	after := int64(0)
	if value := r.URL.Query().Get("after"); value != "" {
		after, err = strconv.ParseInt(value, 10, 64)
		if err != nil || after < 0 {
			reject(w, 400, "invalid_cursor")
			return
		}
	}
	id := r.URL.Query().Get("id")
	if id != "" && !rtcCallID(id) {
		reject(w, 400, "invalid_call")
		return
	}
	b := &s.calls
	b.mu.Lock()
	defer b.mu.Unlock()
	now := s.stamp()
	b.reap(now)
	if id == "" {
		id = b.current[p.ID]
	}
	c := b.calls[id]
	if c == nil || !c.allowed(p) || (c.state == "queued" && p.ID == c.recipient.ID) {
		write(w, 200, map[string]any{"call": nil})
		return
	}
	c.touch(p, now)
	write(w, 200, map[string]any{"call": b.view(c, p, after, now)})
}

func rtcCallID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func (s *service) handleCallAction(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !rtcCallID(id) {
		reject(w, 404, "call_unavailable")
		return
	}
	var in struct {
		Action string `json:"action"`
		Type   string `json:"type"`
		Data   string `json:"data"`
	}
	if !readJSON(w, r, 96<<10, &in) {
		return
	}
	p, err := s.rtcAccount(r)
	if err != nil {
		internal(w, err)
		return
	}
	b := &s.calls
	b.mu.Lock()
	defer b.mu.Unlock()
	now := s.stamp()
	b.reap(now)
	c := b.calls[id]
	if c == nil || !c.allowed(p) || (c.state == "queued" && p.ID == c.recipient.ID) {
		reject(w, 404, "call_unavailable")
		return
	}
	switch in.Action {
	case "accept":
		if c.state == "active" && p.ID == c.recipient.ID && c.recipient.Key == p.Key {
			c.touch(p, now)
			write(w, 200, b.view(c, p, 0, now))
			return
		}
		if c.state != "ringing" || p.ID != c.recipient.ID {
			reject(w, 409, "call_state")
			return
		}
		c.recipient.Key = p.Key
		c.state, c.changed, c.recipientSeen = "active", now, now
	case "end":
		if c.state != "ended" {
			b.finish(c, now)
			b.reap(now)
		}
	case "signal":
		audioType := in.Type == "audio_offer" || in.Type == "audio_answer"
		if c.state != "active" || len(c.signals) >= maxCallSignals {
			reject(w, 409, "call_state")
			return
		}
		switch in.Type {
		case "offer", "audio_offer":
			if p.ID != c.caller.ID || len(in.Data) > 24<<10 || (!audioType && !strings.HasPrefix(in.Data, "v=0")) || (audioType && !validAudioKeyPacket(in.Data)) {
				reject(w, 400, "invalid_signal")
				return
			}
			if c.offer {
				if c.sameSignal(p, in.Type, in.Data) {
					write(w, 200, b.view(c, p, 0, now))
					return
				}
				reject(w, 409, "call_state")
				return
			}
			c.offer = true
			c.audioRelay = audioType
		case "answer", "audio_answer":
			if p.ID != c.recipient.ID || !c.offer || c.audioRelay != audioType || len(in.Data) > 24<<10 || (!audioType && !strings.HasPrefix(in.Data, "v=0")) || (audioType && !validAudioKeyPacket(in.Data)) {
				reject(w, 400, "invalid_signal")
				return
			}
			if c.answer {
				if c.sameSignal(p, in.Type, in.Data) {
					write(w, 200, b.view(c, p, 0, now))
					return
				}
				reject(w, 409, "call_state")
				return
			}
			c.answer = true
		case "ice":
			if c.audioRelay || len(in.Data) == 0 || len(in.Data) > 2048 {
				reject(w, 400, "invalid_signal")
				return
			}
		default:
			reject(w, 400, "invalid_signal")
			return
		}
		c.signals = append(c.signals, rtcCallSignal{Cursor: int64(len(c.signals) + 1), Type: in.Type, Data: in.Data, from: p.ID})
	default:
		reject(w, 400, "invalid_action")
		return
	}
	c.touch(p, now)
	write(w, 200, b.view(c, p, 0, now))
}

func (c *rtcCall) sameSignal(p callAccount, kind, data string) bool {
	for _, sig := range c.signals {
		if sig.from == p.ID && sig.Type == kind && sig.Data == data {
			return true
		}
	}
	return false
}
