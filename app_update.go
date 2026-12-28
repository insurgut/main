package main

import (
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var appVersionPattern = regexp.MustCompile(`^[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)

func compareAppVersion(a, b string) int {
	if !appVersionPattern.MatchString(a) || !appVersionPattern.MatchString(b) {
		return 0
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range x {
		av, _ := strconv.Atoi(x[i])
		bv, _ := strconv.Atoi(y[i])
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
	}
	return 0
}

type appUpdateReply struct {
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
	URL       string `json:"url,omitempty"`
}

func appUpdateFor(client, latest, download, domain string) appUpdateReply {
	if !appVersionPattern.MatchString(client) || !appVersionPattern.MatchString(latest) || compareAppVersion(client, latest) >= 0 {
		return appUpdateReply{}
	}
	u, err := url.Parse(download)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Hostname() == "" || u.Port() != "" {
		return appUpdateReply{}
	}
	host := strings.ToLower(u.Hostname())
	if host != strings.ToLower(domain) && !(host == "github.com" && strings.HasPrefix(u.Path, "/insurgut/main/releases/download/")) {
		return appUpdateReply{}
	}
	if !strings.HasSuffix(strings.ToLower(u.Path), ".apk") {
		return appUpdateReply{}
	}
	return appUpdateReply{Available: true, Version: latest, URL: u.String()}
}

func (s *service) handleAppUpdate(w http.ResponseWriter, r *http.Request) {
	version := r.URL.Query().Get("version")
	if !appVersionPattern.MatchString(version) {
		reject(w, 400, "invalid_version")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	write(w, 200, appUpdateFor(version, strings.TrimSpace(os.Getenv("YECHAT_LATEST_VERSION")), strings.TrimSpace(os.Getenv("YECHAT_UPDATE_URL")), s.domain))
}
