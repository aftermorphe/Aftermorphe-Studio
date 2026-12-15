// Package notion is a small, dependency-free client for the parts of the
// Notion REST API this app uses: querying databases and creating, updating
// and archiving pages. It respects Notion's rate limit (about 3 requests a
// second per integration) and retries 429 and 5xx responses with backoff.
package notion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

const (
	apiBase    = "https://api.notion.com/v1"
	apiVersion = "2022-06-28"
)

// Client talks to the Notion API with one integration token.
type Client struct {
	token   string
	base    string
	http    *http.Client
	limiter chan struct{}
}

// New returns a client. base may be empty to use the real Notion API; tests
// pass an httptest server URL.
func New(token, base string) *Client {
	if base == "" {
		base = apiBase
	}
	c := &Client{
		token:   token,
		base:    base,
		http:    &http.Client{Timeout: 20 * time.Second},
		limiter: make(chan struct{}, 3),
	}
	// Token bucket: refill one slot every 340ms (≈3 req/s), burst of 3.
	for i := 0; i < cap(c.limiter); i++ {
		c.limiter <- struct{}{}
	}
	go func() {
		t := time.NewTicker(340 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			select {
			case c.limiter <- struct{}{}:
			default:
			}
		}
	}()
	return c
}

// APIError is a non-2xx answer from Notion.
type APIError struct {
	Status  int
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *APIError) Error() string {
	return fmt.Sprintf("notion: %d %s: %s", e.Status, e.Code, e.Message)
}

// IsNotFound reports whether err is Notion's object_not_found.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && (ae.Status == 404 || ae.Code == "object_not_found")
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	backoff := 500 * time.Millisecond
	for attempt := 0; ; attempt++ {
		select {
		case <-c.limiter:
		case <-ctx.Done():
			return ctx.Err()
		}
		req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Notion-Version", apiVersion)
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.http.Do(req)
		if err != nil {
			if attempt < 3 && ctx.Err() == nil {
				if !sleep(ctx, backoff) {
					return ctx.Err()
				}
				backoff *= 2
				continue
			}
			return err
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		_ = resp.Body.Close()
		if rerr != nil {
			return rerr
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			if attempt < 4 {
				wait := backoff
				if s, _ := strconv.Atoi(resp.Header.Get("Retry-After")); s > 0 {
					wait = time.Duration(s) * time.Second
				}
				if !sleep(ctx, wait) {
					return ctx.Err()
				}
				backoff *= 2
				continue
			}
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			ae := &APIError{Status: resp.StatusCode}
			_ = json.Unmarshal(data, ae)
			if ae.Message == "" {
				ae.Message = http.StatusText(resp.StatusCode)
			}
			return ae
		}
		if out != nil {
			return json.Unmarshal(data, out)
		}
		return nil
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// Page is a Notion page as returned by the API, with raw properties.
type Page struct {
	ID             string                     `json:"id"`
	Archived       bool                       `json:"archived"`
	CreatedTime    time.Time                  `json:"created_time"`
	LastEditedTime time.Time                  `json:"last_edited_time"`
	URL            string                     `json:"url"`
	Properties     map[string]json.RawMessage `json:"properties"`
}

type queryResp struct {
	Results    []Page `json:"results"`
	HasMore    bool   `json:"has_more"`
	NextCursor string `json:"next_cursor"`
}

// QueryAll returns every page of a database matching filter (nil for all),
// following pagination.
func (c *Client) QueryAll(ctx context.Context, dbID string, filter, sorts any) ([]Page, error) {
	var all []Page
	cursor := ""
	for {
		body := map[string]any{"page_size": 100}
		if filter != nil {
			body["filter"] = filter
		}
		if sorts != nil {
			body["sorts"] = sorts
		}
		if cursor != "" {
			body["start_cursor"] = cursor
		}
		var r queryResp
		if err := c.do(ctx, http.MethodPost, "/databases/"+dbID+"/query", body, &r); err != nil {
			return nil, err
		}
		all = append(all, r.Results...)
		if !r.HasMore || r.NextCursor == "" {
			return all, nil
		}
		cursor = r.NextCursor
	}
}

// CreatePage adds a page (a database row) with the given properties.
func (c *Client) CreatePage(ctx context.Context, dbID string, props map[string]any) (Page, error) {
	var p Page
	err := c.do(ctx, http.MethodPost, "/pages", map[string]any{
		"parent":     map[string]string{"database_id": dbID},
		"properties": props,
	}, &p)
	return p, err
}

// UpdatePage changes some properties of a page.
func (c *Client) UpdatePage(ctx context.Context, pageID string, props map[string]any) (Page, error) {
	var p Page
	err := c.do(ctx, http.MethodPatch, "/pages/"+pageID, map[string]any{"properties": props}, &p)
	return p, err
}

// ArchivePage moves a page to Notion's trash (recoverable for 30 days).
func (c *Client) ArchivePage(ctx context.Context, pageID string) error {
	return c.do(ctx, http.MethodPatch, "/pages/"+pageID, map[string]any{"archived": true}, nil)
}

// CreateDatabase creates a database under a parent page. Used by the setup command.
func (c *Client) CreateDatabase(ctx context.Context, parentPageID, title string, props map[string]any) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.do(ctx, http.MethodPost, "/databases", map[string]any{
		"parent":     map[string]string{"type": "page_id", "page_id": parentPageID},
		"title":      []any{map[string]any{"type": "text", "text": map[string]string{"content": title}}},
		"properties": props,
	}, &out)
	return out.ID, err
}

// DatabaseProps returns the names of a database's properties (columns).
func (c *Client) DatabaseProps(ctx context.Context, dbID string) (map[string]bool, error) {
	var r struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := c.do(ctx, http.MethodGet, "/databases/"+dbID, nil, &r); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for name := range r.Properties {
		out[name] = true
	}
	return out, nil
}

// AddProperties adds columns to a database. Existing columns aren't touched,
// so pass only the new ones.
func (c *Client) AddProperties(ctx context.Context, dbID string, props map[string]any) error {
	return c.do(ctx, http.MethodPatch, "/databases/"+dbID, map[string]any{"properties": props}, nil)
}

// ChildDatabases returns the databases placed directly on a page, by title.
func (c *Client) ChildDatabases(ctx context.Context, pageID string) (map[string]string, error) {
	out := map[string]string{}
	cursor := ""
	for {
		path := "/blocks/" + pageID + "/children?page_size=100"
		if cursor != "" {
			path += "&start_cursor=" + cursor
		}
		var r struct {
			Results []struct {
				ID            string `json:"id"`
				Type          string `json:"type"`
				Archived      bool   `json:"archived"`
				InTrash       bool   `json:"in_trash"`
				ChildDatabase struct {
					Title string `json:"title"`
				} `json:"child_database"`
			} `json:"results"`
			HasMore    bool   `json:"has_more"`
			NextCursor string `json:"next_cursor"`
		}
		if err := c.do(ctx, http.MethodGet, path, nil, &r); err != nil {
			return nil, err
		}
		for _, b := range r.Results {
			if b.Type == "child_database" && !b.Archived && !b.InTrash {
				if _, seen := out[b.ChildDatabase.Title]; !seen {
					out[b.ChildDatabase.Title] = b.ID
				}
			}
		}
		if !r.HasMore || r.NextCursor == "" {
			return out, nil
		}
		cursor = r.NextCursor
	}
}
