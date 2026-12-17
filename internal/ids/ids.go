// Package ids generates and validates immutable public identifiers, labels,
// and random secrets. Public identifiers are what the printed QR code encodes.
package ids

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"regexp"
)

// publicIDLength is 12 characters of RFC 4648 base32 (60 bits of entropy).
const publicIDLength = 12

// base32Alphabet has 32 symbols, so a byte masked with &31 is unbiased.
const base32Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"

var publicIDPattern = regexp.MustCompile(`^[A-Z2-7]{12}$`)

// NewPublicID returns a fresh, unguessable public identifier.
func NewPublicID() (string, error) {
	buf := make([]byte, publicIDLength)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("random public id: %w", err)
	}
	out := make([]byte, publicIDLength)
	for i, b := range buf {
		out[i] = base32Alphabet[b&31]
	}
	return string(out), nil
}

// ValidPublicID reports whether s has the shape of a public identifier.
func ValidPublicID(s string) bool {
	return publicIDPattern.MatchString(s)
}

// NewSecret returns a URL-safe random secret of 32 bytes, used for session
// and API tokens and for the first-run setup token.
func NewSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("random secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// RandomHex returns 2n lowercase hex characters from n random bytes.
func RandomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("random hex: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// HashSecret returns the SHA-256 verifier stored in place of a secret.
// Secrets are high-entropy random values, so a fast hash is appropriate here
// (unlike user passwords, which use Argon2id).
func HashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
