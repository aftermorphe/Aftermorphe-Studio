// Package canva connects Studio to the agency's Canva account through the
// Canva Connect API: OAuth with PKCE, importing generated decks as editable
// designs, and exporting designs as PDF, PowerPoint or images.
//
// Canva refresh tokens are single use, so every refresh stores the new one.
// The token lives in Secret Manager; older versions are destroyed.
package canva

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Scopes requested at sign-in. They must also be ticked in the Canva
// integration's settings.
var Scopes = []string{"design:content:read", "design:content:write", "design:meta:read", "profile:read"}

// ErrNotConnected means Canva isn't connected yet.
var ErrNotConnected = errors.New("Canva isn't connected yet. Open Connections to connect it.")

// Token is what's stored.
type Token struct {
	Refresh     string    `json:"refresh_token"`
	Access      string    `json:"access_token,omitempty"`
	Expiry      time.Time `json:"expiry,omitempty"`
	Name        string    `json:"name,omitempty"`
	ConnectedAt time.Time `json:"connected_at"`
}

// TokenStore persists the token.
type TokenStore interface {
	Load(ctx context.Context) (Token, error) // zero Token when none
	Save(ctx context.Context, t Token) error
}

// Client is the Canva connection.
type Client struct {
	ClientID, ClientSecret string
	RedirectURL            string
	Store                  TokenStore
	HTTP                   *http.Client
	AuthURL, APIURL        string // overridable in tests

	mu     sync.Mutex
	tok    Token
	loaded time.Time
}

func (c *Client) init() {
	if c.AuthURL == "" {
		c.AuthURL = "https://www.canva.com/api/oauth/authorize"
	}
	if c.APIURL == "" {
		c.APIURL = "https://api.canva.com/rest/v1"
	}
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 90 * time.Second}
	}
}

// Configured reports whether a Canva integration is set up on the server.
func (c *Client) Configured() bool { return c != nil && c.ClientID != "" && c.ClientSecret != "" }

// NewPKCE returns a random code verifier and its S256 challenge.
func NewPKCE() (verifier, challenge string) {
	b := make([]byte, 48)
	rand.Read(b)
	verifier = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

// AuthCodeURL is where to send the admin to approve access.
func (c *Client) AuthCodeURL(state, challenge string) string {
	c.init()
	q := url.Values{
		"client_id": {c.ClientID}, "redirect_uri": {c.RedirectURL}, "response_type": {"code"},
		"scope": {strings.Join(Scopes, " ")}, "code_challenge": {challenge}, "code_challenge_method": {"s256"}, "state": {state},
	}
	return c.AuthURL + "?" + q.Encode()
}

type tokenResp struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expires int    `json:"expires_in"`
	Error   string `json:"error"`
	Desc    string `json:"error_description"`
}

var errGrant = errors.New("canva: invalid grant")

func (c *Client) postToken(ctx context.Context, form url.Values) (tokenResp, error) {
	c.init()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.APIURL+"/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(c.ClientID, c.ClientSecret)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return tokenResp{}, fmt.Errorf("canva sign-in: %w", err)
	}
	defer res.Body.Close()
	var t tokenResp
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t)
	if res.StatusCode != http.StatusOK || t.Access == "" {
		if t.Error == "invalid_grant" {
			return t, errGrant
		}
		return t, fmt.Errorf("Canva sign-in failed: %s %s", t.Error, t.Desc)
	}
	return t, nil
}

// Exchange finishes sign-in and stores the tokens.
func (c *Client) Exchange(ctx context.Context, code, verifier string) (Token, error) {
	t, err := c.postToken(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {c.RedirectURL}})
	if err != nil {
		if errors.Is(err, errGrant) {
			return Token{}, errors.New("That Canva sign-in link expired. Try connecting again.")
		}
		return Token{}, err
	}
	tok := Token{Refresh: t.Refresh, Access: t.Access, Expiry: time.Now().Add(time.Duration(t.Expires) * time.Second).UTC(), ConnectedAt: time.Now().UTC()}
	var p struct {
		Profile struct {
			DisplayName string `json:"display_name"`
		} `json:"profile"`
	}
	if c.raw(ctx, tok.Access, http.MethodGet, "/users/me/profile", nil, "", nil, &p) == nil {
		tok.Name = p.Profile.DisplayName
	}
	if err := c.Store.Save(ctx, tok); err != nil {
		return Token{}, fmt.Errorf("saving the Canva connection: %w", err)
	}
	c.mu.Lock()
	c.tok, c.loaded = tok, time.Now()
	c.mu.Unlock()
	return tok, nil
}

func (c *Client) loadLocked(ctx context.Context, force bool) (Token, error) {
	if !force && time.Since(c.loaded) < time.Minute {
		return c.tok, nil
	}
	t, err := c.Store.Load(ctx)
	if err != nil {
		return c.tok, err
	}
	c.tok, c.loaded = t, time.Now()
	return t, nil
}

// Status returns the stored connection.
func (c *Client) Status(ctx context.Context) (Token, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loadLocked(ctx, false)
}

// Disconnect revokes the token at Canva (best effort) and forgets it.
func (c *Client) Disconnect(ctx context.Context) error {
	c.init()
	c.mu.Lock()
	tok, _ := c.loadLocked(ctx, true)
	c.mu.Unlock()
	if tok.Refresh != "" {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.APIURL+"/oauth/revoke", strings.NewReader(url.Values{"token": {tok.Refresh}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetBasicAuth(c.ClientID, c.ClientSecret)
		if res, err := c.HTTP.Do(req); err == nil {
			res.Body.Close()
		}
	}
	if err := c.Store.Save(ctx, Token{}); err != nil {
		return err
	}
	c.mu.Lock()
	c.tok, c.loaded = Token{}, time.Now()
	c.mu.Unlock()
	return nil
}

// access returns a valid access token, refreshing (and storing the rotated
// refresh token) when needed.
func (c *Client) access(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	tok, err := c.loadLocked(ctx, false)
	if err != nil {
		return "", err
	}
	if tok.Refresh == "" {
		return "", ErrNotConnected
	}
	if tok.Access != "" && time.Until(tok.Expiry) > 2*time.Minute {
		return tok.Access, nil
	}
	t, err := c.postToken(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tok.Refresh}})
	if errors.Is(err, errGrant) {
		// Another instance may have used this refresh token already: reload and retry once.
		fresh, lerr := c.loadLocked(ctx, true)
		if lerr == nil && fresh.Refresh != "" && fresh.Refresh != tok.Refresh {
			if fresh.Access != "" && time.Until(fresh.Expiry) > 2*time.Minute {
				return fresh.Access, nil
			}
			tok = fresh
			t, err = c.postToken(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tok.Refresh}})
		}
	}
	if err != nil {
		if errors.Is(err, errGrant) {
			return "", errors.New("Canva access expired or was removed. Reconnect Canva in Connections.")
		}
		return "", err
	}
	tok.Access, tok.Expiry = t.Access, time.Now().Add(time.Duration(t.Expires)*time.Second).UTC()
	if t.Refresh != "" {
		tok.Refresh = t.Refresh
	}
	if err := c.Store.Save(ctx, tok); err != nil {
		return "", fmt.Errorf("saving the refreshed Canva token: %w", err)
	}
	c.tok, c.loaded = tok, time.Now()
	return tok.Access, nil
}

// APIError is an error answer from Canva.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e.Status == http.StatusTooManyRequests {
		return "Canva is limiting requests right now. Try again in a minute."
	}
	if e.Status == http.StatusForbidden && strings.Contains(e.Message, "scope") {
		return "Canva didn't allow that. Tick the design scopes in your Canva integration and reconnect."
	}
	return "Canva said: " + e.Message
}

func (c *Client) raw(ctx context.Context, access, method, path string, body io.Reader, ctype string, hdr map[string]string, out any) error {
	c.init()
	req, err := http.NewRequestWithContext(ctx, method, c.APIURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("canva: %w", err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode >= 300 {
		var e struct{ Code, Message string }
		_ = json.Unmarshal(data, &e)
		if e.Message == "" {
			e.Message = res.Status
		}
		return &APIError{Status: res.StatusCode, Code: e.Code, Message: e.Message}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (c *Client) call(ctx context.Context, method, path string, body io.Reader, ctype string, hdr map[string]string, out any) error {
	a, err := c.access(ctx)
	if err != nil {
		return err
	}
	return c.raw(ctx, a, method, path, body, ctype, hdr, out)
}

// Design is a Canva design.
type Design struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	PageCount int    `json:"page_count"`
	URLs      struct {
		Edit string `json:"edit_url"`
		View string `json:"view_url"`
	} `json:"urls"`
	Thumbnail *struct {
		URL string `json:"url"`
	} `json:"thumbnail,omitempty"`
}

// Job is an import or export job.
type Job struct {
	ID     string `json:"id"`
	Status string `json:"status"` // in_progress, success, failed
	Result *struct {
		Designs []Design `json:"designs"`
	} `json:"result,omitempty"`
	URLs  []string `json:"urls,omitempty"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// Err returns the job's failure as an error, or nil.
func (j Job) Err() error {
	if j.Status != "failed" {
		return nil
	}
	if j.Error != nil && j.Error.Message != "" {
		return errors.New("Canva couldn't finish: " + j.Error.Message)
	}
	return errors.New("Canva couldn't finish this job")
}

func clipRunes(s string, n int) string {
	if r := []rune(strings.TrimSpace(s)); len(r) > n {
		return string(r[:n])
	}
	return strings.TrimSpace(s)
}

// Import starts importing a file (such as a .pptx) as a new editable design.
func (c *Client) Import(ctx context.Context, title, mime string, data []byte) (Job, error) {
	title = clipRunes(title, 50)
	if title == "" {
		title = "Studio design"
	}
	meta, _ := json.Marshal(map[string]string{"title_base64": base64.StdEncoding.EncodeToString([]byte(title)), "mime_type": mime})
	var r struct{ Job Job }
	err := c.call(ctx, http.MethodPost, "/imports", bytes.NewReader(data), "application/octet-stream", map[string]string{"Import-Metadata": string(meta)}, &r)
	return r.Job, err
}

// ImportJob checks an import.
func (c *Client) ImportJob(ctx context.Context, id string) (Job, error) {
	var r struct{ Job Job }
	err := c.call(ctx, http.MethodGet, "/imports/"+url.PathEscape(id), nil, "", nil, &r)
	return r.Job, err
}

// Export starts exporting a design. format is pdf, pptx, png or jpg.
func (c *Client) Export(ctx context.Context, designID, format string) (Job, error) {
	switch format {
	case "pdf", "pptx", "png", "jpg":
	default:
		return Job{}, errors.New("export as pdf, pptx, png or jpg")
	}
	f := map[string]any{"type": format}
	if format == "jpg" {
		f["quality"] = 90
	}
	b, _ := json.Marshal(map[string]any{"design_id": designID, "format": f})
	var r struct{ Job Job }
	err := c.call(ctx, http.MethodPost, "/exports", bytes.NewReader(b), "application/json", nil, &r)
	return r.Job, err
}

// ExportJob checks an export.
func (c *Client) ExportJob(ctx context.Context, id string) (Job, error) {
	var r struct{ Job Job }
	err := c.call(ctx, http.MethodGet, "/exports/"+url.PathEscape(id), nil, "", nil, &r)
	return r.Job, err
}

// Wait polls check until the job leaves in_progress or max passes.
// It returns the last job seen; a still-running job is not an error.
func Wait(ctx context.Context, j Job, max time.Duration, check func(context.Context, string) (Job, error)) (Job, error) {
	deadline := time.Now().Add(max)
	delay := 1500 * time.Millisecond
	for j.Status == "in_progress" && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return j, ctx.Err()
		case <-time.After(delay):
		}
		nj, err := check(ctx, j.ID)
		if err != nil {
			return j, err
		}
		j = nj
		if delay < 5*time.Second {
			delay += delay / 2
		}
	}
	return j, j.Err()
}

// Design fetches a design, including fresh edit and view links.
func (c *Client) Design(ctx context.Context, id string) (Design, error) {
	var r struct{ Design Design }
	err := c.call(ctx, http.MethodGet, "/designs/"+url.PathEscape(id), nil, "", nil, &r)
	return r.Design, err
}
