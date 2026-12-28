package main

import (
	"context"
	"encoding/binary"
	"github.com/coder/websocket"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Short-lived voice channels. Audio is carried over TLS and mixed in memory.
// Keep this independent from direct calls and their end-to-end keys.
type communityMixer struct {
	mu    sync.Mutex
	rooms map[int64]map[int]*listener
}
type listener struct {
	input  chan []byte
	output chan []byte
}

func (v *communityMixer) count(topic int64) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.rooms[topic])
}

func (v *communityMixer) enter(topic int64, actor int) *listener {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.rooms == nil {
		v.rooms = make(map[int64]map[int]*listener)
	}
	group := v.rooms[topic]
	if group == nil {
		group = make(map[int]*listener)
		v.rooms[topic] = group
		go v.mix(topic)
	}
	if len(group) >= 12 || group[actor] != nil {
		return nil
	}
	l := &listener{make(chan []byte, 5), make(chan []byte, 4)}
	group[actor] = l
	return l
}
func (v *communityMixer) leave(topic int64, actor int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.rooms[topic], actor)
}
func (v *communityMixer) mix(topic int64) {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for range tick.C {
		v.mu.Lock()
		group := v.rooms[topic]
		if len(group) == 0 {
			delete(v.rooms, topic)
			v.mu.Unlock()
			return
		}
		var sum [320]int
		frames := make(map[int][]byte)
		for id, p := range group {
			select {
			case b := <-p.input:
				frames[id] = b
				for i := range sum {
					sum[i] += int(int16(binary.LittleEndian.Uint16(b[2*i:])))
				}
			default:
			}
		}
		for id, p := range group {
			own := frames[id]
			if len(frames) == 0 || own != nil && len(frames) == 1 {
				continue
			}
			data := mixCommunityVoice(sum, own)
			pushLatestVoiceFrame(p.output, data)
		}
		v.mu.Unlock()
	}
}
func pushLatestVoiceFrame(q chan []byte, frame []byte) {
	select {
	case q <- frame:
		return
	default:
	}
	select {
	case <-q:
	default:
	}
	select {
	case q <- frame:
	default:
	}
}

func mixCommunityVoice(sum [320]int, own []byte) []byte {
	peak := 0
	for i, sample := range sum {
		if own != nil {
			sample -= int(int16(binary.LittleEndian.Uint16(own[2*i:])))
		}
		sum[i] = sample
		peak = max(peak, sample, -sample)
	}
	data := make([]byte, 640)
	for i, sample := range sum {
		if peak > 32768 {
			sample = sample * 32767 / peak
		}
		binary.LittleEndian.PutUint16(data[2*i:], uint16(max(-32768, min(32767, sample))))
	}
	return data
}
func (s *service) voiceAccess(ctx context.Context, sess session, id, topic int64) (int, bool) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false
	}
	defer tx.Rollback()
	var dummy int
	if tx.QueryRow("SELECT 1 FROM sessions WHERE token=? AND expires>? AND owner=?", sess.token, s.stamp(), sess.owner).Scan(&dummy) != nil {
		return 0, false
	}
	d, actor, _, err := discussionMember(ctx, tx, id, sess.owner)
	if err != nil || !channelVisible(tx, id, topic, actor) || tx.QueryRow("SELECT 1 FROM community_channels WHERE topic=? AND kind='voice'", topic).Scan(&dummy) != nil {
		return 0, false
	}
	caps, err := discussionCapabilitiesFor(ctx, tx, id, actor, d.Owner)
	if err != nil {
		return 0, false
	}
	plain := !extraProtected(tx, id, actor) && caps.has(discussionCapSend)
	if !plain && !granted(tx, id, actor, "connect_voice") {
		return 0, false
	}
	return actor, !muted(tx, id, actor, s.stamp()) && (plain || granted(tx, id, actor, "speak_voice"))
}
func (s *service) roomVoice(w http.ResponseWriter, r *http.Request) {
	id, ok := discussionID(w, r)
	if !ok {
		return
	}
	topic, e := strconv.ParseInt(r.URL.Query().Get("topic"), 10, 64)
	if e != nil || topic <= 0 {
		reject(w, 400, "invalid_topic")
		return
	}
	sess := active(r)
	if !s.limit(w, r, "voice-room:"+sess.owner, 30, 60) {
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	actor, speak := s.voiceAccess(ctx, sess, id, topic)
	if actor == 0 {
		reject(w, 403, "voice_forbidden")
		return
	}
	l := s.voiceRooms.enter(topic, actor)
	if l == nil {
		reject(w, 409, "voice_busy")
		return
	}
	defer s.voiceRooms.leave(topic, actor)
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(640)
	rx := make(chan []byte, 4)
	go func() {
		defer cancel()
		start := time.Now()
		n := 0
		for {
			kind, b, e := conn.Read(ctx)
			if e != nil || kind != websocket.MessageBinary || len(b) != 640 {
				return
			}
			if time.Since(start) > time.Second {
				start = time.Now()
				n = 0
			}
			n++
			if n > 80 {
				return
			}
			if ctx.Err() != nil {
				return
			}
			pushLatestVoiceFrame(rx, b)
		}
	}()
	writeFrame := func(t websocket.MessageType, b []byte) bool {
		short, end := context.WithTimeout(ctx, 500*time.Millisecond)
		defer end()
		return conn.Write(short, t, b) == nil
	}
	status := func() bool {
		if speak {
			return writeFrame(websocket.MessageText, []byte("speak"))
		}
		return writeFrame(websocket.MessageText, []byte("listen"))
	}
	if !status() {
		return
	}
	check := time.NewTicker(time.Second)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-check.C:
			who, allowed := s.voiceAccess(ctx, sess, id, topic)
			if who != actor {
				return
			}
			if speak != allowed {
				speak = allowed
				if !speak {
					for len(l.input) > 0 {
						select {
						case <-l.input:
						default:
						}
					}
				}
				if !status() {
					return
				}
			}
		case b := <-rx:
			if speak {
				pushLatestVoiceFrame(l.input, b)
			}
		case out := <-l.output:
			if !writeFrame(websocket.MessageBinary, out) {
				return
			}
		}
	}
}
