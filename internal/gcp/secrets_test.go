package gcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecrets(t *testing.T) {
	meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Metadata-Flavor") != "Google" {
			t.Error("missing metadata header")
		}
		switch r.URL.Path {
		case "/project/project-id":
			w.Write([]byte("aftermorphe"))
		case "/instance/service-accounts/default/token":
			w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
		}
	}))
	defer meta.Close()
	var added string
	var disabled, destroyed []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Error("missing token")
		}
		p := r.URL.Path
		switch {
		case p == "/projects/aftermorphe/secrets/ADMIN_PASSWORD/versions/latest:access":
			w.Write([]byte(`{"payload":{"data":"` + base64.StdEncoding.EncodeToString([]byte("pw value\n")) + `"}}`))
		case p == "/projects/aftermorphe/secrets/ADMIN_PASSWORD:addVersion":
			var b struct{ Payload struct{ Data string } }
			json.NewDecoder(r.Body).Decode(&b)
			v, _ := base64.StdEncoding.DecodeString(b.Payload.Data)
			added = string(v)
			w.Write([]byte(`{"name":"projects/1/secrets/ADMIN_PASSWORD/versions/3"}`))
		case p == "/projects/aftermorphe/secrets/ADMIN_PASSWORD/versions":
			if f := r.URL.Query().Get("filter"); f != "state:ENABLED" && f != "state:ENABLED OR state:DISABLED" {
				t.Error("filter missing")
			}
			w.Write([]byte(`{"versions":[{"name":"projects/1/secrets/ADMIN_PASSWORD/versions/3"},{"name":"projects/1/secrets/ADMIN_PASSWORD/versions/1"}]}`))
		case strings.HasSuffix(p, ":destroy"):
			destroyed = append(destroyed, p)
			w.Write([]byte(`{}`))
		case strings.HasSuffix(p, ":disable"):
			disabled = append(disabled, p)
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	s := &Secrets{BaseURL: api.URL, MetadataURL: meta.URL}
	ctx := context.Background()
	if v, err := s.Latest(ctx, "ADMIN_PASSWORD"); err != nil || v != "pw value" {
		t.Fatalf("latest: %q %v", v, err)
	}
	ver, err := s.AddVersion(ctx, "ADMIN_PASSWORD", "new hash")
	if err != nil || added != "new hash" {
		t.Fatalf("add: %v %q", err, added)
	}
	if err := s.DisableOthers(ctx, "ADMIN_PASSWORD", ver); err != nil || len(disabled) != 1 || !strings.HasSuffix(disabled[0], "/versions/1:disable") {
		t.Fatalf("disable: %v %v", err, disabled)
	}
	if err := s.DestroyOthers(ctx, "ADMIN_PASSWORD", ver); err != nil || len(destroyed) != 1 || !strings.HasSuffix(destroyed[0], "/versions/1:destroy") {
		t.Fatalf("destroy: %v %v", err, destroyed)
	}
}
