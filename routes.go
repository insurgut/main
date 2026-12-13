package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
)

// Each operation path has a stable public identifier. Parameters stay in their
// original order, and methods sharing a path share the same identifier.
func compactPath(template string) string {
	digest := sha256.Sum256([]byte(template))
	id := hex.EncodeToString(digest[:2])
	path := "/v1/" + id
	for _, part := range strings.Split(template, "/") {
		if strings.HasPrefix(part, "{") {
			path += "/" + part
		}
	}
	return path
}

func compactResource(template, identifier string) string {
	path, _, _ := strings.Cut(compactPath(template), "{")
	return path + identifier
}

func compactRouter() (*http.ServeMux, func(string, http.HandlerFunc)) {
	mux := http.NewServeMux()
	ids := make(map[string]string)
	return mux, func(pattern string, handler http.HandlerFunc) {
		method, template, ok := strings.Cut(pattern, " ")
		if !ok {
			panic("missing method in route pattern")
		}
		path := compactPath(template)
		id := strings.SplitN(path[len("/v1/"):], "/", 2)[0]
		if previous, found := ids[id]; found && previous != template {
			panic("route hash collision: " + previous + " and " + template)
		}
		ids[id] = template
		mux.HandleFunc(method+" "+path, func(w http.ResponseWriter, r *http.Request) {
			r.Pattern = pattern
			handler(w, r)
		})
	}
}
