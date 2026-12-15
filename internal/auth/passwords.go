package auth

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// Current is the admin password as the server knows it right now.
type Current struct {
	Hash string // PBKDF2 hash to check logins against
	FP   string // fingerprint of the stored value: changes whenever the password does
}

// PasswordStore holds the admin password.
type PasswordStore interface {
	Current(ctx context.Context) (Current, error)
	Set(ctx context.Context, hash string) error
}

// IsHash reports whether s is a stored PBKDF2 hash rather than a plain password.
func IsHash(s string) bool { return strings.HasPrefix(s, "pbkdf2-sha256$") }

// fingerprint identifies the stored value without revealing it: a slow,
// salted key derivation (PBKDF2), so it can't be used to guess the password.
// It runs once per password change, not per login.
func fingerprint(raw string) string {
	sum, err := pbkdf2.Key(sha256.New, raw, []byte("am-password-fingerprint"), 210000, 9)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(sum)
}

// fromRaw turns a stored value (plain password or hash) into a Current.
// A plain value is hashed once per change, not per login.
func fromRaw(raw string) (Current, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Current{}, errors.New("the admin password is empty")
	}
	h := raw
	if !IsHash(raw) {
		var err error
		if h, err = hash(raw); err != nil {
			return Current{}, err
		}
	}
	return Current{Hash: h, FP: fingerprint(raw)}, nil
}

// StaticStore keeps the password in memory (local development, or when no
// Secret Manager secret is configured). Changes are lost on restart.
type StaticStore struct {
	mu  sync.Mutex
	cur Current
}

// NewStaticStore accepts a plain password or a hash.
func NewStaticStore(raw string) (*StaticStore, error) {
	c, err := fromRaw(raw)
	if err != nil {
		return nil, err
	}
	return &StaticStore{cur: c}, nil
}

func (s *StaticStore) Current(context.Context) (Current, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur, nil
}

func (s *StaticStore) Set(_ context.Context, hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cur = Current{Hash: hash, FP: fingerprint(hash)}
	return nil
}

// SecretAPI is the part of a Secret Manager client the store needs.
type SecretAPI interface {
	Latest(ctx context.Context, name string) (string, error)
	AddVersion(ctx context.Context, name, value string) (string, error)
	DestroyOthers(ctx context.Context, name, keep string) error
}

// SecretStore keeps the password in a Secret Manager secret. It re-reads the
// secret at most every TTL, so a value changed in the Cloud console takes
// effect within seconds and every running instance agrees.
type SecretStore struct {
	API      SecretAPI
	Name     string        // e.g. "ADMIN_PASSWORD"
	Fallback string        // the value injected at start-up, used if Secret Manager is unreachable
	TTL      time.Duration // default 30s
	OnWarn   func(msg string, err error)

	mu  sync.Mutex
	raw string
	cur Current
	at  time.Time
}

func (s *SecretStore) ttl() time.Duration {
	if s.TTL > 0 {
		return s.TTL
	}
	return 30 * time.Second
}

func (s *SecretStore) Current(ctx context.Context) (Current, error) {
	s.mu.Lock()
	if s.cur.Hash != "" && time.Since(s.at) < s.ttl() {
		c := s.cur
		s.mu.Unlock()
		return c, nil
	}
	s.mu.Unlock()

	raw, err := s.API.Latest(ctx, s.Name)
	if err != nil {
		if s.OnWarn != nil {
			s.OnWarn("reading the admin password from Secret Manager", err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.at = time.Now() // don't hammer the API while it's failing
		if s.cur.Hash != "" {
			return s.cur, nil
		}
		if c, ferr := fromRaw(s.Fallback); ferr == nil {
			s.raw, s.cur = s.Fallback, c
			return c, nil
		}
		return Current{}, err
	}
	s.mu.Lock()
	if raw == s.raw && s.cur.Hash != "" {
		s.at = time.Now()
		c := s.cur
		s.mu.Unlock()
		return c, nil
	}
	s.mu.Unlock()
	c, err := fromRaw(raw) // may hash: done outside the lock
	if err != nil {
		return Current{}, err
	}
	s.mu.Lock()
	s.raw, s.cur, s.at = raw, c, time.Now()
	s.mu.Unlock()
	return c, nil
}

func (s *SecretStore) Set(ctx context.Context, hash string) error {
	version, err := s.API.AddVersion(ctx, s.Name, hash)
	if err != nil {
		return err
	}
	if err := s.API.DestroyOthers(ctx, s.Name, version); err != nil && s.OnWarn != nil {
		s.OnWarn("destroying older admin password versions (the new password is saved)", err)
	}
	s.mu.Lock()
	s.raw, s.cur, s.at = hash, Current{Hash: hash, FP: fingerprint(hash)}, time.Now()
	s.mu.Unlock()
	return nil
}

// ---- password-reset links ----

type resetClaims struct {
	Sub string `json:"sub"`
	FP  string `json:"fp"`
	Exp int64  `json:"exp"`
}

func resetKey(secret []byte) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("am-password-reset-v1")) // separate key: a session cookie can never pass as a reset link
	return m.Sum(nil)
}

func signWith(key []byte, payload string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// ResetToken returns a signed link token for user. It stops working after ttl
// or as soon as the password changes (fp), so each link works only once.
func ResetToken(secret []byte, user, fp string, ttl time.Duration) string {
	b, _ := json.Marshal(resetClaims{Sub: user, FP: fp, Exp: time.Now().Add(ttl).Unix()})
	payload := base64.RawURLEncoding.EncodeToString(b)
	return payload + "." + signWith(resetKey(secret), payload)
}

// VerifyReset returns the user a valid token was issued for.
func VerifyReset(secret []byte, token, fp string) (string, bool) {
	payload, sig, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(signWith(resetKey(secret), payload))) {
		return "", false
	}
	b, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return "", false
	}
	var c resetClaims
	if json.Unmarshal(b, &c) != nil || time.Now().Unix() > c.Exp || !hmac.Equal([]byte(c.FP), []byte(fp)) {
		return "", false
	}
	return c.Sub, true
}
