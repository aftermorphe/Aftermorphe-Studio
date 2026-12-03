package notion

import (
	"encoding/json"
	"strings"
	"time"
)

// Builders turn Go values into Notion property values for create/update.

// Title builds a title property.
func Title(s string) any { return map[string]any{"title": richText(s)} }

// Text builds a rich_text property, split into Notion's 2000-character chunks.
func Text(s string) any { return map[string]any{"rich_text": richText(s)} }

func richText(s string) []any {
	out := []any{}
	r := []rune(s)
	for len(r) > 0 {
		n := len(r)
		if n > 2000 {
			n = 2000
		}
		out = append(out, map[string]any{"type": "text", "text": map[string]string{"content": string(r[:n])}})
		r = r[n:]
		if len(out) >= 50 { // Notion caps rich_text arrays at 100 items; 50×2000 chars is plenty
			break
		}
	}
	return out
}

// Number builds a number property; nil clears it.
func Number(v *float64) any {
	if v == nil {
		return map[string]any{"number": nil}
	}
	return map[string]any{"number": *v}
}

// Select builds a select property; empty clears it.
func Select(s string) any {
	if s == "" {
		return map[string]any{"select": nil}
	}
	return map[string]any{"select": map[string]string{"name": cleanOption(s)}}
}

// MultiSelect builds a multi_select property.
func MultiSelect(vals []string) any {
	opts := []any{}
	seen := map[string]bool{}
	for _, v := range vals {
		v = cleanOption(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		opts = append(opts, map[string]string{"name": v})
	}
	return map[string]any{"multi_select": opts}
}

// Notion select options may not contain commas.
func cleanOption(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", " "))
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100])
	}
	return s
}

// Email builds an email property; empty clears it.
func Email(s string) any {
	if s == "" {
		return map[string]any{"email": nil}
	}
	return map[string]any{"email": s}
}

// Phone builds a phone_number property; empty clears it.
func Phone(s string) any {
	if s == "" {
		return map[string]any{"phone_number": nil}
	}
	return map[string]any{"phone_number": s}
}

// URL builds a url property; empty clears it.
func URL(s string) any {
	if s == "" {
		return map[string]any{"url": nil}
	}
	return map[string]any{"url": s}
}

// Checkbox builds a checkbox property.
func Checkbox(b bool) any { return map[string]any{"checkbox": b} }

// Date builds a date-only property from "YYYY-MM-DD"; empty clears it.
func Date(ymd string) any {
	if ymd == "" {
		return map[string]any{"date": nil}
	}
	return map[string]any{"date": map[string]string{"start": ymd}}
}

// DateTime builds a date property with a time; zero clears it.
func DateTime(t time.Time) any {
	if t.IsZero() {
		return map[string]any{"date": nil}
	}
	return map[string]any{"date": map[string]string{"start": t.UTC().Format(time.RFC3339)}}
}

// Relation builds a relation property to the given page IDs.
func Relation(ids ...string) any {
	rel := []any{}
	for _, id := range ids {
		if id != "" {
			rel = append(rel, map[string]string{"id": id})
		}
	}
	return map[string]any{"relation": rel}
}

// Readers pull Go values out of raw property JSON from a Page.

type rawProp struct {
	Type        string                  `json:"type"`
	Title       []rt                    `json:"title"`
	RichText    []rt                    `json:"rich_text"`
	Number      *float64                `json:"number"`
	Select      *struct{ Name string }  `json:"select"`
	MultiSelect []struct{ Name string } `json:"multi_select"`
	Email       *string                 `json:"email"`
	Phone       *string                 `json:"phone_number"`
	URL         *string                 `json:"url"`
	Checkbox    bool                    `json:"checkbox"`
	Date        *struct{ Start string } `json:"date"`
	Relation    []struct{ ID string }   `json:"relation"`
	CreatedTime string                  `json:"created_time"`
}

type rt struct {
	PlainText string `json:"plain_text"`
	Text      struct {
		Content string `json:"content"`
	} `json:"text"`
}

func (p rawProp) text(list []rt) string {
	var b strings.Builder
	for _, t := range list {
		if t.PlainText != "" {
			b.WriteString(t.PlainText)
		} else {
			b.WriteString(t.Text.Content)
		}
	}
	return b.String()
}

// Props wraps a page's properties for convenient typed reads.
type Props map[string]json.RawMessage

func (ps Props) get(name string) rawProp {
	var p rawProp
	if raw, ok := ps[name]; ok {
		_ = json.Unmarshal(raw, &p)
	}
	return p
}

// String reads title, rich_text, select, email, phone or url as a string.
func (ps Props) String(name string) string {
	p := ps.get(name)
	switch {
	case len(p.Title) > 0:
		return p.text(p.Title)
	case len(p.RichText) > 0:
		return p.text(p.RichText)
	case p.Select != nil:
		return p.Select.Name
	case p.Email != nil:
		return *p.Email
	case p.Phone != nil:
		return *p.Phone
	case p.URL != nil:
		return *p.URL
	}
	return ""
}

// Number reads a number property (nil when empty).
func (ps Props) Number(name string) *float64 { return ps.get(name).Number }

// Strings reads a multi_select property.
func (ps Props) Strings(name string) []string {
	out := []string{}
	for _, o := range ps.get(name).MultiSelect {
		out = append(out, o.Name)
	}
	return out
}

// Bool reads a checkbox property.
func (ps Props) Bool(name string) bool { return ps.get(name).Checkbox }

// Date reads the start of a date property as Notion returned it.
func (ps Props) Date(name string) string {
	if d := ps.get(name).Date; d != nil {
		return d.Start
	}
	return ""
}

// Relations reads the page IDs of a relation property.
func (ps Props) Relations(name string) []string {
	out := []string{}
	for _, r := range ps.get(name).Relation {
		out = append(out, r.ID)
	}
	return out
}
