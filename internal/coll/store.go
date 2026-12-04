package coll

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/aftermorphe/aftermorphe-studio/internal/notion"
)

// Rec is one record: field keys to values (string, float64 or bool), plus
// "_id", "_url", "_edited" and "_createdAt" set by the store.
type Rec map[string]any

var (
	ErrNotFound = errors.New("not found")
	ErrNotReady = errors.New("still loading from Notion")
	ErrInvalid  = errors.New("invalid")
	ErrUnknown  = errors.New("unknown collection")
)

var reDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// Clean validates rec against spec and returns only known, well-formed fields.
func (s Spec) Clean(in Rec) (Rec, error) {
	out := Rec{}
	for _, f := range s.Fields {
		v, ok := in[f.Key]
		if !ok || v == nil {
			continue
		}
		switch f.Kind {
		case Title, Text, Email, URL, Select, Date:
			str, _ := v.(string)
			str = strings.TrimSpace(str)
			max := f.Max
			if max == 0 {
				max = 10000
			}
			if utf8.RuneCountInString(str) > max {
				return nil, fmt.Errorf("%w: %s is longer than %d characters", ErrInvalid, f.Prop, max)
			}
			switch {
			case str == "":
			case f.Kind == Date && !reDate.MatchString(str):
				return nil, fmt.Errorf("%w: %s must be a date", ErrInvalid, f.Prop)
			case f.Kind == Email && !strings.Contains(str, "@"):
				return nil, fmt.Errorf("%w: %s doesn't look like an email", ErrInvalid, f.Prop)
			case f.Kind == URL:
				u, err := url.Parse(str)
				if err != nil || u.Scheme != "https" || u.Host == "" {
					return nil, fmt.Errorf("%w: %s must start with https://", ErrInvalid, f.Prop)
				}
			case f.Kind == Select && len(f.Options) > 0 && !contains(f.Options, str):
				return nil, fmt.Errorf("%w: %s must be one of %s", ErrInvalid, f.Prop, strings.Join(f.Options, ", "))
			}
			out[f.Key] = str
		case Number:
			n, ok := v.(float64)
			if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
				if str, isStr := v.(string); isStr && strings.TrimSpace(str) == "" {
					continue
				}
				return nil, fmt.Errorf("%w: %s must be a number", ErrInvalid, f.Prop)
			}
			out[f.Key] = n
		case Checkbox:
			b, _ := v.(bool)
			out[f.Key] = b
		}
	}
	if k := s.titleKey(); k != "" {
		if str, _ := out[k].(string); str == "" {
			f, _ := s.field(k)
			return nil, fmt.Errorf("%w: %s is required", ErrInvalid, f.Prop)
		}
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (s Spec) props(r Rec) map[string]any {
	p := map[string]any{}
	for _, f := range s.Fields {
		v, has := r[f.Key]
		str, _ := v.(string)
		switch f.Kind {
		case Title:
			p[f.Prop] = notion.Title(str)
		case Text:
			p[f.Prop] = notion.Text(str)
		case Email:
			p[f.Prop] = notion.Email(str)
		case URL:
			p[f.Prop] = notion.URL(str)
		case Select:
			p[f.Prop] = notion.Select(str)
		case Date:
			p[f.Prop] = notion.Date(str)
		case Number:
			if n, ok := v.(float64); ok && has {
				p[f.Prop] = notion.Number(&n)
			} else {
				p[f.Prop] = notion.Number(nil)
			}
		case Checkbox:
			b, _ := v.(bool)
			p[f.Prop] = notion.Checkbox(b)
		}
	}
	return p
}

func (s Spec) fromPage(pg notion.Page) Rec {
	ps := notion.Props(pg.Properties)
	r := Rec{"_id": pg.ID, "_url": pg.URL, "_edited": pg.LastEditedTime.UTC().Format(time.RFC3339)}
	if !pg.CreatedTime.IsZero() {
		r["_createdAt"] = pg.CreatedTime.UTC().Format(time.RFC3339)
	}
	for _, f := range s.Fields {
		switch f.Kind {
		case Number:
			if n := ps.Number(f.Prop); n != nil {
				r[f.Key] = *n
			}
		case Checkbox:
			r[f.Key] = ps.Bool(f.Prop)
		case Date:
			if d := ps.Date(f.Prop); d != "" {
				if len(d) > 10 {
					d = d[:10]
				}
				r[f.Key] = d
			}
		default:
			if v := ps.String(f.Prop); v != "" {
				r[f.Key] = v
			}
		}
	}
	return r
}

// Schema is the Notion database definition for spec.
func (s Spec) Schema() map[string]any {
	props := map[string]any{}
	for _, f := range s.Fields {
		var def any
		switch f.Kind {
		case Title:
			def = map[string]any{"title": map[string]any{}}
		case Text:
			def = map[string]any{"rich_text": map[string]any{}}
		case Number:
			def = map[string]any{"number": map[string]any{"format": "number"}}
		case Select:
			opts := []map[string]string{}
			for _, o := range f.Options {
				opts = append(opts, map[string]string{"name": o})
			}
			def = map[string]any{"select": map[string]any{"options": opts}}
		case Date:
			def = map[string]any{"date": map[string]any{}}
		case Email:
			def = map[string]any{"email": map[string]any{}}
		case URL:
			def = map[string]any{"url": map[string]any{}}
		case Checkbox:
			def = map[string]any{"checkbox": map[string]any{}}
		}
		props[f.Prop] = def
	}
	return props
}

// Backend is where records live. NotionBackend is the real one.
type Backend interface {
	// Resolve returns the database ID for spec, creating it (and its seed rows) if needed.
	Resolve(ctx context.Context, s Spec) (string, error)
	Query(ctx context.Context, db string, since time.Time) ([]notion.Page, error)
	Create(ctx context.Context, db string, props map[string]any) (notion.Page, error)
	Update(ctx context.Context, id string, props map[string]any) (notion.Page, error)
	Archive(ctx context.Context, id string) error
}

// NotionBackend keeps every collection as a database on one parent page.
type NotionBackend struct {
	C      *notion.Client
	Parent string

	mu      sync.Mutex
	dbs     map[string]string // title -> id, read once
	checked map[string]bool   // databases whose columns were checked this run
}

func (n *NotionBackend) Resolve(ctx context.Context, s Spec) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.dbs == nil {
		dbs, err := n.C.ChildDatabases(ctx, n.Parent)
		if err != nil {
			return "", fmt.Errorf("reading the Notion page: %w", err)
		}
		n.dbs = dbs
	}
	if id := n.dbs[s.Title]; id != "" {
		if !n.checked[id] {
			// A database made by an older Studio may lack columns added since:
			// add them, or every save that uses them would be refused.
			if err := n.addMissing(ctx, id, s); err != nil {
				return "", fmt.Errorf("adding new columns to the %s database: %w", s.Title, err)
			}
			if n.checked == nil {
				n.checked = map[string]bool{}
			}
			n.checked[id] = true
		}
		return id, nil
	}
	id, err := n.C.CreateDatabase(ctx, n.Parent, s.Title, s.Schema())
	if err != nil {
		return "", fmt.Errorf("creating the %s database: %w", s.Title, err)
	}
	for _, r := range s.Seed {
		if _, err := n.C.CreatePage(ctx, id, s.props(r)); err != nil {
			return "", fmt.Errorf("adding starting rows to %s: %w", s.Title, err)
		}
	}
	n.dbs[s.Title] = id
	return id, nil
}

func (n *NotionBackend) addMissing(ctx context.Context, id string, s Spec) error {
	have, err := n.C.DatabaseProps(ctx, id)
	if err != nil {
		return err
	}
	add := map[string]any{}
	for name, def := range s.Schema() {
		if !have[name] {
			if _, isTitle := def.(map[string]any)["title"]; isTitle {
				continue // a database has exactly one title column; never add another
			}
			add[name] = def
		}
	}
	if len(add) == 0 {
		return nil
	}
	return n.C.AddProperties(ctx, id, add)
}

func (n *NotionBackend) Query(ctx context.Context, db string, since time.Time) ([]notion.Page, error) {
	var filter any
	if !since.IsZero() {
		filter = map[string]any{"timestamp": "last_edited_time", "last_edited_time": map[string]string{"on_or_after": since.UTC().Format(time.RFC3339)}}
	}
	return n.C.QueryAll(ctx, db, filter, nil)
}
func (n *NotionBackend) Create(ctx context.Context, db string, props map[string]any) (notion.Page, error) {
	return n.C.CreatePage(ctx, db, props)
}
func (n *NotionBackend) Update(ctx context.Context, id string, props map[string]any) (notion.Page, error) {
	return n.C.UpdatePage(ctx, id, props)
}
func (n *NotionBackend) Archive(ctx context.Context, id string) error {
	return n.C.ArchivePage(ctx, id)
}

// Store caches every collection in memory and writes through to the backend.
type Store struct {
	B   Backend
	Log *slog.Logger

	mu   sync.RWMutex
	data map[string]*cache
}

type cache struct {
	sync   sync.Mutex // one sync at a time
	db     string
	recs   map[string]Rec
	ready  bool
	synced time.Time
	full   time.Time
	err    error
}

// NewStore returns a store over b.
func NewStore(b Backend, log *slog.Logger) *Store {
	if log == nil {
		log = slog.Default()
	}
	return &Store{B: b, Log: log, data: map[string]*cache{}}
}

func (st *Store) cacheFor(key string) *cache {
	st.mu.Lock()
	defer st.mu.Unlock()
	c := st.data[key]
	if c == nil {
		c = &cache{recs: map[string]Rec{}}
		st.data[key] = c
	}
	return c
}

// Fresh makes sure collection key is loaded and no older than maxAge.
func (st *Store) Fresh(ctx context.Context, key string, maxAge time.Duration) error {
	s, ok := SpecFor(key)
	if !ok {
		return ErrUnknown
	}
	c := st.cacheFor(key)
	st.mu.RLock()
	ready, synced := c.ready, c.synced
	st.mu.RUnlock()
	if ready && time.Since(synced) < maxAge {
		return nil
	}
	if !c.sync.TryLock() {
		if !ready {
			c.sync.Lock() // wait for the first load
			c.sync.Unlock()
		}
		return nil
	}
	defer c.sync.Unlock()
	ctx = context.WithoutCancel(ctx)
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if c.db == "" {
		db, err := st.B.Resolve(ctx, s)
		if err != nil {
			st.setErr(c, err)
			return err
		}
		c.db = db
	}
	full := !ready || time.Since(c.full) > 10*time.Minute
	var since time.Time
	if !full {
		since = synced.Add(-2 * time.Minute) // Notion timestamps are minute-precise
	}
	start := time.Now()
	pages, err := st.B.Query(ctx, c.db, since)
	if err != nil {
		st.setErr(c, err)
		return err
	}
	st.mu.Lock()
	if full {
		c.recs = map[string]Rec{}
		c.full = start
	}
	for _, p := range pages {
		if p.Archived {
			delete(c.recs, p.ID)
			continue
		}
		c.recs[p.ID] = s.fromPage(p)
	}
	c.ready, c.synced, c.err = true, start, nil
	st.mu.Unlock()
	return nil
}

func (st *Store) setErr(c *cache, err error) {
	st.mu.Lock()
	c.err = err
	st.mu.Unlock()
	st.Log.Error("collection sync", "err", err)
}

// List returns every record in key, newest edit first.
func (st *Store) List(key string) ([]Rec, error) {
	c := st.cacheFor(key)
	st.mu.RLock()
	defer st.mu.RUnlock()
	if !c.ready {
		if c.err != nil {
			return nil, c.err
		}
		return nil, ErrNotReady
	}
	out := make([]Rec, 0, len(c.recs))
	for _, r := range c.recs {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["_edited"].(string) > out[j]["_edited"].(string) })
	return out, nil
}

func (st *Store) put(key string, s Spec, p notion.Page) Rec {
	r := s.fromPage(p)
	c := st.cacheFor(key)
	st.mu.Lock()
	c.recs[p.ID] = r
	st.mu.Unlock()
	return r
}

// Create adds a record.
func (st *Store) Create(ctx context.Context, key string, in Rec) (Rec, error) {
	s, ok := SpecFor(key)
	if !ok {
		return nil, ErrUnknown
	}
	r, err := s.Clean(in)
	if err != nil {
		return nil, err
	}
	if err := st.Fresh(ctx, key, time.Hour); err != nil {
		return nil, err
	}
	c := st.cacheFor(key)
	p, err := st.B.Create(ctx, c.db, s.props(r))
	if err != nil {
		return nil, err
	}
	return st.put(key, s, p), nil
}

// Update replaces a record's fields.
func (st *Store) Update(ctx context.Context, key, id string, in Rec) (Rec, error) {
	s, ok := SpecFor(key)
	if !ok {
		return nil, ErrUnknown
	}
	r, err := s.Clean(in)
	if err != nil {
		return nil, err
	}
	c := st.cacheFor(key)
	st.mu.RLock()
	_, exists := c.recs[id]
	st.mu.RUnlock()
	if !exists {
		return nil, ErrNotFound
	}
	p, err := st.B.Update(ctx, id, s.props(r))
	if err != nil {
		if notion.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return st.put(key, s, p), nil
}

// Delete archives a record in Notion (it can be restored from Notion's trash).
func (st *Store) Delete(ctx context.Context, key, id string) error {
	if _, ok := SpecFor(key); !ok {
		return ErrUnknown
	}
	c := st.cacheFor(key)
	st.mu.RLock()
	_, exists := c.recs[id]
	st.mu.RUnlock()
	if !exists {
		return ErrNotFound
	}
	if err := st.B.Archive(ctx, id); err != nil && !notion.IsNotFound(err) {
		return err
	}
	st.mu.Lock()
	delete(c.recs, id)
	st.mu.Unlock()
	return nil
}
