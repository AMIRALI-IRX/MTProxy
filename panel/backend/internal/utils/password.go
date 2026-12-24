package utils

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/pbkdf2"
)

// Argon2id parameters (OWASP-recommended ballpark).
const (
	argonTime    = 3
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 4
	argonKeyLen  = 32
	argonSaltLen = 16
)

// HashPassword returns a PHC-style encoded Argon2id hash.
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword checks a password against an encoded Argon2id hash.
// Legacy PBKDF2 hashes from the Python panel ("pbkdf2$salt$dk", stdlib
// base64, PBKDF2-HMAC-SHA256, 200k iterations) are also accepted so
// migrated admins keep their passwords.
func VerifyPassword(password, encoded string) bool {
	if strings.HasPrefix(encoded, "pbkdf2$") {
		parts := strings.Split(encoded, "$")
		if len(parts) != 3 {
			return false
		}
		salt, err := base64.StdEncoding.DecodeString(parts[1])
		if err != nil || len(salt) == 0 || len(salt) > 64 {
			return false
		}
		want, err := base64.StdEncoding.DecodeString(parts[2])
		if err != nil || len(want) < 16 || len(want) > 64 {
			return false
		}
		got := pbkdf2.Key([]byte(password), salt, 200_000, len(want), sha256.New)
		return subtle.ConstantTimeCompare(got, want) == 1
	}
	parts := strings.Split(encoded, "$")
	// ["", "argon2id", "v=19", "m=...,t=...,p=...", salt, key]
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var mem, tim, par uint32
	for _, kv := range strings.Split(parts[3], ",") {
		kvParts := strings.SplitN(kv, "=", 2)
		if len(kvParts) != 2 {
			return false
		}
		n, err := strconv.ParseUint(kvParts[1], 10, 32)
		if err != nil {
			return false
		}
		switch kvParts[0] {
		case "m":
			mem = uint32(n)
		case "t":
			tim = uint32(n)
		case "p":
			par = uint32(n)
		}
	}
	// Bound every parameter before use: a planted hash (e.g. via a restored
	// backup) must not be able to panic (par truncating to uint8 0) or make
	// login allocate gigabytes / spin for minutes.
	if mem < 8*1024 || mem > 512*1024 || tim == 0 || tim > 10 || par == 0 || par > 16 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) < 16 || len(want) > 64 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, tim, mem, uint8(par), uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// ConstantTimeEqual for env-managed credentials.
func ConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
