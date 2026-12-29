package main

import (
	"encoding/json"
	"io"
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
	SHA256    string `json:"sha256,omitempty"`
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

type clientReleaseManifest struct {
	Version   string                 `json:"version"`
	URL       string                 `json:"url"`
	APKCommit string                 `json:"apk_commit,omitempty"`
	APKSHA256 string                 `json:"apk_sha256,omitempty"`
	APKSize   int64                  `json:"apk_size,omitempty"`
	Previous  *clientReleaseManifest `json:"previous,omitempty"`
}

func readClientRelease(path string) clientReleaseManifest {
	file, err := os.Open(path)
	if err != nil {
		return clientReleaseManifest{}
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(data) > 4096 {
		return clientReleaseManifest{}
	}
	var release clientReleaseManifest
	if json.Unmarshal(data, &release) != nil {
		return clientReleaseManifest{}
	}
	return release
}

func configuredClientRelease() clientReleaseManifest {
	version, download := strings.TrimSpace(os.Getenv("YECHAT_LATEST_VERSION")), strings.TrimSpace(os.Getenv("YECHAT_UPDATE_URL"))
	if version != "" || download != "" {
		return clientReleaseManifest{Version: version, URL: download}
	}
	path := os.Getenv("YECHAT_RELEASE_MANIFEST")
	if path == "" {
		path = "client-release.json"
	}
	return readClientRelease(path)
}

func (s *service) handleAppUpdate(w http.ResponseWriter, r *http.Request) {
	version := r.URL.Query().Get("version")
	if !appVersionPattern.MatchString(version) {
		reject(w, 400, "invalid_version")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
    current:=configuredClientRelease()
    release:=current
    if current.APKCommit!="" {
        if !current.hasAPKParts() || current.URL!=s.origin+current.apkPath() {
            w.Header().Set("Cache-Control","no-store")
            write(w,200,appUpdateReply{})
            return
        }
        if s.hostedAPK(current,current)=="" {
            w.Header().Set("Cache-Control","no-store")
            previous:=current.previousAPK(s.origin)
            if previous==nil || compareAppVersion(version,previous.Version)>=0 || s.hostedAPK(*previous,current)=="" {
                write(w,200,appUpdateReply{})
                return
            }
            release=*previous
        }
    }
	offer := appUpdateFor(version, release.Version, release.URL, s.domain)
	if offer.Available && release.hasAPKParts() {
		offer.SHA256 = release.APKSHA256
	}
	write(w, 200, offer)
}
