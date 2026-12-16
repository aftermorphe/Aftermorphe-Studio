package httpapi

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aftermorphe/aftermorphe-studio/internal/flows"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

func (rt *flowRT) sheetsRead(ctx context.Context, n flows.Node) (outs, int, string, error) {
	id := google.SheetID(flows.Str(n, "sheet"))
	if id == "" {
		return nil, 0, "", errors.New("paste the Google Sheets link")
	}
	if !rt.s.Google.Configured() {
		return nil, 0, "", errors.New("Google isn't connected: connect it in Connections")
	}
	rows, err := rt.s.Google.ReadSheet(ctx, id, strings.TrimSpace(flows.Str(n, "tab")))
	if err != nil {
		return nil, 0, "", err
	}
	if len(rows) == 0 {
		return outs{}, 0, "the sheet is empty", nil
	}
	head := rows[0]
	rs, anyOf := flows.Rules(n)
	max := limitN(n, "max", 200, flows.MaxItems)
	o := outs{}
	for i, r := range rows[1:] {
		it := flows.Item{"row": float64(i + 2)}
		blank := true
		for j, h := range head {
			h = strings.TrimSpace(h)
			if h == "" {
				continue
			}
			v := ""
			if j < len(r) {
				v = r[j]
			}
			if strings.TrimSpace(v) != "" {
				blank = false
			}
			it[h] = setValue(v)
		}
		if blank || !flows.Match(it, rs, anyOf) {
			continue
		}
		o.add("", it)
		if len(o[""]) >= max {
			break
		}
	}
	return o, 0, fmt.Sprintf("%d of %d rows", len(o[""]), len(rows)-1), nil
}

// cellSafe stops text from a website or an AI being read as a formula.
// Columns whose template itself starts with "=" are the admin's formulas.
func cellSafe(v, tmpl string) any {
	if strings.HasPrefix(strings.TrimSpace(tmpl), "=") {
		return v
	}
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func (rt *flowRT) sheetsWrite(ctx context.Context, n flows.Node, in []flows.Item) (outs, int, string, error) {
	g := rt.s.Google
	id := google.SheetID(flows.Str(n, "sheet"))
	tab := strings.TrimSpace(flows.Str(n, "tab"))
	if id == "" || tab == "" {
		return nil, 0, "", errors.New("paste the Google Sheets link and name the tab")
	}
	if !g.Configured() {
		return nil, 0, "", errors.New("Google isn't connected: connect it in Connections")
	}
	cols := flows.Pairs(n, "columns")
	if len(cols) == 0 {
		return nil, 0, "", errors.New("add at least one column")
	}
	if flows.Str(n, "mode") == "Update the row it came from" {
		return rt.sheetsSourceRow(ctx, n, in, id, tab, cols)
	}
	update := flows.Str(n, "mode") != "Always add"
	keyCol := strings.TrimSpace(flows.Str(n, "key"))
	if err := g.EnsureTab(ctx, id, tab); err != nil {
		return nil, 0, "", err
	}
	rows, err := g.ReadSheet(ctx, id, tab)
	if err != nil {
		return nil, 0, "", err
	}
	var head []string
	if len(rows) > 0 {
		head = append(head, rows[0]...)
	}
	idx := map[string]int{}
	for i, h := range head {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			if _, ok := idx[h]; !ok {
				idx[h] = i
			}
		}
	}
	headChanged := false
	for _, c := range cols {
		if _, ok := idx[strings.ToLower(c[0])]; !ok {
			idx[strings.ToLower(c[0])] = len(head)
			head = append(head, c[0])
			headChanged = true
		}
	}
	if update {
		if _, ok := idx[strings.ToLower(keyCol)]; !ok {
			return nil, 0, "", fmt.Errorf("the key column %q isn't one of the columns", keyCol)
		}
	}
	if headChanged {
		hv := make([]any, len(head))
		for i, h := range head {
			hv[i] = h
		}
		if err := g.WriteRows(ctx, id, tab, 1, [][]any{hv}); err != nil {
			return nil, 0, "", err
		}
	}
	existing := map[string]int{} // key → index in rows
	if update {
		k := idx[strings.ToLower(keyCol)]
		for i := 1; i < len(rows); i++ {
			if k < len(rows[i]) {
				if v := strings.ToLower(strings.TrimSpace(rows[i][k])); v != "" {
					existing[v] = i
				}
			}
		}
	}
	nextRow := max(len(rows), 1) + 1 // 1-based row number of the next new row
	var ups []google.SheetUpdate
	var adds [][]any
	o := outs{}
	added, updated := 0, 0
	pending := map[string]int{} // keys added in this run → position in adds
	for _, it := range in {
		vals := map[int]string{}
		for _, c := range cols {
			vals[idx[strings.ToLower(c[0])]] = rt.fill(c[1], it)
		}
		key := ""
		if update {
			key = strings.ToLower(strings.TrimSpace(vals[idx[strings.ToLower(keyCol)]]))
		}
		build := func(base []string) []any {
			row := make([]any, len(head))
			for i := range head {
				if v, ok := vals[i]; ok {
					tmpl := ""
					for _, c := range cols {
						if idx[strings.ToLower(c[0])] == i {
							tmpl = c[1]
						}
					}
					row[i] = cellSafe(v, tmpl)
				} else if i < len(base) {
					row[i] = cellSafe(base[i], "")
				} else {
					row[i] = ""
				}
			}
			return row
		}
		x := flows.Copy(it)
		if ri, ok := existing[key]; update && key != "" && ok {
			ups = append(ups, google.SheetUpdate{Row: ri + 1, Values: build(rows[ri])})
			x["sheetRow"] = float64(ri + 1)
			updated++
		} else if pi, ok := pending[key]; update && key != "" && ok {
			adds[pi] = build(nil) // the same key twice in one run: keep the last
			x["sheetRow"] = float64(nextRow - len(adds) + pi)
		} else {
			if key != "" {
				pending[key] = len(adds)
			}
			adds = append(adds, build(nil))
			x["sheetRow"] = float64(nextRow)
			nextRow++
			added++
		}
		o.add("", x)
	}
	for i := 0; i < len(ups); i += 200 {
		if err := g.UpdateRows(ctx, id, tab, ups[i:min(i+200, len(ups))]); err != nil {
			return nil, 0, "", err
		}
	}
	if len(adds) > 0 {
		if err := g.AppendRows(ctx, id, tab, adds); err != nil {
			return nil, 0, "", err
		}
	}
	return o, 0, fmt.Sprintf("%d added, %d updated in “%s”", added, updated, tab), nil
}

// sheetsSourceRow writes the columns into the row each item was read from
// ({{row}}, set by "Read a Google Sheet"), e.g. Status = done.
func (rt *flowRT) sheetsSourceRow(ctx context.Context, n flows.Node, in []flows.Item, id, tab string, cols [][2]string) (outs, int, string, error) {
	g := rt.s.Google
	rows, err := g.ReadSheet(ctx, id, tab)
	if err != nil {
		return nil, 0, "", err
	}
	if len(rows) == 0 {
		return nil, 0, "", fmt.Errorf("“%s” has no header row", tab)
	}
	head := rows[0]
	idx := map[string]int{}
	for i, h := range head {
		idx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, c := range cols {
		if _, ok := idx[strings.ToLower(c[0])]; !ok {
			return nil, 0, "", fmt.Errorf("“%s” has no column called %q", tab, c[0])
		}
	}
	latest := map[int]google.SheetUpdate{} // one write per row: the last item wins
	skipped := 0
	for _, it := range in {
		r := int(flows.Num(flows.Node{Type: n.Type, Cfg: map[string]any{"r": flows.ValueText(it["row"])}}, "r"))
		if r < 2 || r > len(rows) {
			skipped++
			continue
		}
		vals := make([]any, len(head))
		for i := range head {
			if i < len(rows[r-1]) {
				vals[i] = cellSafe(rows[r-1][i], "")
			} else {
				vals[i] = ""
			}
		}
		for _, c := range cols {
			vals[idx[strings.ToLower(c[0])]] = cellSafe(rt.fill(c[1], it), c[1])
		}
		latest[r] = google.SheetUpdate{Row: r, Values: vals}
	}
	ups := make([]google.SheetUpdate, 0, len(latest))
	for _, u := range latest {
		ups = append(ups, u)
	}
	if err := g.UpdateRows(ctx, id, tab, ups); err != nil {
		return nil, 0, "", err
	}
	note := fmt.Sprintf("%d rows updated in “%s”", len(ups), tab)
	if skipped > 0 {
		note += fmt.Sprintf(", %d items had no source row", skipped)
	}
	return outs{"": in}, 0, note, nil
}
