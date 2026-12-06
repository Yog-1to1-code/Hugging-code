package main

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// authGate protects every endpoint except GET /health with a constant-time
// comparison against BRIDGE_SECRET. The incoming token is NEVER forwarded
// upstream.
type authGate struct {
	secret    string
	openPaths map[string]bool
}

func newAuthGate(secret string) *authGate {
	return &authGate{
		secret:    secret,
		openPaths: map[string]bool{"GET /health": true},
	}
}

func (a *authGate) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.openPaths[r.Method+" "+r.URL.Path] {
			next.ServeHTTP(w, r)
			return
		}
		if !a.authorized(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": map[string]any{"type": "unauthorized", "message": "missing or invalid bearer token"},
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *authGate) authorized(r *http.Request) bool {
	if a.secret == "" {
		return false // fail closed
	}
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	token := strings.TrimPrefix(header, prefix)
	return subtle.ConstantTimeCompare([]byte(token), []byte(a.secret)) == 1
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = jsonEncode(w, body)
}
