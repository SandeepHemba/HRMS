package employee

import (
	"crypto/rand"
	"math/big"

	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
)

// TemporaryPassword returns a random 12-character password that satisfies the
// platform policy (upper, lower, digit) and avoids look-alike characters.
func TemporaryPassword() (string, error) {
	const (
		lower = "abcdefghijkmnpqrstuvwxyz"
		upper = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		digit = "23456789"
		all   = lower + upper + digit
	)
	pick := func(set string) (byte, error) {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		if err != nil {
			return 0, err
		}
		return set[n.Int64()], nil
	}
	b := make([]byte, 12)
	for i, set := range []string{lower, upper, digit} {
		c, err := pick(set)
		if err != nil {
			return "", err
		}
		b[i] = c
	}
	for i := 3; i < len(b); i++ {
		c, err := pick(all)
		if err != nil {
			return "", err
		}
		b[i] = c
	}
	// Fisher-Yates so the guaranteed classes are not always first.
	for i := len(b) - 1; i > 0; i-- {
		j, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", err
		}
		b[i], b[j.Int64()] = b[j.Int64()], b[i]
	}
	return string(b), nil
}

// HashPassword uses the platform-wide Argon2id cost; identity re-hashes at sign-in if it rises.
func HashPassword(p string) (string, error) {
	return crypto.HashPassword(p, crypto.DefaultPasswordParams)
}
