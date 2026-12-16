// Package flows is Studio's workflow model: a graph of blocks (one start
// block, then steps) that pass a list of items from block to block. Some
// blocks have several outputs (If: yes/no; Validate email: valid/review/
// invalid), and each connection leaves from one of them. This package holds
// the block catalogue, the admin's settings, checks a graph, orders its
// steps, fills templates and works out when a scheduled workflow is due.
// The server runs the blocks.
package flows

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Item is one record moving through a workflow (a place, a lead, a row).
type Item = map[string]any

// Node is one block placed on the canvas.
type Node struct {
	ID   string         `json:"id"`
	Type string         `json:"type"`
	X    float64        `json:"x"`
	Y    float64        `json:"y"`
	Name string         `json:"name,omitempty"` // the admin's own label
	Note string         `json:"note,omitempty"`
	Off  bool           `json:"off,omitempty"` // skipped: items pass straight through
	Cfg  map[string]any `json:"cfg"`
}

// Edge connects one output of a block to another block's input.
type Edge struct {
	From string `json:"from"`
	Port string `json:"port,omitempty"` // output name; "" is the main output
	To   string `json:"to"`
}

// Graph is a whole workflow.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Trigger returns the graph's start block.
func (g Graph) Trigger() (Node, bool) {
	for _, n := range g.Nodes {
		if b, ok := Find(n.Type); ok && b.Trigger {
			return n, true
		}
	}
	return Node{}, false
}

func (g Graph) node(id string) Node {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	return Node{}
}

// InEdges are the connections feeding into a block.
func (g Graph) InEdges(id string) []Edge {
	var in []Edge
	for _, e := range g.Edges {
		if e.To == id {
			in = append(in, e)
		}
	}
	return in
}

// Ports are a block's outputs ("" when it has a single output).
func Ports(n Node) []string {
	b, ok := Find(n.Type)
	if !ok {
		return []string{""}
	}
	if n.Type == "switch" { // outputs are the values the admin lists, plus "other"
		var ps []string
		for _, v := range strings.Split(Str(n, "values"), ",") {
			if v = strings.TrimSpace(v); v != "" {
				ps = append(ps, v)
			}
		}
		ps = append(ps, "other")
		if Str(n, "onError") == ErrRoute {
			ps = append(ps, "error")
		}
		return ps
	}
	ps := b.Ports
	if len(ps) == 0 {
		ps = []string{""}
	}
	if !b.Trigger && Str(n, "onError") == ErrRoute {
		ps = append(append([]string{}, ps...), "error")
	}
	return ps
}

// MaxNodes caps how many blocks a workflow can hold.
const MaxNodes = 60

// Check reports what's wrong with a graph, or nil when it can run.
func (g Graph) Check() error {
	if len(g.Nodes) == 0 {
		return errors.New("add a start block and at least one step")
	}
	if len(g.Nodes) > MaxNodes {
		return fmt.Errorf("a workflow can have at most %d blocks", MaxNodes)
	}
	ids := map[string]Node{}
	triggers := 0
	for _, n := range g.Nodes {
		b, ok := Find(n.Type)
		if !ok {
			return fmt.Errorf("unknown block %q", n.Type)
		}
		if n.ID == "" {
			return errors.New("every block needs its own id")
		}
		if _, dup := ids[n.ID]; dup {
			return errors.New("every block needs its own id")
		}
		ids[n.ID] = n
		if b.Trigger {
			triggers++
		}
		if n.Off {
			continue
		}
		for _, f := range b.Fields {
			if f.Required && isBlank(n.Cfg[f.Key]) && f.Default == nil {
				return fmt.Errorf("%s: fill in %s", label(n, b), f.Label)
			}
		}
	}
	if triggers != 1 {
		return errors.New("a workflow needs exactly one start block")
	}
	for _, e := range g.Edges {
		from, ok1 := ids[e.From]
		to, ok2 := ids[e.To]
		if !ok1 || !ok2 || e.From == e.To {
			return errors.New("a connection points to a missing block")
		}
		if b, _ := Find(to.Type); b.Trigger {
			return errors.New("nothing can connect into a start block")
		}
		okPort := false
		for _, p := range Ports(from) {
			if p == e.Port {
				okPort = true
			}
		}
		if !okPort {
			b, _ := Find(from.Type)
			return fmt.Errorf("%s has no output called %q", label(from, b), e.Port)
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

func label(n Node, b Block) string {
	if n.Name != "" {
		return n.Name
	}
	return b.Name
}

// Label is how a block is named in run logs.
func Label(n Node) string {
	b, _ := Find(n.Type)
	return label(n, b)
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

// Order gives the blocks reachable from the start block in run order (each
// after every block feeding it). It fails on a loop.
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
	if len(out) != len(reach) {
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
	for _, f := range Common {
		if f.Key == key {
			return f.Default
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
	case []any:
		var s []string
		for _, x := range v {
			s = append(s, fmt.Sprint(x))
		}
		return strings.Join(s, ",")
	case []string:
		return strings.Join(v, ",")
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

// Pairs reads a "name = value" setting (one per line), keeping order.
func Pairs(n Node, key string) [][2]string {
	var out [][2]string
	for _, l := range strings.Split(Str(n, key), "\n") {
		k, v, ok := strings.Cut(l, "=")
		if k = strings.TrimSpace(k); ok && k != "" {
			out = append(out, [2]string{k, strings.TrimSpace(v)})
		}
	}
	return out
}
