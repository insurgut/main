package main

import (
	"encoding/binary"
	"testing"
	"time"
)

func TestCommunityVoiceExcludesSelfAndPreservesOrdinaryPCM(t *testing.T) {
	var sum [320]int
	own := make([]byte, 640)
	for i := range sum {
		sample := int16(i*30 - 4800)
		binary.LittleEndian.PutUint16(own[2*i:], uint16(sample))
		sum[i] = int(sample) + 6000
	}
	mixed := mixCommunityVoice(sum, own)
	for i := range sum {
		if sample := int16(binary.LittleEndian.Uint16(mixed[2*i:])); sample != 6000 {
			t.Fatalf("self leaked: %d", sample)
		}
	}
}
func TestCommunityVoicePeakNormalization(t *testing.T) {
	var sum [320]int
	sum[0], sum[1], sum[2] = 60000, -30000, 15000
	mixed := mixCommunityVoice(sum, nil)
	got := func(i int) int16 { return int16(binary.LittleEndian.Uint16(mixed[2*i:])) }
	if got(0) != 32767 || got(1) != -16383 || got(2) != 8191 {
		t.Fatalf("distorted mix: %d %d %d", got(0), got(1), got(2))
	}
}
func TestCommunityVoiceQueueKeepsNewest(t *testing.T) {
	q := make(chan []byte, 2)
	for i := byte(1); i <= 4; i++ {
		pushLatestVoiceFrame(q, []byte{i})
	}
	if a, b := <-q, <-q; a[0] != 3 || b[0] != 4 {
		t.Fatalf("stale frames: %v %v", a, b)
	}
}

func TestCommunityVoiceTwoListeners(t *testing.T) {
	var mixer communityMixer
	a := mixer.enter(91, 1)
	b := mixer.enter(91, 2)
	if a == nil || b == nil {
		t.Fatal("join failed")
	}
	defer mixer.leave(91, 1)
	defer mixer.leave(91, 2)
	frame := make([]byte, 640)
	for i := 0; i < 320; i++ {
		binary.LittleEndian.PutUint16(frame[i*2:], 4000)
	}
	a.input <- frame
	select {
	case received := <-b.output:
		if len(received) != 640 || binary.LittleEndian.Uint16(received) != 4000 {
			t.Fatal("incorrect remote frame")
		}
	case <-time.After(time.Second):
		t.Fatal("remote audio timeout")
	}
	select {
	case <-a.output:
		t.Fatal("speaker received own unmixed audio")
	case <-time.After(60 * time.Millisecond):
	}
}
