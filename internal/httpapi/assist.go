package httpapi

// Post assistant: Gemini helps prepare an Instagram post (reviews the images,
// writes caption options, writes and records a voiceover) and finds past
// images by meaning. It runs on the Gemini key from Connections and uses
// free-tier models only. Kept out of Generate on purpose: it's for the work
// around a post, not for making images.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/gemini"
)

// freeTierNote is shown with every assistant result.
const freeTierNote = "Gemini free tier: Google may use what's sent to improve its products, so keep confidential client material out."

type assistIn struct {
	Media   []string `json:"media"` // Drive file IDs, in slide order
	Brand   string   `json:"brand"`
	Format  string   `json:"format"`
	Title   string   `json:"title"`
	Caption string   `json:"caption"`
	Angle   string   `json:"angle"`  // what the post should say, optional
	Search  bool     `json:"search"` // ground in Google Search
	Seconds int      `json:"seconds"`
}

func (s *server) assistReady(w http.ResponseWriter) bool {
	if !s.Gemini.Enabled() {
		writeErr(w, http.StatusBadRequest, gemini.ErrNoKey.Error())
		return false
	}
	return true
}

func assistErr(w http.ResponseWriter, err error) {
	var ae *gemini.APIError
	if errors.As(err, &ae) && ae.Status == http.StatusTooManyRequests {
		writeErr(w, http.StatusTooManyRequests, err.Error())
		return
	}
	writeErr(w, http.StatusBadGateway, err.Error())
}

// assistMedia downloads the post's pictures (and short videos) from Drive for
// Gemini to look at. Videos over 18 MB are skipped with a note.
func (s *server) assistMedia(ctx context.Context, ids []string, max int) ([]gemini.Part, []string, error) {
	var parts []gemini.Part
	var notes []string
	total := 0
	for i, id := range ids {
		if i == max {
			notes = append(notes, fmt.Sprintf("Only the first %d slides were checked.", max))
			break
		}
		if !fileIDRe.MatchString(id) {
			continue
		}
		b, mime, err := s.Google.Download(ctx, id)
		if err != nil {
			return nil, nil, fmt.Errorf("couldn't open slide %d from Drive: %w", i+1, err)
		}
		switch {
		case strings.HasPrefix(mime, "image/"):
		case strings.HasPrefix(mime, "video/") && len(b) <= 18<<20:
		case strings.HasPrefix(mime, "video/"):
			notes = append(notes, fmt.Sprintf("Slide %d is a video over 18 MB, so it wasn't checked.", i+1))
			continue
		default:
			continue
		}
		if total+len(b) > 19<<20 {
			notes = append(notes, fmt.Sprintf("Slides from %d on weren't checked (too much to send at once).", i+1))
			break
		}
		total += len(b)
		parts = append(parts, gemini.Text(fmt.Sprintf("Slide %d:", i+1)), gemini.Media(mime, b))
	}
	if len(parts) == 0 {
		return nil, notes, errors.New("pick at least one image or video for the post first")
	}
	return parts, notes, nil
}

func brandOf(b string) string {
	if b = strings.TrimSpace(b); b == "" {
		return "Aftermorphe"
	}
	return clipStr(b, 80)
}

var fileIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{10,100}$`)

// ---- review ----

type reviewOut struct {
	Verdict string `json:"verdict"` // ready, fix
	Summary string `json:"summary"`
	Issues  []struct {
		Slide    int    `json:"slide"`
		Severity string `json:"severity"` // must, should, nice
		Note     string `json:"note"`
	} `json:"issues"`
	Strengths []string `json:"strengths"`
}

const reviewSystem = `You check Instagram posts for a creative agency before they go out. Look at each slide closely and judge it as a demanding art director would.
Check: the product and logo look right (no misspelt brand names, warped logos or garbled text); people look natural (hands, fingers, faces, eyes, limbs); text on the image is readable at phone size and inside a 4:5 crop; nothing important sits in the outer 6% where Instagram's interface covers it; the slides of a carousel feel like one set; the image fits the brand; no claims or symbols that could break Meta's ad rules.
Be specific and short: name the slide and what to fix. Don't praise filler. If it's ready to post, say so.
Answer in JSON only: {"verdict":"ready"|"fix","summary":"one or two sentences","issues":[{"slide":1,"severity":"must"|"should"|"nice","note":"…"}],"strengths":["…"]}`

// errBadInput marks assistant errors caused by the request (no images…).
type errBadInput struct{ error }

// reviewPost asks Gemini to check a post's images (and caption).
func (s *server) reviewPost(ctx context.Context, in assistIn) (reviewOut, []string, string, error) {
	media, notes, err := s.assistMedia(ctx, in.Media, 10)
	if err != nil {
		return reviewOut{}, nil, "", errBadInput{err}
	}
	ask := fmt.Sprintf("Brand: %s. Format: %s.", brandOf(in.Brand), clipStr(in.Format, 20))
	if c := strings.TrimSpace(in.Caption); c != "" {
		ask += "\nCaption it will go out with (check it matches the images):\n" + clipStr(c, 2200)
	}
	ans, err := s.Gemini.Generate(ctx, gemini.Ask{System: reviewSystem, Parts: append([]gemini.Part{gemini.Text(ask)}, media...), JSON: true, MaxOut: 2000})
	if err != nil {
		return reviewOut{}, notes, "", err
	}
	var out reviewOut
	if err := gemini.JSONOut(ans.Text, &out); err != nil {
		return reviewOut{}, notes, "", err
	}
	if out.Verdict != "ready" {
		out.Verdict = "fix"
	}
	return out, notes, ans.Model, nil
}

func assistFail(w http.ResponseWriter, err error) {
	var bad errBadInput
	if errors.As(err, &bad) {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	assistErr(w, err)
}

func (s *server) assistReview(w http.ResponseWriter, r *http.Request) {
	if !s.assistReady(w) {
		return
	}
	var in assistIn
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	out, notes, model, err := s.reviewPost(ctx, in)
	if err != nil {
		assistFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"review": out, "notes": notes, "model": model, "privacy": freeTierNote})
}

// ---- captions ----

type captionOut struct {
	Options []struct {
		Angle    string   `json:"angle"`
		Caption  string   `json:"caption"`
		Hashtags []string `json:"hashtags"`
	} `json:"options"`
}

const captionSystem = `You write Instagram captions for a growth agency's posts. Write three different options, each with its own angle.
Each caption: a scroll-stopping first line (at most 8 words, no emoji at the start); then 2 to 4 short lines that say something true about what's in the images; then one clear call to action. Plain, confident words, short sentences, no hype words (revolutionary, game-changing, unleash, elevate) and no exclamation-mark spam. At most 2 emoji in the whole caption. Never invent prices, offers, dates, awards or claims that aren't given. If the brand isn't the product's maker (a concept ad for a known brand), don't pretend to speak as that company: write as an agency showing its work.
Give 5 to 12 relevant hashtags per option, mixing broad and niche, without the # sign.
Answer in JSON only: {"options":[{"angle":"…","caption":"…","hashtags":["…"]}]}`

func (s *server) captionStyle(ctx context.Context, brand string) string {
	var b strings.Builder
	for _, sk := range s.allSkills(ctx) {
		n := strings.ToLower(sk.Name + " " + sk.Desc)
		own := brandOf(brand) == "Aftermorphe"
		if sk.ID == "b-voice" && !own {
			continue
		}
		if sk.ID == "b-voice" || strings.Contains(n, "caption") || strings.Contains(n, "hook") || (strings.Contains(n, "voice") && strings.Contains(n, strings.ToLower(brandOf(brand)))) {
			fmt.Fprintf(&b, "\n\nHouse style “%s”:\n%s", sk.Name, clipStr(sk.Instructions, 2500))
		}
		if b.Len() > 6000 {
			break
		}
	}
	return b.String()
}

// captionOptions asks Gemini for three caption options for a post.
func (s *server) captionOptions(ctx context.Context, in assistIn) (captionOut, []gemini.Source, []string, string, error) {
	media, notes, err := s.assistMedia(ctx, in.Media, 6)
	if err != nil {
		return captionOut{}, nil, nil, "", errBadInput{err}
	}
	ask := fmt.Sprintf("Posting as: %s. Format: %s. Post title in our plan: %s.", brandOf(in.Brand), clipStr(in.Format, 20), clipStr(strings.TrimSpace(in.Title), 120))
	if a := strings.TrimSpace(in.Angle); a != "" {
		ask += "\nWhat the post should get across: " + clipStr(a, 500)
	}
	if c := strings.TrimSpace(in.Caption); c != "" {
		ask += "\nCurrent draft caption (improve on it, keep any facts in it):\n" + clipStr(c, 2200)
	}
	if in.Search {
		ask += "\nUse Google Search for current, relevant hashtags and anything timely about this kind of product. Answer with the JSON only."
	}
	ans, err := s.Gemini.Generate(ctx, gemini.Ask{System: captionSystem + s.captionStyle(ctx, in.Brand), Parts: append([]gemini.Part{gemini.Text(ask)}, media...), JSON: true, Search: in.Search, MaxOut: 3000})
	if err != nil {
		return captionOut{}, nil, notes, "", err
	}
	var out captionOut
	if err := gemini.JSONOut(ans.Text, &out); err != nil {
		return captionOut{}, nil, notes, "", err
	}
	for i := range out.Options {
		var tags []string
		for _, t := range out.Options[i].Hashtags {
			if t = strings.Trim(strings.TrimSpace(t), "#,"); t != "" && !strings.ContainsAny(t, " \t\n") && len(tags) < 15 {
				tags = append(tags, t)
			}
		}
		out.Options[i].Hashtags = tags
	}
	return out, ans.Sources, notes, ans.Model, nil
}

func (s *server) assistCaption(w http.ResponseWriter, r *http.Request) {
	if !s.assistReady(w) {
		return
	}
	var in assistIn
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	out, sources, notes, model, err := s.captionOptions(ctx, in)
	if err != nil {
		assistFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": out.Options, "sources": sources, "notes": notes, "model": model, "privacy": freeTierNote})
}

// ---- voiceover ----

const scriptSystem = `You write voiceover scripts for short Instagram reels. Write what is said out loud only: no stage directions, no scene labels, no emoji, no hashtags. Conversational, confident, short sentences. Open with a hook in the first 2 seconds and end with one clear call to action. Never invent prices, offers or claims that aren't given. Roughly 2.5 spoken words per second.
Answer in JSON only: {"script":"…","style":"how to say it, in a few words"}`

func (s *server) assistScript(w http.ResponseWriter, r *http.Request) {
	if !s.assistReady(w) {
		return
	}
	var in assistIn
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	sec := in.Seconds
	if sec < 5 || sec > 90 {
		sec = 15
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	var media []gemini.Part
	var notes []string
	if len(in.Media) > 0 {
		var err error
		if media, notes, err = s.assistMedia(ctx, in.Media, 6); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	ask := fmt.Sprintf("Brand: %s. Length: about %d seconds (about %d words). Post: %s.", brandOf(in.Brand), sec, sec*5/2, clipStr(strings.TrimSpace(in.Title), 120))
	if a := strings.TrimSpace(in.Angle); a != "" {
		ask += "\nWhat it should get across: " + clipStr(a, 500)
	}
	if c := strings.TrimSpace(in.Caption); c != "" {
		ask += "\nThe post's caption, for context:\n" + clipStr(c, 1500)
	}
	ans, err := s.Gemini.Generate(ctx, gemini.Ask{System: scriptSystem + s.captionStyle(ctx, in.Brand), Parts: append([]gemini.Part{gemini.Text(ask)}, media...), JSON: true, MaxOut: 1500})
	if err != nil {
		assistErr(w, err)
		return
	}
	var out struct {
		Script string `json:"script"`
		Style  string `json:"style"`
	}
	if err := gemini.JSONOut(ans.Text, &out); err != nil || strings.TrimSpace(out.Script) == "" {
		writeErr(w, http.StatusBadGateway, "Gemini's script came back empty; try again")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"script": out.Script, "style": out.Style, "notes": notes, "model": ans.Model, "privacy": freeTierNote})
}

func (s *server) assistVoiceover(w http.ResponseWriter, r *http.Request) {
	if !s.assistReady(w) {
		return
	}
	var in struct {
		Text  string `json:"text"`
		Voice string `json:"voice"`
		Style string `json:"style"`
		Brand string `json:"brand"`
		Title string `json:"title"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	sp, err := s.Gemini.Speak(ctx, in.Text, in.Voice, clipStr(in.Style, 200))
	if err != nil {
		var ae *gemini.APIError
		if errors.As(err, &ae) {
			assistErr(w, err)
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	voice, _ := gemini.ValidVoice(in.Voice)
	if voice == "" {
		voice = "Kore"
	}
	out := map[string]any{"seconds": sp.Seconds, "model": sp.Model, "voice": voice, "privacy": freeTierNote,
		"data": "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(sp.WAV)}
	tok, _ := s.Google.Status(ctx)
	if s.Google.Configured() && tok.Refresh != "" {
		client := strings.TrimSpace(in.Brand)
		if client == "Aftermorphe" {
			client = ""
		}
		title := strings.TrimSpace(in.Title)
		if title == "" {
			title = "Voiceover"
		}
		name := clipStr(fmt.Sprintf("%s – %s – voiceover (%s) %s.wav", brandOf(in.Brand), clipStr(title, 60), voice, time.Now().In(ist).Format("2006-01-02 1504")), 200)
		f, err := s.saveMedia(ctx, client, "audio", name, "audio/wav", bytes.NewReader(sp.WAV))
		if err != nil {
			out["warning"] = "Made, but couldn't save to Drive: " + err.Error()
		} else {
			out["file"] = map[string]string{"id": f.ID, "name": name, "link": f.Link}
		}
	} else {
		out["warning"] = "Connect Google to save voiceovers to Drive; you can still play and download this one."
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) assistVoices(w http.ResponseWriter, r *http.Request) {
	var v []map[string]string
	for _, x := range gemini.Voices {
		v = append(v, map[string]string{"name": x[0], "style": x[1]})
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": s.Gemini.Enabled(), "voices": v, "privacy": freeTierNote})
}

// ---- search by meaning ----

// embedCache keeps document vectors by the hash of their text, so a search
// only embeds what's new since the last one.
type embedCache struct {
	mu sync.Mutex
	m  map[string][]float32
}

func (c *embedCache) vectors(ctx context.Context, g *gemini.Client, texts []string) ([][]float32, error) {
	keys := make([]string, len(texts))
	var missing []string
	var missingAt []int
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string][]float32{}
	}
	out := make([][]float32, len(texts))
	for i, t := range texts {
		h := sha256.Sum256([]byte(gemini.EmbedModel + "\x00" + t))
		keys[i] = hex.EncodeToString(h[:])
		if v, ok := c.m[keys[i]]; ok {
			out[i] = v
		} else {
			missing, missingAt = append(missing, t), append(missingAt, i)
		}
	}
	c.mu.Unlock()
	if len(missing) > 0 {
		vs, err := g.Embed(ctx, missing, false)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		if len(c.m) > 20000 {
			c.m = map[string][]float32{}
		}
		for j, i := range missingAt {
			out[i] = vs[j]
			c.m[keys[i]] = vs[j]
		}
		c.mu.Unlock()
	}
	return out, nil
}

type hit struct {
	ID    string  `json:"id"`
	Score float64 `json:"score"`
}

func rank(q []float32, ids []string, vs [][]float32, min float64, n int) []hit {
	var out []hit
	for i, v := range vs {
		if sc := gemini.Cosine(q, v); sc >= min {
			out = append(out, hit{ids[i], sc})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// assistSearch finds skills, or a brand's past images, by meaning.
// kind=skills: every skill. kind=media: images made in Generate for the
// brand, matched on their brief and prompt.
func (s *server) assistSearch(w http.ResponseWriter, r *http.Request) {
	if !s.assistReady(w) {
		return
	}
	var in struct {
		Kind  string `json:"kind"`
		Q     string `json:"q"`
		Brand string `json:"brand"`
	}
	if err := readJSON(w, r, &in, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	q := strings.TrimSpace(in.Q)
	if q == "" {
		writeErr(w, http.StatusBadRequest, "type what you're looking for")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	var ids, docs []string
	switch in.Kind {
	case "skills":
		for _, sk := range s.allSkills(ctx) {
			ids = append(ids, sk.ID)
			docs = append(docs, fmt.Sprintf("%s. %s. Tags: %s.\n%s", sk.Name, sk.Desc, strings.Join(sk.Tags, ", "), clipStr(sk.Instructions, 3000)))
		}
	case "media":
		list, err := s.listColl(ctx, "gens")
		if err != nil {
			s.collErr(w, err)
			return
		}
		brand := strings.TrimSpace(in.Brand)
		for _, g := range list {
			c := strings.TrimSpace(str(g["client"]))
			if !(c == brand || (brand == "Aftermorphe" && c == "") || (brand == "" && c == "")) {
				continue
			}
			text := strings.TrimSpace(str(g["campaign"]) + ". " + str(g["brief"]) + "\n" + clipStr(str(g["prompt"]), 3000))
			for _, id := range mediaIDs(str(g["files"])) {
				ids = append(ids, id)
				docs = append(docs, text)
			}
		}
	default:
		writeErr(w, http.StatusBadRequest, "kind must be skills or media")
		return
	}
	if len(docs) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"hits": []hit{}})
		return
	}
	if len(docs) > 600 {
		ids, docs = ids[len(ids)-600:], docs[len(docs)-600:]
	}
	vs, err := s.embeds.vectors(ctx, s.Gemini, docs)
	if err != nil {
		assistErr(w, err)
		return
	}
	qv, err := s.Gemini.Embed(ctx, []string{q}, true)
	if err != nil {
		assistErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hits": rank(qv[0], ids, vs, 0.45, 40), "privacy": freeTierNote})
}

// assistCheck tries each Gemini feature once, so the Connections page can
// show which work on this key (the free tier has no image or video models).
func (s *server) assistCheck(w http.ResponseWriter, r *http.Request) {
	if !s.assistReady(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	res := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	try := func(name string, f func() (string, error)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, err := f()
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				res[name] = "✗ " + err.Error()
			} else {
				res[name] = "✓ " + m
			}
		}()
	}
	try("writing", func() (string, error) {
		a, err := s.Gemini.Generate(ctx, gemini.Ask{Parts: []gemini.Part{gemini.Text("Reply with the word ok.")}, MaxOut: 20})
		return a.Model, err
	})
	try("search", func() (string, error) {
		a, err := s.Gemini.Generate(ctx, gemini.Ask{Parts: []gemini.Part{gemini.Text("What is today's date in India? One line.")}, Search: true, MaxOut: 60})
		return a.Model, err
	})
	try("voice", func() (string, error) {
		sp, err := s.Gemini.Speak(ctx, "Studio check.", "Kore", "")
		return fmt.Sprintf("%s, %.1fs", sp.Model, sp.Seconds), err
	})
	try("embeddings", func() (string, error) {
		v, err := s.Gemini.Embed(ctx, []string{"studio check"}, true)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s, %d dimensions", gemini.EmbedModel, len(v[0])), nil
	})
	wg.Wait()
	writeJSON(w, http.StatusOK, res)
}
