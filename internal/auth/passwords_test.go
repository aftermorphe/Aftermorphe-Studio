package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeSecrets struct {
	versions  []string
	destroyed int
	fail      bool
	reads     int
}

func (f *fakeSecrets) Latest(context.Context, string) (string, error) {
	f.reads++
	if f.fail {
		return "", errors.New("down")
	}
	return f.versions[len(f.versions)-1], nil
}
func (f *fakeSecrets) AddVersion(_ context.Context, _ string, v string) (string, error) {
	f.versions = append(f.versions, v)
	return "v" + string(rune('0'+len(f.versions))), nil
}
func (f *fakeSecrets) DestroyOthers(context.Context, string, string) error {
	f.destroyed++
	return nil
}

func TestSecretStoreReadsPlainAndSaves(t *testing.T) {
	ctx := context.Background()
	f := &fakeSecrets{versions: []string{"first long password"}}
	s := &SecretStore{API: f, Name: "ADMIN_PASSWORD", TTL: time.Hour}
	c1, err := s.Current(ctx)
	if err != nil || !CheckPassword("first long password", c1.Hash) {
		t.Fatalf("plain secret should work: %v", err)
	}
	if c2, _ := s.Current(ctx); c2.FP != c1.FP || f.reads != 1 {
		t.Fatal("should be cached within TTL")
	}
	h, _ := HashPassword("second long password")
	if err := s.Set(ctx, h); err != nil {
		t.Fatal(err)
	}
	if f.versions[1] != h || f.destroyed != 1 {
		t.Fatal("new version must hold the hash, and old versions be destroyed")
	}
	c3, _ := s.Current(ctx)
	if c3.FP == c1.FP || !CheckPassword("second long password", c3.Hash) {
		t.Fatal("password should have changed")
	}
	// Same stored value gives the same fingerprint on another instance, so sessions survive.
	other := &SecretStore{API: f, Name: "ADMIN_PASSWORD"}
	if c4, _ := other.Current(ctx); c4.FP != c3.FP {
		t.Fatal("fingerprint must not depend on the instance")
	}
}

func TestSecretStoreFallsBack(t *testing.T) {
	s := &SecretStore{API: &fakeSecrets{fail: true}, Name: "X", Fallback: "fallback long password"}
	c, err := s.Current(context.Background())
	if err != nil || !CheckPassword("fallback long password", c.Hash) {
		t.Fatalf("should use the start-up value when Secret Manager is down: %v", err)
	}
}

func TestResetToken(t *testing.T) {
	secret := []byte(strings.Repeat("k", 32))
	tok := ResetToken(secret, "me@x.com", "fpA", time.Minute)
	if u, ok := VerifyReset(secret, tok, "fpA"); !ok || u != "me@x.com" {
		t.Fatal("valid token rejected")
	}
	if _, ok := VerifyReset(secret, tok, "fpB"); ok {
		t.Fatal("token must die once the password changes")
	}
	if _, ok := VerifyReset([]byte(strings.Repeat("z", 32)), tok, "fpA"); ok {
		t.Fatal("token signed with another secret accepted")
	}
	if _, ok := VerifyReset(secret, ResetToken(secret, "me@x.com", "fpA", -time.Second), "fpA"); ok {
		t.Fatal("expired token accepted")
	}
	// A session cookie value must not work as a reset token.
	if _, ok := VerifyReset(secret, "e30."+signWith(secret, "e30"), "fpA"); ok {
		t.Fatal("session-signed value accepted as reset token")
	}
}
