// Package flows is Studio's workflow model: a graph of blocks (one trigger,
// then steps) that pass a list of items from block to block. This package
// holds the block catalogue, checks a graph, orders its steps, fills
// templates and works out when a scheduled workflow is due. The server runs
// the blocks.
package flows

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Item is one record moving through a workflow (a place, a lead, a report).
type Item = map[string]any

// Node is one block placed on the canvas.
type Node struct {
	ID   string         `json:"id"`
	Type string         `json:"type"`
	X    float64        `json:"x"`
	Y    float64        `json:"y"`
	Cfg  map[string]any `json:"cfg"`
}

// Edge connects one block's output to another's input.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Graph is a whole workflow.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Field is one setting of a block, as the editor shows it.
type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"` // text, textarea, number, select, bool, days, time
	Options  []string `json:"options,omitempty"`
	Default  any      `json:"default,omitempty"`
	Hint     string   `json:"hint,omitempty"`
	Required bool     `json:"required,omitempty"`
}

// Block describes one kind of block.
type Block struct {
	Type    string   `json:"type"`
	Group   string   `json:"group"`
	Name    string   `json:"name"`
	Blurb   string   `json:"blurb"`
	Icon    string   `json:"icon"`
	Color   string   `json:"color"`
	Trigger bool     `json:"trigger,omitempty"`
	Fields  []Field  `json:"fields"`
	Gives   []string `json:"gives,omitempty"` // item fields this block adds, for {{field}} hints
	Cost    string   `json:"cost,omitempty"`
}

// Days of the week as schedules store them.
var Days = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

// Limits keep one run small and cheap.
const (
	MaxNodes    = 30
	MaxItems    = 200
	MaxAI       = 40 // Gemini calls per run
	MaxLeads    = 60 // leads added per run
	MaxPlaces   = 60
	MaxEmailLen = 20000
)

// Blocks is the catalogue, in palette order.
var Blocks = []Block{
	{Type: "trigger.manual", Group: "Start", Name: "Run by hand", Icon: "hand", Color: "lav", Trigger: true,
		Blurb: "Runs when you press Run now."},
	{Type: "trigger.schedule", Group: "Start", Name: "On a schedule", Icon: "clock", Color: "butter", Trigger: true,
		Blurb: "Runs on the days and time you pick (India time).",
		Fields: []Field{{Key: "days", Label: "Days", Kind: "days", Default: []string{"Mon", "Tue", "Wed", "Thu", "Fri"}, Required: true},
			{Key: "time", Label: "Time", Kind: "time", Default: "08:00", Required: true}}},
	{Type: "trigger.lead", Group: "Start", Name: "New lead", Icon: "funnel", Color: "sky", Trigger: true,
		Blurb: "Runs when a lead arrives from the website, Studio or Claude. Passes the lead on.",
		Gives: []string{"name", "company", "email", "phone", "instagram", "website", "city", "service", "budget", "source", "notes", "leadId"}},

	{Type: "maps.search", Group: "Find", Name: "Find local businesses", Icon: "pin", Color: "sage",
		Blurb: "Searches Google Maps, e.g. “gyms in Ahmedabad”. Needs a Google Maps key in Connections.",
		Cost:  "Google Maps Text Search (Enterprise, because of phone and website): billed per request by Google; there is a free monthly allowance",
		Fields: []Field{{Key: "query", Label: "Search", Kind: "text", Default: "gyms in Ahmedabad", Required: true, Hint: "What and where, like you'd type in Google Maps"},
			{Key: "max", Label: "Most results", Kind: "number", Default: 20, Hint: "Up to 60"},
			{Key: "noWebsite", Label: "Only businesses without a website", Kind: "bool", Default: true},
			{Key: "minRating", Label: "Lowest rating", Kind: "number", Default: 0, Hint: "0 for any"},
			{Key: "minReviews", Label: "Fewest reviews", Kind: "number", Default: 0}},
		Gives: []string{"name", "address", "phone", "website", "rating", "reviews", "maps"}},

	{Type: "filter", Group: "Shape", Name: "Keep only", Icon: "filter", Color: "lav",
		Blurb: "Keeps the items that match, drops the rest.",
		Fields: []Field{{Key: "field", Label: "Field", Kind: "text", Default: "rating", Required: true},
			{Key: "op", Label: "Rule", Kind: "select", Options: []string{"is empty", "is not empty", "contains", "does not contain", "equals", "at least", "at most"}, Default: "at least"},
			{Key: "value", Label: "Value", Kind: "text", Default: "4"}}},
	{Type: "dedupe", Group: "Shape", Name: "Skip existing leads", Icon: "copy", Color: "lav",
		Blurb: "Drops items already in Leads (same phone, email or business name)."},
	{Type: "limit", Group: "Shape", Name: "Take the first", Icon: "list", Color: "lav",
		Blurb:  "Keeps only the first few items.",
		Fields: []Field{{Key: "n", Label: "How many", Kind: "number", Default: 10, Required: true}}},

	{Type: "ai.write", Group: "AI", Name: "Write with Gemini", Icon: "sparkle", Color: "pink",
		Blurb: "Writes text for each item, like an outreach message. Use {{field}} to put in an item's details. Free tier.",
		Fields: []Field{{Key: "prompt", Label: "Instructions", Kind: "textarea", Required: true,
			Default: "Write a short, friendly WhatsApp message (under 60 words) to {{name}}, a business in {{address}} rated {{rating}} from {{reviews}} Google reviews. They don't have a website. Offer Aftermorphe's help building one that brings in customers, and ask if they'd like a quick chat. No hashtags."},
			{Key: "field", Label: "Save the text as", Kind: "text", Default: "message", Required: true}},
		Gives: []string{"message"}},

	{Type: "lead.add", Group: "Act", Name: "Add to Leads", Icon: "plus", Color: "sky",
		Blurb: "Adds each item to the Leads pipeline (skips ones already there).",
		Fields: []Field{{Key: "notes", Label: "Notes", Kind: "textarea", Default: "{{message}}\n\nGoogle Maps: {{maps}}"},
			{Key: "service", Label: "Service", Kind: "text", Default: "Website"},
			{Key: "temp", Label: "Temperature", Kind: "select", Options: []string{"Cold", "Warm", "Hot"}, Default: "Cold"}},
		Gives: []string{"leadId"}},
	{Type: "task.add", Group: "Act", Name: "Create a task", Icon: "check", Color: "sky",
		Blurb: "Adds a task to Studio's Tasks for each item.",
		Fields: []Field{{Key: "title", Label: "Task", Kind: "text", Default: "Reply to {{name}}", Required: true},
			{Key: "due", Label: "Due in (days)", Kind: "number", Default: 0},
			{Key: "priority", Label: "Priority", Kind: "select", Options: []string{"Normal", "High", "Low"}, Default: "High"},
			{Key: "notes", Label: "Notes", Kind: "textarea", Default: "{{message}}"}}},

	{Type: "report", Group: "Report", Name: "Instagram & ads report", Icon: "chart", Color: "peach",
		Blurb:  "Pulls @aftermorphe's Instagram numbers and the ad account's spend and results.",
		Fields: []Field{{Key: "days", Label: "Period", Kind: "select", Options: []string{"7", "14", "30"}, Default: "7"}},
		Gives:  []string{"subject", "report"}},

	{Type: "email.me", Group: "Notify", Name: "Email me", Icon: "mail", Color: "peach",
		Blurb: "Emails you (Studio's admin address) a summary. Never emails anyone else.",
		Fields: []Field{{Key: "subject", Label: "Subject", Kind: "text", Default: "{{count}} new prospects from Studio", Required: true},
			{Key: "intro", Label: "Opening line", Kind: "textarea", Default: "Here's what the workflow found:"},
			{Key: "each", Label: "For each item", Kind: "textarea", Default: "{{name}} · {{phone}}\n{{message}}"}}},
}

// Find returns a block by type.
func Find(t string) (Block, bool) {
	for _, b := range Blocks {
		if b.Type == t {
			return b, true
		}
	}
	return Block{}, false
}

// Trigger returns the graph's trigger block.
func (g Graph) Trigger() (Node, bool) {
	for _, n := range g.Nodes {
		if b, ok := Find(n.Type); ok && b.Trigger {
			return n, true
		}
	}
	return Node{}, false
}

// Check reports what's wrong with a graph, or nil when it can run.
func (g Graph) Check() error {
	if len(g.Nodes) == 0 {
		return errors.New("add a start block and at least one step")
	}
	if len(g.Nodes) > MaxNodes {
		return fmt.Errorf("a workflow can have at most %d blocks", MaxNodes)
	}
	ids := map[string]bool{}
	triggers := 0
	for _, n := range g.Nodes {
		b, ok := Find(n.Type)
		if !ok {
			return fmt.Errorf("unknown block %q", n.Type)
		}
		if n.ID == "" || ids[n.ID] {
			return errors.New("every block needs its own id")
		}
		ids[n.ID] = true
		if b.Trigger {
			triggers++
		}
		for _, f := range b.Fields {
			if f.Required && isBlank(n.Cfg[f.Key]) && f.Default == nil {
				return fmt.Errorf("%s: fill in %s", b.Name, f.Label)
			}
		}
	}
	if triggers != 1 {
		return errors.New("a workflow needs exactly one start block")
	}
	for _, e := range g.Edges {
		if !ids[e.From] || !ids[e.To] || e.From == e.To {
			return errors.New("a connection points to a missing block")
		}
		if b, _ := Find(g.node(e.To).Type); b.Trigger {
			return errors.New("nothing can connect into a start block")
		}
	}
	order, err := g.Order()
	if err != nil {
		return err
	}
	if len(order) != len(g.Nodes) {
		return errors.New("some blocks aren't connected to the start block")
	}
	if len(order) < 2 {
		return errors.New("connect at least one step after the start block")
	}
	return nil
}

func isBlank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	}
	return false
}

func (g Graph) node(id string) Node {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	return Node{}
}

// Inputs are the blocks feeding into id.
func (g Graph) Inputs(id string) []string {
	var in []string
	for _, e := range g.Edges {
		if e.To == id {
			in = append(in, e.From)
		}
	}
	return in
}

// Order gives the blocks reachable from the trigger in run order (every
// block after all the blocks feeding it). It fails on a loop.
func (g Graph) Order() ([]Node, error) {
	t, ok := g.Trigger()
	if !ok {
		return nil, errors.New("add a start block")
	}
	reach := map[string]bool{t.ID: true}
	for changed := true; changed; {
		changed = false
		for _, e := range g.Edges {
			if reach[e.From] && !reach[e.To] {
				reach[e.To], changed = true, true
			}
		}
	}
	indeg := map[string]int{}
	for _, e := range g.Edges {
		if reach[e.From] && reach[e.To] {
			indeg[e.To]++
		}
	}
	queue := []string{t.ID}
	var out []Node
	seen := map[string]bool{}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, g.node(id))
		var next []string
		for _, e := range g.Edges {
			if e.From == id && reach[e.To] {
				indeg[e.To]--
				if indeg[e.To] == 0 {
					next = append(next, e.To)
				}
			}
		}
		sort.Strings(next)
		queue = append(queue, next...)
	}
	n := 0
	for id := range reach {
		_ = id
		n++
	}
	if len(out) != n {
		return nil, errors.New("the workflow has a loop")
	}
	return out, nil
}

// Cfg reads a setting, falling back to the block's default.
func Cfg(n Node, key string) any {
	if v, ok := n.Cfg[key]; ok && !isBlank(v) {
		return v
	}
	if b, ok := Find(n.Type); ok {
		for _, f := range b.Fields {
			if f.Key == key {
				return f.Default
			}
		}
	}
	return nil
}

// Str reads a setting as text.
func Str(n Node, key string) string {
	switch v := Cfg(n, key).(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.4f", v), "0"), ".")
	default:
		return fmt.Sprint(v)
	}
}

// Num reads a setting as a number.
func Num(n Node, key string) float64 {
	switch v := Cfg(n, key).(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case string:
		var f float64
		_, _ = fmt.Sscan(strings.TrimSpace(v), &f)
		return f
	}
	return 0
}

// Bool reads a setting as a yes/no.
func Bool(n Node, key string) bool {
	switch v := Cfg(n, key).(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "yes"
	}
	return false
}

var tmplRe = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.]+)\s*\}\}`)

// Fill puts an item's fields into a template: {{name}}, {{phone}}, …
// Unknown fields become empty. extra adds values such as {{count}}.
func Fill(tmpl string, it Item, extra map[string]any) string {
	return tmplRe.ReplaceAllStringFunc(tmpl, func(m string) string {
		k := tmplRe.FindStringSubmatch(m)[1]
		v, ok := it[k]
		if !ok {
			v = extra[k]
		}
		return ValueText(v)
	})
}

// ValueText shows a field value as text.
func ValueText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprint(int64(x))
		}
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", x), "0"), ".")
	case int:
		return fmt.Sprint(x)
	case []string:
		return strings.Join(x, ", ")
	default:
		return fmt.Sprint(x)
	}
}

// Keep applies a "Keep only" rule to an item.
func Keep(it Item, field, op, value string) bool {
	v := ValueText(it[field])
	num := func(s string) (float64, bool) {
		var f float64
		_, err := fmt.Sscan(strings.TrimSpace(s), &f)
		return f, err == nil
	}
	switch op {
	case "is empty":
		return strings.TrimSpace(v) == ""
	case "is not empty":
		return strings.TrimSpace(v) != ""
	case "contains":
		return strings.Contains(strings.ToLower(v), strings.ToLower(value))
	case "does not contain":
		return !strings.Contains(strings.ToLower(v), strings.ToLower(value))
	case "equals":
		return strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(value))
	case "at least", "at most":
		a, ok1 := num(v)
		b, ok2 := num(value)
		if !ok1 || !ok2 {
			return false
		}
		if op == "at least" {
			return a >= b
		}
		return a <= b
	}
	return true
}

// Slot is the scheduled time a run belongs to, like "2026-12-16 08:00".
// Due returns the most recent slot at or before now (within the last 6
// hours, so a long outage doesn't fire old runs) when it hasn't run yet.
func Due(n Node, last string, now time.Time, loc *time.Location) (slot string, due bool) {
	if n.Type != "trigger.schedule" {
		return "", false
	}
	days := map[string]bool{}
	switch v := Cfg(n, "days").(type) {
	case []any:
		for _, d := range v {
			days[fmt.Sprint(d)] = true
		}
	case []string:
		for _, d := range v {
			days[d] = true
		}
	}
	var hh, mm int
	if _, err := fmt.Sscanf(Str(n, "time"), "%d:%d", &hh, &mm); err != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return "", false
	}
	now = now.In(loc)
	for back := 0; back <= 1; back++ {
		d := now.AddDate(0, 0, -back)
		at := time.Date(d.Year(), d.Month(), d.Day(), hh, mm, 0, 0, loc)
		if at.After(now) || now.Sub(at) > 6*time.Hour {
			continue
		}
		if !days[Days[(int(at.Weekday())+6)%7]] {
			continue
		}
		slot = at.Format("2006-01-02 15:04")
		return slot, slot != last
	}
	return "", false
}
