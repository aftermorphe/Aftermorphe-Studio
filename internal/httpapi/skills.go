package httpapi

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/skills"
)

var ist = time.FixedZone("IST", 5*3600+1800)

func (s *server) skill(id string) (skills.Skill, bool) {
	if id == "" {
		return skills.Skill{}, false
	}
	if b, ok := skills.Builtin(id); ok {
		return b, true
	}
	list, err := s.Coll.List("skills")
	if err != nil {
		return skills.Skill{}, false
	}
	for _, r := range list {
		if r["_id"] == id {
			return skills.WithTags(skills.Skill{ID: id, Name: str(r["name"]), Desc: str(r["desc"]), Instructions: str(r["instructions"]), Src: str(r["src"])}, str(r["tags"])), true
		}
	}
	return skills.Skill{}, false
}

func str(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

// clipStr shortens s to at most n characters, ending in "…" when cut, so
// the result always fits a field of n characters.
func clipStr(s string, n int) string {
	if r := []rune(s); len(r) > n {
		if n < 1 {
			return ""
		}
		return string(r[:n-1]) + "…"
	}
	return s
}

// skillsList returns built-in and saved skills.
func (s *server) skillsList(w http.ResponseWriter, r *http.Request) {
	out := append([]skills.Skill{}, skills.Builtins...)
	if err := s.Coll.Fresh(r.Context(), "skills", s.SyncEvery); err == nil {
		list, _ := s.Coll.List("skills")
		for _, x := range list {
			out = append(out, skills.WithTags(skills.Skill{ID: str(x["_id"]), Name: str(x["name"]), Desc: str(x["desc"]), Instructions: str(x["instructions"]), Src: map[bool]string{true: str(x["src"]), false: "Custom"}[str(x["src"]) != ""]}, str(x["tags"])))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// skillsImport saves SKILL.md files as skills.
func (s *server) skillsImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Files []struct{ Name, Text string } `json:"files"`
		// Zips are .zip archives, base64: every SKILL.md inside is imported.
		Zips []struct{ Name, Data string } `json:"zips"`
	}
	if err := readJSON(w, r, &in, 16<<20); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	for _, z := range in.Zips {
		data, err := base64.StdEncoding.DecodeString(z.Data)
		if err != nil {
			writeErr(w, http.StatusBadRequest, z.Name+": that isn't a readable .zip file")
			return
		}
		files, err := skills.FromZip(data)
		if err != nil {
			writeErr(w, http.StatusBadRequest, z.Name+": "+err.Error())
			return
		}
		for _, f := range files {
			name := f.Name
			if !strings.Contains(name, "/") { // a lone SKILL.md at the zip's root: name it after the zip
				name = strings.TrimSuffix(z.Name, ".zip") + "/" + name
			}
			in.Files = append(in.Files, struct{ Name, Text string }{name, f.Text})
		}
	}
	if len(in.Files) == 0 || len(in.Files) > 30 {
		writeErr(w, http.StatusBadRequest, "Pick between 1 and 30 SKILL.md files (or a .zip of skill folders).")
		return
	}
	var saved []coll.Rec
	var skipped []string
	for _, f := range in.Files {
		fallback := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(f.Name, ".md"), "/SKILL"), "/skill")
		if i := strings.LastIndex(fallback, "/"); i >= 0 {
			fallback = fallback[i+1:]
		}
		sk := skills.Parse(f.Text, fallback)
		if sk.Instructions == "" {
			skipped = append(skipped, f.Name+" (no instructions)")
			continue
		}
		rec, err := s.Coll.Create(r.Context(), "skills", coll.Rec{"name": sk.Name, "desc": sk.Desc, "instructions": sk.Instructions, "src": "Imported"})
		if err != nil {
			skipped = append(skipped, f.Name+" ("+err.Error()+")")
			continue
		}
		saved = append(saved, rec)
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": saved, "skipped": skipped})
}
