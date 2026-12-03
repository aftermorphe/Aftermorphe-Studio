package skills

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	s := Parse("---\nname: \"Audit writer\"\ndescription: Writes SEO audits\nlicense: MIT\n---\n\n# Steps\n1. Check speed\n", "fallback")
	if s.Name != "Audit writer" || s.Desc != "Writes SEO audits" || !strings.HasPrefix(s.Instructions, "# Steps") || s.Src != "Imported" {
		t.Fatalf("%+v", s)
	}
	s = Parse("Just do it well.", "my-skill")
	if s.Name != "my-skill" || s.Instructions != "Just do it well." {
		t.Fatalf("%+v", s)
	}
	s = Parse("\ufeff---\r\nname: x\r\n---\r\nbody", "")
	if s.Name != "x" || s.Instructions != "body" {
		t.Fatalf("crlf/bom: %+v", s)
	}
	if long := Parse(strings.Repeat("a", MaxInstructions+50), ""); len([]rune(long.Instructions)) != MaxInstructions || long.Name != "Imported skill" {
		t.Fatal("not clipped")
	}
}

func TestBuiltins(t *testing.T) {
	seen := map[string]bool{}
	for _, b := range Builtins {
		if seen[b.ID] || !strings.HasPrefix(b.ID, "b-") || b.Instructions == "" {
			t.Fatalf("bad builtin %+v", b)
		}
		seen[b.ID] = true
	}
	if _, ok := Builtin("b-proposal"); !ok {
		t.Fatal("missing b-proposal")
	}
}
