package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPasswordHash(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword("correct horse battery", h) || CheckPassword("wrong horse battery", h) {
		t.Fatal("password check is wrong")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short passwords must be refused")
	}
	if CheckPassword("x", "garbage") {
		t.Fatal("malformed hash must fail")
	}
}

func TestSessionCookie(t *testing.T) {
	s := Sessions{Secret: []byte(strings.Repeat("k", 32))}
	rec := httptest.NewRecorder()
	s.Issue(rec, "me@aftermorphe.com", "fp1")
	c := rec.Result().Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Fatal("cookie flags")
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(c)
	if u, fp := s.User(req); u != "me@aftermorphe.com" || fp != "fp1" {
		t.Fatal("valid cookie rejected")
	}
	forged := *c
	forged.Value = c.Value[:len(c.Value)-2] + "xx"
	req2 := httptest.NewRequest("GET", "/", nil)
	req2.AddCookie(&forged)
	if u, _ := s.User(req2); u != "" {
		t.Fatal("forged cookie accepted")
	}
	other := Sessions{Secret: []byte(strings.Repeat("z", 32))}
	if u, _ := other.User(req); u != "" {
		t.Fatal("cookie signed with another secret accepted")
	}
}
