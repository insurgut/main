package main

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestYeChatICECredentials(t *testing.T) {
	t.Setenv("YECHAT_RTC_ICE_URLS", "https://ignored.invalid,stun:media.yechat.invalid:3478,turns:media.yechat.invalid:5349?transport=tcp")
	t.Setenv("YECHAT_RTC_TURN_SECRET", "32-byte-secret-fixture-not-for-use")
	a := rtcICEFor(100, 1, "call")
	b := rtcICEFor(100, 2, "call")
	if len(a) != 2 || len(b) != 2 || a[0].Credential != "" || a[1].Credential == b[1].Credential || !strings.HasPrefix(a[1].Username, "28900:1-") {
		t.Fatal("ICE config did not isolate credentials")
	}
	if raw, err := base64.StdEncoding.DecodeString(a[1].Credential); err != nil || len(raw) != 20 {
		t.Fatal("invalid TURN credential")
	}
	t.Setenv("YECHAT_RTC_TURN_SECRET", "")
	if len(rtcICEFor(100, 1, "call")) != 1 {
		t.Fatal("TURN configured without a shared secret")
	}
}
