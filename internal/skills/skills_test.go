package skills

import (
	"archive/zip"
	"bytes"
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

func makeZip(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	return buf.Bytes()
}

func TestFromZip(t *testing.T) {
	skill := "---\nname: premium-product-ad-campaign\ndescription: Ads\n---\n# Realism first"
	// A folder of skill folders, with junk alongside.
	z := makeZip(t, map[string]string{
		"skills/premium/SKILL.md": skill, "skills/premium/scripts/run.py": "print(1)", "skills/premium/README.md": "readme",
		"skills/other/SKILL.md": "# Other", "__MACOSX/skills/premium/._SKILL.md": "junk",
	})
	files, err := FromZip(z)
	if err != nil || len(files) != 2 {
		t.Fatalf("files %v err %v", files, err)
	}
	// One markdown file and no SKILL.md: that file is the skill.
	if files, err := FromZip(makeZip(t, map[string]string{"premium-product-ad-campaign.md": skill})); err != nil || len(files) != 1 {
		t.Fatalf("single md: %v %v", files, err)
	}
	if _, err := FromZip(makeZip(t, map[string]string{"a.txt": "x", "b.png": "x"})); err == nil {
		t.Fatal("no markdown must fail")
	}
	if _, err := FromZip([]byte("not a zip")); err == nil {
		t.Fatal("garbage must fail")
	}
	big := makeZip(t, map[string]string{"x/SKILL.md": strings.Repeat("a", 300<<10)})
	if _, err := FromZip(big); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("oversized SKILL.md: %v", err)
	}
}

func TestTags(t *testing.T) {
	if got := ParseTags("image, VIDEO; custom tag,image"); len(got) != 3 || got[0] != "Image" || got[1] != "Video" || got[2] != "custom tag" {
		t.Fatalf("parse: %v", got)
	}
	got := InferTags("premium-product-ad-Camera-spec", "Photography-first product advertising workflow with Sony camera and lens direction, practical lighting setups", "")
	if !hasT(got, "Image") || !hasT(got, "Ads") {
		t.Fatalf("infer: %v", got)
	}
	if sk := WithTags(Skill{Name: "Reel scripts", Desc: "Short video scripts for reels"}, ""); !hasT(sk.Tags, "Video") || sk.TagsSet {
		t.Fatalf("with: %+v", sk)
	}
	if sk := WithTags(Skill{Name: "x"}, "SEO"); !sk.TagsSet || sk.Tags[0] != "SEO" {
		t.Fatalf("typed: %+v", sk)
	}
	for _, b := range Builtins {
		if len(b.Tags) == 0 {
			t.Fatalf("%s has no tags", b.ID)
		}
	}
}

func hasT(l []string, t string) bool {
	for _, x := range l {
		if x == t {
			return true
		}
	}
	return false
}
