// Package secrets encrypts the secrets of connector services and instances
// before they are stored (AES-256-GCM, a random nonce per value).
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// KeySize is the length of the key in bytes.
const KeySize = 32

// ErrDecrypt means a stored value cannot be decrypted: it was encrypted with
// another key or has been altered.
var ErrDecrypt = errors.New("cannot decrypt the stored secret: wrong KNOWCEL_SECRETS_KEY or damaged data")

// Box encrypts and decrypts values with one key.
type Box struct {
	aead cipher.AEAD
}

// ParseKey decodes a key given as base64 (standard or URL alphabet, padded or
// not) of exactly KeySize bytes, as `openssl rand -base64 32` prints it.
func ParseKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if key, err := enc.DecodeString(s); err == nil {
			if len(key) != KeySize {
				return nil, fmt.Errorf("must decode to %d bytes, got %d", KeySize, len(key))
			}
			return key, nil
		}
	}
	return nil, errors.New("must be base64 (for example from `openssl rand -base64 32`)")
}

// New returns a Box for key, which must be KeySize bytes.
func New(key []byte) (*Box, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("secrets key must be %d bytes, got %d", KeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Encrypt returns nonce || ciphertext. context is authenticated but not
// stored: it binds a value to what it belongs to (for example a row id), so a
// value copied to another row does not decrypt.
func (b *Box) Encrypt(plaintext, context []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return b.aead.Seal(nonce, nonce, plaintext, context), nil
}

// Decrypt reverses Encrypt with the same context.
func (b *Box) Decrypt(data, context []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(data) < n+b.aead.Overhead() {
		return nil, ErrDecrypt
	}
	plain, err := b.aead.Open(nil, data[:n], data[n:], context)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}
