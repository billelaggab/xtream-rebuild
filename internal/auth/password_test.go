package auth

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("s3cret-pass")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("unexpected hash format: %q", hash)
	}
	if !VerifyPassword("s3cret-pass", hash) {
		t.Fatal("expected password to verify")
	}
	if VerifyPassword("wrong-pass", hash) {
		t.Fatal("wrong password must not verify")
	}
	if VerifyPassword("s3cret-pass", "not-a-hash") {
		t.Fatal("malformed hash must not verify")
	}
}

func TestHashPasswordUsesRandomSalt(t *testing.T) {
	a, err := HashPassword("same-password")
	if err != nil {
		t.Fatal(err)
	}
	b, err := HashPassword("same-password")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("hashes should differ because salts are random")
	}
}

func TestLegacyPasswordFormats(t *testing.T) {
	md5Sum := md5.Sum([]byte("legacy-pass"))
	md5Hex := hex.EncodeToString(md5Sum[:])
	sha1Sum := sha1.Sum([]byte("legacy-pass"))
	sha1Hex := hex.EncodeToString(sha1Sum[:])
	sha256Sum := sha256.Sum256([]byte("legacy-pass"))
	sha256Hex := hex.EncodeToString(sha256Sum[:])
	bcryptHash, err := bcrypt.GenerateFromPassword([]byte("legacy-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	bcryptY := "$2y$" + string(bcryptHash[4:])

	cases := []struct {
		name string
		hash string
	}{
		{"tagged md5", "md5:" + md5Hex},
		{"bare md5", md5Hex},
		{"tagged sha1", "sha1:" + sha1Hex},
		{"tagged sha256", "sha256:" + sha256Hex},
		{"plain tag", "plain:legacy-pass"},
		{"bcrypt", string(bcryptHash)},
		{"bcrypt 2y", bcryptY},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !VerifyPassword("legacy-pass", tc.hash) {
				t.Fatalf("expected %q to verify", tc.name)
			}
			if VerifyPassword("wrong-pass", tc.hash) {
				t.Fatalf("wrong password must not verify against %q", tc.name)
			}
			if !NeedsRehash(tc.hash) {
				t.Fatalf("%q should need rehash", tc.name)
			}
		})
	}

	argon, err := HashPassword("legacy-pass")
	if err != nil {
		t.Fatal(err)
	}
	if NeedsRehash(argon) {
		t.Fatal("argon2id hash must not need rehash")
	}
	if VerifyPassword("legacy-pass", "md5:nothex") {
		t.Fatal("malformed md5 tag must not verify")
	}
}

func TestNewTokenAndHash(t *testing.T) {
	token, err := NewToken(32)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 64 {
		t.Fatalf("expected 64 hex chars, got %d", len(token))
	}
	if HashToken(token) == token || len(HashToken(token)) != 64 {
		t.Fatal("unexpected token hash")
	}
	other, _ := NewToken(32)
	if token == other {
		t.Fatal("tokens must be unique")
	}
}

func TestRandomPassword(t *testing.T) {
	pw, err := RandomPassword(16)
	if err != nil {
		t.Fatal(err)
	}
	if len(pw) != 16 {
		t.Fatalf("expected 16 chars, got %d", len(pw))
	}
}
