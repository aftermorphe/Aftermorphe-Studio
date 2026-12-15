package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/pptx"
)

const pptxMime = "application/vnd.openxmlformats-officedocument.presentationml.presentation"

type deckType struct {
	Key, Label string
	Carousel   bool
	Skill      string
	Short      string
}

var deckTypes = []deckType{
	{"proposal", coll.DesignTypes[0], false, "b-proposal", "Proposal"},
	{"plan", coll.DesignTypes[1], false, "b-bizplan", "Business plan"},
	{"services", coll.DesignTypes[2], false, "b-bizplan", "Services"},
	{"report", coll.DesignTypes[3], false, "b-report", "Monthly report"},
	{"carousel", coll.DesignTypes[4], true, "b-carousel", "Carousel"},
}

func deckTypeFor(k string) deckType {
	for _, d := range deckTypes {
		if d.Key == k {
			return d
		}
	}
	return deckTypes[0]
}

type slideIn struct {
	Title  string   `json:"title"`
	Points []string `json:"points"`
}

func cleanSlides(in []slideIn) []slideIn {
	out := []slideIn{}
	for _, s := range in {
		t := strings.TrimSpace(clipStr(s.Title, 160))
		var pts []string
		for _, p := range s.Points {
			if p = strings.TrimSpace(clipStr(p, 400)); p != "" && len(pts) < pptx.MaxPoints {
				pts = append(pts, p)
			}
		}
		if t == "" && len(pts) == 0 {
			continue
		}
		out = append(out, slideIn{Title: t, Points: pts})
		if len(out) == pptx.MaxSlides {
			break
		}
	}
	return out
}

// deckIn is an edited outline ready to build.
type deckIn struct {
	Title    string    `json:"title"`
	Type     string    `json:"type"`
	Client   string    `json:"client"`
	Theme    string    `json:"theme"`
	Sections []slideIn `json:"sections"`
}

func (d deckIn) deck() (pptx.Deck, deckType, error) {
	dt := deckTypeFor(d.Type)
	sl := cleanSlides(d.Sections)
	if len(sl) == 0 {
		return pptx.Deck{}, dt, errors.New("Add at least one slide first.")
	}
	title := strings.TrimSpace(clipStr(d.Title, 140))
	if title == "" {
		title = dt.Label
	}
	client := strings.TrimSpace(clipStr(d.Client, 120))
	sub, footer := "By Aftermorphe", "AFTERMORPHE"
	if client != "" {
		sub = "Prepared for " + client + " by Aftermorphe"
	}
	if dt.Carousel && client != "" {
		footer = strings.ToUpper(client)
	}
	out := pptx.Deck{Title: title, Label: dt.Short, Subtitle: sub, Footer: footer, Date: time.Now().In(ist), Carousel: dt.Carousel, Theme: pptx.ThemeNamed(d.Theme)}
	for _, s := range sl {
		out.Slides = append(out.Slides, pptx.Slide{Title: s.Title, Points: s.Points})
	}
	return out, dt, nil
}

func (s *server) buildDeck(w http.ResponseWriter, r *http.Request) (deckIn, pptx.Deck, deckType, []byte, bool) {
	var in deckIn
	if err := readJSON(w, r, &in, 512<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return in, pptx.Deck{}, deckType{}, nil, false
	}
	d, dt, err := in.deck()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return in, d, dt, nil, false
	}
	s.brandDeck(&d)
	b, err := pptx.Build(d)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return in, d, dt, nil, false
	}
	return in, d, dt, b, true
}

// brandDeck adds the agency's tagline and contact lines (from Business
// details) for the cover and the closing slide.
func (s *server) brandDeck(d *pptx.Deck) {
	b := s.bizRec()
	d.Tagline = "Your brand, after the morph."
	var c []string
	for _, v := range []string{str(b["email"]), str(b["phone"]), strings.TrimPrefix(strings.TrimPrefix(strings.TrimSuffix(s.PublicURL, "/"), "https://"), "http://")} {
		if v = strings.TrimSpace(v); v != "" && !strings.Contains(v, "localhost") {
			c = append(c, v)
		}
	}
	d.Contact = c
}

// deckPreview lays the outline out exactly as the PowerPoint would and
// returns the pages, so Studio can show the slides before downloading.
func (s *server) deckPreview(w http.ResponseWriter, r *http.Request) {
	var in deckIn
	if err := readJSON(w, r, &in, 512<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	d, _, err := in.deck()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.brandDeck(&d)
	p, err := pptx.Preview(d)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, p)
}

// ---- build ----

func (s *server) deckPPTX(w http.ResponseWriter, r *http.Request) {
	_, d, _, b, ok := s.buildDeck(w, r)
	if !ok {
		return
	}
	name := pptx.FileName(d.Title)
	w.Header().Set("Content-Type", pptxMime)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, strings.Map(func(r rune) rune {
		if r > 127 || r == '"' {
			return '_'
		}
		return r
	}, name), url.PathEscape(name)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func (s *server) saveDesign(ctx context.Context, in deckIn, dt deckType, slides int, designID, file string) coll.Rec {
	rec := coll.Rec{"title": clipStr(strings.TrimSpace(in.Title), 120), "client": clipStr(strings.TrimSpace(in.Client), 120), "type": dt.Label,
		"slides": float64(slides), "created": time.Now().In(ist).Format("2006-01-02")}
	if rec["title"] == "" {
		rec["title"] = dt.Label
	}
	if designID != "" {
		rec["designId"] = designID
	}
	if file != "" {
		rec["file"] = file
	}
	out, err := s.Coll.Create(ctx, "designs", rec)
	if err != nil {
		s.Log.Warn("saving design record", "err", err)
		return rec
	}
	return out
}

func slideCount(d pptx.Deck) int {
	if d.Carousel {
		return len(d.Slides)
	}
	return len(d.Slides) + 1
}

func (s *server) deckDrive(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	in, d, dt, b, ok := s.buildDeck(w, r)
	if !ok {
		return
	}
	f, err := s.saveMedia(r.Context(), in.Client, "docs", pptx.FileName(d.Title), pptxMime, bytes.NewReader(b))
	if err != nil {
		s.googleErr(w, err)
		return
	}
	rec := s.saveDesign(r.Context(), in, dt, slideCount(d), "", f.Link)
	writeJSON(w, http.StatusOK, map[string]any{"file": f, "design": rec})
}
