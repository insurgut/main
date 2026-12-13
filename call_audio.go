package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// Header contains only the sequence number. The fixed payload is 20ms of PCM16
// (16kHz mono) protected with a client-generated AES-GCM key the relay never receives.
const encryptedAudioFrameBytes = 8 + 640 + 16

type callAudioPipe struct {
	// Tiny queue: prioritize current speech instead of replaying stale audio.
	inbox chan []byte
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
	b := &s.calls
	b.mu.Lock()
	b.reap(s.stamp())
	c := b.calls[id]
	if c == nil || c.state != "active" || !c.allowed(p) || !c.audioRelay || !c.answer {
		b.mu.Unlock()
		reject(w, 404, "call_unavailable")
		return
	}
	if c.audioPeers[p.ID] != nil {
		b.mu.Unlock()
		reject(w, 409, "audio_already_connected")
		return
	}
	if c.audioPeers == nil {
		c.audioPeers = make(map[int64]*callAudioPipe, 2)
		c.audioDone = make(chan struct{})
	}
	pipe := &callAudioPipe{inbox: make(chan []byte, 5)}
	c.audioPeers[p.ID] = pipe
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

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(encryptedAudioFrameBytes)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	sess := active(r)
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
			target := c.audioPeers[other]
			if target != nil {
				select {
				case target.inbox <- frame:
				default:
					// Drop the oldest packet when the listener cannot keep up.
					select {
					case <-target.inbox:
					default:
					}
					select {
					case target.inbox <- frame:
					default:
					}
				}
			}
			b.mu.Unlock()
		}
	}()
	ticker := time.NewTicker(12 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-ticker.C:
			op, stop := context.WithTimeout(ctx, 3*time.Second)
			ok := s.liveSession(op, sess)
			stop()
			if !ok {
				return
			}
		case frame := <-pipe.inbox:
			op, stop := context.WithTimeout(ctx, time.Second)
			err := conn.Write(op, websocket.MessageBinary, frame)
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
