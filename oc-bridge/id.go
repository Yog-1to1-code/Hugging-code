package main

import (
	"crypto/rand"
	"encoding/hex"
)

// newID generates a non-empty, OpenCode-style id: <prefix><32 hex>.
// OpenCode uses ses_*, msg_*, etc. We only require non-empty uniqueness;
// callers may always supply their own ids via headers/body.
func newID(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand should never fail; fall back to a counter-ish value.
		return prefix + hex.EncodeToString([]byte("oc-bridge-fallback-id"))
	}
	return prefix + hex.EncodeToString(b[:])
}

func newSessionID() string { return newID("ses_") }
func newMessageID() string { return newID("msg_") }
