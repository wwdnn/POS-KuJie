package usecase

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
)

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// HashToken is the only form a session token takes at rest. A database dump
// must not hand anyone a working session.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// CSRFTokenFor derives the CSRF token from the session token, so nothing extra
// is stored and a database dump still yields neither value.
func CSRFTokenFor(token string) string {
	sum := sha256.Sum256([]byte("csrf:" + token))
	return hex.EncodeToString(sum[:])
}
