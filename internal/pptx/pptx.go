// Package pptx writes simple, branded PowerPoint files (decks and Instagram
// carousels) from an outline, using only the standard library. The files
// open in PowerPoint, Keynote, Google Slides and LibreOffice, and Canva can
// import them as editable designs.
package pptx

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// Slide is one slide of the outline.
type Slide struct {
	Title  string   `json:"title"`
	Points []string `json:"points"`
}

// Deck is what to build.
type Deck struct {
	Title    string
	Label    string // small tag on the cover, e.g. "Proposal"
	Subtitle string // e.g. "Prepared for Sunrise Bakery"
	Footer   string // brand text on every slide, e.g. "AFTERMORPHE"
	Date     time.Time
	Carousel bool     // portrait 4:5 Instagram slides instead of a 16:9 deck
	Tagline  string   // under the cover of a Signature deck
	Contact  []string // lines on the closing slide of a Signature deck
	Theme    Theme
	Slides   []Slide
}

// Theme is a colour and type style. Colours are hex without '#'.
type Theme struct {
	Name                                  string
	BG, Ink, Mute, Accent, AccentInk, Bar string
	Head, Body                            string
	HeadW, BodyW                          float64 // average glyph width as a share of the font size, for fitting
	// Signature themes use the Aftermorphe layouts (see signature.go).
	Signature               bool
	Dark, Light, Card, Line string // cover background, text on dark, cards, rules
}

// Themes Studio offers.
var (
	Aftermorphe = Theme{Name: "aftermorphe", BG: "F6F3EC", Ink: "121212", Mute: "77726A", Accent: "FFD84D", AccentInk: "141312", Bar: "121212",
		Head: "Barlow Condensed", Body: "Inter", HeadW: 0.43, BodyW: 0.53,
		Signature: true, Dark: "141312", Light: "F6F3EC", Card: "FFFFFF", Line: "E2DCD0"}
	Clean = Theme{Name: "clean", BG: "FFFFFF", Ink: "1D2433", Mute: "667085", Accent: "2F5BEA", AccentInk: "FFFFFF", Bar: "2F5BEA",
		Head: "Inter", Body: "Inter", HeadW: 0.55, BodyW: 0.53}
	Midnight = Theme{Name: "midnight", BG: "141312", Ink: "F3EFE7", Mute: "A19C93", Accent: "FFD84D", AccentInk: "141312", Bar: "FFD84D",
		Head: "Barlow Condensed", Body: "Inter", HeadW: 0.43, BodyW: 0.53,
		Signature: true, Dark: "0A0909", Light: "F3EFE7", Card: "201E1C", Line: "34312D"}
)

// ThemeNamed returns a theme by name (Aftermorphe by default).
func ThemeNamed(n string) Theme {
	switch n {
	case "clean":
		return Clean
	case "midnight":
		return Midnight
	}
	return Aftermorphe
}

const emu = 914400 // per inch

// Limits keep files sane.
const (
	MaxSlides = 30
	MaxPoints = 8
	maxText   = 400
)

func clean(s string, n int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' && r != '\t' || r == 0xFFFE || r == 0xFFFF || (r >= 0xD800 && r <= 0xDFFF) {
			return -1
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n-1]) + "…"
	}
	return s
}

func bulletless(s string) string {
	return strings.TrimLeft(s, "-•*–— \t")
}

func xmlEsc(s string) string {
	var b bytes.Buffer
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ---- text fitting ----

// lines estimates how many lines text takes at size pt in a box w EMU wide.
func lines(text string, pt, glyph float64, w int64) int {
	perLine := float64(w) / emu * 72 / (pt * glyph)
	if perLine < 1 {
		perLine = 1
	}
	n := 0
	for _, para := range strings.Split(text, "\n") {
		words := strings.Fields(para)
		cur, l := 0.0, 1
		for _, wd := range words {
			wl := float64(len([]rune(wd)))
			if cur > 0 && cur+1+wl > perLine {
				l++
				cur = wl
			} else if cur > 0 {
				cur += 1 + wl
			} else {
				cur = wl
			}
		}
		n += l
	}
	return n
}

// fit picks the largest size (points) at which paras fit the box.
func fit(paras []string, sizes []float64, glyph float64, w, h int64, gap float64) float64 {
	for _, pt := range sizes {
		height := 0.0
		for i, p := range paras {
			height += float64(lines(p, pt, glyph, w)) * pt * 1.18
			if i > 0 {
				height += gap * pt
			}
		}
		if height*emu/72 <= float64(h)*0.94 {
			return pt
		}
	}
	return sizes[len(sizes)-1]
}

// ---- shapes ----

type run struct {
	text  string
	font  string
	pt    float64
	bold  bool
	color string
	spc   int // letter spacing, hundredths of a point
}

type para struct {
	runs   []run
	bullet string // bullet colour; empty for no bullet
	after  float64
	align  string
}

type box struct {
	x, y, w, h int64
	fill       string
	geom       string
	anchor     string
	inset      int64
	paras      []para
}

func (b box) xml(id int) string {
	var s strings.Builder
	geom := b.geom
	if geom == "" {
		geom = "rect"
	}
	fmt.Fprintf(&s, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Shape %d"/><p:cNvSpPr%s/><p:nvPr/></p:nvSpPr>`, id, id, map[bool]string{true: ` txBox="1"`, false: ""}[len(b.paras) > 0 && b.fill == ""])
	fmt.Fprintf(&s, `<p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="%s"><a:avLst/></a:prstGeom>`, b.x, b.y, b.w, b.h, geom)
	if b.fill != "" {
		fmt.Fprintf(&s, `<a:solidFill><a:srgbClr val="%s"/></a:solidFill>`, b.fill)
	} else {
		s.WriteString(`<a:noFill/>`)
	}
	s.WriteString(`<a:ln><a:noFill/></a:ln></p:spPr>`)
	anchor := b.anchor
	if anchor == "" {
		anchor = "t"
	}
	fmt.Fprintf(&s, `<p:txBody><a:bodyPr wrap="square" lIns="%d" tIns="%d" rIns="%d" bIns="%d" anchor="%s" rtlCol="0"><a:normAutofit/></a:bodyPr><a:lstStyle/>`, b.inset, b.inset, b.inset, b.inset, anchor)
	if len(b.paras) == 0 {
		s.WriteString(`<a:p><a:endParaRPr lang="en-US" dirty="0"/></a:p>`)
	}
	for _, p := range b.paras {
		s.WriteString(`<a:p>`)
		algn := ""
		if p.align != "" {
			algn = fmt.Sprintf(` algn="%s"`, p.align)
		}
		if p.bullet != "" {
			pt := 18.0
			if len(p.runs) > 0 {
				pt = p.runs[0].pt
			}
			ind := int64(pt * 1.15 / 72 * emu)
			fmt.Fprintf(&s, `<a:pPr marL="%d" indent="%d"%s><a:lnSpc><a:spcPct val="105000"/></a:lnSpc><a:spcAft><a:spcPts val="%d"/></a:spcAft><a:buClr><a:srgbClr val="%s"/></a:buClr><a:buFont typeface="Arial"/><a:buChar char="&#8226;"/></a:pPr>`,
				ind, -ind, algn, int(p.after*100), p.bullet)
		} else {
			fmt.Fprintf(&s, `<a:pPr%s><a:lnSpc><a:spcPct val="95000"/></a:lnSpc><a:spcAft><a:spcPts val="%d"/></a:spcAft><a:buNone/></a:pPr>`, algn, int(p.after*100))
		}
		for _, r := range p.runs {
			b := ""
			if r.bold {
				b = ` b="1"`
			}
			spc := ""
			if r.spc != 0 {
				spc = fmt.Sprintf(` spc="%d"`, r.spc)
			}
			fmt.Fprintf(&s, `<a:r><a:rPr lang="en-US" sz="%d"%s%s dirty="0"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:latin typeface="%s"/><a:cs typeface="%s"/></a:rPr><a:t>%s</a:t></a:r>`,
				int(math.Round(r.pt*100)), b, spc, r.color, xmlEsc(r.font), xmlEsc(r.font), xmlEsc(r.text))
		}
		s.WriteString(`</a:p>`)
	}
	s.WriteString(`</p:txBody></p:sp>`)
	return s.String()
}

func in(v float64) int64 { return int64(v * emu) }

// ---- layout ----

type page struct {
	bg    string
	boxes []box
}

func (d Deck) pages() []page {
	if d.Carousel {
		return d.carousel()
	}
	return d.presentation()
}

func (d Deck) footer(t Theme, W, H int64, n, total int, color string, pt float64) []box {
	m := in(0.8)
	if d.Carousel {
		m = in(0.9)
	}
	y := H - m/2 - in(0.45)
	out := []box{}
	if d.Footer != "" {
		out = append(out, box{x: m, y: y, w: W/2 - m, h: in(0.45), anchor: "ctr", paras: []para{{runs: []run{{text: d.Footer, font: t.Head, pt: pt, bold: true, color: color, spc: 150}}}}})
	}
	if total > 0 {
		out = append(out, box{x: W / 2, y: y, w: W/2 - m, h: in(0.45), anchor: "ctr", paras: []para{{align: "r", runs: []run{{text: fmt.Sprintf("%d / %d", n, total), font: t.Body, pt: pt, color: color}}}}})
	}
	return out
}

func (d Deck) presentation() []page {
	t := d.Theme
	if t.Signature {
		return d.signature()
	}
	W, H := in(13.333), in(7.5)
	m := in(0.8)
	total := len(d.Slides) + 1
	var out []page

	// cover
	cw := W - 2*m
	title := clean(d.Title, 140)
	tpt := fit([]string{title}, []float64{66, 60, 54, 48, 42, 36}, t.HeadW, cw, in(2.7), 0)
	cover := page{bg: t.BG}
	cover.boxes = append(cover.boxes, box{x: 0, y: 0, w: in(0.28), h: H, fill: t.Accent})
	if d.Label != "" {
		lab := strings.ToUpper(clean(d.Label, 40))
		cover.boxes = append(cover.boxes, box{x: m, y: in(0.85), w: in(0.2 + float64(len([]rune(lab)))*0.13), h: in(0.42), fill: t.Accent, geom: "roundRect", anchor: "ctr", inset: in(0.06),
			paras: []para{{align: "ctr", runs: []run{{text: lab, font: t.Body, pt: 12, bold: true, color: t.AccentInk, spc: 100}}}}})
	}
	cover.boxes = append(cover.boxes, box{x: m, y: in(1.7), w: cw, h: in(2.9), anchor: "b", paras: []para{{runs: []run{{text: title, font: t.Head, pt: tpt, bold: true, color: t.Ink}}}}})
	sub := []para{}
	if d.Subtitle != "" {
		sub = append(sub, para{after: 4, runs: []run{{text: clean(d.Subtitle, 160), font: t.Body, pt: 20, color: t.Ink}}})
	}
	if !d.Date.IsZero() {
		sub = append(sub, para{runs: []run{{text: d.Date.Format("2 January 2006"), font: t.Body, pt: 14, color: t.Mute}}})
	}
	cover.boxes = append(cover.boxes, box{x: m, y: in(4.85), w: cw, h: in(1.2), paras: sub})
	cover.boxes = append(cover.boxes, d.footer(t, W, H, 0, 0, t.Mute, 12)...)
	out = append(out, cover)

	for i, s := range d.Slides {
		p := page{bg: t.BG}
		n := i + 2
		st := clean(s.Title, 120)
		pts := points(s.Points)
		p.boxes = append(p.boxes, box{x: m, y: in(0.62), w: in(0.55), h: in(0.07), fill: t.Bar})
		p.boxes = append(p.boxes, box{x: m + in(0.7), y: in(0.45), w: in(3), h: in(0.4), anchor: "ctr", paras: []para{{runs: []run{{text: fmt.Sprintf("%02d", n), font: t.Body, pt: 12, bold: true, color: t.Mute, spc: 100}}}}})
		if len(pts) == 0 { // section divider
			hpt := fit([]string{st}, []float64{60, 54, 48, 42, 36}, t.HeadW, cw, in(4.2), 0)
			p.boxes = append(p.boxes, box{x: m, y: in(1.3), w: cw, h: in(4.6), anchor: "ctr", paras: []para{{runs: []run{{text: st, font: t.Head, pt: hpt, bold: true, color: t.Ink}}}}})
		} else {
			hpt := fit([]string{st}, []float64{44, 40, 36, 32, 28}, t.HeadW, cw, in(1.35), 0)
			p.boxes = append(p.boxes, box{x: m, y: in(1.0), w: cw, h: in(1.45), anchor: "t", paras: []para{{runs: []run{{text: st, font: t.Head, pt: hpt, bold: true, color: t.Ink}}}}})
			bw, bh := cw-in(0.4), in(4.05)
			bpt := fit(pts, []float64{28, 26, 24, 22, 20, 18, 16, 14}, t.BodyW, bw, bh, 0.55)
			var ps []para
			for _, x := range pts {
				ps = append(ps, para{bullet: t.Bar, after: bpt * 0.55, runs: []run{{text: x, font: t.Body, pt: bpt, color: t.Ink}}})
			}
			p.boxes = append(p.boxes, box{x: m, y: in(2.55), w: cw, h: bh, paras: ps})
		}
		p.boxes = append(p.boxes, d.footer(t, W, H, n, total, t.Mute, 11)...)
		out = append(out, p)
	}
	return out
}

func points(in []string) []string {
	var out []string
	for _, p := range in {
		if p = clean(bulletless(p), maxText); p != "" {
			out = append(out, p)
		}
		if len(out) == MaxPoints {
			break
		}
	}
	return out
}

func (d Deck) carousel() []page {
	t := d.Theme
	W, H := in(11.25), in(14.0625) // 1080 × 1350 px at 96 dpi
	m := in(0.9)
	cw := W - 2*m
	total := len(d.Slides)
	var out []page
	for i, s := range d.Slides {
		first, last := i == 0, i == total-1 && total > 1
		bg, ink, mute := t.BG, t.Ink, t.Mute
		if first || last {
			bg, ink, mute = t.Accent, t.AccentInk, t.AccentInk
		}
		p := page{bg: bg}
		st := clean(s.Title, 120)
		pts := points(s.Points)
		if !first {
			p.boxes = append(p.boxes, box{x: m, y: in(0.9), w: in(3), h: in(0.6), anchor: "ctr", paras: []para{{runs: []run{{text: fmt.Sprintf("%02d / %02d", i+1, total), font: t.Body, pt: 20, bold: true, color: mute, spc: 100}}}}})
		}
		if first {
			hpt := fit([]string{st}, []float64{110, 100, 92, 84, 76, 68, 60}, t.HeadW, cw, in(6.5), 0)
			p.boxes = append(p.boxes, box{x: m, y: in(2.2), w: cw, h: in(6.8), anchor: "b", paras: []para{{runs: []run{{text: st, font: t.Head, pt: hpt, bold: true, color: ink}}}}})
			if len(pts) > 0 {
				spt := fit([]string{strings.Join(pts, "\n")}, []float64{36, 32, 28, 24}, t.BodyW, cw, in(3.0), 0.3)
				var ps []para
				for _, x := range pts {
					ps = append(ps, para{after: spt * 0.3, runs: []run{{text: x, font: t.Body, pt: spt, color: ink}}})
				}
				p.boxes = append(p.boxes, box{x: m, y: in(9.4), w: cw, h: in(3.0), paras: ps})
			}
		} else {
			hpt := fit([]string{st}, []float64{84, 76, 68, 60, 54, 48}, t.HeadW, cw, in(3.6), 0)
			p.boxes = append(p.boxes, box{x: m, y: in(1.9), w: cw, h: in(3.8), anchor: "b", paras: []para{{runs: []run{{text: st, font: t.Head, pt: hpt, bold: true, color: ink}}}}})
			p.boxes = append(p.boxes, box{x: m, y: in(6.05), w: in(1.1), h: in(0.1), fill: map[bool]string{true: t.AccentInk, false: t.Bar}[last]})
			if len(pts) > 0 {
				bh := in(5.6)
				bpt := fit(pts, []float64{40, 36, 32, 30, 28, 26, 24}, t.BodyW, cw-in(0.5), bh, 0.5)
				var ps []para
				for _, x := range pts {
					pp := para{after: bpt * 0.5, runs: []run{{text: x, font: t.Body, pt: bpt, color: ink}}}
					if len(pts) > 1 {
						pp.bullet = map[bool]string{true: t.AccentInk, false: t.Bar}[last]
					}
					ps = append(ps, pp)
				}
				p.boxes = append(p.boxes, box{x: m, y: in(6.55), w: cw, h: bh, paras: ps})
			}
		}
		p.boxes = append(p.boxes, d.footer(t, W, H, 0, 0, mute, 18)...)
		out = append(out, p)
	}
	return out
}

// ---- package ----

const (
	nsA = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"`
	nsR = `xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	nsP = `xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`
	hdr = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	rel = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	grp = `<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`
)

func rels(items ...[2]string) string {
	var s strings.Builder
	s.WriteString(hdr + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i, it := range items {
		fmt.Fprintf(&s, `<Relationship Id="rId%d" Type="%s" Target="%s"/>`, i+1, it[0], it[1])
	}
	s.WriteString(`</Relationships>`)
	return s.String()
}

func (d Deck) theme() string {
	t := d.Theme
	c := func(tag, v string) string { return fmt.Sprintf(`<a:%s><a:srgbClr val="%s"/></a:%s>`, tag, v, tag) }
	fill := `<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>`
	ln := `<a:ln w="6350"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>`
	eff := `<a:effectStyle><a:effectLst/></a:effectStyle>`
	return hdr + `<a:theme ` + nsA + ` name="` + xmlEsc(t.Name) + `"><a:themeElements><a:clrScheme name="` + xmlEsc(t.Name) + `">` +
		c("dk1", t.Ink) + c("lt1", "FFFFFF") + c("dk2", t.Ink) + c("lt2", t.BG) +
		c("accent1", t.Accent) + c("accent2", t.Bar) + c("accent3", t.Mute) + c("accent4", "F7C0CE") + c("accent5", "C9CDF3") + c("accent6", "C6DEA8") +
		c("hlink", "2F5BEA") + c("folHlink", "6B4EAA") + `</a:clrScheme>` +
		`<a:fontScheme name="` + xmlEsc(t.Name) + `"><a:majorFont><a:latin typeface="` + xmlEsc(t.Head) + `"/><a:ea typeface=""/><a:cs typeface=""/></a:majorFont><a:minorFont><a:latin typeface="` + xmlEsc(t.Body) + `"/><a:ea typeface=""/><a:cs typeface=""/></a:minorFont></a:fontScheme>` +
		`<a:fmtScheme name="Studio"><a:fillStyleLst>` + fill + fill + fill + `</a:fillStyleLst><a:lnStyleLst>` + ln + ln + ln + `</a:lnStyleLst><a:effectStyleLst>` + eff + eff + eff + `</a:effectStyleLst><a:bgFillStyleLst>` + fill + fill + fill + `</a:bgFillStyleLst></a:fmtScheme>` +
		`</a:themeElements><a:objectDefaults/><a:extraClrSchemeLst/></a:theme>`
}

// Build returns the .pptx file.
func Build(d Deck) ([]byte, error) {
	if len(d.Slides) == 0 {
		return nil, errors.New("the outline has no slides")
	}
	if len(d.Slides) > MaxSlides {
		d.Slides = d.Slides[:MaxSlides]
	}
	if d.Theme.Head == "" {
		d.Theme = Aftermorphe
	}
	if d.Title = clean(d.Title, 140); d.Title == "" {
		d.Title = "Untitled"
	}
	pages := d.pages()
	W, H := d.size()

	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	put := func(name, body string) error {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(body))
		return err
	}

	var ct strings.Builder
	ct.WriteString(hdr + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>`)
	ct.WriteString(`<Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/>`)
	ct.WriteString(`<Override PartName="/ppt/slideMasters/slideMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml"/>`)
	ct.WriteString(`<Override PartName="/ppt/slideLayouts/slideLayout1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml"/>`)
	ct.WriteString(`<Override PartName="/ppt/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>`)
	for i := range pages {
		fmt.Fprintf(&ct, `<Override PartName="/ppt/slides/slide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>`, i+1)
	}
	ct.WriteString(`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/><Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/></Types>`)

	date := d.Date
	if date.IsZero() {
		date = time.Now()
	}
	files := [][2]string{
		{"[Content_Types].xml", ct.String()},
		{"_rels/.rels", rels([2]string{rel + "officeDocument", "ppt/presentation.xml"}, [2]string{"http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties", "docProps/core.xml"}, [2]string{rel + "extended-properties", "docProps/app.xml"})},
		{"docProps/core.xml", hdr + `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><dc:title>` + xmlEsc(d.Title) + `</dc:title><dc:creator>Aftermorphe Studio</dc:creator><dcterms:created xsi:type="dcterms:W3CDTF">` + date.UTC().Format(time.RFC3339) + `</dcterms:created></cp:coreProperties>`},
		{"docProps/app.xml", hdr + fmt.Sprintf(`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"><Application>Aftermorphe Studio</Application><Slides>%d</Slides></Properties>`, len(pages))},
		{"ppt/theme/theme1.xml", d.theme()},
		{"ppt/slideMasters/slideMaster1.xml", hdr + `<p:sldMaster ` + nsA + ` ` + nsR + ` ` + nsP + `><p:cSld><p:bg><p:bgPr><a:solidFill><a:srgbClr val="` + d.Theme.BG + `"/></a:solidFill><a:effectLst/></p:bgPr></p:bg><p:spTree>` + grp + `</p:spTree></p:cSld><p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/><p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst><p:txStyles><p:titleStyle><a:lvl1pPr><a:defRPr sz="4400"/></a:lvl1pPr></p:titleStyle><p:bodyStyle><a:lvl1pPr><a:defRPr sz="2000"/></a:lvl1pPr></p:bodyStyle><p:otherStyle><a:lvl1pPr><a:defRPr sz="1800"/></a:lvl1pPr></p:otherStyle></p:txStyles></p:sldMaster>`},
		{"ppt/slideMasters/_rels/slideMaster1.xml.rels", rels([2]string{rel + "slideLayout", "../slideLayouts/slideLayout1.xml"}, [2]string{rel + "theme", "../theme/theme1.xml"})},
		{"ppt/slideLayouts/slideLayout1.xml", hdr + `<p:sldLayout ` + nsA + ` ` + nsR + ` ` + nsP + ` type="blank" preserve="1"><p:cSld name="Blank"><p:spTree>` + grp + `</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`},
		{"ppt/slideLayouts/_rels/slideLayout1.xml.rels", rels([2]string{rel + "slideMaster", "../slideMasters/slideMaster1.xml"})},
	}

	var pres, prel strings.Builder
	pres.WriteString(hdr + `<p:presentation ` + nsA + ` ` + nsR + ` ` + nsP + ` saveSubsetFonts="1"><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst><p:sldIdLst>`)
	items := [][2]string{{rel + "slideMaster", "slideMasters/slideMaster1.xml"}, {rel + "theme", "theme/theme1.xml"}}
	for i, pg := range pages {
		fmt.Fprintf(&pres, `<p:sldId id="%d" r:id="rId%d"/>`, 256+i, i+3)
		items = append(items, [2]string{rel + "slide", fmt.Sprintf("slides/slide%d.xml", i+1)})
		var s strings.Builder
		s.WriteString(hdr + `<p:sld ` + nsA + ` ` + nsR + ` ` + nsP + `><p:cSld><p:bg><p:bgPr><a:solidFill><a:srgbClr val="` + pg.bg + `"/></a:solidFill><a:effectLst/></p:bgPr></p:bg><p:spTree>` + grp)
		for j, b := range pg.boxes {
			s.WriteString(b.xml(j + 2))
		}
		s.WriteString(`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`)
		files = append(files, [2]string{fmt.Sprintf("ppt/slides/slide%d.xml", i+1), s.String()},
			[2]string{fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", i+1), rels([2]string{rel + "slideLayout", "../slideLayouts/slideLayout1.xml"})})
	}
	fmt.Fprintf(&pres, `</p:sldIdLst><p:sldSz cx="%d" cy="%d"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`, W, H)
	prel.WriteString(rels(items...))
	files = append(files, [2]string{"ppt/presentation.xml", pres.String()}, [2]string{"ppt/_rels/presentation.xml.rels", prel.String()})

	for _, f := range files {
		if err := put(f[0], f[1]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// FileName is a safe file name for the deck.
func FileName(title string) string {
	s := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == ' ', r == '-', r == '_', r == '.':
			return r
		case r > 127 && r != 0xFFFD:
			return r
		}
		return -1
	}, title)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	if s == "" {
		s = "Deck"
	}
	return s + ".pptx"
}

// size is the slide size in EMU.
func (d Deck) size() (int64, int64) {
	if d.Carousel {
		return in(11.25), in(14.0625)
	}
	return in(13.333), in(7.5)
}

// PreviewRun, PreviewPara, PreviewBox and PreviewPage describe the slides
// exactly as Build lays them out, so Studio can draw a preview in the browser
// before anything is downloaded or saved. Positions are fractions of the
// slide; text sizes are in points on a slide PreviewDeck.WidthPt wide.
type PreviewRun struct {
	Text    string  `json:"t"`
	Font    string  `json:"f"`
	Pt      float64 `json:"pt"`
	Bold    bool    `json:"b,omitempty"`
	Color   string  `json:"c"`
	Spacing float64 `json:"spc,omitempty"` // points
}
type PreviewPara struct {
	Runs   []PreviewRun `json:"runs"`
	Bullet string       `json:"bullet,omitempty"`
	After  float64      `json:"after,omitempty"`
	Align  string       `json:"align,omitempty"`
}
type PreviewBox struct {
	Rect   [4]float64    `json:"r"` // x, y, w, h as fractions
	Fill   string        `json:"fill,omitempty"`
	Geom   string        `json:"geom,omitempty"`
	Anchor string        `json:"anchor,omitempty"`
	Inset  float64       `json:"inset,omitempty"` // points
	Paras  []PreviewPara `json:"paras,omitempty"`
}
type PreviewPage struct {
	BG    string       `json:"bg"`
	Boxes []PreviewBox `json:"boxes"`
}
type PreviewDeck struct {
	WidthPt  float64       `json:"widthPt"`
	HeightPt float64       `json:"heightPt"`
	Fonts    [2]string     `json:"fonts"` // heading, body
	Pages    []PreviewPage `json:"pages"`
}

// Preview lays the deck out as Build would and returns the pages.
func Preview(d Deck) (PreviewDeck, error) {
	if len(d.Slides) == 0 {
		return PreviewDeck{}, errors.New("the outline has no slides")
	}
	if len(d.Slides) > MaxSlides {
		d.Slides = d.Slides[:MaxSlides]
	}
	if d.Theme.Head == "" {
		d.Theme = Aftermorphe
	}
	if d.Title = clean(d.Title, 140); d.Title == "" {
		d.Title = "Untitled"
	}
	W, H := d.size()
	out := PreviewDeck{WidthPt: float64(W) / emu * 72, HeightPt: float64(H) / emu * 72, Fonts: [2]string{d.Theme.Head, d.Theme.Body}}
	for _, pg := range d.pages() {
		pp := PreviewPage{BG: pg.bg}
		for _, b := range pg.boxes {
			pb := PreviewBox{Rect: [4]float64{float64(b.x) / float64(W), float64(b.y) / float64(H), float64(b.w) / float64(W), float64(b.h) / float64(H)},
				Fill: b.fill, Geom: b.geom, Anchor: b.anchor, Inset: float64(b.inset) / emu * 72}
			for _, p := range b.paras {
				q := PreviewPara{Bullet: p.bullet, After: p.after, Align: p.align}
				for _, r := range p.runs {
					q.Runs = append(q.Runs, PreviewRun{Text: r.text, Font: r.font, Pt: r.pt, Bold: r.bold, Color: r.color, Spacing: float64(r.spc) / 100})
				}
				pb.Paras = append(pb.Paras, q)
			}
			pp.Boxes = append(pp.Boxes, pb)
		}
		out.Pages = append(out.Pages, pp)
	}
	return out, nil
}
