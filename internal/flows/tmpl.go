package flows

import (
	"encoding/json"
	"fmt"
	"math"
	"net/mail"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Templates put item fields into text: {{name}}, {{response.data.0.id}},
// with filters after a bar: {{name | title}}, {{email | default: none}},
// {{siteText | truncate: 400}}. Unknown fields become empty.

var tmplRe = regexp.MustCompile(`\{\{\s*([^{}|]+?)\s*((?:\|[^{}|]*)*)\}\}`)

// Get reads a field, or a path into nested values ("response.items.0.name").
func Get(it Item, path string) any {
	path = strings.TrimSpace(path)
	if v, ok := it[path]; ok {
		return v
	}
	var cur any = it
	for _, p := range strings.Split(path, ".") {
		switch c := cur.(type) {
		case map[string]any:
			v, ok := c[p]
			if !ok {
				return nil
			}
			cur = v
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i < 0 || i >= len(c) {
				return nil
			}
			cur = c[i]
		case []string:
			i, err := strconv.Atoi(p)
			if err != nil || i < 0 || i >= len(c) {
				return nil
			}
			cur = c[i]
		default:
			return nil
		}
	}
	return cur
}

// Fill puts an item's fields into a template. extra adds values such as
// {{count}}; it's looked up when the item lacks the field.
func Fill(tmpl string, it Item, extra map[string]any) string {
	if !strings.Contains(tmpl, "{{") {
		return tmpl
	}
	return tmplRe.ReplaceAllStringFunc(tmpl, func(m string) string {
		sm := tmplRe.FindStringSubmatch(m)
		v := Get(it, sm[1])
		if v == nil && extra != nil {
			v = Get(extra, sm[1])
		}
		if v == nil {
			switch sm[1] {
			case "now":
				v = time.Now().In(ist).Format("2006-01-02 15:04")
			case "today":
				v = time.Now().In(ist).Format("2006-01-02")
			}
		}
		for _, f := range strings.Split(sm[2], "|")[1:] {
			v = applyFilter(v, strings.TrimSpace(f), it, extra)
		}
		return ValueText(v)
	})
}

var ist = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Kolkata"); err == nil {
		return l
	}
	return time.FixedZone("IST", 5*3600+1800)
}()

// Filters lists the template filters, for the editor's help.
var Filters = []string{"days_since", "upper", "lower", "title", "trim", "first", "last", "default: text", "truncate: 200", "domain", "replace: old => new",
	"before: text", "after: text", "after_last: text", "join: , ", "count", "number", "round", "plus: 1", "times: 2", "url", "slug", "json", "email_name"}

func applyFilter(v any, f string, it Item, extra map[string]any) any {
	name, arg, _ := strings.Cut(f, ":")
	name = strings.ToLower(strings.TrimSpace(name))
	if strings.HasPrefix(arg, " ") {
		arg = arg[1:]
	}
	s := ValueText(v)
	switch name {
	case "upper":
		return strings.ToUpper(s)
	case "lower":
		return strings.ToLower(s)
	case "title":
		return titleCase(s)
	case "trim":
		return strings.TrimSpace(s)
	case "first", "last":
		if l := listOf(v); len(l) > 1 || (len(l) == 1 && isList(v)) {
			if name == "first" {
				return l[0]
			}
			return l[len(l)-1]
		}
		w := strings.Fields(s)
		if len(w) == 0 {
			return ""
		}
		if name == "first" {
			return w[0]
		}
		return w[len(w)-1]
	case "default":
		if strings.TrimSpace(s) == "" {
			if d := Get(it, arg); d != nil && ValueText(d) != "" { // a field name falls back to that field
				return d
			}
			if extra != nil {
				if d := Get(extra, arg); d != nil && ValueText(d) != "" {
					return d
				}
			}
			return arg
		}
		return v
	case "truncate":
		n, _ := strconv.Atoi(strings.TrimSpace(arg))
		if n <= 0 {
			n = 200
		}
		if r := []rune(s); len(r) > n {
			return strings.TrimSpace(string(r[:n])) + "…"
		}
		return s
	case "domain":
		return DomainOf(s)
	case "replace":
		old, nw, _ := strings.Cut(arg, "=>")
		old, nw = strings.TrimSpace(old), strings.TrimSpace(nw)
		if old == "" {
			return s
		}
		return strings.ReplaceAll(s, old, nw)
	case "before":
		if b, _, ok := strings.Cut(s, arg); ok && arg != "" {
			return b
		}
		return s
	case "after":
		if _, a, ok := strings.Cut(s, arg); ok && arg != "" {
			return a
		}
		return ""
	case "after_last":
		if i := strings.LastIndex(s, arg); i >= 0 && arg != "" {
			return strings.TrimSpace(s[i+len(arg):])
		}
		return s
	case "join":
		switch arg {
		case "":
			arg = ", "
		case ",", ";", "|", "·", "-": // the space after was trimmed
			arg += " "
		}
		return strings.Join(listOf(v), arg)
	case "count":
		if isList(v) {
			return float64(len(listOf(v)))
		}
		return float64(len([]rune(s)))
	case "number":
		f, _ := toNum(s)
		return f
	case "round":
		f, _ := toNum(s)
		return math.Round(f)
	case "plus", "times":
		a, _ := toNum(s)
		b, _ := toNum(arg)
		if name == "plus" {
			return a + b
		}
		return a * b
	case "url":
		return url.QueryEscape(s)
	case "slug":
		var b strings.Builder
		dash := false
		for _, r := range strings.ToLower(s) {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				b.WriteRune(r)
				dash = false
			} else if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
		return strings.Trim(b.String(), "-")
	case "json":
		j, _ := json.Marshal(v)
		return string(j)
	case "days_since": // a date → whole days ago
		if t, ok := parseDate(s); ok {
			return math.Floor(time.Since(t).Hours() / 24)
		}
		return ""
	case "email_name": // "priya.shah@x.com" → "Priya"
		local, _, _ := strings.Cut(s, "@")
		parts := strings.FieldsFunc(local, func(r rune) bool { return r == '.' || r == '_' || r == '-' || r == '+' || unicode.IsDigit(r) })
		if len(parts) == 0 {
			return ""
		}
		return titleCase(parts[0])
	}
	return v
}

func titleCase(s string) string {
	w := strings.Fields(strings.ToLower(s))
	for i, x := range w {
		r := []rune(x)
		r[0] = unicode.ToUpper(r[0])
		w[i] = string(r)
	}
	return strings.Join(w, " ")
}

func isList(v any) bool {
	switch v.(type) {
	case []any, []string:
		return true
	}
	return false
}

func listOf(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			out = append(out, ValueText(e))
		}
		return out
	case nil:
		return nil
	case string:
		if strings.TrimSpace(x) == "" {
			return nil
		}
		var out []string
		for _, p := range strings.FieldsFunc(x, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return []string{ValueText(v)}
}

// List reads a field as a list of strings (a list, or text split on commas).
func List(v any) []string { return listOf(v) }

// DomainOf gives the domain of a link or email address.
func DomainOf(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.LastIndex(s, "@"); i >= 0 && !strings.Contains(s, "/") {
		return s[i+1:]
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

func toNum(s string) (float64, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, ",", ""), "₹", ""))
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

// ValueText shows a field value as text.
func ValueText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "yes"
		}
		return "no"
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(x, 'f', 2, 64), "0"), ".")
	case int:
		return strconv.Itoa(x)
	case []string:
		return strings.Join(x, ", ")
	case []any:
		return strings.Join(listOf(x), ", ")
	case map[string]any:
		j, _ := json.Marshal(x)
		return string(j)
	default:
		return fmt.Sprint(x)
	}
}

// ---- rules ----

// Rule is one condition: field, op, value (value can use templates).
type Rule struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

// Rules reads a block's "rules" setting: one "field | op | value" per line,
// and optionally a line "match: any" (default all). Older blocks with
// field/op/value settings still work.
func Rules(n Node) (rs []Rule, any bool) {
	if _, has := n.Cfg["rules"]; !has && n.Type == "filter" && !isBlank(n.Cfg["field"]) { // saved before rules existed
		return []Rule{{Str(n, "field"), Str(n, "op"), Str(n, "value")}}, false
	}
	for _, l := range strings.Split(Str(n, "rules"), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if k, v, ok := strings.Cut(l, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "match") && !strings.Contains(l, "|") {
			any = strings.EqualFold(strings.TrimSpace(v), "any")
			continue
		}
		p := strings.SplitN(l, "|", 3)
		for len(p) < 3 {
			p = append(p, "")
		}
		rs = append(rs, Rule{strings.TrimSpace(p[0]), strings.TrimSpace(p[1]), strings.TrimSpace(p[2])})
	}
	return rs, any
}

// Match checks an item against rules (all must hold, or any when any).
func Match(it Item, rs []Rule, any bool) bool {
	if len(rs) == 0 {
		return true
	}
	for _, r := range rs {
		ok := Keep(it, r.Field, r.Op, Fill(r.Value, it, nil))
		if any && ok {
			return true
		}
		if !any && !ok {
			return false
		}
	}
	return !any
}

// Keep applies one rule to an item.
func Keep(it Item, field, op, value string) bool {
	raw := Get(it, field)
	v := ValueText(raw)
	switch strings.ToLower(strings.TrimSpace(op)) {
	case "is empty":
		return strings.TrimSpace(v) == ""
	case "is not empty":
		return strings.TrimSpace(v) != ""
	case "contains":
		return strings.Contains(strings.ToLower(v), strings.ToLower(value))
	case "does not contain":
		return !strings.Contains(strings.ToLower(v), strings.ToLower(value))
	case "equals", "is":
		return strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(value))
	case "does not equal", "is not":
		return !strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(value))
	case "starts with":
		return strings.HasPrefix(strings.ToLower(v), strings.ToLower(value))
	case "ends with":
		return strings.HasSuffix(strings.ToLower(v), strings.ToLower(value))
	case "is not one of":
		for _, o := range listOf(value) {
			if strings.EqualFold(strings.TrimSpace(v), o) {
				return false
			}
		}
		return true
	case "is one of":
		for _, o := range listOf(value) {
			if strings.EqualFold(strings.TrimSpace(v), o) {
				return true
			}
		}
		return false
	case "matches pattern":
		re, err := regexp.Compile("(?i)" + value)
		return err == nil && re.MatchString(v)
	case "at least", "at most", "more than", "less than":
		a, ok1 := toNum(v)
		b, ok2 := toNum(value)
		if !ok1 || !ok2 {
			return false
		}
		switch strings.ToLower(op) {
		case "at least":
			return a >= b
		case "at most":
			return a <= b
		case "more than":
			return a > b
		}
		return a < b
	case "is a valid email":
		a, err := mail.ParseAddress(strings.TrimSpace(v))
		return err == nil && a.Address == strings.TrimSpace(v) && strings.Contains(a.Address[strings.LastIndex(a.Address, "@"):], ".")
	case "is true":
		b, _ := raw.(bool)
		return b || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	case "is false":
		b, _ := raw.(bool)
		return !(b || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes"))
	}
	return true
}

// SortItems orders items by a field.
func SortItems(in []Item, field, order string) {
	sort.SliceStable(in, func(i, j int) bool {
		a, b := ValueText(Get(in[i], field)), ValueText(Get(in[j], field))
		switch order {
		case "A to Z":
			return strings.ToLower(a) < strings.ToLower(b)
		case "Z to A":
			return strings.ToLower(a) > strings.ToLower(b)
		}
		x, ok1 := toNum(a)
		y, ok2 := toNum(b)
		if !ok1 {
			return false
		}
		if !ok2 {
			return true
		}
		if order == "Lowest first" {
			return x < y
		}
		return x > y
	})
}

// Copy returns a shallow copy of an item.
func Copy(it Item) Item {
	o := make(Item, len(it))
	for k, v := range it {
		o[k] = v
	}
	return o
}

// ParseItems reads test items: "name = value" lines, a blank line between
// items, or a JSON array or object.
func ParseItems(s string) []Item {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{") {
		var arr []Item
		if json.Unmarshal([]byte(s), &arr) == nil {
			return arr
		}
		var one Item
		if json.Unmarshal([]byte(s), &one) == nil {
			return []Item{one}
		}
	}
	var out []Item
	cur := Item{}
	for _, l := range strings.Split(s+"\n\n", "\n") {
		if strings.TrimSpace(l) == "" {
			if len(cur) > 0 {
				out = append(out, cur)
				cur = Item{}
			}
			continue
		}
		if k, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) != "" {
			v = strings.TrimSpace(v)
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				cur[strings.TrimSpace(k)] = f
			} else {
				cur[strings.TrimSpace(k)] = v
			}
		}
	}
	return out
}

// ---- schedules ----

// Due returns the most recent slot at or before now (within the last 6
// hours, so a long outage doesn't fire old runs) when it hasn't run yet.
// A slot looks like "2026-12-16 08:00".
func Due(n Node, last string, now time.Time, loc *time.Location) (slot string, due bool) {
	if n.Type != "trigger.schedule" {
		return "", false
	}
	now = now.In(loc)
	if Str(n, "mode") == "Every few hours" {
		every := int(Num(n, "every"))
		if every < 1 || every > 24 {
			every = 6
		}
		from, to := clock(Str(n, "from"), 0), clock(Str(n, "to"), 23*60+59)
		for back := 0; back <= 1; back++ {
			d := now.AddDate(0, 0, -back)
			day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
			for m := 24*60 - 1; m >= 0; m-- { // latest slot first
				if m < from || m > to || (m-from)%(every*60) != 0 {
					continue
				}
				at := day.Add(time.Duration(m) * time.Minute)
				if at.After(now) {
					continue
				}
				if now.Sub(at) > 6*time.Hour {
					return "", false
				}
				slot = at.Format("2006-01-02 15:04")
				return slot, slot != last
			}
		}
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
	m := clock(Str(n, "time"), -1)
	if m < 0 {
		return "", false
	}
	for back := 0; back <= 1; back++ {
		d := now.AddDate(0, 0, -back)
		at := time.Date(d.Year(), d.Month(), d.Day(), m/60, m%60, 0, 0, loc)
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

func clock(s string, def int) int {
	var hh, mm int
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d:%d", &hh, &mm); err != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return def
	}
	return hh*60 + mm
}

// parseDate reads the date formats APIs commonly send.
func parseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02", "02/01/2006", "Jan 2, 2006", "2 Jan 2006"} {
		if t, err := time.ParseInLocation(f, s, ist); err == nil {
			return t, true
		}
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil && n > 1e9 { // unix seconds or ms
		if n > 1e12 {
			n /= 1000
		}
		return time.Unix(int64(n), 0), true
	}
	return time.Time{}, false
}

// ParseDate is parseDate for the server.
func ParseDate(s string) (time.Time, bool) { return parseDate(s) }
