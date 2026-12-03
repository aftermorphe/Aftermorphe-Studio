// Package gcp is a tiny Secret Manager client for code running on Google
// Cloud (Cloud Run): it authenticates with the instance's service account via
// the metadata server, so no keys are stored anywhere.
package gcp

import (
	"bytes"
	"context"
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

// Secrets reads and writes Secret Manager secrets in one project.
type Secrets struct {
	Project     string // optional: found from the metadata server when empty
	BaseURL     string // tests only; default https://secretmanager.googleapis.com/v1
	MetadataURL string // tests only; default http://metadata.google.internal/computeMetadata/v1
	HTTP        *http.Client

	mu     sync.Mutex
	token  string
	expiry time.Time
}

func (s *Secrets) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (s *Secrets) base() string {
	if s.BaseURL != "" {
		return strings.TrimRight(s.BaseURL, "/")
	}
	return "https://secretmanager.googleapis.com/v1"
}

func (s *Secrets) meta() string {
	if s.MetadataURL != "" {
		return strings.TrimRight(s.MetadataURL, "/")
	}
	return "http://metadata.google.internal/computeMetadata/v1"
}

func (s *Secrets) metaGet(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.meta()+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	res, err := s.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("metadata server: %w", err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("metadata server: %s", res.Status)
	}
	return b, nil
}

func (s *Secrets) auth(ctx context.Context) (token, project string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Project == "" {
		b, err := s.metaGet(ctx, "/project/project-id")
		if err != nil {
			return "", "", err
		}
		s.Project = strings.TrimSpace(string(b))
	}
	if s.token == "" || time.Until(s.expiry) < time.Minute {
		b, err := s.metaGet(ctx, "/instance/service-accounts/default/token")
		if err != nil {
			return "", "", err
		}
		var t struct {
			AccessToken string `json:"access_token"`
			ExpiresIn   int    `json:"expires_in"`
		}
		if err := json.Unmarshal(b, &t); err != nil || t.AccessToken == "" {
			return "", "", errors.New("metadata server: no access token")
		}
		s.token, s.expiry = t.AccessToken, time.Now().Add(time.Duration(t.ExpiresIn)*time.Second)
	}
	return s.token, s.Project, nil
}

func (s *Secrets) call(ctx context.Context, method, path string, body, out any) error {
	tok, project, err := s.auth(ctx)
	if err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base()+"/projects/"+url.PathEscape(project)+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.client().Do(req)
	if err != nil {
		return fmt.Errorf("secret manager: %w", err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode/100 != 2 {
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		return fmt.Errorf("secret manager %s: %s", res.Status, e.Error.Message)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// Latest returns the value of the newest enabled version of a secret.
func (s *Secrets) Latest(ctx context.Context, name string) (string, error) {
	var r struct {
		Payload struct{ Data string } `json:"payload"`
	}
	if err := s.call(ctx, http.MethodGet, "/secrets/"+url.PathEscape(name)+"/versions/latest:access", nil, &r); err != nil {
		return "", err
	}
	b, err := base64.StdEncoding.DecodeString(r.Payload.Data)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// AddVersion stores value as the new latest version and returns its resource name.
func (s *Secrets) AddVersion(ctx context.Context, name, value string) (string, error) {
	var r struct{ Name string }
	body := map[string]any{"payload": map[string]string{"data": base64.StdEncoding.EncodeToString([]byte(value))}}
	if err := s.call(ctx, http.MethodPost, "/secrets/"+url.PathEscape(name)+":addVersion", body, &r); err != nil {
		return "", err
	}
	return r.Name, nil
}

// DisableOthers disables every enabled version except keep (a full version
// resource name), so an old password can't be read back from history.
func (s *Secrets) DisableOthers(ctx context.Context, name, keep string) error {
	var r struct {
		Versions []struct{ Name string } `json:"versions"`
	}
	q := "?filter=" + url.QueryEscape("state:ENABLED") + "&pageSize=100"
	if err := s.call(ctx, http.MethodGet, "/secrets/"+url.PathEscape(name)+"/versions"+q, nil, &r); err != nil {
		return err
	}
	var errs []error
	for _, v := range r.Versions {
		if v.Name == keep {
			continue
		}
		id := v.Name[strings.LastIndex(v.Name, "/")+1:]
		if err := s.call(ctx, http.MethodPost, "/secrets/"+url.PathEscape(name)+"/versions/"+url.PathEscape(id)+":disable", map[string]any{}, nil); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// DestroyOthers permanently destroys every version except keep. It's for
// tokens that rotate often (Canva), where old versions only cost money.
func (s *Secrets) DestroyOthers(ctx context.Context, name, keep string) error {
	var r struct {
		Versions []struct{ Name string } `json:"versions"`
	}
	q := "?filter=" + url.QueryEscape("state:ENABLED OR state:DISABLED") + "&pageSize=100"
	if err := s.call(ctx, http.MethodGet, "/secrets/"+url.PathEscape(name)+"/versions"+q, nil, &r); err != nil {
		return err
	}
	var errs []error
	for _, v := range r.Versions {
		if v.Name == keep {
			continue
		}
		id := v.Name[strings.LastIndex(v.Name, "/")+1:]
		if err := s.call(ctx, http.MethodPost, "/secrets/"+url.PathEscape(name)+"/versions/"+url.PathEscape(id)+":destroy", map[string]any{}, nil); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
