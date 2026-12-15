// Package skills holds the instructions Claude follows for repeat work:
// the built-in skills, and parsing of SKILL.md files the admin imports.
package skills

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
)

// Skill is a named set of instructions.
type Skill struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Desc         string `json:"desc"`
	Instructions string `json:"instructions"`
	Src          string `json:"src"` // Built in, Custom, Imported
	// Tags say what a skill is for (Image, Video, Copy…), for search.
	Tags []string `json:"tags"`
	// TagsSet is true when the tags were chosen, not worked out.
	TagsSet bool `json:"tagsSet,omitempty"`
}

// Builtins ship with Studio and can't be edited.
var Builtins = []Skill{
	{ID: "b-carousel", Tags: []string{"Carousel", "Instagram", "Copy"}, TagsSet: true, Name: "Carousel writer", Desc: "Instagram carousels: hook, value slides, call to action", Src: "Built in",
		Instructions: "Write Instagram carousels of 6 to 10 slides. Slide 1 is a scroll-stopping hook of at most 8 words. Each middle slide makes one point in under 25 words. The last slide is a clear call to action (for Aftermorphe: Comment MORPHE or DM us). Plain language, no hashtags inside slides; list 5 to 8 hashtags separately."},
	{ID: "b-proposal", Tags: []string{"Deck", "Proposal", "Strategy"}, TagsSet: true, Name: "Proposal & deliverables", Desc: "What we provide, what we will provide, timeline, investment", Src: "Built in",
		Instructions: "Structure: the client’s goal; where they are today; our approach; deliverables per month (concrete and countable, e.g. 8 carousels, 2 UGC ads, 4 SEO articles); timeline in weeks; KPIs we will report on; investment in the client’s currency; next steps. Never promise specific results — say what will be measured."},
	{ID: "b-bizplan", Tags: []string{"Deck", "Strategy"}, TagsSet: true, Name: "Business plan deck", Desc: "Growth plan for a client business", Src: "Built in",
		Instructions: "Slides: cover; the business today; market and audience; 12-month goals; channel strategy (ads, SEO, website, content); 90-day plan; deliverables; budget split; KPIs and reporting; team and process; next steps. Keep each slide to one idea with 3 to 5 short points."},
	{ID: "b-report", Tags: []string{"Report", "Deck"}, TagsSet: true, Name: "Monthly client report", Desc: "Results, learnings and next month’s plan", Src: "Built in",
		Instructions: "Sections: headline result; KPIs vs last month; what worked; what didn’t; what we change next month; deliverables completed; next month’s plan. Use only numbers that are provided; write \"to fill\" where a number is missing."},
	{ID: "b-adcopy", Tags: []string{"Copy", "Ads"}, TagsSet: true, Name: "Ad copy variants", Desc: "Five angles of ad copy for testing", Src: "Built in",
		Instructions: "Write 5 variants, each with a hook, primary text (max 125 characters), headline (max 40 characters) and CTA. Vary the angle: pain, desire, proof, offer, curiosity. No claims that cannot be verified."},
	{ID: "b-image", Tags: []string{"Image", "Ads"}, TagsSet: true, Name: "Ad image prompts", Desc: "Briefs for campaign images made with generate_images", Src: "Built in",
		Instructions: "Before generating, agree the brief with the user and show it to them, because every run costs money. A brief covers: subject (the product, kept exactly as photographed), scene and background, lighting (direction, softness, time of day), camera (angle, lens feel, depth of field), composition (where the product sits, space left for a headline), mood and colour palette, and the format (4:5 for feed, 9:16 for stories and reels, 1:1 for grids). Pick a direction preset when one fits. Give each reference image one role: Composition, Lighting & style, or Mood & setting. Never ask the model to add text, prices or logos; those go on in design. Start with 2 drafts on flare at low or medium quality, let the user pick one, refine it with edit_image, and only then make the final with final: true on sunburst, after the user approves the cost. Check the result for changes to the product's shape, label or logo and say so if you see any."},
	{ID: "b-audit", Tags: []string{"Audit", "Instagram", "Ads"}, TagsSet: true, Name: "Instagram & Meta Ads audit", Desc: "Playbook for client audits: reels patterns, hooks, timing, ads efficiency", Src: "Built in",
		Instructions: "Lead with the one change that would move results most. Judge content on reach for discovery, saves and shares for value, and follows for conversion; likes alone mean little. Compare formats (reels, carousels, single images) by average reach and by saves and shares per post. For reels, look at the hook (the first line and what the first seconds promise), length against reach, average watch time and skip rate: a high skip rate means the opening isn't earning attention. Check posting rhythm (posts per week, gaps) and the best day and time slots, noting small samples. Look at captions: length, a clear call to action, and hashtag count. Name the top posts and what they share (topic, hook style, format) and the weakest and why. For ads: spend, cost per click, CTR, CPM, return on ad spend and cost per result; flag ads that spent with nothing to show, ads above frequency 3 (fatigue) and the campaigns that earn their budget. Recommendations: content pillars to keep, formats to double, hooks to test (write 3 example hooks in the brand's voice), a posting schedule, and for ads what to pause, scale and test. End with a 4-week plan the client can follow."},
	{ID: "b-voice", Tags: []string{"Brand", "Copy"}, TagsSet: true, Name: "Aftermorphe brand voice", Desc: "How Aftermorphe sounds", Src: "Built in",
		Instructions: "Confident, plain-spoken and warm. Short sentences. No hype words such as revolutionary or game-changing. Tagline: \"Your brand, after the morph.\""},
}

// Builtin returns the built-in skill with id.
func Builtin(id string) (Skill, bool) {
	for _, s := range Builtins {
		if s.ID == id {
			return s, true
		}
	}
	return Skill{}, false
}

// Limits for imported skills.
const (
	MaxName         = 80
	MaxDesc         = 300
	MaxInstructions = 20000
)

var frontMatter = regexp.MustCompile(`(?s)\A\s*---\s*\r?\n(.*?)\r?\n---\s*(?:\r?\n|\z)(.*)\z`)

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// Parse reads a SKILL.md: YAML front matter with name and description, then
// the instructions. fallback names the skill when the file doesn't.
// Scripts or other files a skill refers to are not run in Studio.
func Parse(text, fallback string) Skill {
	text = strings.TrimPrefix(text, "\ufeff")
	fm, body := "", text
	if m := frontMatter.FindStringSubmatch(text); m != nil {
		fm, body = m[1], m[2]
	}
	get := func(key string) string {
		for _, line := range strings.Split(fm, "\n") {
			k, v, ok := strings.Cut(line, ":")
			if ok && strings.TrimSpace(k) == key {
				v = strings.TrimSpace(v)
				if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
					v = v[1 : len(v)-1]
				}
				return v
			}
		}
		return ""
	}
	name := get("name")
	if name == "" {
		name = fallback
	}
	if name == "" {
		name = "Imported skill"
	}
	return Skill{Name: clip(name, MaxName), Desc: clip(get("description"), MaxDesc), Instructions: clip(body, MaxInstructions), Src: "Imported"}
}

// Zip limits, to keep a hostile or huge archive from exhausting memory.
const (
	MaxZipBytes   = 8 << 20   // the archive itself
	maxZipEntries = 500       // files listed in it
	maxFileBytes  = 256 << 10 // one SKILL.md, uncompressed
	maxTotalBytes = 4 << 20   // all markdown read from one archive
)

// File is a markdown file read from an import.
type File struct{ Name, Text string }

// FromZip returns the skills in a .zip: every SKILL.md in it (a skill folder,
// or a folder of skill folders). An archive with no SKILL.md but a single
// markdown file is read as that one skill. Other files are ignored.
func FromZip(data []byte) ([]File, error) {
	if len(data) > MaxZipBytes {
		return nil, fmt.Errorf("the zip is larger than %d MB", MaxZipBytes>>20)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("that isn't a readable .zip file")
	}
	if len(zr.File) > maxZipEntries {
		return nil, fmt.Errorf("the zip has more than %d files", maxZipEntries)
	}
	var skillsMD, otherMD []*zip.File
	for _, f := range zr.File {
		name := f.Name
		if f.FileInfo().IsDir() || strings.HasPrefix(name, "__MACOSX/") || strings.Contains(name, "/.") || strings.HasPrefix(path.Base(name), ".") {
			continue
		}
		switch {
		case strings.EqualFold(path.Base(name), "SKILL.md"):
			skillsMD = append(skillsMD, f)
		case strings.EqualFold(path.Ext(name), ".md"):
			otherMD = append(otherMD, f)
		}
	}
	pick := skillsMD
	if len(pick) == 0 && len(otherMD) == 1 {
		pick = otherMD
	}
	if len(pick) == 0 {
		return nil, errors.New("no SKILL.md found in the zip")
	}
	var out []File
	total := 0
	for _, f := range pick {
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("couldn't read %s in the zip", f.Name)
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxFileBytes+1))
		_ = rc.Close()
		if err != nil {
			return nil, fmt.Errorf("couldn't read %s in the zip", f.Name)
		}
		if len(b) > maxFileBytes {
			return nil, fmt.Errorf("%s is larger than %d KB", f.Name, maxFileBytes>>10)
		}
		if total += len(b); total > maxTotalBytes {
			return nil, errors.New("the zip holds too much text")
		}
		out = append(out, File{Name: f.Name, Text: string(b)})
	}
	return out, nil
}

// TagList is the tags Studio suggests, in the order the filter shows them.
var TagList = []string{"Image", "Video", "Copy", "Carousel", "Deck", "Proposal", "Report", "Audit", "Ads", "Instagram", "SEO", "Website", "Email", "Brand", "Strategy"}

// tagWords are the words that suggest a tag when a skill has none set.
var tagWords = []struct {
	tag   string
	words []string
}{
	{"Image", []string{"image", "photo", "photograph", "camera", "lens", "lighting", "visual", "render", "picture"}},
	{"Video", []string{"video", "reel", "reels", "motion", "animation", "ugc", "footage", "shot list", "storyboard"}},
	{"Copy", []string{"copy", "caption", "headline", "hook", "script", "write"}},
	{"Carousel", []string{"carousel", "slides"}},
	{"Deck", []string{"deck", "presentation", "pitch"}},
	{"Proposal", []string{"proposal", "deliverables", "quote"}},
	{"Report", []string{"report", "kpi", "results"}},
	{"Audit", []string{"audit"}},
	{"Ads", []string{"ad ", "ads", "advert", "campaign", "meta ads", "roas"}},
	{"Instagram", []string{"instagram", "insta", "reel"}},
	{"SEO", []string{"seo", "search engine", "keyword"}},
	{"Website", []string{"website", "landing page", "web page"}},
	{"Email", []string{"email", "newsletter"}},
	{"Brand", []string{"brand voice", "tone of voice", "brand identity", "brand guide"}},
	{"Strategy", []string{"strategy", "plan", "roadmap"}},
}

// ParseTags reads tags typed as "Image, Video" (or one per line), keeping
// the known spelling of a suggested tag.
func ParseTags(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == ';' || r == '#' }) {
		t = strings.TrimSpace(t)
		if t == "" || len([]rune(t)) > 30 {
			continue
		}
		for _, k := range TagList {
			if strings.EqualFold(k, t) {
				t = k
			}
		}
		if l := strings.ToLower(t); !seen[l] {
			seen[l] = true
			out = append(out, t)
		}
		if len(out) == 8 {
			break
		}
	}
	return out
}

// InferTags suggests tags from a skill's name, description and the start of
// its instructions, for skills saved without tags.
func InferTags(name, desc, instructions string) []string {
	head := []rune(instructions)
	if len(head) > 1500 {
		head = head[:1500]
	}
	strong := " " + strings.ToLower(name+" "+desc) + " "
	weak := " " + strings.ToLower(string(head)) + " "
	var out []string
	for _, tw := range tagWords {
		score := 0
		for _, w := range tw.words {
			score += 3 * strings.Count(strong, w)
			score += strings.Count(weak, w)
		}
		if score >= 3 {
			out = append(out, tw.tag)
		}
	}
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

// WithTags fills in a saved skill's tags: the ones typed, or suggested ones.
func WithTags(sk Skill, typed string) Skill {
	if t := ParseTags(typed); len(t) > 0 {
		sk.Tags, sk.TagsSet = t, true
	} else {
		sk.Tags = InferTags(sk.Name, sk.Desc, sk.Instructions)
	}
	if sk.Tags == nil {
		sk.Tags = []string{}
	}
	return sk
}
