// Package auth holds passwords, sessions and the auth middleware
// (specs/api.md §1.5–1.6, database.md §2).
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Password parameters from specs/api.md §1.5: argon2id, m=19456 KiB, t=2,
// p=1, 16-byte salt, 32-byte key.
const (
	argon2Version = 19
	memoryKiB     = 19456
	timeCost      = 2
	parallelism   = 1
	saltLen       = 16
	keyLen        = 32
)

// Password length bounds (api.md §1.5). No other composition rules.
const (
	MinPasswordLength = 10
	MaxPasswordLength = 256
)

// ValidatePassword enforces the length bounds.
func ValidatePassword(pw string) error {
	if utf8.RuneCountInString(pw) < MinPasswordLength {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}
	if utf8.RuneCountInString(pw) > MaxPasswordLength {
		return fmt.Errorf("password must be at most %d characters", MaxPasswordLength)
	}
	return nil
}

// HashPassword returns the argon2id PHC string for pw
// ($argon2id$v=19$m=…,t=…,p=…$salt$hash, base64 without padding).
func HashPassword(pw string) (string, error) {
	if err := ValidatePassword(pw); err != nil {
		return "", err
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(pw), salt, timeCost, memoryKiB, parallelism, keyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2Version, memoryKiB, timeCost, parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword compares pw against a stored PHC string in constant time.
// A malformed hash never verifies.
func VerifyPassword(stored, pw string) bool {
	p, err := parsePHC(stored)
	if err != nil {
		return false
	}
	key := argon2.IDKey([]byte(pw), p.salt, p.timeCost, p.memoryKiB, uint8(p.parallelism), uint32(len(p.key)))
	return subtle.ConstantTimeCompare(key, p.key) == 1
}

// phcParams is a decoded argon2id PHC string.
type phcParams struct {
	memoryKiB   uint32
	timeCost    uint32
	parallelism uint32
	salt        []byte
	key         []byte
}

// parsePHC decodes "$argon2id$v=19$m=M,t=T,p=P$<salt-b64>$<hash-b64>"
// (base64 standard alphabet, with or without padding).
func parsePHC(s string) (phcParams, error) {
	var p phcParams
	parts := strings.Split(s, "$")
	if len(parts) != 6 || parts[0] != "" {
		return p, errors.New("malformed PHC string")
	}
	if parts[1] != "argon2id" {
		return p, fmt.Errorf("unsupported argon2 variant %q", parts[1])
	}
	if parts[2] != fmt.Sprintf("v=%d", argon2Version) {
		return p, fmt.Errorf("unsupported PHC version %q", parts[2])
	}
	for _, pair := range strings.Split(parts[3], ",") {
		kv := strings.SplitN(pair, "=", 2)
		if len(kv) != 2 {
			return p, fmt.Errorf("malformed parameter %q", pair)
		}
		n, err := strconv.ParseUint(kv[1], 10, 32)
		if err != nil {
			return p, fmt.Errorf("parameter %s: %w", kv[0], err)
		}
		switch kv[0] {
		case "m":
			p.memoryKiB = uint32(n)
		case "t":
			p.timeCost = uint32(n)
		case "p":
			p.parallelism = uint32(n)
		default:
			return p, fmt.Errorf("unknown parameter %q", kv[0])
		}
	}
	if p.memoryKiB == 0 || p.timeCost == 0 || p.parallelism == 0 {
		return p, errors.New("missing m, t or p parameter")
	}
	var err error
	if p.salt, err = decodeB64(parts[4]); err != nil {
		return p, fmt.Errorf("salt: %w", err)
	}
	if p.key, err = decodeB64(parts[5]); err != nil {
		return p, fmt.Errorf("hash: %w", err)
	}
	if len(p.salt) == 0 || len(p.key) == 0 {
		return p, errors.New("empty salt or hash")
	}
	return p, nil
}

// decodeB64 accepts the standard alphabet with or without padding.
func decodeB64(s string) ([]byte, error) {
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}
