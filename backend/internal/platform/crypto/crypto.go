// Package crypto implements AES-256-GCM encryption for secrets stored at rest.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
)

// ErrInvalidCiphertext is returned when the ciphertext is malformed or fails authentication.
var ErrInvalidCiphertext = errors.New("crypto: invalid ciphertext")

// Cipher encrypts and decrypts blobs with a single AES-256-GCM master key.
type Cipher struct {
	aead cipher.AEAD
}

// New creates a Cipher. The key must be exactly 32 bytes.
func New(key []byte) (*Cipher, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("crypto: key must be 32 bytes, got %d", len(key))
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

// Encrypt returns nonce||ciphertext. A fresh random nonce is used on every call.
// aad is optional associated data that must be supplied again on Decrypt
// (e.g. the row id) to bind the ciphertext to its context.
func (c *Cipher) Encrypt(plaintext, aad []byte) ([]byte, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return c.aead.Seal(nonce, nonce, plaintext, aad), nil
}

// Decrypt reverses Encrypt.
func (c *Cipher) Decrypt(blob, aad []byte) ([]byte, error) {
	ns := c.aead.NonceSize()
	if len(blob) < ns+c.aead.Overhead() {
		return nil, ErrInvalidCiphertext
	}
	pt, err := c.aead.Open(nil, blob[:ns], blob[ns:], aad)
	if err != nil {
		return nil, ErrInvalidCiphertext
	}
	return pt, nil
}
