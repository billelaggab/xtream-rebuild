package auth

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

const (
	argonMemory  uint32 = 64 * 1024
	argonTime    uint32 = 3
	argonThreads uint8  = 2
	argonKeyLen  uint32 = 32
	saltLen             = 16
)

// HashPassword produces an Argon2id hash using a random salt.
func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword checks password against a stored hash. Argon2id is the
// native format; bcrypt and tagged legacy formats (md5:, sha1:, sha256:,
// plain:) are accepted so migrated legacy accounts can keep working until
// their first successful login re-hashes them with Argon2id.
func VerifyPassword(password, encoded string) bool {
	if strings.HasPrefix(encoded, "$argon2id$") {
		return verifyArgon2id(password, encoded)
	}
	if strings.HasPrefix(encoded, "$2a$") || strings.HasPrefix(encoded, "$2b$") || strings.HasPrefix(encoded, "$2y$") {
		if bcrypt.CompareHashAndPassword([]byte(encoded), []byte(password)) == nil {
			return true
		}
		// Go's bcrypt historically only accepted $2a$/$2b$; $2y$ is wire-compatible.
		if strings.HasPrefix(encoded, "$2y$") {
			normalized := "$2a$" + encoded[4:]
			return bcrypt.CompareHashAndPassword([]byte(normalized), []byte(password)) == nil
		}
		return false
	}
	if plain, ok := strings.CutPrefix(encoded, "plain:"); ok {
		return subtle.ConstantTimeCompare([]byte(password), []byte(plain)) == 1
	}
	if sum, ok := taggedHex(encoded, "md5:"); ok {
		return compareDigestHex(password, "md5", sum)
	}
	if sum, ok := taggedHex(encoded, "sha1:"); ok {
		return compareDigestHex(password, "sha1", sum)
	}
	if sum, ok := taggedHex(encoded, "sha256:"); ok {
		return compareDigestHex(password, "sha256", sum)
	}
	// Untagged hex digests are treated as legacy MD5/SHA1/SHA256 hashes.
	switch len(encoded) {
	case 32:
		return compareDigestHex(password, "md5", encoded)
	case 40:
		return compareDigestHex(password, "sha1", encoded)
	case 64:
		return compareDigestHex(password, "sha256", encoded)
	}
	return false
}

// NeedsRehash reports whether a stored hash should be upgraded to Argon2id
// after a successful password check.
func NeedsRehash(encoded string) bool {
	return !strings.HasPrefix(encoded, "$argon2id$")
}

func taggedHex(encoded, prefix string) (string, bool) {
	sum, ok := strings.CutPrefix(encoded, prefix)
	if !ok {
		return "", false
	}
	sum = strings.TrimSpace(sum)
	switch len(sum) {
	case 32, 40, 64:
		return sum, true
	}
	return "", false
}

func compareDigestHex(password, algo, wantHex string) bool {
	var got []byte
	switch algo {
	case "md5":
		sum := md5.Sum([]byte(password))
		got = sum[:]
	case "sha1":
		sum := sha1.Sum([]byte(password))
		got = sum[:]
	case "sha256":
		sum := sha256.Sum256([]byte(password))
		got = sum[:]
	default:
		return false
	}
	want, err := hex.DecodeString(strings.ToLower(wantHex))
	if err != nil || len(want) != len(got) {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

func verifyArgon2id(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}

	var memory uint32
	var iterations uint32
	var threads uint64
	for _, kv := range strings.Split(parts[3], ",") {
		pair := strings.SplitN(kv, "=", 2)
		if len(pair) != 2 {
			return false
		}
		switch pair[0] {
		case "m":
			v, err := strconv.ParseUint(pair[1], 10, 32)
			if err != nil {
				return false
			}
			memory = uint32(v)
		case "t":
			v, err := strconv.ParseUint(pair[1], 10, 32)
			if err != nil {
				return false
			}
			iterations = uint32(v)
		case "p":
			v, err := strconv.ParseUint(pair[1], 10, 8)
			if err != nil {
				return false
			}
			threads = v
		}
	}
	if memory == 0 || iterations == 0 || threads == 0 {
		return false
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) == 0 {
		return false
	}

	computed := argon2.IDKey([]byte(password), salt, iterations, memory, uint8(threads), uint32(len(expected)))
	return subtle.ConstantTimeCompare(computed, expected) == 1
}

// NewToken returns n random bytes encoded as lowercase hex.
func NewToken(n int) (string, error) {
	if n <= 0 {
		return "", errors.New("token size must be positive")
	}
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// HashToken returns the SHA-256 hex digest of a token, used for DB storage.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// RandomPassword returns a random password from an unambiguous alphabet.
func RandomPassword(n int) (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	if n <= 0 {
		n = 12
	}
	buf := make([]byte, n)
	random := make([]byte, n)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	for i := range buf {
		buf[i] = alphabet[int(random[i])%len(alphabet)]
	}
	return string(buf), nil
}
