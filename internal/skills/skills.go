// Package skills holds the instructions Claude follows for repeat work:
// the built-in skills, and parsing of SKILL.md files the admin imports.
package skills

import (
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
}

// Builtins ship with Studio and can't be edited.
var Builtins = []Skill{
	{ID: "b-carousel", Name: "Carousel writer", Desc: "Instagram carousels: hook, value slides, call to action", Src: "Built in",
		Instructions: "Write Instagram carousels of 6 to 10 slides. Slide 1 is a scroll-stopping hook of at most 8 words. Each middle slide makes one point in under 25 words. The last slide is a clear call to action (for Aftermorphe: Comment MORPHE or DM us). Plain language, no hashtags inside slides; list 5 to 8 hashtags separately."},
	{ID: "b-proposal", Name: "Proposal & deliverables", Desc: "What we provide, what we will provide, timeline, investment", Src: "Built in",
		Instructions: "Structure: the client’s goal; where they are today; our approach; deliverables per month (concrete and countable, e.g. 8 carousels, 2 UGC ads, 4 SEO articles); timeline in weeks; KPIs we will report on; investment in the client’s currency; next steps. Never promise specific results — say what will be measured."},
	{ID: "b-bizplan", Name: "Business plan deck", Desc: "Growth plan for a client business", Src: "Built in",
		Instructions: "Slides: cover; the business today; market and audience; 12-month goals; channel strategy (ads, SEO, website, content); 90-day plan; deliverables; budget split; KPIs and reporting; team and process; next steps. Keep each slide to one idea with 3 to 5 short points."},
	{ID: "b-report", Name: "Monthly client report", Desc: "Results, learnings and next month’s plan", Src: "Built in",
		Instructions: "Sections: headline result; KPIs vs last month; what worked; what didn’t; what we change next month; deliverables completed; next month’s plan. Use only numbers that are provided; write \"to fill\" where a number is missing."},
	{ID: "b-adcopy", Name: "Ad copy variants", Desc: "Five angles of ad copy for testing", Src: "Built in",
		Instructions: "Write 5 variants, each with a hook, primary text (max 125 characters), headline (max 40 characters) and CTA. Vary the angle: pain, desire, proof, offer, curiosity. No claims that cannot be verified."},
	{ID: "b-image", Name: "Ad image prompts", Desc: "Briefs for campaign images made with generate_images", Src: "Built in",
		Instructions: "Before generating, agree the brief with the user and show it to them, because every run costs money. A brief covers: subject (the product, kept exactly as photographed), scene and background, lighting (direction, softness, time of day), camera (angle, lens feel, depth of field), composition (where the product sits, space left for a headline), mood and colour palette, and the format (4:5 for feed, 9:16 for stories and reels, 1:1 for grids). Pick a direction preset when one fits. Give each reference image one role: Composition, Lighting & style, or Mood & setting. Never ask the model to add text, prices or logos; those go on in design. Start with 2 drafts on flare at low or medium quality, let the user pick one, refine it with edit_image, and only then make the final with final: true on sunburst, after the user approves the cost. Check the result for changes to the product's shape, label or logo and say so if you see any."},
	{ID: "b-voice", Name: "Aftermorphe brand voice", Desc: "How Aftermorphe sounds", Src: "Built in",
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
