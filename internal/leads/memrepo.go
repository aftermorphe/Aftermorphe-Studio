package leads

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sort"
	"sync"
	"time"
)

// MemRepo is an in-memory Repo used by tests and by DEV_MEMORY_STORE=true for
// running the app locally without a Notion workspace. Data is lost on restart.
type MemRepo struct {
	mu    sync.Mutex
	leads map[string]Lead
	acts  []Activity
}

// NewMemRepo returns an empty in-memory repo.
func NewMemRepo() *MemRepo { return &MemRepo{leads: map[string]Lead{}} }

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (m *MemRepo) ListLeads(_ context.Context, since time.Time) ([]Lead, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Lead{}
	for _, l := range m.leads {
		if since.IsZero() || !l.EditedAt.Before(since) {
			l.Enrich()
			out = append(out, l)
		}
	}
	return out, nil
}

func (m *MemRepo) CreateLead(_ context.Context, l Lead) (Lead, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l.ID = newID()
	l.CreatedAt, l.EditedAt = time.Now(), time.Now()
	m.leads[l.ID] = l
	return l, nil
}

func (m *MemRepo) UpdateLead(_ context.Context, l Lead) (Lead, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.leads[l.ID]; !ok {
		return Lead{}, ErrNotFound
	}
	l.EditedAt = time.Now()
	m.leads[l.ID] = l
	return l, nil
}

func (m *MemRepo) ArchiveLead(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.leads, id)
	return nil
}

func (m *MemRepo) ListActivities(_ context.Context, leadID string) ([]Activity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Activity{}
	for _, a := range m.acts {
		if a.LeadID == leadID {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

func (m *MemRepo) CreateActivity(_ context.Context, a Activity) (Activity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a.ID = newID()
	m.acts = append(m.acts, a)
	return a, nil
}
