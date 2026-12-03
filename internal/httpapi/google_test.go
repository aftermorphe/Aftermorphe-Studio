package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestGoogleRoutesWithoutSetup(t *testing.T) {
	e := setup(t)
	e.login(t)
	resp, out := e.do(t, "GET", "/api/google/status", nil, true)
	if resp.StatusCode != 200 || out["configured"] != false {
		t.Fatalf("status: %d %v", resp.StatusCode, out)
	}
	if resp, _ := e.do(t, "POST", "/api/google/email", map[string]any{"to": []string{"a@b.co"}}, true); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("email without setup: %d", resp.StatusCode)
	}
	// Callback with a forged state goes back to Studio with an error, never connecting.
	resp, _ = e.do(t, "GET", "/api/google/callback?state=x&code=y", nil, true)
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(resp.Header.Get("Location"), "#conn") {
		t.Fatalf("callback: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
}
