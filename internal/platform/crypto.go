package platform

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"gitage/internal/model"
)

// SecretBox encrypts and decrypts secrets with AES-256-GCM using versioned envelopes:
// v1:<key_id>:<base64url(nonce)>:<base64url(ciphertext)>
type SecretBox struct {
	key   []byte
	keyID string
	// enabled is false when no master key is configured.
	enabled bool
}

var errNoMasterKey = errors.New("master key not configured")

// NewSecretBox creates a SecretBox from the supplied master key material. Empty key yields a disabled box.
func NewSecretBox(masterKey string) (*SecretBox, error) {
	masterKey = strings.TrimSpace(masterKey)
	if masterKey == "" {
		return &SecretBox{enabled: false}, nil
	}
	key, err := deriveMasterKey(masterKey)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(key)
	return &SecretBox{key: key, keyID: hex.EncodeToString(sum[:4]), enabled: true}, nil
}

func deriveMasterKey(s string) ([]byte, error) {
	if len(s) == 64 {
		if b, err := hex.DecodeString(s); err == nil {
			return b, nil
		}
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	// Derive deterministically from arbitrary passphrase.
	sum := sha256.Sum256([]byte(s))
	return sum[:], nil
}

// Enabled reports whether a master key is configured.
func (b *SecretBox) Enabled() bool { return b != nil && b.enabled }

// KeyID returns the key identifier embedded in envelopes.
func (b *SecretBox) KeyID() string {
	if b == nil {
		return ""
	}
	return b.keyID
}

// Encrypt encrypts plaintext with AAD = entityID + "|" + field.
func (b *SecretBox) Encrypt(plaintext, entityID, field string) (string, error) {
	if !b.Enabled() {
		return "", model.ErrMasterKeyNeeded
	}
	block, err := aes.NewCipher(b.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	aad := []byte(entityID + "|" + field)
	ct := gcm.Seal(nil, nonce, []byte(plaintext), aad)
	return fmt.Sprintf("v1:%s:%s:%s", b.keyID,
		base64.RawURLEncoding.EncodeToString(nonce),
		base64.RawURLEncoding.EncodeToString(ct)), nil
}

// Decrypt opens an envelope produced by Encrypt. AAD mismatch or tampering fails.
func (b *SecretBox) Decrypt(envelope, entityID, field string) (string, error) {
	if !b.Enabled() {
		return "", model.ErrMasterKeyNeeded
	}
	parts := strings.Split(envelope, ":")
	if len(parts) != 4 || parts[0] != "v1" {
		return "", errors.New("invalid secret envelope")
	}
	if parts[1] != b.keyID {
		return "", errors.New("secret key id mismatch")
	}
	nonce, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", errors.New("invalid secret nonce")
	}
	ct, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil {
		return "", errors.New("invalid secret ciphertext")
	}
	block, err := aes.NewCipher(b.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	aad := []byte(entityID + "|" + field)
	pt, err := gcm.Open(nil, nonce, ct, aad)
	if err != nil {
		return "", errors.New("secret decryption failed")
	}
	return string(pt), nil
}

// MaskSecret returns a fixed mask plus the last 4 characters of a secret.
func MaskSecret(secret string) (masked, last4 string) {
	runes := []rune(secret)
	if len(runes) >= 4 {
		last4 = string(runes[len(runes)-4:])
	} else {
		last4 = ""
	}
	return "••••••••" + last4, last4
}

// RandomHex returns n random bytes hex encoded.
func RandomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// RandomToken returns n random bytes URL-safe base64 encoded (no padding).
func RandomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// NewID returns an opaque identifier with a prefix, e.g. usr_<hex>.
func NewID(prefix string) string {
	h, err := RandomHex(10)
	if err != nil {
		return prefix + "_fallback"
	}
	return prefix + "_" + h
}

// HashSessionID hashes a raw session token with SHA-256 hex.
func HashSessionID(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// SessionPublicID returns a short non-reversible public identifier for a session hash.
func SessionPublicID(idHash string) string {
	if len(idHash) > 16 {
		return idHash[:16]
	}
	return idHash
}
