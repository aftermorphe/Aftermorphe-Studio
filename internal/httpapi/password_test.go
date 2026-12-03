package httpapi

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeMail struct {
	mu   sync.Mutex
	sent []string
}

func (f *fakeMail) Send(_ context.Context, to, subject, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, to+"|"+body)
	return nil
}

func (f *fakeMail) last(t *testing.T) string {
	t.Helper()
	for i := 0; i < 50; i++ {
		f.mu.Lock()
		n := len(f.sent)
		var s string
		if n > 0 {
			s = f.sent[n-1]
		}
		f.mu.Unlock()
		if n > 0 {
			return s
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no email sent")
	return ""
}

func TestChangePasswordSignsOutOtherSessions(t *testing.T) {
	e := setup(t)
	e.login(t)
	c2 := *e.c
	c2.Jar = newJar()
	second := env{e.srv, &c2, e.store, e.mail}
	second.login(t)

	if resp, out := e.do(t, "POST", "/api/password/change", map[string]string{"current": "wrong password!!", "new": "brand new long password"}, true); resp.StatusCode != 400 {
		t.Fatalf("wrong current password must fail, got %d %v", resp.StatusCode, out)
	}
	if resp, _ := e.do(t, "POST", "/api/password/change", map[string]string{"current": "a long test password", "new": "short"}, true); resp.StatusCode != 400 {
		t.Fatal("short new password must fail")
	}
	if resp, out := e.do(t, "POST", "/api/password/change", map[string]string{"current": "a long test password", "new": "brand new long password"}, true); resp.StatusCode != 200 {
		t.Fatalf("change failed: %d %v", resp.StatusCode, out)
	}
	if resp, _ := e.do(t, "GET", "/api/leads", nil, true); resp.StatusCode != 200 {
		t.Fatal("this browser should stay signed in")
	}
	if resp, _ := second.do(t, "GET", "/api/leads", nil, true); resp.StatusCode != 401 {
		t.Fatal("other sessions must be signed out after a password change")
	}
	if resp, _ := second.do(t, "POST", "/api/login", map[string]string{"email": "me@aftermorphe.com", "password": "brand new long password"}, false); resp.StatusCode != 200 {
		t.Fatal("new password should work")
	}
}

func TestForgotAndResetPassword(t *testing.T) {
	e := setup(t)
	mail := mailOf(t, e)

	// Unknown email: same answer, no email.
	if resp, _ := e.do(t, "POST", "/api/password/forgot", map[string]string{"email": "nobody@x.com"}, false); resp.StatusCode != 200 {
		t.Fatal("forgot should always answer 200")
	}
	if resp, _ := e.do(t, "POST", "/api/password/forgot", map[string]string{"email": "ME@aftermorphe.com"}, false); resp.StatusCode != 200 {
		t.Fatal("forgot failed")
	}
	msg := mail.last(t)
	if !strings.HasPrefix(msg, "me@aftermorphe.com|") || !strings.Contains(msg, "https://aftermorphe.test/studio/reset#t=") {
		t.Fatalf("bad email: %q", msg)
	}
	tok := msg[strings.Index(msg, "#t=")+3:]
	tok = strings.Fields(tok)[0]
	tok, _ = url.QueryUnescape(tok)

	if resp, _ := e.do(t, "POST", "/api/password/reset", map[string]string{"token": tok + "x", "password": "reset long password"}, false); resp.StatusCode != 400 {
		t.Fatal("tampered token must fail")
	}
	if resp, out := e.do(t, "POST", "/api/password/reset", map[string]string{"token": tok, "password": "reset long password"}, false); resp.StatusCode != 200 {
		t.Fatalf("reset failed: %d %v", resp.StatusCode, out)
	}
	if resp, _ := e.do(t, "GET", "/api/leads", nil, true); resp.StatusCode != 200 {
		t.Fatal("reset should sign the admin in")
	}
	if resp, _ := e.do(t, "POST", "/api/password/reset", map[string]string{"token": tok, "password": "another long password"}, false); resp.StatusCode != http.StatusBadRequest {
		t.Fatal("a reset link must work only once")
	}
}
