package leads

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/notion"
)

// Repo is the system of record (Notion in production, a fake in tests).
type Repo interface {
	ListLeads(ctx context.Context, editedSince time.Time) ([]Lead, error)
	CreateLead(ctx context.Context, l Lead) (Lead, error)
	UpdateLead(ctx context.Context, l Lead) (Lead, error)
	ArchiveLead(ctx context.Context, id string) error
	ListActivities(ctx context.Context, leadID string) ([]Activity, error)
	CreateActivity(ctx context.Context, a Activity) (Activity, error)
}

// NotionRepo stores leads and activities in two Notion databases.
type NotionRepo struct {
	C          *notion.Client
	LeadsDB    string
	ActivityDB string
}

// ListLeads returns leads edited since t (all leads when t is zero).
func (r NotionRepo) ListLeads(ctx context.Context, since time.Time) ([]Lead, error) {
	var filter any
	if !since.IsZero() {
		filter = map[string]any{"timestamp": "last_edited_time", "last_edited_time": map[string]string{"on_or_after": since.UTC().Format(time.RFC3339)}}
	}
	pages, err := r.C.QueryAll(ctx, r.LeadsDB, filter, nil)
	if err != nil {
		return nil, err
	}
	out := make([]Lead, 0, len(pages))
	for _, p := range pages {
		if !p.Archived {
			out = append(out, FromPage(p))
		}
	}
	return out, nil
}

func (r NotionRepo) CreateLead(ctx context.Context, l Lead) (Lead, error) {
	p, err := r.C.CreatePage(ctx, r.LeadsDB, ToProps(l))
	if err != nil {
		return Lead{}, err
	}
	return FromPage(p), nil
}

func (r NotionRepo) UpdateLead(ctx context.Context, l Lead) (Lead, error) {
	p, err := r.C.UpdatePage(ctx, l.ID, ToProps(l))
	if err != nil {
		return Lead{}, err
	}
	return FromPage(p), nil
}

func (r NotionRepo) ArchiveLead(ctx context.Context, id string) error {
	return r.C.ArchivePage(ctx, id)
}

func (r NotionRepo) ListActivities(ctx context.Context, leadID string) ([]Activity, error) {
	pages, err := r.C.QueryAll(ctx, r.ActivityDB,
		map[string]any{"property": ActivityLeadProp, "relation": map[string]string{"contains": leadID}},
		[]any{map[string]string{"timestamp": "created_time", "direction": "descending"}})
	if err != nil {
		return nil, err
	}
	out := make([]Activity, 0, len(pages))
	for _, p := range pages {
		out = append(out, ActivityFromPage(p))
	}
	return out, nil
}

func (r NotionRepo) CreateActivity(ctx context.Context, a Activity) (Activity, error) {
	p, err := r.C.CreatePage(ctx, r.ActivityDB, ActivityProps(a))
	if err != nil {
		return Activity{}, err
	}
	return ActivityFromPage(p), nil
}

// ErrNotFound is returned for unknown lead IDs.
var ErrNotFound = errors.New("lead not found")

// ErrNotReady is returned before the first sync with Notion finishes.
var ErrNotReady = errors.New("still loading leads from Notion")

// Store keeps every lead in memory so Studio reads are instant, pulls changes
// made in Notion on an interval, and writes through to Notion immediately.
type Store struct {
	repo Repo
	log  *slog.Logger

	mu       sync.RWMutex
	leads    map[string]Lead
	ready    bool
	synced   time.Time
	lastFull time.Time
	syncErr  error

	actMu sync.Mutex
	acts  map[string]actEntry

	syncMu sync.Mutex // one Notion sync at a time
}

type actEntry struct {
	at   time.Time
	list []Activity
}

// NewStore returns an empty store; call Start to begin syncing.
func NewStore(repo Repo, log *slog.Logger) *Store {
	if log == nil {
		log = slog.Default()
	}
	return &Store{repo: repo, log: log, leads: map[string]Lead{}, acts: map[string]actEntry{}}
}

// Start runs a first sync now, then keeps the cache fresh in the background:
// incremental syncs every interval and a full resync (which also drops leads
// deleted in Notion) every 10 minutes.
func (s *Store) Start(ctx context.Context, every time.Duration) {
	s.EnsureFresh(ctx, every)
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.EnsureFresh(ctx, every)
			}
		}
	}()
}

// EnsureFresh syncs if the cache is older than maxAge. Handlers call it on each
// request, which keeps the cache right on hosts that pause idle instances
// (such as Vercel). Before the first sync it waits; afterwards, if another
// request is already syncing, it returns at once and serves the current data.
func (s *Store) EnsureFresh(ctx context.Context, maxAge time.Duration) {
	s.mu.RLock()
	ready, synced, lastFull := s.ready, s.synced, s.lastFull
	s.mu.RUnlock()
	if ready && time.Since(synced) < maxAge {
		return
	}
	if !s.syncMu.TryLock() {
		if !ready { // wait for the first load to finish
			s.syncMu.Lock()
			s.syncMu.Unlock()
		}
		return
	}
	defer s.syncMu.Unlock()
	s.Sync(context.WithoutCancel(ctx), !ready || time.Since(lastFull) > 10*time.Minute)
}

// Sync pulls from Notion. A full sync replaces the cache; an incremental sync
// merges leads edited since the last sync (with a minute of overlap).
func (s *Store) Sync(ctx context.Context, full bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	start := time.Now()
	s.mu.RLock()
	since := s.synced.Add(-time.Minute)
	s.mu.RUnlock()
	if full {
		since = time.Time{}
	}
	list, err := s.repo.ListLeads(ctx, since)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.syncErr = err
		s.log.Warn("notion sync failed", "err", err, "full", full)
		return
	}
	if full {
		s.leads = make(map[string]Lead, len(list))
		s.lastFull = start
	}
	for _, l := range list {
		s.leads[l.ID] = l
	}
	s.synced, s.ready, s.syncErr = start, true, nil
	s.log.Debug("notion sync", "full", full, "changed", len(list), "total", len(s.leads), "took", time.Since(start))
}

// Status reports when the cache last synced and any sync error.
func (s *Store) Status() (ready bool, synced time.Time, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ready, s.synced, s.syncErr
}

// List returns all leads, newest first.
func (s *Store) List() ([]Lead, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.ready {
		return nil, ErrNotReady
	}
	out := make([]Lead, 0, len(s.leads))
	for _, l := range s.leads {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Get returns one lead.
func (s *Store) Get(id string) (Lead, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	l, ok := s.leads[id]
	if !ok {
		return Lead{}, ErrNotFound
	}
	return l, nil
}

// FindDuplicate returns an existing lead with the same email or phone.
func (s *Store) FindDuplicate(email, phone string) (Lead, bool) {
	email = strings.ToLower(strings.TrimSpace(email))
	phone = lastDigits(phone)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, l := range s.leads {
		if (email != "" && l.Email == email) || (len(phone) >= 8 && lastDigits(l.Phone) == phone) {
			return l, true
		}
	}
	return Lead{}, false
}

func lastDigits(p string) string {
	d := make([]rune, 0, len(p))
	for _, r := range p {
		if r >= '0' && r <= '9' {
			d = append(d, r)
		}
	}
	if len(d) > 10 {
		d = d[len(d)-10:]
	}
	return string(d)
}

// Create validates a new lead, writes it to Notion and caches it.
func (s *Store) Create(ctx context.Context, l Lead, by string) (Lead, error) {
	l.ID = ""
	if err := l.Normalize(); err != nil {
		return Lead{}, err
	}
	now := time.Now()
	l.StageChanged = now
	if l.Stage == "Won" {
		l.WonAt = now
	}
	created, err := s.repo.CreateLead(ctx, l)
	if err != nil {
		return Lead{}, err
	}
	s.put(created)
	if by != "" {
		s.logActivity(ctx, created.ID, "Created", by)
	}
	return s.Get(created.ID)
}

// Update applies a full replacement of the editable fields of lead id.
// Stage changes stamp the time, record where a lost deal was lost from, and
// add a timeline entry.
func (s *Store) Update(ctx context.Context, id string, next Lead) (Lead, error) {
	cur, err := s.Get(id)
	if err != nil {
		return Lead{}, err
	}
	next.ID, next.URL, next.CreatedAt = cur.ID, cur.URL, cur.CreatedAt
	next.ActCount, next.StageChanged, next.WonAt, next.LostFrom = cur.ActCount, cur.StageChanged, cur.WonAt, cur.LostFrom
	if err := next.Normalize(); err != nil {
		return Lead{}, err
	}
	stageChanged := next.Stage != cur.Stage
	if stageChanged {
		next.StageChanged = time.Now()
		if next.Stage == "Won" {
			next.WonAt = next.StageChanged
		}
		if next.Stage == "Lost" {
			next.LostFrom = cur.Stage
		}
	}
	saved, err := s.repo.UpdateLead(ctx, next)
	if err != nil {
		return Lead{}, err
	}
	s.put(saved)
	if stageChanged {
		msg := cur.Stage + " → " + next.Stage
		if next.Stage == "Lost" && next.LostReason != "" {
			msg += " (" + next.LostReason + ")"
		}
		s.logActivity(ctx, id, "Stage", msg)
	}
	return s.Get(id)
}

// Archive moves a lead to Notion's trash and drops it from the cache.
func (s *Store) Archive(ctx context.Context, id string) error {
	if _, err := s.Get(id); err != nil {
		return err
	}
	if err := s.repo.ArchiveLead(ctx, id); err != nil && !notion.IsNotFound(err) {
		return err
	}
	s.mu.Lock()
	delete(s.leads, id)
	s.mu.Unlock()
	return nil
}

// Activities returns a lead's timeline, cached for a minute.
func (s *Store) Activities(ctx context.Context, leadID string) ([]Activity, error) {
	if _, err := s.Get(leadID); err != nil {
		return nil, err
	}
	s.actMu.Lock()
	e, ok := s.acts[leadID]
	s.actMu.Unlock()
	if ok && time.Since(e.at) < time.Minute {
		return e.list, nil
	}
	list, err := s.repo.ListActivities(ctx, leadID)
	if err != nil {
		return nil, err
	}
	s.actMu.Lock()
	s.acts[leadID] = actEntry{time.Now(), list}
	s.actMu.Unlock()
	return list, nil
}

// AddActivity logs a timeline entry and bumps the lead's activity count
// (which feeds the engagement part of the score).
func (s *Store) AddActivity(ctx context.Context, a Activity) (Activity, error) {
	if err := a.Normalize(); err != nil {
		return Activity{}, err
	}
	l, err := s.Get(a.LeadID)
	if err != nil {
		return Activity{}, err
	}
	saved, err := s.repo.CreateActivity(ctx, a)
	if err != nil {
		return Activity{}, err
	}
	s.prependAct(a.LeadID, saved)
	if a.Type != "Stage" && a.Type != "Created" {
		l.ActCount++
		if up, err := s.repo.UpdateLead(ctx, l); err == nil {
			s.put(up)
		} else {
			s.log.Warn("activity count update failed", "lead", l.ID, "err", err)
		}
	}
	return saved, nil
}

func (s *Store) logActivity(ctx context.Context, leadID, typ, text string) {
	a := Activity{LeadID: leadID, Type: typ, Text: text, At: time.Now()}
	if saved, err := s.repo.CreateActivity(ctx, a); err == nil {
		s.prependAct(leadID, saved)
	} else {
		s.log.Warn("could not log activity", "lead", strings.ReplaceAll(strings.ReplaceAll(leadID, "\n", " "), "\r", " "), "err", strings.ReplaceAll(strings.ReplaceAll(err.Error(), "\n", " "), "\r", " "))
	}
}

func (s *Store) prependAct(leadID string, a Activity) {
	s.actMu.Lock()
	defer s.actMu.Unlock()
	if e, ok := s.acts[leadID]; ok {
		e.list = append([]Activity{a}, e.list...)
		s.acts[leadID] = e
	}
}

func (s *Store) put(l Lead) {
	l.Enrich()
	s.mu.Lock()
	s.leads[l.ID] = l
	s.mu.Unlock()
}
