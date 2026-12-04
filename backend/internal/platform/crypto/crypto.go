// Package crypto provides password hashing (Argon2id), field-level AES-256-GCM
// encryption for PII at rest, opaque token helpers and display masking.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// ---------------------------------------------------------------------------
// Argon2id password hashing (PHC string format)
// ---------------------------------------------------------------------------

// PasswordParams are the Argon2id cost parameters. Defaults follow the OWASP
// recommendation (m=19 MiB, t=2, p=1) raised to 64 MiB.
type PasswordParams struct {
	Memory      uint32 // KiB
	Iterations  uint32
	Parallelism uint8
	SaltLen     uint32
	KeyLen      uint32
}

var DefaultPasswordParams = PasswordParams{Memory: 64 * 1024, Iterations: 3, Parallelism: 2, SaltLen: 16, KeyLen: 32}

var (
	ErrInvalidHash         = errors.New("crypto: invalid password hash encoding")
	ErrIncompatibleVersion = errors.New("crypto: incompatible argon2 version")
)

// HashPassword returns an Argon2id PHC string:
// $argon2id$v=19$m=65536,t=3,p=2$<salt>$<hash>
func HashPassword(password string, p PasswordParams) (string, error) {
	salt := make([]byte, p.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("crypto: read salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, p.Iterations, p.Memory, p.Parallelism, p.KeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.Memory, p.Iterations, p.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword checks password against an Argon2id PHC string in constant time.
// needsRehash reports that the stored hash uses weaker parameters than want.
func VerifyPassword(password, encoded string, want PasswordParams) (ok, needsRehash bool, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, false, ErrInvalidHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil {
		return false, false, ErrInvalidHash
	}
	if version != argon2.Version {
		return false, false, ErrIncompatibleVersion
	}
	var p PasswordParams
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Iterations, &p.Parallelism); err != nil {
		return false, false, ErrInvalidHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, false, ErrInvalidHash
	}
	hash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(hash) == 0 {
		return false, false, ErrInvalidHash
	}
	// Refuse absurd parameters from a corrupted/hostile row (memory-exhaustion guard).
	if p.Memory > 1<<20 || p.Iterations > 10 || p.Parallelism == 0 || p.Parallelism > 16 {
		return false, false, ErrInvalidHash
	}
	p.SaltLen, p.KeyLen = uint32(len(salt)), uint32(len(hash))
	got := argon2.IDKey([]byte(password), salt, p.Iterations, p.Memory, p.Parallelism, p.KeyLen)
	ok = subtle.ConstantTimeCompare(hash, got) == 1
	needsRehash = ok && (p.Memory < want.Memory || p.Iterations < want.Iterations || p.Parallelism < want.Parallelism)
	return ok, needsRehash, nil
}

// ---------------------------------------------------------------------------
// AES-256-GCM field encryption
// ---------------------------------------------------------------------------

const fieldVersion byte = 1

// FieldCipher encrypts individual column values. Output layout:
//
//	version(1) || nonce(12) || ciphertext||tag
//
// The caller supplies associated data (e.g. "users.totp_secret:<user id>") that is
// authenticated but not stored, binding a ciphertext to its column and row so it
// cannot be swapped between records.
type FieldCipher struct {
	aead cipher.AEAD
}

func NewFieldCipher(key []byte) (*FieldCipher, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("crypto: field key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("crypto: new cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto: new gcm: %w", err)
	}
	return &FieldCipher{aead: aead}, nil
}

func (f *FieldCipher) Encrypt(plaintext, aad []byte) ([]byte, error) {
	nonce := make([]byte, f.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("crypto: read nonce: %w", err)
	}
	out := make([]byte, 0, 1+len(nonce)+len(plaintext)+f.aead.Overhead())
	out = append(out, fieldVersion)
	out = append(out, nonce...)
	return f.aead.Seal(out, nonce, plaintext, aad), nil
}

func (f *FieldCipher) Decrypt(blob, aad []byte) ([]byte, error) {
	ns := f.aead.NonceSize()
	if len(blob) < 1+ns+f.aead.Overhead() || blob[0] != fieldVersion {
		return nil, errors.New("crypto: malformed ciphertext")
	}
	pt, err := f.aead.Open(nil, blob[1:1+ns], blob[1+ns:], aad)
	if err != nil {
		return nil, errors.New("crypto: decryption failed")
	}
	return pt, nil
}

// ---------------------------------------------------------------------------
// Opaque tokens & masking
// ---------------------------------------------------------------------------

// RandomToken returns n random bytes encoded as unpadded URL-safe base64.
func RandomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("crypto: read random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken returns the SHA-256 of a high-entropy opaque token (refresh/onboarding
// tokens). Fast hashing is appropriate because the input is 256 random bits.
func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// MaskTail keeps the last `keep` characters and masks the rest: "XXXXXX1234".
func MaskTail(s string, keep int) string {
	r := []rune(s)
	if len(r) <= keep {
		return strings.Repeat("X", len(r))
	}
	return strings.Repeat("X", len(r)-keep) + string(r[len(r)-keep:])
}

// MaskPAN renders ABCDE1234F as "AB******4F" for API responses.
func MaskPAN(pan string) string {
	r := []rune(pan)
	if len(r) != 10 {
		return MaskTail(pan, 0)
	}
	return string(r[:2]) + "******" + string(r[8:])
}
