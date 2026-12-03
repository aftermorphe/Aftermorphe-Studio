package config

import (
	"strings"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/auth"
)

func TestLoadWithParentPageAndPlainPassword(t *testing.T) {
	t.Setenv("NOTION_TOKEN", "secret_x")
	t.Setenv("NOTION_PARENT_PAGE", "https://www.notion.so/team/Aftermorphe-CRM-0123456789abcdef0123456789abcdef?pvs=4")
	t.Setenv("ADMIN_EMAIL", "Me@Aftermorphe.com")
	t.Setenv("ADMIN_PASSWORD", "a long enough password")
	t.Setenv("SESSION_SECRET", strings.Repeat("s", 32))
	t.Setenv("PORT", "3000")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.NotionParentPage != "0123456789abcdef0123456789abcdef" || c.Addr != ":3000" || c.AdminEmail != "me@aftermorphe.com" {
		t.Fatalf("unexpected %+v", c)
	}
	if c.AdminPassword != "a long enough password" {
		t.Fatal("ADMIN_PASSWORD should be read")
	}
	if _, err := auth.NewStaticStore(c.AdminPassword); err != nil {
		t.Fatal(err)
	}
}

func TestLoadListsMissing(t *testing.T) {
	t.Setenv("SESSION_SECRET", strings.Repeat("s", 32))
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "NOTION_TOKEN") || !strings.Contains(err.Error(), "ADMIN_EMAIL") {
		t.Fatalf("err = %v", err)
	}
}
