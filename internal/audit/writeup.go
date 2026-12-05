package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Point is one finding.
type Point struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// Rec is one recommendation.
type Rec struct {
	Priority string `json:"priority"` // High, Medium, Low
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Impact   string `json:"impact"` // what should improve, and how it will be measured
}

// Week is one week of the 30-day plan.
type Week struct {
	Label string   `json:"label"`
	Items []string `json:"items"`
}

// Writeup is the written analysis of a Report.
type Writeup struct {
	Headline        string    `json:"headline"`
	Summary         string    `json:"summary"`
	Working         []Point   `json:"working"`
	NotWorking      []Point   `json:"notWorking"`
	Reels           []Point   `json:"reels"`
	Content         []Point   `json:"content"` // hooks, captions, timing
	Ads             []Point   `json:"ads"`
	Recommendations []Rec     `json:"recommendations"`
	Plan            []Week    `json:"plan"`
	Model           string    `json:"model,omitempty"`
	Skill           string    `json:"skill,omitempty"`
	Made            time.Time `json:"made"`
}

// Writer sends a system prompt and a user prompt to a language model and
// returns its text reply.
type Writer func(ctx context.Context, system, prompt string) (string, error)

const frame = `You are the senior strategist at Aftermorphe, a growth agency, writing an audit of a client's Instagram account and Meta ads for the client to read.

Rules:
- Use only the numbers in the data. Never invent a metric, benchmark, follower count or result. If something isn't in the data, say it wasn't available.
- Every finding names the number behind it (for example "Reels reach 2.4x more accounts than carousels: 3,120 vs 1,290 on average").
- Treat small samples carefully: if a group has fewer than 3 posts, call it a signal, not a pattern.
- Write for a business owner: plain words, short sentences, no jargon without a short explanation.
- Recommendations are specific and doable in the next 30 days, each with what should improve and how it will be measured. Never promise results.
- Engagement rate means (likes + comments + saves + shares) / reach.
- Reply with one JSON object only, no other text, in this shape:
{"headline": "one sentence", "summary": "3-5 sentences",
 "working": [{"title": "...", "detail": "..."}], "notWorking": [...], "reels": [...], "content": [...], "ads": [...],
 "recommendations": [{"priority": "High|Medium|Low", "title": "...", "detail": "...", "impact": "..."}],
 "plan": [{"label": "Week 1", "items": ["..."]}]}
Give 3-5 items in working and notWorking, 2-4 in reels and content, 0-4 in ads (empty when there is no ad data), 5-8 recommendations and a 4-week plan.`

// Prompts builds the system and user prompts for a report. skill is the
// agency's audit skill, added to the instructions.
func Prompts(r Report, client, skill string) (string, string) {
	sys := frame
	if s := strings.TrimSpace(skill); s != "" {
		sys += "\n\nThe agency's audit playbook (follow it where it doesn't conflict with the rules above):\n" + s
	}
	slim := r
	slim.Account.Picture = ""
	for i := range slim.Top {
		slim.Top[i].Thumb = ""
	}
	for i := range slim.Bottom {
		slim.Bottom[i].Thumb = ""
	}
	b, _ := json.MarshalIndent(slim, "", " ")
	who := client
	if who == "" {
		who = "@" + r.Account.Username
	}
	return sys, fmt.Sprintf("Client: %s\nInstagram: @%s\nTime zone for days and hours: India (IST)\n\nAudit data (worked out by Studio):\n%s", who, r.Account.Username, b)
}

// ParseWriteup reads the model's reply.
func ParseWriteup(text string) (Writeup, error) {
	t := strings.TrimSpace(text)
	t = strings.TrimPrefix(t, "```json")
	t = strings.TrimPrefix(t, "```")
	t = strings.TrimSuffix(strings.TrimSpace(t), "```")
	if i, j := strings.Index(t, "{"), strings.LastIndex(t, "}"); i >= 0 && j > i {
		t = t[i : j+1]
	}
	var w Writeup
	if err := json.Unmarshal([]byte(t), &w); err != nil {
		return w, errors.New("the AI's reply wasn't valid JSON; try again")
	}
	if strings.TrimSpace(w.Headline) == "" && len(w.Recommendations) == 0 {
		return w, errors.New("the AI's reply was empty; try again")
	}
	w.Made = time.Now()
	return w, nil
}

// Write produces the written analysis with the given model.
func Write(ctx context.Context, wr Writer, r Report, client, skill string) (Writeup, error) {
	sys, prompt := Prompts(r, client, skill)
	text, err := wr(ctx, sys, prompt)
	if err != nil {
		return Writeup{}, err
	}
	return ParseWriteup(text)
}

// Markdown renders a writeup as Markdown (for Notion and for Claude).
func (w Writeup) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s\n", w.Headline, w.Summary)
	sec := func(h string, ps []Point) {
		if len(ps) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n## %s\n", h)
		for _, p := range ps {
			fmt.Fprintf(&b, "- **%s** %s\n", p.Title, p.Detail)
		}
	}
	sec("What's working", w.Working)
	sec("What isn't", w.NotWorking)
	sec("Reels", w.Reels)
	sec("Hooks, captions and timing", w.Content)
	sec("Ads", w.Ads)
	if len(w.Recommendations) > 0 {
		b.WriteString("\n## Recommendations\n")
		for _, r := range w.Recommendations {
			fmt.Fprintf(&b, "- [%s] **%s** %s _Impact: %s_\n", r.Priority, r.Title, r.Detail, r.Impact)
		}
	}
	if len(w.Plan) > 0 {
		b.WriteString("\n## 30-day plan\n")
		for _, wk := range w.Plan {
			fmt.Fprintf(&b, "- **%s:** %s\n", wk.Label, strings.Join(wk.Items, "; "))
		}
	}
	return b.String()
}
