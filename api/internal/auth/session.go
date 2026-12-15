package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
)

// A session token is 32 random bytes (base64url, 43 chars) held only in the
// browser's HttpOnly cookie. The database stores sha256(token), so a leaked
// database cannot be replayed as cookies.
const tokenLen = 43

func newToken() (token string, idHash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token), nil
}

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// CSRFToken is derived from the session token (domain-separated sha256), so it
// needs no storage and is unguessable without the cookie. The SPA receives it
// from login and GET /auth/me and echoes it in the X-CSRF-Token header.
func CSRFToken(sessionToken string) string {
	h := sha256.Sum256([]byte("car-booking/csrf/v1:" + sessionToken))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// CSRFValid compares in constant time.
func CSRFValid(sessionToken, presented string) bool {
	return subtle.ConstantTimeCompare([]byte(CSRFToken(sessionToken)), []byte(presented)) == 1
}
