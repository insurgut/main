package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// Header contains only the sequence number. The fixed payload is 20ms of PCM16
// (16kHz mono) protected with a client-generated AES-GCM key the relay never receives.
const encryptedAudioFrameBytes = 8 + 640 + 16
const audioAttemptHeader = "X-YeChat-Audio-Attempt"
const maxRelayFrameAge = 120 * time.Millisecond
const audioWriteTimeout = 500 * time.Millisecond

type relayAudioFrame struct {
	payload  []byte
	received time.Time
}

func (f relayAudioFrame) fresh(now time.Time) bool {
	return now.Sub(f.received) <= maxRelayFrameAge
}

type callAudioPipe struct {
	// Tiny queue: prioritize current speech instead of replaying stale audio.
	inbox  chan relayAudioFrame
	cancel context.CancelFunc
}

func (c *rtcCall) stopAudio() {
	if c.audioDone != nil {
		close(c.audioDone)
		c.audioDone = nil
	}
	c.audioPeers = nil
}

func (s *service) handleCallAudio(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !rtcCallID(id) {
		reject(w, 404, "call_unavailable")
		return
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		reject(w, 400, "websocket_required")
		return
	}
	p, err := s.rtcAccount(r)
	if err != nil {
		internal(w, err)
		return
	}
	attemptHeader := r.Header.Get(audioAttemptHeader)
	var attempt uint32
	if attemptHeader != "" {
		number, err := strconv.ParseUint(attemptHeader, 10, 32)
		if err != nil || number == 0 {
			reject(w, 400, "invalid_audio_attempt")
			return
		}
		attempt = uint32(number)
	}
	b := &s.calls
	// Keep the old stream live until its replacement actually completes the upgrade.
	admit := func(c *rtcCall) int {
		if c == nil || c.state != "active" || !c.allowed(p) || !c.audioRelay || !c.answer {
			return 404
		}
		if attempt == 0 {
			if c.audioPeers[p.ID] != nil || c.audioAttempts[p.ID] != 0 {
				return 409
			}
		} else if attempt <= c.audioAttempts[p.ID] {
			return 409
		}
		return 0
	}
	b.mu.Lock()
	b.reap(s.stamp())
	status := admit(b.calls[id])
	b.mu.Unlock()
	if status == 404 {
		reject(w, status, "call_unavailable")
		return
	}
	if status == 409 {
		reject(w, status, "audio_already_connected")
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(encryptedAudioFrameBytes)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	sess := active(r)

	b.mu.Lock()
	c := b.calls[id]
	if admit(c) != 0 {
		b.mu.Unlock()
		return
	}
	if c.audioPeers == nil {
		c.audioPeers = make(map[int64]*callAudioPipe, 2)
		c.audioDone = make(chan struct{})
	}
	if c.audioAttempts == nil {
		c.audioAttempts = make(map[int64]uint32, 2)
	}
	if incumbent := c.audioPeers[p.ID]; incumbent != nil {
		incumbent.cancel()
	}
	if attempt > 0 {
		c.audioAttempts[p.ID] = attempt
	}
	pipe := &callAudioPipe{inbox: make(chan relayAudioFrame, 5), cancel: cancel}
	c.audioPeers[p.ID] = pipe
	c.touch(p, s.stamp())
	done := c.audioDone
	other := c.recipient.ID
	if other == p.ID {
		other = c.caller.ID
	}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if c.audioPeers[p.ID] == pipe {
			delete(c.audioPeers, p.ID)
		}
	}()

	// Probe TCP blackholes without blocking the media writer, even when no one is speaking.
	// Only successful pong + live auth extend the active call.
	go func() {
		defer cancel()
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-ticker.C:
				op, stop := context.WithTimeout(ctx, 4*time.Second)
				ok := s.liveSession(op, sess) && conn.Ping(op) == nil
				stop()
				if !ok {
					return
				}
				b.mu.Lock()
				if c.audioPeers[p.ID] == pipe {
					c.touch(p, s.stamp())
				}
				b.mu.Unlock()
			}
		}
	}()
	go func() {
		defer cancel()
		// Valid PCM20 cadence is 50/s; allow TCP bursts but bound the sender.
		balance := 45.0
		last := time.Now()
		for {
			typ, frame, err := conn.Read(ctx)
			if err != nil || typ != websocket.MessageBinary || len(frame) != encryptedAudioFrameBytes {
				return
			}
			now := time.Now()
			balance = min(45, balance+now.Sub(last).Seconds()*72)
			last = now
			if balance < 1 {
				return
			}
			balance--
			b.mu.Lock()
			if c.audioPeers[p.ID] != pipe {
				b.mu.Unlock()
				return
			}
			target := c.audioPeers[other]
			if target != nil {
				select {
				case target.inbox <- relayAudioFrame{payload: frame, received: now}:
				default:
					// Drop the oldest packet when the listener cannot keep up.
					select {
					case <-target.inbox:
					default:
					}
					select {
					case target.inbox <- relayAudioFrame{payload: frame, received: now}:
					default:
					}
				}
			}
			b.mu.Unlock()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case frame := <-pipe.inbox:
			if !frame.fresh(time.Now()) {
				continue
			}
			op, stop := context.WithTimeout(ctx, audioWriteTimeout)
			err := conn.Write(op, websocket.MessageBinary, frame.payload)
			stop()
			if err != nil {
				return
			}
		}
	}
}

// The server checks the opaque envelope's version and structure, never opens it.
func validAudioKeyPacket(encoded string) bool {
	if len(encoded) < 32 || len(encoded) > 4096 {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}
	var body struct {
		Version    string `json:"v"`
		Ciphertext string `json:"ciphertext"`
		Signature  string `json:"signature"`
	}
	return json.Unmarshal(raw, &body) == nil && body.Version == "yechat-audio-key-v1" && len(body.Ciphertext) > 24 && len(body.Signature) > 24
}
