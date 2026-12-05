package audit

import (
	"context"
	"strings"
	"testing"
	"time"
)

const igCSV = "\xef\xbb\xbfPost ID,Account username,Account name,Description,Duration (sec),Publish time,Permalink,Post type,Views,Reach,Likes,Shares,Follows,Comments,Saves\n" +
	"1,tallyfield,Tallyfield,\"Which phone is worth it? 👇\nFull breakdown\n#phones #tech\",22,12/01/2026 19:30,https://instagram.com/reel/1,IG reel,5400,4000,300,40,12,25,90\n" +
	"2,tallyfield,Tallyfield,Comment LINK for the list,0,12/02/2026 10:00,https://instagram.com/p/2,IG carousel,2100,1500,120,10,3,8,60\n" +
	"3,tallyfield,Tallyfield,Morning,0,12/03/2026 08:00,https://instagram.com/p/3,IG image,700,500,20,1,0,2,3\n" +
	"4,tallyfield,Tallyfield,Budget picks under 20k,31,12/04/2026 20:15,https://instagram.com/reel/4,IG reel,8000,6200,500,90,30,40,150\n" +
	"5,tallyfield,Tallyfield,A story,0,12/04/2026 21:00,https://instagram.com/s/5,IG story,100,90,0,0,0,0,0\n"

const adsCSV = "Reporting starts,Reporting ends,Campaign name,Ad set name,Ad name,Amount spent (INR),Impressions,Reach,Frequency,Link clicks,CTR (link click-through rate),Purchases,Purchases conversion value\n" +
	"2026-11-01,2026-11-30,Sales,Broad,Video A,10000,200000,80000,2.5,3000,1.5,40,60000\n" +
	"2026-11-01,2026-11-30,Sales,Broad,Static B,8000,150000,30000,5,600,0.4,0,0\n" +
	"2026-11-01,2026-11-30,Traffic,LAL,Carousel C,2000,60000,40000,1.5,900,1.5,2,2600\n"

func TestParseInstagramCSV(t *testing.T) {
	d, err := ParseCSV("content.csv", []byte(igCSV))
	if err != nil {
		t.Fatal(err)
	}
	if d.Account.Username != "tallyfield" || len(d.Posts) != 4 {
		t.Fatalf("account %q, %d posts (stories are skipped)", d.Account.Username, len(d.Posts))
	}
	p := d.Posts[0]
	if p.Type != "REEL" || p.Reach != 4000 || p.Saves != 90 || p.DurationSec != 22 || p.Time.IsZero() {
		t.Fatalf("post %+v", p)
	}
	if d.Posts[1].Type != "CAROUSEL" || d.Posts[2].Type != "IMAGE" {
		t.Fatal("types")
	}
	if p.AvgWatchSec != -1 {
		t.Fatal("a missing column should read as unknown (-1)")
	}
}

func TestParseAdsCSV(t *testing.T) {
	d, err := ParseCSV("ads.csv", []byte(adsCSV))
	if err != nil {
		t.Fatal(err)
	}
	if d.Currency != "INR" || len(d.Ads) != 3 || d.Ads[0].Spend != 10000 || d.Ads[0].Clicks != 3000 || d.Ads[0].Revenue != 60000 || d.Ads[0].Purchases != 40 {
		t.Fatalf("%+v", d)
	}
	if _, err := ParseCSV("x.csv", []byte("a,b\n1,2\n")); err == nil {
		t.Fatal("an unknown export should be refused")
	}
}

func TestAnalyze(t *testing.T) {
	ig, _ := ParseCSV("content.csv", []byte(igCSV))
	ads, _ := ParseCSV("ads.csv", []byte(adsCSV))
	var d Dataset
	d.Merge(ig)
	d.Merge(ads)
	d.Merge(ig) // merging again must not duplicate
	if len(d.Posts) != 4 || len(d.Ads) != 3 {
		t.Fatalf("merge: %d posts, %d ads", len(d.Posts), len(d.Ads))
	}
	r := Analyze(d, time.Time{}, time.Time{})
	if r.Posts != 4 || r.Formats[0].Type != "REEL" || r.Formats[0].AvgReach != 5100 {
		t.Fatalf("formats %+v", r.Formats)
	}
	if r.ReelShare != 50 || r.Reels.Count != 2 {
		t.Fatalf("reels %v %+v", r.ReelShare, r.Reels)
	}
	if r.Top[0].ID != "4" || r.Top[0].Hook != "Budget picks under 20k" || r.Bottom[0].ID != "3" {
		t.Fatalf("top %+v bottom %+v", r.Top, r.Bottom)
	}
	if r.CTA[0].Count != 1 { // "Comment LINK" is a call to action
		t.Fatalf("cta %+v", r.CTA)
	}
	if r.Days[3].Label != "Thu" || r.Days[3].Count != 1 { // 3 Dec 2026 is a Thursday
		t.Fatalf("days %+v", r.Days)
	}
	if Hook("Which phone is worth it? 👇\nmore") != "Which phone is worth it? 👇" {
		t.Fatal("hook is the first line")
	}
	a := r.Ads
	if a == nil || a.Spend != 20000 || a.Revenue != 62600 || a.ROAS != 3.13 || a.Purchases != 42 {
		t.Fatalf("ads %+v", a)
	}
	if len(a.Waste) != 1 || a.Waste[0].Name != "Static B" || len(a.Fatigued) != 1 || a.Fatigued[0].Name != "Static B" {
		t.Fatalf("waste %+v fatigued %+v", a.Waste, a.Fatigued)
	}
	if a.Top[0].Name != "Video A" {
		t.Fatalf("top ads %+v", a.Top)
	}
}

func TestWriteupRoundTrip(t *testing.T) {
	ig, _ := ParseCSV("content.csv", []byte(igCSV))
	r := Analyze(ig, time.Time{}, time.Time{})
	var gotSys, gotPrompt string
	fake := func(ctx context.Context, sys, prompt string) (string, error) {
		gotSys, gotPrompt = sys, prompt
		return "```json\n{\"headline\":\"Reels carry the account\",\"summary\":\"S\",\"working\":[{\"title\":\"Reels\",\"detail\":\"5,100 reach\"}],\"recommendations\":[{\"priority\":\"High\",\"title\":\"Post 3 reels a week\",\"detail\":\"d\",\"impact\":\"reach\"}],\"plan\":[{\"label\":\"Week 1\",\"items\":[\"a\"]}]}\n```", nil
	}
	w, err := Write(context.Background(), fake, r, "Tallyfield", "PLAYBOOK-XYZ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotSys, "PLAYBOOK-XYZ") || !strings.Contains(gotPrompt, "\"avgReach\"") || !strings.Contains(gotPrompt, "Tallyfield") {
		t.Fatal("the skill and the report must reach the model")
	}
	if w.Headline != "Reels carry the account" || len(w.Recommendations) != 1 || w.Made.IsZero() {
		t.Fatalf("%+v", w)
	}
	if md := w.Markdown(); !strings.Contains(md, "## Recommendations") || !strings.Contains(md, "[High] **Post 3 reels a week**") {
		t.Fatal(md)
	}
	if _, err := ParseWriteup("not json"); err == nil {
		t.Fatal("garbage must be refused")
	}
}
