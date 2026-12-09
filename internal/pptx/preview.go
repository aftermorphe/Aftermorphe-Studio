package pptx

// Preview describes the slides exactly as Build lays them out, so Studio can
// draw them on the page while the outline is being written. Positions and
// sizes are fractions of the slide; font sizes are in points.

// PreviewDeck is the whole deck.
type PreviewDeck struct {
	W      float64       `json:"w"` // slide size in points
	H      float64       `json:"h"`
	Slides []PreviewPage `json:"slides"`
}

// PreviewPage is one slide.
type PreviewPage struct {
	BG    string       `json:"bg"`
	Boxes []PreviewBox `json:"boxes"`
}

// PreviewBox is a shape, with text or not.
type PreviewBox struct {
	X      float64       `json:"x"`
	Y      float64       `json:"y"`
	W      float64       `json:"w"`
	H      float64       `json:"h"`
	Fill   string        `json:"fill,omitempty"`
	Geom   string        `json:"geom,omitempty"` // rect, roundRect or ellipse
	Anchor string        `json:"anchor,omitempty"`
	Inset  float64       `json:"inset,omitempty"` // points
	Paras  []PreviewPara `json:"paras,omitempty"`
}

// PreviewPara is a paragraph.
type PreviewPara struct {
	Align  string       `json:"align,omitempty"`
	Bullet string       `json:"bullet,omitempty"` // bullet colour
	After  float64      `json:"after,omitempty"`  // space after, points
	Runs   []PreviewRun `json:"runs"`
}

// PreviewRun is a span of text in one style.
type PreviewRun struct {
	Text    string  `json:"text"`
	Font    string  `json:"font"`
	Pt      float64 `json:"pt"`
	Bold    bool    `json:"bold,omitempty"`
	Color   string  `json:"color"`
	Spacing float64 `json:"spacing,omitempty"` // letter spacing, points
}

// Preview returns the slide layout for d.
func Preview(d Deck) (PreviewDeck, error) {
	d, err := d.prep()
	if err != nil {
		return PreviewDeck{}, err
	}
	W, H := in(13.333), in(7.5)
	if d.Carousel {
		W, H = in(11.25), in(14.0625)
	}
	pt := func(v int64) float64 { return float64(v) / emu * 72 }
	out := PreviewDeck{W: pt(W), H: pt(H)}
	for _, pg := range d.pages() {
		p := PreviewPage{BG: pg.bg}
		for _, b := range pg.boxes {
			geom := b.geom
			if geom == "" {
				geom = "rect"
			}
			pb := PreviewBox{X: float64(b.x) / float64(W), Y: float64(b.y) / float64(H), W: float64(b.w) / float64(W), H: float64(b.h) / float64(H),
				Fill: b.fill, Geom: geom, Anchor: b.anchor, Inset: pt(b.inset)}
			for _, pa := range b.paras {
				pp := PreviewPara{Align: pa.align, Bullet: pa.bullet, After: pa.after}
				for _, r := range pa.runs {
					pp.Runs = append(pp.Runs, PreviewRun{Text: r.text, Font: r.font, Pt: r.pt, Bold: r.bold, Color: r.color, Spacing: float64(r.spc) / 100})
				}
				pb.Paras = append(pb.Paras, pp)
			}
			p.Boxes = append(p.Boxes, pb)
		}
		out.Slides = append(out.Slides, p)
	}
	return out, nil
}
