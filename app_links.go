package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

var appPath = regexp.MustCompile("^/([a-z0-9_]{3,32}|i/~?[a-z0-9][a-z0-9-]{1,46}[a-z0-9]|(i|invite)/[A-Za-z0-9_-]{24}|server/[a-z0-9][a-z0-9-]{1,46}[a-z0-9]|profile/[A-Za-z0-9]{5}|profile/[1-9][0-9]{2,7}/[a-z0-9_]{3,32})$")

func (s *service) publicLink(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != "GET" && r.Method != "HEAD" || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" {
		return false
	}
	if r.URL.Path == "/.well-known/assetlinks.json" {
		write(w, 200, []any{map[string]any{
			"relation": []string{"delegate_permission/common.handle_all_urls"},
			"target": map[string]any{
				"namespace": "android_app", "package_name": "dev.lisurgut.yechat.debug",
				"sha256_cert_fingerprints": []string{"0A:70:6A:A5:1B:73:35:B8:84:7D:E1:DC:9E:EB:E8:6C:10:BD:38:EE:5A:2A:69:41:C8:17:CB:29:4D:81:40:11"},
			},
			"relation_extensions": map[string]any{
				"delegate_permission/common.handle_all_urls": map[string]any{
					"dynamic_app_link_components": []any{
						map[string]any{"/": "/downloads/*", "exclude": true},
						map[string]any{"/": "*"},
					},
				},
			},
		}})
		return true
	}
	if r.URL.Path == "/healthz" || !appPath.MatchString(r.URL.Path) {
		return false
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'sha256-t12Zjq70k7vnpIiS9uJLHAGyg0m8/yQf2uqkDkmU6jo='; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	path := strings.TrimPrefix(r.URL.Path, "/")
	if value, ok := strings.CutPrefix(path, "profile/"); ok && !strings.Contains(value, "/") {
		if !s.limit(w, r, "public-link:"+peerAddress(r), 120, 60) {
			return true
		}
		id, valid := normalizePublicProfileID(value)
		if !valid {
			http.Error(w, "Профиль не найден. Проверь ID.", http.StatusNotFound)
			return true
		}
		if _, err := s.ownerByPublicProfileID(r.Context(), id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				http.Error(w, "Профиль не найден. Проверь ID.", http.StatusNotFound)
			} else {
				internal(w, err)
			}
			return true
		}
		path = "profile/" + id
	}
	if !strings.Contains(path, "/") {
		if !s.limit(w, r, "public-link:"+peerAddress(r), 120, 60) {
			return true
		}
		var id int
		err := s.db.QueryRowContext(r.Context(), `SELECT p.id FROM profiles p
			WHERE p.owner=? AND NOT EXISTS (SELECT 1 FROM hidden_canonical_usernames h WHERE h.profile_id=p.id)
			UNION ALL SELECT profile_id FROM username_aliases WHERE alias=? AND active=1 LIMIT 1`, path, path).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "Профиль не найден. Проверь имя пользователя.", http.StatusNotFound)
			return true
		}
		if err != nil {
			internal(w, err)
			return true
		}
		path = fmt.Sprintf("profile/%d/%s", id, path)
	}
	fmt.Fprintf(w, landingPage, appTarget(path))
	return true
}

var inviteKey = regexp.MustCompile("^[A-Za-z0-9_-]{24}$")

func appTarget(path string) string {
	if strings.HasPrefix(path, "i/") {
		key := strings.TrimPrefix(path, "i/")
		if inviteKey.MatchString(key) {
			return "yechat://invite/" + key
		}
		return "yechat://server/" + strings.TrimPrefix(key, "~")
	}
	return "yechat://" + path
}

const landingPage = `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>yeчат</title><style>body{color-scheme:light dark;background:Canvas;color:CanvasText;text-align:center;padding:16vh 18px;font:18px system-ui}a{display:inline-block;background:#5345ac;color:white;border-radius:32px;text-decoration:none;padding:14px 28px}p{font-size:15px;line-height:1.5;max-width:320px;margin:24px auto}</style><h1>yeчат</h1><a id="launch" href="%s">Открыть в yeчат</a><script>(()=>{const open=()=>{if(document.visibilityState!=="visible")return;document.removeEventListener("visibilitychange",open);location.replace(document.getElementById("launch").href)};document.addEventListener("visibilitychange",open);open()})();</script><p>Если приложение не открылось автоматически, нажми кнопку.</p></html>`
