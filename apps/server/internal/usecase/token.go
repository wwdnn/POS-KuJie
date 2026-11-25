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

// Only the hash is stored: a database dump must not hand anyone a working session.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func CSRFTokenFor(token string) string {
	sum := sha256.Sum256([]byte("csrf:" + token))
	return hex.EncodeToString(sum[:])
}
