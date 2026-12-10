package ledger

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Sealer encrypts the payee details with AES-256-GCM under a key that only
// the Studio server holds (PAYEE_KEY in Secret Manager). Anyone who can
// write to the database but doesn't have the key can't put in other
// details: Studio refuses anything it can't open.
type Sealer struct{ aead cipher.AEAD }

// ErrTampered means stored payee details don't open with the key: they were
// changed outside Studio, rolled back, or the key is wrong.
var ErrTampered = errors.New("ledger: the stored payment details failed their check")

// ErrNoKey means payee details can't be saved because no key is set.
var ErrNoKey = errors.New("ledger: PAYEE_KEY isn't set, so payment details can't be saved")

// NewSealer takes the key as base64 of 32 random bytes
// (openssl rand -base64 32).
func NewSealer(key string) (*Sealer, error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(key))
	if err != nil || len(k) != 32 {
		return nil, errors.New("PAYEE_KEY must be 32 random bytes in base64 (openssl rand -base64 32)")
	}
	b, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: g}, nil
}

const sealPrefix = "v1:"

// seal encrypts v as JSON. what binds the result to where it's stored, so a
// value can't be moved from one place to another.
func (s *Sealer) seal(what string, v any) (string, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return sealPrefix + base64.StdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, plain, []byte(what))), nil
}

func (s *Sealer) open(what, sealed string, v any) error {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, sealPrefix))
	if !strings.HasPrefix(sealed, sealPrefix) || err != nil || len(raw) < s.aead.NonceSize() {
		return ErrTampered
	}
	n := s.aead.NonceSize()
	plain, err := s.aead.Open(nil, raw[:n], raw[n:], []byte(what))
	if err != nil {
		return ErrTampered
	}
	if err := json.Unmarshal(plain, v); err != nil {
		return fmt.Errorf("%w: %v", ErrTampered, err)
	}
	return nil
}

// sealedPayee is what's encrypted: the details and the number of the change
// that saved them. On reading, that number must be the latest change, so an
// older (genuine) value copied back in is caught too.
type sealedPayee struct {
	Payee  Payee `json:"p"`
	Change int64 `json:"c"`
}

const (
	aadPayee  = "studio.payee"
	aadChange = "studio.payee_changes"
)
