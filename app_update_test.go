package main

import "testing"

func TestAppUpdateOffer(t *testing.T) {
	f := newChatActionFixture(t)
	t.Setenv("YECHAT_LATEST_VERSION", "0.7.18")
	t.Setenv("YECHAT_UPDATE_URL", "https://relay.example/download/yechat-0.7.18.apk")
	var offer appUpdateReply
	f.request("GET", "/v1/app-update?version=0.7.17", "", nil, 200, &offer)
	if !offer.Available || offer.Version != "0.7.18" || offer.URL == "" {
		t.Fatalf("offer: %+v", offer)
	}
	for _, version := range []string{"0.7.18", "0.8.0", "0.10.0"} {
		offer = appUpdateReply{}
		f.request("GET", "/v1/app-update?version="+version, "", nil, 200, &offer)
		if offer.Available {
			t.Fatalf("unnecessary update for %s", version)
		}
	}
	for _, bad := range []string{"http://relay.example/yechat.apk", "https://evil.example/yechat.apk", "https://relay.example@evil.example/yechat.apk", "https://relay.example/page"} {
		if appUpdateFor("0.7.17", "0.7.18", bad, "relay.example").Available {
			t.Fatalf("untrusted URL advertised: %s", bad)
		}
	}
	f.request("GET", "/v1/app-update?version=invalid", "", nil, 400, nil)
}
