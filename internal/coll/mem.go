package coll

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/notion"
)

// MemBackend keeps pages in memory, for tests and DEV_MEMORY_STORE mode.
type MemBackend struct {
	mu    sync.Mutex
	pages map[string]notion.Page // id -> page
	dbOf  map[string]string      // page id -> db
	dbs   map[string]string      // title -> db
}

func NewMemBackend() *MemBackend {
	return &MemBackend{pages: map[string]notion.Page{}, dbOf: map[string]string{}, dbs: map[string]string{}}
}

func newID() string { b := make([]byte, 16); rand.Read(b); return hex.EncodeToString(b) }

// propsToRaw turns property builders into the JSON shape Notion returns.
func propsToRaw(props map[string]any) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, v := range props {
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		for typ, val := range m { // {"title": [...]} -> {"type":"title","title":[...]}
			if typ == "rich_text" || typ == "title" {
				// builders send [{text:{content}}]; Notion returns plain_text too
				if list, ok := val.([]any); ok {
					for _, it := range list {
						if mm, ok := it.(map[string]any); ok {
							if t, ok := mm["text"].(map[string]any); ok {
								mm["plain_text"] = t["content"]
							}
						}
					}
				}
			}
			if typ == "date" && val != nil {
				if mm, ok := val.(map[string]any); ok && mm["start"] == nil {
					val = nil
				}
			}
			m["type"] = typ
		}
		b, _ = json.Marshal(m)
		out[k] = b
	}
	return out
}

func (m *MemBackend) Resolve(_ context.Context, s Spec) (string, error) {
	m.mu.Lock()
	if id := m.dbs[s.Title]; id != "" {
		m.mu.Unlock()
		return id, nil
	}
	id := newID()
	m.dbs[s.Title] = id
	m.mu.Unlock()
	for _, r := range s.Seed {
		if _, err := m.Create(context.Background(), id, s.props(r)); err != nil {
			return "", err
		}
	}
	return id, nil
}

func (m *MemBackend) Query(_ context.Context, db string, since time.Time) ([]notion.Page, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []notion.Page
	for id, p := range m.pages {
		if m.dbOf[id] == db && !p.LastEditedTime.Before(since) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *MemBackend) Create(_ context.Context, db string, props map[string]any) (notion.Page, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	p := notion.Page{ID: newID(), CreatedTime: now, LastEditedTime: now, Properties: propsToRaw(props)}
	m.pages[p.ID] = p
	m.dbOf[p.ID] = db
	return p, nil
}

func (m *MemBackend) Update(_ context.Context, id string, props map[string]any) (notion.Page, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pages[id]
	if !ok {
		return notion.Page{}, &notion.APIError{Status: 404, Code: "object_not_found"}
	}
	for k, v := range propsToRaw(props) {
		p.Properties[k] = v
	}
	p.LastEditedTime = time.Now()
	m.pages[id] = p
	return p, nil
}

func (m *MemBackend) Archive(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pages[id]
	if !ok {
		return &notion.APIError{Status: 404, Code: "object_not_found"}
	}
	p.Archived = true
	p.LastEditedTime = time.Now()
	m.pages[id] = p
	return nil
}
