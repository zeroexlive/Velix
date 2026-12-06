package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// PasswordParams are Argon2id parameters. Defaults follow OWASP guidance
// (m=64MiB, t=3, p=2). Tests inject cheap parameters explicitly.
type PasswordParams struct {
	MemoryKiB  uint32
	Iterations uint32
	Parallel   uint8
	SaltLen    uint32
	KeyLen     uint32
}

func DefaultPasswordParams() PasswordParams {
	return PasswordParams{MemoryKiB: 64 * 1024, Iterations: 3, Parallel: 2, SaltLen: 16, KeyLen: 32}
}

func HashPassword(password string, p PasswordParams) (string, error) {
	if len(password) < 12 {
		return "", fmt.Errorf("%w: password must be at least 12 characters", ErrValidation)
	}
	if len(password) > 256 {
		return "", fmt.Errorf("%w: password too long", ErrValidation)
	}
	salt := make([]byte, p.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, p.Iterations, p.MemoryKiB, p.Parallel, p.KeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		p.MemoryKiB, p.Iterations, p.Parallel,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" {
		return false
	}
	var m, t uint32
	var par uint8
	for _, kv := range strings.Split(parts[3], ",") {
		f := strings.SplitN(kv, "=", 2)
		if len(f) != 2 {
			return false
		}
		n, err := strconv.ParseUint(f[1], 10, 32)
		if err != nil {
			return false
		}
		switch f[0] {
		case "m":
			m = uint32(n)
		case "t":
			t = uint32(n)
		case "p":
			par = uint8(n)
		default:
			return false
		}
	}
	// Bound parameters from stored strings to avoid DoS via crafted rows.
	if m == 0 || m > 1024*1024 || t == 0 || t > 10 || par == 0 || par > 16 {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 || len(want) > 128 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, t, m, par, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

var errNoKey = errors.New("auth: no mfa key")
