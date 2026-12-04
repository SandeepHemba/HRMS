package crypto

import (
	"bytes"
	"strings"
	"testing"
)

var fastParams = PasswordParams{Memory: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLen: 16, KeyLen: 32}

func TestPasswordRoundTrip(t *testing.T) {
	h, err := HashPassword("Correct Horse 9!", fastParams)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=8192,t=1,p=1$") {
		t.Fatalf("unexpected encoding: %s", h)
	}
	ok, rehash, err := VerifyPassword("Correct Horse 9!", h, fastParams)
	if err != nil || !ok || rehash {
		t.Fatalf("verify: ok=%v rehash=%v err=%v", ok, rehash, err)
	}
	ok, _, err = VerifyPassword("wrong", h, fastParams)
	if err != nil || ok {
		t.Fatalf("wrong password accepted: ok=%v err=%v", ok, err)
	}
	// stronger target parameters => rehash requested on success
	_, rehash, _ = VerifyPassword("Correct Horse 9!", h, PasswordParams{Memory: 16 * 1024, Iterations: 2, Parallelism: 1})
	if !rehash {
		t.Fatal("expected needsRehash with stronger parameters")
	}
}

func TestPasswordSaltedAndMalformed(t *testing.T) {
	a, _ := HashPassword("x", fastParams)
	b, _ := HashPassword("x", fastParams)
	if a == b {
		t.Fatal("hashes must be salted")
	}
	for _, bad := range []string{"", "plain", "$argon2id$v=19$m=1,t=1,p=1$AAAA", "$argon2i$v=19$m=8,t=1,p=1$AAAA$AAAA", "$argon2id$v=19$m=999999999,t=1,p=1$AAAA$AAAA"} {
		if _, _, err := VerifyPassword("x", bad, fastParams); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestFieldCipher(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	fc, err := NewFieldCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	aad := []byte("users.totp_secret:abc")
	ct, err := fc.Encrypt([]byte("JBSWY3DPEHPK3PXP"), aad)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte("JBSWY3DPEHPK3PXP")) {
		t.Fatal("plaintext visible in ciphertext")
	}
	pt, err := fc.Decrypt(ct, aad)
	if err != nil || string(pt) != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("decrypt: %q %v", pt, err)
	}
	if _, err := fc.Decrypt(ct, []byte("users.totp_secret:other")); err == nil {
		t.Fatal("ciphertext must be bound to its AAD")
	}
	ct[len(ct)-1] ^= 1
	if _, err := fc.Decrypt(ct, aad); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
	if _, err := fc.Decrypt([]byte{1, 2, 3}, aad); err == nil {
		t.Fatal("short ciphertext accepted")
	}
	if _, err := NewFieldCipher(make([]byte, 16)); err == nil {
		t.Fatal("16-byte key must be rejected")
	}
	c1, _ := fc.Encrypt([]byte("same"), nil)
	c2, _ := fc.Encrypt([]byte("same"), nil)
	if bytes.Equal(c1, c2) {
		t.Fatal("nonce reuse")
	}
}

func TestTokensAndMasking(t *testing.T) {
	a, _ := RandomToken(32)
	b, _ := RandomToken(32)
	if a == b || len(a) < 43 {
		t.Fatalf("weak tokens: %q %q", a, b)
	}
	if !bytes.Equal(HashToken("x"), HashToken("x")) || bytes.Equal(HashToken("x"), HashToken("y")) {
		t.Fatal("HashToken must be deterministic and collision-free for distinct inputs")
	}
	if got := MaskPAN("ABCDE1234F"); got != "AB******4F" {
		t.Fatalf("MaskPAN = %q", got)
	}
	if got := MaskTail("123456789012", 4); got != "XXXXXXXX9012" {
		t.Fatalf("MaskTail = %q", got)
	}
}

func TestParseGSTIN(t *testing.T) {
	valid := []string{"27AAPFU0939F1ZV", "27aapfu0939f1zv ", "07AAGFF2194N1Z1", "27AAACR5055K1Z7"}
	for _, v := range valid {
		g, err := ParseGSTIN(v)
		if err != nil {
			t.Fatalf("%q should be valid: %v", v, err)
		}
		if g.StateCode != g.Number[:2] || g.PAN != g.Number[2:12] {
			t.Fatalf("bad derivation: %+v", g)
		}
	}
	g, _ := ParseGSTIN("27AAPFU0939F1ZV")
	if g.PAN != "AAPFU0939F" || g.StateCode != "27" || g.StateName != "Maharashtra" {
		t.Fatalf("derived parts wrong: %+v", g)
	}

	cases := map[string]error{
		"":                 ErrGSTINFormat,
		"27AAPFU0939F1Z":   ErrGSTINFormat,
		"27AAPFU0939F1ZVV": ErrGSTINFormat,
		"27AAPFU0939F1XV":  ErrGSTINFormat, // 14th char must be Z
		"28AAPFU0939F1ZV":  ErrGSTINState,  // 28 is not a current code
		"27AAPFU0939F1ZW":  ErrGSTINChecksum,
		"27AAPFU0939F1Z0":  ErrGSTINChecksum,
	}
	for in, want := range cases {
		if _, err := ParseGSTIN(in); err != want {
			t.Errorf("ParseGSTIN(%q) = %v, want %v", in, err, want)
		}
	}
}
