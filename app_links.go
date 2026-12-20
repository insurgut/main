package main

import (
	"fmt"
	"net/http"
	"regexp"
)

var appPath = regexp.MustCompile("^/([a-z0-9_]{3,32}|i/~?[a-z0-9][a-z0-9-]{1,46}[a-z0-9]|(i|invite)/[A-Za-z0-9_-]{24}|server/[a-z0-9][a-z0-9-]{1,46}[a-z0-9]|profile/[1-9][0-9]{2}/[a-z0-9_]{3,32})$")

func publicLink(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != "GET" && r.Method != "HEAD" || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" {
		return false
	}
	if r.URL.Path == "/.well-known/assetlinks.json" {
		write(w, 200, []any{map[string]any{"relation": []string{"delegate_permission/common.handle_all_urls"}, "target": map[string]any{
			"namespace": "android_app", "package_name": "dev.lisurgut.yechat.debug", "sha256_cert_fingerprints": []string{"0A:70:6A:A5:1B:73:35:B8:84:7D:E1:DC:9E:EB:E8:6C:10:BD:38:EE:5A:2A:69:41:C8:17:CB:29:4D:81:40:11"}}}})
		return true
	}
	if r.URL.Path == "/healthz" || !appPath.MatchString(r.URL.Path) {
		return false
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>yeчат</title><style>body{color-scheme:light dark;background:Canvas;color:CanvasText;text-align:center;padding:16vh 18px;font:18px system-ui}a{display:inline-block;background:#5345ac;color:white;border-radius:32px;text-decoration:none;padding:14px 28px}</style><h1>yeчат</h1><p>Чтобы продолжить, открой ссылку на телефоне с установленным приложением.</p><a href="intent://ye-chat.ru/%s#Intent;scheme=https;package=dev.lisurgut.yechat.debug;end">Открыть в yeчат</a></html>`, r.URL.Path[1:])
	return true
}
