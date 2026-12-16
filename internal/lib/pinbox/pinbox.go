// Package pinbox keeps a reversible copy of the PIN of a user for the administration to see and hand over: AES-256-GCM
// with a key derived from the signing key of the service. Logging in still checks the bcrypt hash; a copy sealed with
// another key (the signing key changed) does not open and the PIN is shown as unknown.
package pinbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
)

type Box struct{ aead cipher.AEAD }

// New makes a box from the signing key; an empty key gives a box that seals nothing.
func New(signingKey string) *Box {
	if signingKey == "" {
		return &Box{}
	}
	key := sha256.Sum256([]byte("rms-pin-v1:" + signingKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return &Box{}
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return &Box{}
	}
	return &Box{aead: aead}
}

var ErrNoKey = errors.New("pinbox: no key")

// Seal returns the sealed PIN; "" when the box has no key.
func (b *Box) Seal(pin string) (string, error) {
	if b == nil || b.aead == nil {
		return "", nil
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b.aead.Seal(nonce, nonce, []byte(pin), nil)), nil
}

// Open returns the PIN of a sealed value.
func (b *Box) Open(sealed string) (string, error) {
	if b == nil || b.aead == nil {
		return "", ErrNoKey
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < b.aead.NonceSize() {
		return "", errors.New("pinbox: malformed")
	}
	n := b.aead.NonceSize()
	pin, err := b.aead.Open(nil, raw[:n], raw[n:], nil)
	return string(pin), err
}

// NewPIN returns a random PIN of the given number of digits.
func NewPIN(digits int) (string, error) {
	out := make([]byte, digits)
	for i := range out {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		out[i] = byte('0' + n.Int64())
	}
	return string(out), nil
}

// NewToken returns a random token of a user: 32 hex digits.
func NewToken() (string, error) {
	b := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	const hex = "0123456789abcdef"
	out := make([]byte, 32)
	for i, v := range b {
		out[i*2], out[i*2+1] = hex[v>>4], hex[v&15]
	}
	return string(out), nil
}
