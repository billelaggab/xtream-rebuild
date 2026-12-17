package auth

import (
	"strings"
	"testing"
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
