package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Password policy mirrors openapi.yaml (minLength 8, maxLength 128, counted in
// characters). Length only: no composition rules, which add friction without
// adding much strength.
const (
	MinPasswordLen = 8
	MaxPasswordLen = 128
)

func ValidatePassword(pw string) error {
	if n := utf8.RuneCountInString(pw); n < MinPasswordLen || n > MaxPasswordLen {
		return fmt.Errorf("%w: must be %d to %d characters", ErrPasswordPolicy, MinPasswordLen, MaxPasswordLen)
	}
	return nil
}

// PasswordHasher is what Service needs; Argon2id implements it.
type PasswordHasher interface {
	Hash(password string) (string, error)
	// Verify reports whether password matches encoded. needsRehash is true when
	// the stored hash uses weaker parameters than the hasher's current ones.
	Verify(password, encoded string) (ok, needsRehash bool, err error)
}

// Argon2id hashes passwords with argon2id and stores them in the PHC string
// format: $argon2id$v=19$m=65536,t=3,p=1$<salt>$<hash>. Parameters travel with
// each hash, so they can be raised later and old hashes are upgraded at login.
type Argon2id struct {
	MemoryKiB uint32
	Time      uint32
	Threads   uint8
	SaltLen   uint32
	KeyLen    uint32
}

// DefaultHasher: 64 MiB, 3 passes, 1 lane (above the OWASP minimum of 19 MiB / 2).
// Each concurrent login holds 64 MiB while hashing; size the container for that
// or lower MemoryKiB.
var DefaultHasher = Argon2id{MemoryKiB: 64 * 1024, Time: 3, Threads: 1, SaltLen: 16, KeyLen: 32}

func (a Argon2id) Hash(password string) (string, error) {
	salt := make([]byte, a.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, a.Time, a.MemoryKiB, a.Threads, a.KeyLen)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, a.MemoryKiB, a.Time, a.Threads, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

var errBadHash = errors.New("auth: malformed password hash")

func (a Argon2id) Verify(password, encoded string) (bool, bool, error) {
	parts := strings.Split(encoded, "$")
	// ["", "argon2id", "v=19", "m=..,t=..,p=..", salt, hash]
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, false, errBadHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, false, errBadHash
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m == 0 || t == 0 || p == 0 || m > 1<<20 {
		return false, false, errBadHash
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(salt) == 0 || len(want) == 0 {
		return false, false, errBadHash
	}
	got := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want)))
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return false, false, nil
	}
	needs := m != a.MemoryKiB || t != a.Time || p != a.Threads || uint32(len(want)) != a.KeyLen
	return true, needs, nil
}
