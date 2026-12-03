package canva

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
)

// SecretAPI is the part of a Secret Manager client the store needs.
type SecretAPI interface {
	Latest(ctx context.Context, name string) (string, error)
	AddVersion(ctx context.Context, name, value string) (string, error)
	DestroyOthers(ctx context.Context, name, keep string) error
}

// SecretStore keeps the token in a Secret Manager secret. Canva rotates the
// refresh token on every refresh, so older versions are destroyed to keep
// the version count (and cost) down. "none" means not connected.
type SecretStore struct {
	API  SecretAPI
	Name string
}

func (s SecretStore) Load(ctx context.Context) (Token, error) {
	raw, err := s.API.Latest(ctx, s.Name)
	if err != nil {
		if strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "NOT_FOUND") {
			return Token{}, nil
		}
		return Token{}, err
	}
	var t Token
	if json.Unmarshal([]byte(raw), &t) != nil {
		return Token{}, nil
	}
	return t, nil
}

func (s SecretStore) Save(ctx context.Context, t Token) error {
	val := "none"
	if t.Refresh != "" {
		b, _ := json.Marshal(t)
		val = string(b)
	}
	v, err := s.API.AddVersion(ctx, s.Name, val)
	if err != nil {
		return err
	}
	_ = s.API.DestroyOthers(ctx, s.Name, v) // best effort
	return nil
}

// MemStore keeps the token in memory (local development and tests).
type MemStore struct {
	mu    sync.Mutex
	t     Token
	Saves int
}

func (m *MemStore) Load(context.Context) (Token, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.t, nil
}

func (m *MemStore) Save(_ context.Context, t Token) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.t = t
	m.Saves++
	return nil
}
