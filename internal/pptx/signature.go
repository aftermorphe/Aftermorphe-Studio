package pptx

// The Aftermorphe "Signature" deck: a dark cover with the brand mark, a
// contents slide, yellow section dividers, and content slides whose layout
// follows what's on them (big numbers, cards, a timeline, prices, a single
// statement or a numbered list), then a closing slide with contact details.
// Nothing needs marking up: the outline is read as written.

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	reStat  = regexp.MustCompile(`^\s*((?:[₹$€£]\s?)?[\d][\d.,]*\s?(?:%|x|X|k|K|M|L|Cr|cr|hrs?|days?|\+)?\+?)\s*(?:—|–|-|:|\|)\s*(.{2,})$`)
	reMoney = regexp.MustCompile(`[₹$€£]\s?\d`)
	reStep  = regexp.MustCompile(`(?i)^(week|month|phase|step|day|stage|q[1-4]|sprint)\s*\d*\b`)
	reTime  = regexp.MustCompile(`(?i)\b(timeline|roadmap|phases?|process|how we work|first \d+ days|\d+[- ]day plan|month[- ]by[- ]month|next steps|rollout)\b`)
	rePrice = regexp.MustCompile(`(?i)\b(investment|pricing|prices|fees|packages|plans|budget)\b`)
	reSplit = regexp.MustCompile(`\s+(?:—|–|-|\|)\s+|:\s+`)
)

// head splits "Heading — text" (or "Heading: text") into its parts.
func head(p string) (string, string) {
	if loc := reSplit.FindStringIndex(p); loc != nil && loc[0] > 0 && loc[0] <= 48 {
		return strings.TrimSpace(p[:loc[0]]), strings.TrimSpace(p[loc[1]:])
	}
	return "", p
}

func allMatch(pts []string, f func(string) bool) bool {
	if len(pts) == 0 {
		return false
	}
	for _, p := range pts {
		if !f(p) {
			return false
		}
	}
	return true
}

// Layout names, picked by kind().
const (
	lDivider   = "divider"
	lStats     = "stats"
	lPrices    = "prices"
	lTimeline  = "timeline"
	lCards     = "cards"
	lStatement = "statement"
	lList      = "list"
)

func kind(s Slide, pts []string) string {
	switch n := len(pts); {
	case n == 0:
		return lDivider
	case n >= 2 && n <= 4 && allMatch(pts, reStat.MatchString):
		return lStats
	case n >= 2 && n <= 4 && rePrice.MatchString(s.Title) && allMatch(pts, reMoney.MatchString):
		return lPrices
	case n >= 3 && n <= 6 && (allMatch(pts, reStep.MatchString) || reTime.MatchString(s.Title) && allMatch(pts, func(p string) bool { h, _ := head(p); return h != "" })):
		return lTimeline
	case n >= 3 && n <= 4 && allMatch(pts, func(p string) bool { h, _ := head(p); return h != "" && len([]rune(p)) <= 150 }):
		return lCards
	case n == 1 && len([]rune(pts[0])) <= 160:
		return lStatement
	}
	return lList
}

var tints = []string{"F7C0CE", "C9CDF3", "C6DEA8", "F9CBA7", "BFDDF2", "F8E7A1"}

func txt(t, font string, pt float64, bold bool, color string) run {
	return run{text: t, font: font, pt: pt, bold: bold, color: color}
}

func one(r run, align string) []para { return []para{{align: align, runs: []run{r}}} }

// mark is the brand mark: a yellow tile with an "A" and the wordmark.
func (d Deck) mark(x, y int64, ink string) []box {
	t := d.Theme
	word := d.Footer
	if word == "" {
		word = "AFTERMORPHE"
	}
	return []box{
		{x: x, y: y, w: in(0.46), h: in(0.46), fill: t.Accent, geom: "roundRect", anchor: "ctr", paras: one(txt(string([]rune(word)[:1]), t.Head, 20, true, t.AccentInk), "ctr")},
		{x: x + in(0.6), y: y, w: in(4), h: in(0.46), anchor: "ctr", paras: []para{{runs: []run{{text: word, font: t.Body, pt: 12, bold: true, color: ink, spc: 400}}}}},
	}
}

func (d Deck) sigFooter(n, total int, ink string) []box {
	t := d.Theme
	W, H := in(13.333), in(7.5)
	m := in(0.7)
	word := d.Footer
	if word == "" {
		word = "AFTERMORPHE"
	}
	return []box{
		{x: m, y: H - in(0.62), w: in(4), h: in(0.3), anchor: "ctr", paras: []para{{runs: []run{{text: word, font: t.Body, pt: 9, bold: true, color: ink, spc: 300}}}}},
		{x: W - m - in(3), y: H - in(0.62), w: in(3), h: in(0.3), anchor: "ctr", paras: []para{{align: "r", runs: []run{{text: fmt.Sprintf("%02d / %02d", n, total), font: t.Body, pt: 9, bold: true, color: ink}}}}},
	}
}

// slideHead is the title block on content slides: a number tag and the title.
func (d Deck) slideHead(n int, title string, w int64) []box {
	t := d.Theme
	m := in(0.7)
	hpt := fit([]string{title}, []float64{50, 46, 42, 38, 34, 30}, t.HeadW, w, in(1.15), 0)
	return []box{
		{x: m, y: in(0.62), w: in(0.12), h: in(0.12), fill: t.Accent, geom: "ellipse"},
		{x: m + in(0.22), y: in(0.5), w: in(4), h: in(0.36), anchor: "ctr", paras: []para{{runs: []run{{text: fmt.Sprintf("%02d", n), font: t.Body, pt: 11, bold: true, color: t.Mute, spc: 150}}}}},
		{x: m, y: in(0.92), w: w, h: in(1.25), anchor: "t", paras: one(txt(title, t.Head, hpt, true, t.Ink), "")},
	}
}

func (d Deck) signature() []page {
	t := d.Theme
	W, H := in(13.333), in(7.5)
	m := in(0.7)
	cw := W - 2*m
	dark := t.Dark
	if dark == "" {
		dark = "141312"
	}
	light := "F3EFE7" // text on dark
	if t.Light != "" {
		light = t.Light
	}
	card := t.Card
	if card == "" {
		card = "FFFFFF"
	}

	var titles []string
	for _, s := range d.Slides {
		if st := clean(s.Title, 120); st != "" {
			titles = append(titles, st)
		}
	}
	agenda := len(d.Slides) >= 5
	total := 1 + len(d.Slides) + 1
	if agenda {
		total++
	}
	var out []page

	// ---- cover ----
	cover := page{bg: dark}
	cover.boxes = append(cover.boxes, box{x: W - in(4.4), y: H - in(4.2), w: in(6.2), h: in(6.2), fill: t.Accent, geom: "ellipse"})
	cover.boxes = append(cover.boxes, box{x: W - in(2.55), y: H - in(2.35), w: in(2.5), h: in(2.5), fill: dark, geom: "ellipse"})
	cover.boxes = append(cover.boxes, d.mark(m, in(0.6), light)...)
	if d.Label != "" {
		lab := strings.ToUpper(clean(d.Label, 40))
		lw := in(0.5 + float64(len([]rune(lab)))*0.12)
		cover.boxes = append(cover.boxes, box{x: W - m - lw, y: in(0.6), w: lw, h: in(0.46), fill: t.Accent, geom: "roundRect", anchor: "ctr",
			paras: []para{{align: "ctr", runs: []run{{text: lab, font: t.Body, pt: 11, bold: true, color: t.AccentInk, spc: 200}}}}})
	}
	tw := in(8.6)
	title := clean(d.Title, 140)
	tpt := fit([]string{title}, []float64{80, 72, 64, 58, 52, 46, 40}, t.HeadW, tw, in(3.0), 0)
	cover.boxes = append(cover.boxes, box{x: m, y: in(1.6), w: tw, h: in(3.1), anchor: "b", paras: one(txt(title, t.Head, tpt, true, light), "")})
	cover.boxes = append(cover.boxes, box{x: m, y: in(4.95), w: in(1.3), h: in(0.09), fill: t.Accent})
	var sub []para
	if d.Subtitle != "" {
		sub = append(sub, para{after: 6, runs: []run{txt(clean(d.Subtitle, 160), t.Body, 18, false, light)}})
	}
	if !d.Date.IsZero() {
		sub = append(sub, para{runs: []run{txt(d.Date.Format("2 January 2006"), t.Body, 13, false, "A19C93")}})
	}
	cover.boxes = append(cover.boxes, box{x: m, y: in(5.25), w: in(7.6), h: in(1.1), paras: sub})
	if d.Tagline != "" {
		cover.boxes = append(cover.boxes, box{x: m, y: H - in(0.75), w: in(6), h: in(0.35), anchor: "ctr", paras: one(txt(d.Tagline, t.Body, 11, false, "A19C93"), "")})
	}
	out = append(out, cover)
	n := 1

	// ---- contents ----
	if agenda {
		n++
		p := page{bg: t.BG}
		p.boxes = append(p.boxes, box{x: m, y: in(0.9), w: in(4.2), h: in(2.2), anchor: "t", paras: one(txt("Contents", t.Head, 64, true, t.Ink), "")})
		p.boxes = append(p.boxes, box{x: m, y: in(2.15), w: in(1.0), h: in(0.09), fill: t.Accent})
		list := titles
		if len(list) > 12 {
			list = list[:12]
		}
		cols := 1
		if len(list) > 6 {
			cols = 2
		}
		colW := (W - in(5.4) - m) / int64(cols)
		per := (len(list) + cols - 1) / cols
		rowH := in(5.4) / int64(max(per, 5))
		for i, ti := range list {
			c, r := i/per, i%per
			x, y := in(5.4)+int64(c)*colW, in(1.0)+int64(r)*rowH
			p.boxes = append(p.boxes, box{x: x, y: y, w: colW - in(0.3), h: in(0.02), fill: t.Line})
			p.boxes = append(p.boxes, box{x: x, y: y + in(0.08), w: in(0.7), h: rowH - in(0.12), anchor: "ctr", paras: one(txt(fmt.Sprintf("%02d", i+1), t.Body, 13, true, t.Mute), "")})
			p.boxes = append(p.boxes, box{x: x + in(0.7), y: y + in(0.08), w: colW - in(1.1), h: rowH - in(0.12), anchor: "ctr", paras: one(txt(ti, t.Body, map[bool]float64{true: 17, false: 20}[cols == 2], true, t.Ink), "")})
		}
		p.boxes = append(p.boxes, d.sigFooter(n, total, t.Mute)...)
		out = append(out, p)
	}

	section := 0
	for _, s := range d.Slides {
		n++
		st := clean(s.Title, 120)
		pts := points(s.Points)
		k := kind(s, pts)
		p := page{bg: t.BG}
		switch k {
		case lDivider:
			section++
			p.bg = t.Accent
			p.boxes = append(p.boxes, box{x: m, y: in(0.55), w: in(6), h: in(2.6), anchor: "t", paras: one(txt(fmt.Sprintf("%02d", section), t.Head, 150, true, t.AccentInk), "")})
			hpt := fit([]string{st}, []float64{72, 64, 58, 52, 46, 40}, t.HeadW, in(10.5), in(2.6), 0)
			p.boxes = append(p.boxes, box{x: m, y: in(3.4), w: in(10.5), h: in(2.8), anchor: "b", paras: one(txt(st, t.Head, hpt, true, t.AccentInk), "")})
			p.boxes = append(p.boxes, box{x: m, y: in(6.4), w: in(1.3), h: in(0.09), fill: t.AccentInk})
			p.boxes = append(p.boxes, d.sigFooter(n, total, t.AccentInk)...)
			out = append(out, p)
			continue

		case lStats:
			p.boxes = append(p.boxes, d.slideHead(n, st, cw)...)
			gap := in(0.3)
			cwid := (cw - gap*int64(len(pts)-1)) / int64(len(pts))
			for i, x := range pts {
				mm := reStat.FindStringSubmatch(x)
				num, label := strings.TrimSpace(mm[1]), strings.TrimSpace(mm[2])
				bx := m + int64(i)*(cwid+gap)
				fill, ink, sub, bar := card, t.Ink, t.Mute, t.Accent
				if i == 0 {
					fill, ink, sub = dark, light, "C9C3B8"
				}
				npt := fit([]string{num}, []float64{88, 80, 72, 64, 56, 48}, t.HeadW, cwid-in(0.7), in(1.4), 0)
				p.boxes = append(p.boxes,
					box{x: bx, y: in(2.45), w: cwid, h: in(3.9), fill: fill, geom: "roundRect"},
					box{x: bx + in(0.35), y: in(2.75), w: cwid - in(0.7), h: in(1.55), anchor: "b", paras: one(txt(num, t.Head, npt, true, map[bool]string{true: t.Accent, false: ink}[i == 0]), "")},
					box{x: bx + in(0.35), y: in(4.45), w: in(0.8), h: in(0.07), fill: bar},
					box{x: bx + in(0.35), y: in(4.7), w: cwid - in(0.7), h: in(1.45), anchor: "t", paras: one(txt(label, t.Body, fit([]string{label}, []float64{22, 20, 18, 16, 14}, t.BodyW, cwid-in(0.7), in(1.4), 0), false, sub), "")},
				)
			}

		case lPrices:
			p.boxes = append(p.boxes, d.slideHead(n, st, cw)...)
			gap := in(0.3)
			cwid := (cw - gap*int64(len(pts)-1)) / int64(len(pts))
			star := -1
			for i, x := range pts {
				if strings.Contains(strings.ToLower(x), "recommended") || strings.Contains(strings.ToLower(x), "popular") {
					star = i
				}
			}
			if star < 0 && len(pts) == 3 {
				star = 1
			}
			for i, x := range pts {
				parts := reSplit.Split(x, 3)
				name, price, desc := parts[0], "", ""
				if len(parts) > 1 {
					price = parts[1]
				}
				if len(parts) > 2 {
					desc = parts[2]
				}
				if !reMoney.MatchString(price) && reMoney.MatchString(name) { // "₹45,000 — Grow"
					name, price = price, name
				}
				desc = strings.TrimSpace(strings.NewReplacer("(recommended)", "", "(most popular)", "", "recommended", "", "Recommended", "").Replace(desc))
				bx := m + int64(i)*(cwid+gap)
				fill, ink, sub := card, t.Ink, t.Mute
				if i == star {
					fill, ink, sub = dark, light, "C9C3B8"
				}
				p.boxes = append(p.boxes, box{x: bx, y: in(2.35), w: cwid, h: in(4.15), fill: fill, geom: "roundRect"})
				if i == star {
					p.boxes = append(p.boxes, box{x: bx + in(0.35), y: in(2.6), w: in(1.7), h: in(0.36), fill: t.Accent, geom: "roundRect", anchor: "ctr", paras: []para{{align: "ctr", runs: []run{{text: "RECOMMENDED", font: t.Body, pt: 9, bold: true, color: t.AccentInk, spc: 150}}}}})
				}
				p.boxes = append(p.boxes,
					box{x: bx + in(0.35), y: in(3.05), w: cwid - in(0.7), h: in(0.6), anchor: "b", paras: one(txt(clean(name, 40), t.Head, 30, true, ink), "")},
					box{x: bx + in(0.35), y: in(3.7), w: cwid - in(0.7), h: in(0.85), anchor: "t", paras: one(txt(clean(price, 40), t.Head, fit([]string{price}, []float64{44, 40, 36, 30, 26}, t.HeadW, cwid-in(0.7), in(0.8), 0), true, map[bool]string{true: t.Accent, false: ink}[i == star]), "")},
					box{x: bx + in(0.35), y: in(4.65), w: cwid - in(0.7), h: in(0.02), fill: map[bool]string{true: "3A3733", false: t.Line}[i == star]},
					box{x: bx + in(0.35), y: in(4.8), w: cwid - in(0.7), h: in(1.5), anchor: "t", paras: one(txt(desc, t.Body, fit([]string{desc}, []float64{19, 18, 16, 15, 14, 13}, t.BodyW, cwid-in(0.7), in(1.5), 0), false, sub), "")},
				)
			}

		case lTimeline:
			p.boxes = append(p.boxes, d.slideHead(n, st, cw)...)
			k := len(pts)
			step := cw / int64(k)
			ly := in(3.0)
			p.boxes = append(p.boxes, box{x: m + in(0.25), y: ly + in(0.24), w: cw - step + in(0.05), h: in(0.04), fill: t.Ink})
			for i, x := range pts {
				h, body := head(x)
				if h == "" {
					h, body = fmt.Sprintf("Step %d", i+1), x
				}
				bx := m + int64(i)*step
				p.boxes = append(p.boxes,
					box{x: bx, y: ly, w: in(0.52), h: in(0.52), fill: map[bool]string{true: t.Accent, false: t.Ink}[i == 0], geom: "ellipse", anchor: "ctr", paras: one(txt(fmt.Sprint(i+1), t.Body, 13, true, map[bool]string{true: t.AccentInk, false: t.BG}[i == 0]), "ctr")},
					box{x: bx, y: ly + in(0.75), w: step - in(0.3), h: in(0.9), anchor: "t", paras: one(txt(clean(h, 60), t.Head, fit([]string{h}, []float64{32, 30, 28, 26, 24, 22, 20}, t.HeadW, step-in(0.3), in(0.85), 0), true, t.Ink), "")},
					box{x: bx, y: ly + in(1.65), w: step - in(0.3), h: in(2.0), anchor: "t", paras: one(txt(body, t.Body, fit([]string{body}, []float64{19, 18, 17, 16, 15, 14, 13, 12}, t.BodyW, step-in(0.3), in(1.95), 0), false, t.Mute), "")},
				)
			}

		case lCards:
			p.boxes = append(p.boxes, d.slideHead(n, st, cw)...)
			gap := in(0.28)
			cwid := (cw - gap*int64(len(pts)-1)) / int64(len(pts))
			for i, x := range pts {
				h, body := head(x)
				bx := m + int64(i)*(cwid+gap)
				p.boxes = append(p.boxes,
					box{x: bx, y: in(2.4), w: cwid, h: in(4.0), fill: tints[i%len(tints)], geom: "roundRect"},
					box{x: bx + in(0.32), y: in(2.65), w: in(0.5), h: in(0.5), fill: t.AccentInk, geom: "ellipse", anchor: "ctr", paras: one(txt(fmt.Sprintf("%02d", i+1), t.Body, 11, true, light), "ctr")},
					box{x: bx + in(0.32), y: in(3.45), w: cwid - in(0.64), h: in(1.05), anchor: "b", paras: one(txt(clean(h, 60), t.Head, fit([]string{h}, []float64{36, 34, 32, 30, 28, 26, 24, 22}, t.HeadW, cwid-in(0.64), in(1.0), 0), true, t.AccentInk), "")},
					box{x: bx + in(0.32), y: in(4.65), w: cwid - in(0.64), h: in(1.6), anchor: "t", paras: one(txt(body, t.Body, fit([]string{body}, []float64{20, 19, 18, 17, 16, 15, 14, 13, 12}, t.BodyW, cwid-in(0.64), in(1.55), 0), false, "2B2926"), "")},
				)
			}

		case lStatement:
			p.boxes = append(p.boxes, box{x: m, y: in(0.62), w: in(0.12), h: in(0.12), fill: t.Accent, geom: "ellipse"})
			p.boxes = append(p.boxes, box{x: m + in(0.22), y: in(0.5), w: in(8), h: in(0.36), anchor: "ctr", paras: []para{{runs: []run{{text: strings.ToUpper(fmt.Sprintf("%02d  ·  %s", n, st)), font: t.Body, pt: 11, bold: true, color: t.Mute, spc: 150}}}}})
			p.boxes = append(p.boxes, box{x: m - in(0.05), y: in(1.1), w: in(1.5), h: in(1.4), anchor: "t", paras: one(txt("“", t.Head, 140, true, t.Accent), "")})
			q := pts[0]
			qpt := fit([]string{q}, []float64{60, 54, 48, 44, 40, 36, 32}, t.HeadW, in(10.6), in(3.6), 0)
			p.boxes = append(p.boxes, box{x: m + in(0.4), y: in(2.2), w: in(10.6), h: in(3.8), anchor: "t", paras: one(txt(q, t.Head, qpt, true, t.Ink), "")})

		default: // numbered list, two columns when long
			p.boxes = append(p.boxes, d.slideHead(n, st, cw)...)
			cols := 1
			if len(pts) > 4 {
				cols = 2
			}
			per := (len(pts) + cols - 1) / cols
			gap := in(0.5)
			colW := (cw - gap*int64(cols-1)) / int64(cols)
			areaH := in(4.15)
			rowH := areaH / int64(max(per, 3))
			var all []string
			for _, x := range pts {
				h, b := head(x)
				all = append(all, strings.TrimSpace(h+" "+b))
			}
			bpt := 20.0
			for _, x := range all {
				if v := fit([]string{x}, []float64{22, 21, 20, 19, 18, 17, 16, 15, 14, 13, 12}, t.BodyW, colW-in(0.9), rowH-in(0.15), 0); v < bpt {
					bpt = v
				}
			}
			for i, x := range pts {
				c, r := i/per, i%per
				bx, by := m+int64(c)*(colW+gap), in(2.35)+int64(r)*rowH
				h, body := head(x)
				runs := []run{txt(body, t.Body, bpt, false, t.Ink)}
				if h != "" {
					runs = []run{txt(h+"  ", t.Body, bpt, true, t.Ink), txt(body, t.Body, bpt, false, t.Mute)}
				}
				p.boxes = append(p.boxes,
					box{x: bx, y: by, w: colW, h: in(0.015), fill: t.Line},
					box{x: bx, y: by + in(0.14), w: in(0.42), h: in(0.42), fill: t.Accent, geom: "ellipse", anchor: "ctr", paras: one(txt(fmt.Sprint(i+1), t.Body, 12, true, t.AccentInk), "ctr")},
					box{x: bx + in(0.65), y: by + in(0.08), w: colW - in(0.65), h: rowH - in(0.1), anchor: "t", paras: []para{{runs: runs}}},
				)
			}
		}
		p.boxes = append(p.boxes, d.sigFooter(n, total, t.Mute)...)
		out = append(out, p)
	}

	// ---- closing ----
	n++
	end := page{bg: dark}
	end.boxes = append(end.boxes, box{x: -in(1.8), y: H - in(2.6), w: in(4.4), h: in(4.4), fill: t.Accent, geom: "ellipse"})
	end.boxes = append(end.boxes, d.mark(m, in(0.6), light)...)
	end.boxes = append(end.boxes, box{x: in(4.2), y: in(1.5), w: W - in(4.2) - m, h: in(2.1), anchor: "b", paras: one(txt("Thank you.", t.Head, 96, true, light), "")})
	end.boxes = append(end.boxes, box{x: in(4.2), y: in(3.7), w: in(1.3), h: in(0.09), fill: t.Accent})
	closing := []para{{after: 14, runs: []run{txt("Let’s build what’s next, together.", t.Body, 20, false, light)}}}
	for _, c := range d.Contact {
		if c = clean(c, 120); c != "" {
			closing = append(closing, para{after: 4, runs: []run{txt(c, t.Body, 15, false, "C9C3B8")}})
		}
	}
	end.boxes = append(end.boxes, box{x: in(4.2), y: in(4.0), w: W - in(4.2) - m, h: in(2.6), anchor: "t", paras: closing})
	out = append(out, end)
	return out
}
