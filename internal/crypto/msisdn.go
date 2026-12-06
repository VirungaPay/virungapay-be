// Package crypto encrypts personal data at rest (MSISDNs for tip payees).
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

// MSISDN protects mobile numbers with AES-GCM.
type MSISDN struct {
	gcm cipher.AEAD
}

// NewMSISDN builds a cipher from a 32-byte key (raw or base64).
func NewMSISDN(key string) (*MSISDN, error) {
	raw, err := decodeKey(key)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &MSISDN{gcm: gcm}, nil
}

func decodeKey(key string) ([]byte, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, errors.New("PII_ENCRYPTION_KEY is required")
	}
	if decoded, err := base64.StdEncoding.DecodeString(key); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	if len(key) == 32 {
		return []byte(key), nil
	}
	return nil, fmt.Errorf("PII_ENCRYPTION_KEY must be 32 bytes (raw or base64)")
}

// Encrypt returns ciphertext and nonce for a normalized MSISDN.
func (m *MSISDN) Encrypt(msisdn string) (ciphertext, nonce []byte, err error) {
	nonce = make([]byte, m.gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, err
	}
	ciphertext = m.gcm.Seal(nil, nonce, []byte(msisdn), nil)
	return ciphertext, nonce, nil
}

// Decrypt recovers the MSISDN.
func (m *MSISDN) Decrypt(ciphertext, nonce []byte) (string, error) {
	plain, err := m.gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// Last4 returns the last four digits for display.
func Last4(msisdn string) string {
	digits := make([]rune, 0, len(msisdn))
	for _, r := range msisdn {
		if r >= '0' && r <= '9' {
			digits = append(digits, r)
		}
	}
	if len(digits) < 4 {
		return ""
	}
	return string(digits[len(digits)-4:])
}

// Mask keeps country hint but hides the subscriber number in logs.
func Mask(msisdn string) string {
	last := Last4(msisdn)
	if last == "" {
		return "***"
	}
	return "***" + last
}
