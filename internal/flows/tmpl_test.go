package flows

import (
	"testing"
	"time"
)

func TestFillFilters(t *testing.T) {
	it := Item{"name": "sfw the GYM", "email": "priya.shah@sfw.in", "site": "https://www.sfw.in/contact", "emails": []any{"a@x.in", "b@x.in"},
		"response": map[string]any{"data": []any{map[string]any{"plan": "pro"}}}, "n": 4.0, "blank": ""}
	for tmpl, want := range map[string]string{
		"{{name | title}}":                      "Sfw The Gym",
		"{{email | email_name}}":                "Priya",
		"{{site | domain}} {{email | domain}}":  "sfw.in sfw.in",
		"{{emails | first}}/{{emails | count}}": "a@x.in/2",
		"{{emails | join: ; }}":                 "a@x.in; b@x.in",
		"{{response.data.0.plan | upper}}":      "PRO",
		"{{blank | default: there}}":            "there",
		"{{blank | default: email}}":            "priya.shah@sfw.in",
		"{{name | truncate: 3}}":                "sfw…",
		"{{n | times: 2.5}} {{n | plus: 1}}":    "10 5",
		"{{name | replace: GYM => club}}":       "sfw the club",
		"{{name | slug}}":                       "sfw-the-gym",
		"{{missing}}x":                          "x",
	} {
		if got := Fill(tmpl, it, nil); got != want {
			t.Errorf("%s = %q, want %q", tmpl, got, want)
		}
	}
}

func TestRules(t *testing.T) {
	it := Item{"rating": 4.6, "city": "Pune", "email": "a@b.in", "tags": "hot, gym", "ok": true}
	n := Node{Type: "if", Cfg: map[string]any{"rules": "rating | at least | 4.5\ncity | is one of | Pune, Mumbai\nemail | is a valid email |"}}
	rs, anyOf := Rules(n)
	if len(rs) != 3 || anyOf || !Match(it, rs, anyOf) {
		t.Fatalf("all rules: %v", rs)
	}
	n.Cfg["rules"] = "match: any\nrating | more than | 5\ntags | contains | gym"
	rs, anyOf = Rules(n)
	if !anyOf || !Match(it, rs, anyOf) {
		t.Fatal("any rule")
	}
	if Keep(it, "ok", "is false", "") || !Keep(it, "city", "matches pattern", "^pu") || Keep(it, "email", "does not equal", "A@B.IN") {
		t.Fatal("single rules")
	}
	old := Node{Type: "filter", Cfg: map[string]any{"field": "rating", "op": "at most", "value": "4"}}
	if rs, _ := Rules(old); len(rs) != 1 || Match(it, rs, false) {
		t.Fatal("old filter settings")
	}
}

func TestPortsAndItems(t *testing.T) {
	if p := Ports(Node{Type: "switch", Cfg: map[string]any{"values": "HOT, WARM", "onError": ErrRoute}}); len(p) != 4 || p[2] != "other" || p[3] != "error" {
		t.Fatalf("switch ports: %v", p)
	}
	if p := Ports(Node{Type: "email.validate"}); len(p) != 3 {
		t.Fatalf("validate ports: %v", p)
	}
	bad := Graph{Nodes: []Node{{ID: "t", Type: "trigger.manual"}, {ID: "i", Type: "if"}, {ID: "l", Type: "limit"}}, Edges: []Edge{{From: "t", To: "i"}, {From: "i", Port: "maybe", To: "l"}}}
	if bad.Check() == nil {
		t.Fatal("unknown port accepted")
	}
	its := ParseItems("name = A\nrating = 4.5\n\nname = B")
	if len(its) != 2 || its[0]["rating"] != 4.5 || its[1]["name"] != "B" {
		t.Fatalf("items: %v", its)
	}
	if j := ParseItems(`[{"a":1},{"a":2}]`); len(j) != 2 {
		t.Fatalf("json items: %v", j)
	}
}

func TestDueEveryFewHours(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	n := Node{Type: "trigger.schedule", Cfg: map[string]any{"mode": "Every few hours", "every": 3.0, "from": "09:00", "to": "18:00"}}
	at := func(h, m int) time.Time { return time.Date(2026, 12, 16, h, m, 0, 0, ist) }
	if s, due := Due(n, "", at(12, 5), ist); !due || s != "2026-12-16 12:00" {
		t.Fatalf("12:05: %s %v", s, due)
	}
	if _, due := Due(n, "2026-12-16 12:00", at(14, 59), ist); due {
		t.Fatal("ran twice")
	}
	if s, _ := Due(n, "", at(20, 0), ist); s != "2026-12-16 18:00" {
		t.Fatalf("after hours: %s", s)
	}
	if _, due := Due(n, "", at(8, 0), ist); due { // yesterday's 18:00 is over 6 hours old
		t.Fatal("before hours")
	}
}

func TestSettingsFix(t *testing.T) {
	s := Settings{DailyCap: 9999, Hot: 40, Warm: 60, Unsubscribe: "Reply stop"}.Fix()
	if s.DailyCap != 400 || s.Warm != 40 || s.Business == "" || s.Unsubscribe != "Reply stop {{link}}" {
		t.Fatalf("fix: %+v", s)
	}
	if s.Tier(39) != "COLD" || s.Tier(40) != "HOT" {
		t.Fatal("tiers")
	}
	r := Settings{Blocked: "competitor.in, @rival.com"}.Fix().Rules()
	if r.Blocked[len(r.Blocked)-1] != "rival.com" {
		t.Fatalf("blocked: %v", r.Blocked)
	}
}

func TestUSRegionHours(t *testing.T) {
	s := DefaultSettings().Fix()
	us := s.RegionOf("US")
	ny, _ := time.LoadLocation("America/New_York")
	if !us.Open(time.Date(2026, 12, 17, 10, 0, 0, 0, ny)) { // Thursday 10:00 in New York
		t.Fatal("US weekday morning closed")
	}
	if us.Open(time.Date(2026, 12, 17, 20, 0, 0, 0, ny)) || us.Open(time.Date(2026, 12, 19, 10, 0, 0, 0, ny)) {
		t.Fatal("US evening or Saturday open")
	}
	if in := s.RegionOf("India"); in.Name != "India" || in.Cap != s.DailyCap {
		t.Fatalf("india: %+v", in)
	}
	if f := (Settings{USZone: "Asia/Tokyo"}).Fix(); f.USZone != "America/New_York" {
		t.Fatalf("zone: %s", f.USZone)
	}
}
