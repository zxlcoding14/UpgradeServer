// Package pii provides authenticated encryption for small personal fields
// (phone / QQ / WeChat) stored on the feedback table. It is AES-256-GCM with a
// random nonce, base64url encoded as nonce‖ciphertext. A nil Cipher (empty
// secret) disables encryption and stores fields as plaintext, for local dev.
package pii

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
)

const nonceSize = 12

// Cipher encrypts/decrypts PII fields. The zero value is valid and is the
// disabled (plaintext passthrough) mode.
type Cipher struct {
	aead cipher.AEAD
}

// New builds a Cipher from a secret. An empty secret returns a disabled Cipher
// (nil, nil): callers may treat it as a no-op cipher whose methods pass data
// through unchanged. A 64-char secret is interpreted as hex; otherwise the
// secret is hashed with SHA-256 to derive the AES key.
func New(secret string) (*Cipher, error) {
	if secret == "" {
		return nil, nil
	}
	key, err := deriveKey(secret)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Cipher{aead: aead}, nil
}

// Enabled reports whether encryption is active.
func (c *Cipher) Enabled() bool { return c != nil && c.aead != nil }

// Encrypt seals plaintext. With a disabled Cipher it returns plaintext as-is.
func (c *Cipher) Encrypt(plaintext string) (string, error) {
	if plaintext == "" || !c.Enabled() {
		return plaintext, nil
	}
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := c.aead.Seal(nil, nonce, []byte(plaintext), nil)
	out := make([]byte, 0, nonceSize+len(ct))
	out = append(out, nonce...)
	out = append(out, ct...)
	return base64.RawURLEncoding.EncodeToString(out), nil
}

// Decrypt opens ciphertext. With a disabled Cipher it returns ct as-is.
func (c *Cipher) Decrypt(ct string) (string, error) {
	if ct == "" || !c.Enabled() {
		return ct, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(ct)
	if err != nil {
		return "", err
	}
	if len(raw) < nonceSize {
		return "", errors.New("pii: ciphertext too short")
	}
	nonce, body := raw[:nonceSize], raw[nonceSize:]
	pt, err := c.aead.Open(nil, nonce, body, nil)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

func deriveKey(secret string) ([]byte, error) {
	if len(secret) == 64 {
		if key, err := hex.DecodeString(secret); err == nil {
			return key, nil
		}
	}
	sum := sha256.Sum256([]byte(secret))
	return sum[:], nil
}
