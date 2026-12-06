package integrations

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeSecrets struct {
	mu       sync.Mutex
	versions []string
	missing  bool
	adds     int
}

func (f *fakeSecrets) Latest(context.Context, string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.missing || len(f.versions) == 0 {
		return "", errors.New("secret manager 404 Not Found: NOT_FOUND")
	}
	return f.versions[len(f.versions)-1], nil
}
func (f *fakeSecrets) AddVersion(_ context.Context, _, v string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.missing = false
	f.versions = append(f.versions, v)
	f.adds++
	return "v" + string(rune('0'+len(f.versions))), nil
}
func (f *fakeSecrets) DestroyOthers(context.Context, string, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.versions = f.versions[len(f.versions)-1:]
	return nil
}

func TestSetGetListClear(t *testing.T) {
	ctx := context.Background()
	sec := &fakeSecrets{missing: true}
	env := map[string]string{"OPENAI_API_KEY": "sk-from-server-1234"}
	s := &Store{API: sec, Name: "STUDIO_INTEGRATIONS", Getenv: func(k string) string { return env[k] }}

	if got := s.Get("openai", "key"); got != "sk-from-server-1234" {
		t.Fatalf("server fallback: %q", got)
	}
	if err := s.Set(ctx, "openai", map[string]string{"key": "  sk-studio-abcd9876  "}); err != nil {
		t.Fatal(err)
	}
	if got := s.Get("openai", "key"); got != "sk-studio-abcd9876" {
		t.Fatalf("studio value wins: %q", got)
	}
	if err := s.Set(ctx, "suno", map[string]string{"key": "suno-key-xyz123", "base": "https://api.example.com"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sec.versions[0], "sk-studio-abcd9876") || len(sec.versions) != 1 {
		t.Fatalf("one version kept with both providers: %v", sec.versions)
	}

	// A fresh store (another instance) reads the same secret.
	s2 := &Store{API: sec, Name: "STUDIO_INTEGRATIONS"}
	if s2.Get("suno", "base") != "https://api.example.com" {
		t.Fatal("second instance didn't read the saved values")
	}

	var openai View
	for _, v := range s.List(ctx) {
		if v.ID == "openai" {
			openai = v
		}
		for _, f := range v.Fields {
			if f.Secret && strings.Contains(f.Shown, "studio-abcd") {
				t.Fatalf("secret leaked in list: %+v", f)
			}
		}
	}
	if !openai.Ready || openai.Fields[0].Source != "studio" || openai.Fields[0].Shown != "••••9876" {
		t.Fatalf("openai view: %+v", openai)
	}

	if err := s.Clear(ctx, "openai"); err != nil {
		t.Fatal(err)
	}
	if got := s.Get("openai", "key"); got != "sk-from-server-1234" {
		t.Fatalf("after clear, server fallback: %q", got)
	}
	if s.Get("suno", "key") != "suno-key-xyz123" {
		t.Fatal("clearing openai removed suno")
	}
}

func TestSetValidation(t *testing.T) {
	s := &Store{}
	ctx := context.Background()
	for _, c := range []struct {
		id string
		in map[string]string
	}{
		{"nope", map[string]string{"key": "x"}},
		{"openai", map[string]string{"other": "x"}},
		{"openai", map[string]string{"key": "  "}},
		{"openai", map[string]string{"key": "a\nb"}},
		{"suno", map[string]string{"base": "http://insecure.example"}},
	} {
		if err := s.Set(ctx, c.id, c.in); err == nil {
			t.Errorf("Set(%s, %v) should fail", c.id, c.in)
		}
	}
	if s.Persistent() {
		t.Fatal("memory store reported persistent")
	}
	if err := s.Set(ctx, "elevenlabs", map[string]string{"key": "el-123456789"}); err != nil || s.Get("elevenlabs", "key") != "el-123456789" {
		t.Fatalf("memory store: %v", err)
	}
}

func TestTest(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("xi-api-key")
		if gotKey != "good-key-1234" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	ctx := context.Background()
	s := &Store{BaseFor: map[string]string{"elevenlabs": srv.URL}}
	if err := s.Test(ctx, "elevenlabs"); err == nil || !strings.Contains(err.Error(), "add the API key") {
		t.Fatalf("no key: %v", err)
	}
	s.Set(ctx, "elevenlabs", map[string]string{"key": "bad-key-0000"})
	if err := s.Test(ctx, "elevenlabs"); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("bad key: %v", err)
	}
	s.Set(ctx, "elevenlabs", map[string]string{"key": "good-key-1234"})
	if err := s.Test(ctx, "elevenlabs"); err != nil {
		t.Fatalf("good key: %v", err)
	}
	if err := s.Test(ctx, "seedance"); err == nil {
		t.Fatal("seedance has no test")
	}
}
