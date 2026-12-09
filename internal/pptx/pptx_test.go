package pptx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func sample(carousel bool) Deck {
	return Deck{
		Title: "Growth plan for Sunrise Bakery & Café <Kolkata>", Label: "Proposal", Subtitle: "Prepared for Sunrise Bakery by Aftermorphe",
		Footer: "AFTERMORPHE", Date: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), Carousel: carousel, Theme: Aftermorphe,
		Slides: []Slide{
			{Title: "Where you are today", Points: []string{"- 2,400 Instagram followers, posting twice a month", "• No Google Business Profile reviews strategy", "Walk-in sales flat since March"}},
			{Title: "Our approach"},
			{Title: "Deliverables per month", Points: []string{"8 carousels", "2 UGC ads", "4 SEO articles", "Monthly ads audit", strings.Repeat("A very long point that keeps going ", 8)}},
			{Title: "Next steps", Points: []string{"Kick-off call", "Access to ad accounts"}},
		},
	}
}

func TestBuildIsValidPackage(t *testing.T) {
	for _, car := range []bool{false, true} {
		b, err := Build(sample(car))
		if err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]bool{}
		for _, f := range z.File {
			names[f.Name] = true
			if !strings.HasSuffix(f.Name, ".xml") && !strings.HasSuffix(f.Name, ".rels") {
				continue
			}
			rc, _ := f.Open()
			data, _ := io.ReadAll(rc)
			rc.Close()
			d := xml.NewDecoder(bytes.NewReader(data))
			for {
				if _, err := d.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("%s: bad XML: %v", f.Name, err)
				}
			}
		}
		want := 6 // cover + 4 + closing (Signature)
		if car {
			want = 4
		}
		for _, n := range []string{"[Content_Types].xml", "ppt/presentation.xml", "ppt/theme/theme1.xml", "ppt/slideMasters/slideMaster1.xml", "ppt/slideLayouts/slideLayout1.xml"} {
			if !names[n] {
				t.Errorf("missing %s", n)
			}
		}
		for i := 1; i <= want; i++ {
			if !names["ppt/slides/slide"+itoa(i)+".xml"] || !names["ppt/slides/_rels/slide"+itoa(i)+".xml.rels"] {
				t.Errorf("carousel=%v missing slide %d", car, i)
			}
		}
		if names["ppt/slides/slide"+itoa(want+1)+".xml"] {
			t.Errorf("carousel=%v: too many slides", car)
		}
		if os.Getenv("PPTX_OUT") != "" {
			os.WriteFile(os.Getenv("PPTX_OUT")+map[bool]string{true: "-carousel", false: "-deck"}[car]+".pptx", b, 0o644)
		}
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestEscapingAndBullets(t *testing.T) {
	b, _ := Build(sample(false))
	z, _ := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	for _, f := range z.File {
		if f.Name == "ppt/slides/slide1.xml" {
			rc, _ := f.Open()
			data, _ := io.ReadAll(rc)
			s := string(data)
			if !strings.Contains(s, "&amp; Café &lt;Kolkata&gt;") {
				t.Error("title not escaped")
			}
		}
		if f.Name == "ppt/slides/slide2.xml" {
			rc, _ := f.Open()
			data, _ := io.ReadAll(rc)
			if strings.Contains(string(data), ">- 2,400") || strings.Contains(string(data), ">• No") {
				t.Error("typed bullets not stripped")
			}
		}
	}
}

func TestEmptyAndFileName(t *testing.T) {
	if _, err := Build(Deck{Title: "x"}); err == nil {
		t.Fatal("expected error for no slides")
	}
	if FileName(`Q1: plan/"final"?`) != "Q1 planfinal.pptx" || FileName("") != "Deck.pptx" {
		t.Fatalf("got %q", FileName(`Q1: plan/"final"?`))
	}
	if ThemeNamed("clean").Name != "clean" || ThemeNamed("zzz").Name != "aftermorphe" {
		t.Fatal("themes")
	}
}
