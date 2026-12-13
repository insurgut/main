package main

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// coturn's REST API mandates HMAC-SHA1 for short-lived TURN passwords.
// This does not determine the SRTP or DTLS algorithms for audio.
var iceEndpoint = regexp.MustCompile(`^(stun|stuns|turn|turns):([a-zA-Z0-9.-]+|\[[0-9a-fA-F:]+\])(:[0-9]{1,5})?(\?transport=(tcp|udp))?$`)

type rtcIceServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

func rtcICEFor(now, account int64, callID string) []rtcIceServer {
	var servers []rtcIceServer
	var relays []string
	for _, uri := range strings.Split(os.Getenv("YECHAT_RTC_ICE_URLS"), ",") {
		if len(servers)+len(relays) >= 6 {
			break
		}
		uri = strings.TrimSpace(uri)
		parts := iceEndpoint.FindStringSubmatch(uri)
		if len(parts) == 0 || len(uri) > 260 {
			continue
		}
		if parts[1] == "turn" || parts[1] == "turns" {
			relays = append(relays, uri)
			continue
		}
		servers = append(servers, rtcIceServer{URLs: []string{uri}})
	}
	key := os.Getenv("YECHAT_RTC_TURN_SECRET")
	if len(relays) > 0 && len(key) >= 32 {
		username := fmt.Sprintf("%d:%d-%s", now+8*3600, account, callID)
		mac := hmac.New(sha1.New, []byte(key))
		_, _ = mac.Write([]byte(username))
		servers = append(servers, rtcIceServer{URLs: relays, Username: username, Credential: base64.StdEncoding.EncodeToString(mac.Sum(nil))})
	}
	return servers
}
