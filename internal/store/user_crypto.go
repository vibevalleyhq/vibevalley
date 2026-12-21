package store

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// SessionTokenPrefix prefixes team login session bearer tokens.
	SessionTokenPrefix = "vv_ses_"
	// PATTokenPrefix prefixes team personal access tokens for CLI / automation.
	PATTokenPrefix = "vv_pat_"
	// InviteCodePrefix prefixes team invitation codes.
	InviteCodePrefix = "vv_inv_"

	passwordAlgoLabel  = "pbkdf2-sha256"
	passwordIterations = 210000
	passwordSaltBytes  = 16
	passwordKeyBytes   = 32
)

// HashPassword hashes a plaintext password with PBKDF2-HMAC-SHA256 and a random 16-byte salt.
func HashPassword(plain string) (string, error) {
	if len(plain) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	salt := make([]byte, passwordSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	dk, err := pbkdf2.Key(sha256.New, plain, salt, passwordIterations, passwordKeyBytes)
	if err != nil {
		return "", fmt.Errorf("derive password key: %w", err)
	}
	return fmt.Sprintf("%s$%d$%s$%s", passwordAlgoLabel, passwordIterations, hex.EncodeToString(salt), hex.EncodeToString(dk)), nil
}

// VerifyPassword verifies plain against an encoded PBKDF2-HMAC-SHA256 hash in constant time.
func VerifyPassword(plain, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != passwordAlgoLabel {
		return false
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters < 10000 || iters > 5_000_000 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil || len(salt) < 8 {
		return false
	}
	want, err := hex.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, plain, salt, iters, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// GeneratePrefixedSecretToken mints a high-entropy random secret with prefix and returns
// (rawToken, sha256HexHash, displayPrefix, err).
func GeneratePrefixedSecretToken(prefix string, numBytes int) (rawToken, tokenHash, tokenPrefix string, err error) {
	if numBytes <= 0 {
		numBytes = 32
	}
	buf := make([]byte, numBytes)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", fmt.Errorf("generate random secret: %w", err)
	}
	rawToken = prefix + hex.EncodeToString(buf)
	tokenHash = HashBearerToken(rawToken)
	prefLen := min(len(prefix)+6, len(rawToken))
	tokenPrefix = rawToken[:prefLen]
	return rawToken, tokenHash, tokenPrefix, nil
}

// HashBearerToken computes the canonical lowercase SHA-256 hex digest of a raw bearer token.
func HashBearerToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
