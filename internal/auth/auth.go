// Package auth handles the single-admin Studio login: PBKDF2 password hashes
// (Go standard library, no dependencies) and HMAC-signed session cookies.
package auth

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	iterations = 600_000 // OWASP 2023 guidance for PBKDF2-HMAC-SHA256
	keyLen     = 32
	CookieName = "am_session"
	sessionTTL = 7 * 24 * time.Hour
)

// HashPassword returns "pbkdf2-sha256$<iterations>$<salt>$<hash>" for a new
// password of at least 12 characters.
func HashPassword(pw string) (string, error) {
	if len([]rune(pw)) < 12 {
		return "", errors.New("use a password of at least 12 characters")
	}
	return hash(pw)
}

func hash(pw string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, pw, salt, iterations, keyLen)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", iterations, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

// CheckPassword compares pw with a stored hash in constant time.
func CheckPassword(pw, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 100_000 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err1 := enc.DecodeString(parts[2])
	want, err2 := enc.DecodeString(parts[3])
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// Sessions issues and verifies signed session cookies.
type Sessions struct {
	Secret []byte
	Secure bool
}

type claims struct {
	Sub string `json:"sub"`
	FP  string `json:"fp"` // password fingerprint: changing the password signs out every session
	Exp int64  `json:"exp"`
}

func (s Sessions) sign(payload string) string {
	m := hmac.New(sha256.New, s.Secret)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Issue sets the session cookie for user, tied to the current password (fp).
func (s Sessions) Issue(w http.ResponseWriter, user, fp string) {
	b, _ := json.Marshal(claims{Sub: user, FP: fp, Exp: time.Now().Add(sessionTTL).Unix()})
	payload := base64.RawURLEncoding.EncodeToString(b)
	// #nosec G124 -- HttpOnly and SameSite=Lax always; Secure comes from config and is on in production (HTTPS)
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: payload + "." + s.sign(payload), Path: "/",
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode, MaxAge: int(sessionTTL.Seconds()),
	})
}

// Clear removes the session cookie.
func (s Sessions) Clear(w http.ResponseWriter) {
	// #nosec G124 -- HttpOnly and SameSite=Lax always; Secure comes from config and is on in production (HTTPS)
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

// User returns the signed-in user and the password fingerprint the session
// was issued for, or "" when the cookie is missing, forged or expired.
func (s Sessions) User(r *http.Request) (user, fp string) {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return "", ""
	}
	payload, sig, ok := strings.Cut(c.Value, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.sign(payload))) {
		return "", ""
	}
	b, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return "", ""
	}
	var cl claims
	if json.Unmarshal(b, &cl) != nil || time.Now().Unix() > cl.Exp {
		return "", ""
	}
	return cl.Sub, cl.FP
}
