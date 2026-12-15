package flows

import (
	"strings"
	"testing"
	"time"
)

func g(nodes []Node, edges ...[2]string) Graph {
	gr := Graph{Nodes: nodes}
	for _, e := range edges {
		gr.Edges = append(gr.Edges, Edge{From: e[0], To: e[1]})
	}
	return gr
}

func TestCheckAndOrder(t *testing.T) {
	ok := g([]Node{{ID: "t", Type: "trigger.manual"}, {ID: "m", Type: "maps.search"}, {ID: "a", Type: "ai.write"}, {ID: "l", Type: "lead.add"}, {ID: "e", Type: "email.me"}},
		[2]string{"t", "m"}, [2]string{"m", "a"}, [2]string{"a", "l"}, [2]string{"a", "e"})
	if err := ok.Check(); err != nil {
		t.Fatal(err)
	}
	o, _ := ok.Order()
	var ids []string
	for _, n := range o {
		ids = append(ids, n.ID)
	}
	if strings.Join(ids, "") != "tmael" {
		t.Fatalf("order %v", ids)
	}
	for name, bad := range map[string]Graph{
		"no trigger":   g([]Node{{ID: "m", Type: "maps.search"}}),
		"two triggers": g([]Node{{ID: "t", Type: "trigger.manual"}, {ID: "u", Type: "trigger.lead"}, {ID: "m", Type: "limit"}}, [2]string{"t", "m"}, [2]string{"u", "m"}),
		"unknown":      g([]Node{{ID: "t", Type: "trigger.manual"}, {ID: "x", Type: "shell.run"}}, [2]string{"t", "x"}),
		"loose block":  g([]Node{{ID: "t", Type: "trigger.manual"}, {ID: "m", Type: "limit"}, {ID: "x", Type: "dedupe"}}, [2]string{"t", "m"}),
		"loop":         g([]Node{{ID: "t", Type: "trigger.manual"}, {ID: "a", Type: "limit"}, {ID: "b", Type: "dedupe"}}, [2]string{"t", "a"}, [2]string{"a", "b"}, [2]string{"b", "a"}),
		"into trigger": g([]Node{{ID: "t", Type: "trigger.manual"}, {ID: "a", Type: "limit"}}, [2]string{"t", "a"}, [2]string{"a", "t"}),
		"only trigger": g([]Node{{ID: "t", Type: "trigger.manual"}}),
	} {
		if err := bad.Check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFillKeepCfg(t *testing.T) {
	it := Item{"name": "SFW Gym", "rating": 4.7, "reviews": 393.0}
	if got := Fill("Hi {{name}}, {{ rating }} from {{reviews}} ({{count}}){{missing}}", it, map[string]any{"count": 3}); got != "Hi SFW Gym, 4.7 from 393 (3)" {
		t.Fatalf("fill: %q", got)
	}
	if !Keep(it, "rating", "at least", "4.5") || Keep(it, "rating", "at most", "4") || !Keep(it, "website", "is empty", "") || !Keep(it, "name", "contains", "gym") {
		t.Fatal("keep rules")
	}
	n := Node{Type: "maps.search", Cfg: map[string]any{"max": "15"}}
	if Num(n, "max") != 15 || !Bool(n, "noWebsite") || Str(n, "query") != "gyms in Ahmedabad" {
		t.Fatal("cfg defaults")
	}
}

func TestDue(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	n := Node{Type: "trigger.schedule", Cfg: map[string]any{"days": []any{"Mon", "Wed"}, "time": "08:00"}}
	mon := time.Date(2026, 12, 14, 8, 3, 0, 0, ist) // a Monday
	slot, due := Due(n, "", mon, ist)
	if !due || slot != "2026-12-14 08:00" {
		t.Fatalf("monday: %q %v", slot, due)
	}
	if _, due := Due(n, slot, mon.Add(time.Minute), ist); due {
		t.Fatal("ran twice")
	}
	if _, due := Due(n, "", time.Date(2026, 12, 14, 7, 59, 0, 0, ist), ist); due {
		t.Fatal("before time")
	}
	if _, due := Due(n, "", time.Date(2026, 12, 15, 8, 30, 0, 0, ist), ist); due {
		t.Fatal("tuesday not chosen")
	}
	if _, due := Due(n, "", time.Date(2026, 12, 14, 15, 0, 0, 0, ist), ist); due {
		t.Fatal("over 6 hours late")
	}
	if s, due := Due(n, "", time.Date(2026, 12, 17, 1, 0, 0, 0, ist), ist); due {
		t.Fatalf("wednesday slot leaked to thursday: %s", s)
	}
}
