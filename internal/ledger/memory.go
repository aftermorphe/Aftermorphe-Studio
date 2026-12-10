package ledger

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Memory is a ledger held in memory with the same rules as Postgres. It is
// lost on restart: Studio uses it in tests and when no database is set up.
type Memory struct {
	Keep bool // pretend to be durable (tests)

	mu       sync.Mutex
	payee    *Payee
	changes  []Change
	versions []Version
	orders   map[string]Order
	payments []Payment
	hooks    map[string]bool // event id -> processed
}

func (m *Memory) Durable() bool              { return m.Keep }
func (m *Memory) Ping(context.Context) error { return nil }
func uuid() string                           { b := make([]byte, 16); rand.Read(b); return hex.EncodeToString(b) }
func (m *Memory) Payee(context.Context) (Payee, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.payee == nil {
		return Payee{}, nil
	}
	return *m.payee, nil
}

func (m *Memory) SetPayee(_ context.Context, p Payee, by, ip string) (bool, error) {
	if strings.TrimSpace(by) == "" {
		return false, fmt.Errorf("%w: who is changing it?", ErrInvalid)
	}
	p = p.normal()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.payee != nil && m.payee.Same(p) || m.payee == nil && p.Empty() {
		return false, nil
	}
	c := Change{ID: int64(len(m.changes) + 1), At: time.Now(), By: by, IP: ip, After: p}
	if m.payee != nil {
		b := m.payee.details()
		c.Before = &b
	}
	m.changes = append(m.changes, c)
	p.UpdatedAt, p.UpdatedBy = time.Now(), by
	m.payee = &p
	return true, nil
}

func (m *Memory) PayeeChanges(_ context.Context, limit int) ([]Change, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Change
	for i := len(m.changes) - 1; i >= 0 && len(out) < max(limit, 1); i-- {
		out = append(out, m.changes[i])
	}
	return out, nil
}

func (m *Memory) latest(id string) (Version, bool) {
	var best Version
	ok := false
	for _, v := range m.versions {
		if v.InvoiceID == id && v.Version > best.Version {
			best, ok = v, true
		}
	}
	return best, ok
}

func (m *Memory) Latest(_ context.Context, id string) (Version, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.latest(id)
	return v, ok, nil
}

func (m *Memory) Freeze(_ context.Context, v Version) (Version, error) {
	if err := validVersion(&v); err != nil {
		return Version{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.latest(v.InvoiceID)
	if ok && cur.SHA256 == v.SHA256 && cur.Number == v.Number && cur.Currency == v.Currency {
		return cur, nil
	}
	v.ID, v.Version, v.SentAt = uuid(), cur.Version+1, time.Now()
	m.versions = append(m.versions, v)
	return v, nil
}

func (m *Memory) Migrate(_ context.Context, v Version, pays []Payment) (bool, error) {
	if err := validVersion(&v); err != nil {
		return false, err
	}
	for i := range pays {
		pays[i].InvoiceID = v.InvoiceID
		if err := validPayment(&pays[i]); err != nil {
			return false, err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.latest(v.InvoiceID); ok {
		return false, nil
	}
	v.ID, v.Version, v.SentAt = uuid(), 1, time.Now()
	m.versions = append(m.versions, v)
	for _, p := range pays {
		p.VersionID = v.ID
		m.insert(p)
	}
	return true, nil
}

func (m *Memory) AddOrder(_ context.Context, o Order) error {
	if o.ID == "" || (o.Kind != "order" && o.Kind != "qr") || o.AmountMinor <= 0 || o.VersionID == "" {
		return fmt.Errorf("%w: order needs an ID, kind, amount and version", ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.orders == nil {
		m.orders = map[string]Order{}
	}
	if _, dup := m.orders[o.ID]; dup {
		return fmt.Errorf("%w: order %s exists", ErrInvalid, o.ID)
	}
	o.Currency, o.CreatedAt = strings.ToUpper(o.Currency), time.Now()
	m.orders[o.ID] = o
	return nil
}

func (m *Memory) Order(_ context.Context, id string) (Order, Version, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[id]
	if !ok {
		return Order{}, Version{}, ErrNotFound
	}
	for _, v := range m.versions {
		if v.ID == o.VersionID {
			return o, v, nil
		}
	}
	return Order{}, Version{}, ErrNotFound
}

func (m *Memory) OpenQR(_ context.Context, versionID string, amountMinor int64, now time.Time) (Order, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best Order
	ok := false
	for _, o := range m.orders {
		if o.Kind != "qr" || o.VersionID != versionID || o.AmountMinor != amountMinor || !o.ExpiresAt.After(now.Add(10*time.Minute)) {
			continue
		}
		used := false
		for _, p := range m.payments {
			used = used || p.OrderRef == o.ID
		}
		if !used && (!ok || o.CreatedAt.After(best.CreatedAt)) {
			best, ok = o, true
		}
	}
	return best, ok, nil
}

func (m *Memory) insert(p Payment) Payment {
	p.ID, p.RecordedAt = int64(len(m.payments)+1), time.Now()
	m.payments = append(m.payments, p)
	return p
}

func (m *Memory) AddPayment(_ context.Context, p Payment) (Payment, bool, error) {
	if err := validPayment(&p); err != nil {
		return Payment{}, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if p.Ref != "" {
		for _, x := range m.payments {
			if x.Provider == p.Provider && x.Ref == p.Ref {
				return x, false, nil
			}
		}
	}
	if p.Kind == KindReversal {
		found := false
		for _, x := range m.payments {
			if x.ID == p.Reverses && x.Kind != KindReversal && x.InvoiceID == p.InvoiceID {
				found = true
			}
			if x.Reverses == p.Reverses {
				return Payment{}, false, ErrReversed
			}
		}
		if !found {
			return Payment{}, false, fmt.Errorf("%w: no payment %d on this invoice", ErrNotFound, p.Reverses)
		}
	}
	return m.insert(p), true, nil
}

func (m *Memory) Payments(_ context.Context, id string) ([]Payment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Payment
	for _, p := range m.payments {
		if p.InvoiceID == id {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *Memory) InvoicesWithPayments(context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, p := range m.payments {
		if !seen[p.InvoiceID] {
			seen[p.InvoiceID] = true
			out = append(out, p.InvoiceID)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (m *Memory) WebhookSeen(_ context.Context, id, _ string, _ bool, _ []byte) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hooks == nil {
		m.hooks = map[string]bool{}
	}
	if m.hooks[id] {
		return false, nil
	}
	m.hooks[id] = false
	return true, nil
}

func (m *Memory) WebhookDone(_ context.Context, id, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hooks == nil {
		m.hooks = map[string]bool{}
	}
	m.hooks[id] = errMsg == ""
	return nil
}
