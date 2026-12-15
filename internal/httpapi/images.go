package httpapi

// The Generate page and the image tools: campaign images from OpenAI's Image
// API (GPT Image 2.6 Flare for drafts, Sunburst for finals), saved to the
// Studio folder on Drive and logged as Generations records in Notion.
//
// Spend is guarded three ways: Sunburst runs need explicit approval, new runs
// stop once the month's spend reaches IMAGE_MONTHLY_CAP_USD, and at most
// IMAGE_DAILY_LIMIT images are made a day. Costs come from the token usage
// OpenAI reports, at standard-tier prices.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/imagegen"
	"github.com/aftermorphe/aftermorphe-studio/internal/skills"
)

// imgIn is an input image from the browser (base64) or from Drive (file id or link).
type imgIn struct {
	Name   string `json:"name"`
	Data   string `json:"data"` // base64, with or without a data: prefix
	FileID string `json:"fileId"`
	Role   string `json:"role"` // references only
	Tag    string `json:"tag"`  // references only: the brief's name for it, e.g. Image1
}

func (i imgIn) empty() bool {
	return strings.TrimSpace(i.Data) == "" && strings.TrimSpace(i.FileID) == ""
}

var driveIDRe = regexp.MustCompile(`/d/([A-Za-z0-9_-]{10,})|[?&]id=([A-Za-z0-9_-]{10,})`)

// driveID accepts a Drive file id or a Drive link.
func driveID(s string) string {
	s = strings.TrimSpace(s)
	if m := driveIDRe.FindStringSubmatch(s); m != nil {
		if m[1] != "" {
			return m[1]
		}
		return m[2]
	}
	return s
}

func (s *server) loadInput(ctx context.Context, in imgIn, what string) (imagegen.Input, error) {
	var b []byte
	if id := driveID(in.FileID); id != "" {
		if !s.Google.Configured() {
			return imagegen.Input{}, errors.New("Google isn't connected, so Studio can't open Drive files")
		}
		data, _, err := s.Google.Download(ctx, id)
		if err != nil {
			return imagegen.Input{}, fmt.Errorf("%s: %w", what, err)
		}
		b = data
	} else {
		d := strings.TrimSpace(in.Data)
		if i := strings.Index(d, ";base64,"); i >= 0 && strings.HasPrefix(d, "data:") {
			d = d[i+len(";base64,"):]
		}
		data, err := base64.StdEncoding.DecodeString(d)
		if err != nil {
			return imagegen.Input{}, fmt.Errorf("%s isn't a readable image", what)
		}
		b = data
	}
	t := imagegen.SniffType(b)
	if t == "" {
		return imagegen.Input{}, fmt.Errorf("%s must be a PNG, JPEG or WebP image", what)
	}
	if len(b) > imagegen.MaxInputLen {
		return imagegen.Input{}, fmt.Errorf("%s is larger than 10 MB", what)
	}
	return imagegen.Input{Name: clipStr(strings.TrimSpace(in.Name), 80), Type: t, Data: b}, nil
}

// ---- spend ----

type imgUsage struct {
	MonthUSD    float64            `json:"monthUSD"`
	CapUSD      float64            `json:"capUSD"`
	TodayImages int                `json:"todayImages"`
	DailyLimit  int                `json:"dailyLimit"`
	PerImageUSD map[string]float64 `json:"perImageUSD"` // average cost per image, by "model|quality"
}

func round4(f float64) float64 { return math.Round(f*1e4) / 1e4 }

func (s *server) imageUsage(ctx context.Context) (imgUsage, error) {
	u := imgUsage{CapUSD: s.ImageCapUSD, DailyLimit: s.ImageDaily, PerImageUSD: map[string]float64{}}
	list, err := s.listColl(ctx, "gens")
	if err != nil {
		return u, err
	}
	t := today()
	month := t[:7]
	sum, cnt := map[string]float64{}, map[string]float64{}
	for _, r := range list {
		cost, _ := r["cost"].(float64)
		n, _ := r["images"].(float64)
		d := str(r["created"])
		if strings.HasPrefix(d, month) {
			u.MonthUSD += cost
		}
		if d == t {
			u.TodayImages += int(n)
		}
		if n > 0 && cost > 0 {
			k := str(r["model"]) + "|" + str(r["quality"])
			sum[k] += cost
			cnt[k] += n
		}
	}
	for k, v := range sum {
		u.PerImageUSD[k] = round4(v / cnt[k])
	}
	u.MonthUSD = round4(u.MonthUSD)
	return u, nil
}

// estimate is the expected cost of n images at model and quality, from past
// runs; nil when there's no history for that combination yet.
func (u imgUsage) estimate(model, quality string, n int) *float64 {
	if per, ok := u.PerImageUSD[model+"|"+quality]; ok {
		v := round4(per * float64(n))
		return &v
	}
	return nil
}

// ---- running a job ----

type imgJob struct {
	Kind     string // Generate, Edit or Final
	Title    string
	Campaign string
	Client   string
	Brief    string
	Prompt   string
	Tier     string // flare, sunburst or gpt2
	Quality  string
	Aspect   string
	N        int
	Inputs   []imagegen.Input
	Approved bool
	Parent   string

	// With a skill, a chat model writes Prompt from DirBrief and the images
	// before generating (the creative director step).
	Skill     string // skill name, for the log
	SkillText string
	DirBrief  string
	Product   bool // Image 1 is the product photo
}

type imgFile struct {
	Name string `json:"name"`
	ID   string `json:"id,omitempty"`
	Link string `json:"link,omitempty"`
}

type imgOut struct {
	Generation coll.Rec  `json:"generation"`
	Images     []imgFile `json:"images"`
	Data       []string  `json:"data,omitempty"` // base64 JPEGs, for the browser only
	CostUSD    float64   `json:"costUSD"`
	Prompt     string    `json:"prompt"`          // the prompt the image model got
	Skill      string    `json:"skill,omitempty"` // the skill that wrote it
	Usage      imgUsage  `json:"usage"`
	Warning    string    `json:"warning,omitempty"`
}

// needApproval is returned for a Sunburst run that hasn't been approved.
type needApproval struct {
	Model       string
	N           int
	EstimateUSD *float64
}

func (e *needApproval) Error() string {
	est := "no cost estimate yet (no earlier runs at this setting)"
	if e.EstimateUSD != nil {
		est = fmt.Sprintf("estimated $%.2f", *e.EstimateUSD)
	}
	return fmt.Sprintf("Final-quality runs (%s) need your approval first: %d image(s), %s. Ask the user, then call again with approved: true.", e.Model, e.N, est)
}

var errImagesOff = errors.New("Image generation is off: add OPENAI_API_KEY to the server (see README).")

// saver is told when the images are made and are being saved to Drive.
type saver interface{ Saving() }

// directorProgress is told when a skill starts and finishes the art direction.
type directorProgress interface {
	Directing(skill string)
	Directed(prompt string)
}

// runImages makes the images. With prog it streams: each variation is its own
// request and previews arrive as OpenAI draws.
func (s *server) runImages(ctx context.Context, j imgJob, keepData bool, prog imagegen.Progress) (imgOut, error) {
	if !s.Images.Enabled() {
		return imgOut{}, errImagesOff
	}
	if j.N <= 0 {
		j.N = 1
	}
	if j.N > imagegen.MaxImages {
		return imgOut{}, fmt.Errorf("ask for 1 to %d images at a time", imagegen.MaxImages)
	}
	if j.Quality == "" {
		j.Quality = "medium"
	}
	model := s.Images.Model(j.Tier)
	usage, err := s.imageUsage(ctx)
	if err != nil {
		return imgOut{}, fmt.Errorf("couldn't read this month's image spend from Notion, so nothing was generated: %w", err)
	}
	if s.Images.IsFinal(model) && !j.Approved {
		return imgOut{}, &needApproval{Model: model, N: j.N, EstimateUSD: usage.estimate(model, j.Quality, j.N)}
	}
	if s.ImageCapUSD > 0 && usage.MonthUSD >= s.ImageCapUSD {
		return imgOut{}, fmt.Errorf("this month's image budget of $%.2f is used up ($%.2f spent). Raise IMAGE_MONTHLY_CAP_USD to continue", s.ImageCapUSD, usage.MonthUSD)
	}
	s.imgMu.Lock()
	if s.ImageDaily > 0 && usage.TodayImages+s.imgPending+j.N > s.ImageDaily {
		left := s.ImageDaily - usage.TodayImages - s.imgPending
		s.imgMu.Unlock()
		return imgOut{}, fmt.Errorf("that would pass today's limit of %d images (%d left). Raise IMAGE_DAILY_LIMIT to continue", s.ImageDaily, max(left, 0))
	}
	s.imgPending += j.N
	s.imgMu.Unlock()
	defer func() { s.imgMu.Lock(); s.imgPending -= j.N; s.imgMu.Unlock() }()

	var dir imagegen.DirectorUsage
	if j.SkillText != "" {
		dp, _ := prog.(directorProgress)
		if dp != nil {
			dp.Directing(j.Skill)
		}
		prompt, du, err := s.Images.Direct(ctx, j.SkillText, j.DirBrief, j.Inputs)
		if err != nil {
			return imgOut{}, err
		}
		if j.Product {
			prompt += "\n\nImage 1 is the exact product: keep its shape, proportions, cap, label text and branding exactly as photographed."
		}
		j.Prompt, dir = prompt, du
		if dp != nil {
			dp.Directed(prompt)
		}
	}
	req := imagegen.Request{Model: model, Prompt: j.Prompt, N: j.N, Size: imagegen.SizeFor(j.Aspect), Quality: j.Quality, Images: j.Inputs}
	var res imagegen.Result
	if prog != nil {
		res, err = s.Images.GenerateStream(ctx, req, prog)
	} else {
		res, err = s.Images.Generate(ctx, req)
	}
	if err != nil {
		return imgOut{}, err
	}
	if sv, ok := prog.(saver); ok {
		sv.Saving()
	}

	out := imgOut{CostUSD: res.CostUSD, Prompt: j.Prompt, Skill: j.Skill}
	label := strings.TrimSpace(j.Client)
	if label == "" {
		label = "Aftermorphe"
	}
	if c := strings.TrimSpace(j.Campaign); c != "" {
		label += " – " + c
	}
	stamp := time.Now().In(ist).Format("2006-01-02 1504")
	tok, _ := s.Google.Status(ctx)
	canSave := s.Google.Configured() && tok.Refresh != ""
	var links []string
	for i, img := range res.Images {
		name := clipStr(fmt.Sprintf("%s – %s %s V%d%s", label, stamp, j.Kind, i+1, imagegen.Ext(img.Type)), 200)
		f := imgFile{Name: name}
		if canSave {
			saved, err := s.saveMedia(ctx, j.Client, "images", name, img.Type, bytes.NewReader(img.Data))
			if err != nil {
				s.Log.Warn("saving image to Drive", "err", err)
				out.Warning = "The images were made but couldn't be saved to Drive: " + err.Error()
			} else {
				f.ID, f.Link = saved.ID, saved.Link
				links = append(links, saved.Link)
			}
		}
		out.Images = append(out.Images, f)
		if keepData {
			out.Data = append(out.Data, base64.StdEncoding.EncodeToString(img.Data))
		}
	}
	if !canSave {
		out.Warning = "Google isn't connected, so these images weren't saved to Drive. Download the ones you want to keep."
	}

	title := strings.TrimSpace(j.Title)
	if title == "" {
		title = fmt.Sprintf("%s · %s · %s", j.Kind, label, stamp)
	}
	rec := coll.Rec{"title": clipStr(title, 150), "campaign": clipStr(strings.TrimSpace(j.Campaign), 120), "client": clipStr(strings.TrimSpace(j.Client), 120),
		"kind": j.Kind, "model": res.Model, "quality": res.Quality, "size": res.Size, "images": float64(len(res.Images)), "cost": res.CostUSD,
		"brief": clipStr(strings.TrimSpace(j.Brief), 19990), "prompt": clipStr(j.Prompt, 31990), "files": clipStr(strings.Join(links, "\n"), 3990),
		"parent": clipStr(strings.TrimSpace(j.Parent), 290), "created": today(), "at": time.Now().UTC().Format(time.RFC3339)}
	if j.Skill != "" {
		rec["skill"] = clipStr(j.Skill, 110)
		rec["director"] = fmt.Sprintf("%s · %d input + %d output tokens", dir.Model, dir.Input, dir.Output)
	}
	saved, err := s.Coll.Create(ctx, "gens", rec)
	if err != nil {
		// The money is spent and the files exist; don't fail the request over the log.
		s.Log.Error("saving generation record", "err", err)
		out.Warning = strings.TrimSpace(out.Warning + " The run wasn't logged in Notion, so this month's spend total may be low.")
		saved = rec
	}
	out.Generation = saved
	usage.MonthUSD = round4(usage.MonthUSD + res.CostUSD)
	usage.TodayImages += len(res.Images)
	out.Usage = usage
	return out, nil
}

// ---- HTTP: the Generate page ----

func (s *server) imagesErr(w http.ResponseWriter, err error) {
	var na *needApproval
	var oe *imagegen.APIError
	switch {
	case errors.As(err, &na):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "needsApproval": true, "model": na.Model, "images": na.N, "estimateUSD": na.EstimateUSD})
	case errors.Is(err, errImagesOff):
		writeErr(w, http.StatusServiceUnavailable, err.Error())
	case errors.As(err, &oe):
		msg := strings.ReplaceAll(strings.ReplaceAll(oe.Message, "\n", " "), "\r", " ")
		s.Log.Warn("openai images", "status", oe.Status, "err", msg)
		writeErr(w, http.StatusBadGateway, err.Error())
	case strings.HasPrefix(err.Error(), "openai:") || strings.Contains(err.Error(), "OpenAI"):
		s.Log.Warn("openai images", "err", logErr(err))
		writeErr(w, http.StatusBadGateway, "Couldn't reach OpenAI: "+strings.TrimPrefix(err.Error(), "openai: "))
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

func (s *server) imagesUsage(w http.ResponseWriter, r *http.Request) {
	u, err := s.imageUsage(r.Context())
	if err != nil {
		s.collErr(w, err)
		return
	}
	aspects := []string{"1:1", "4:5", "9:16", "16:9"}
	skillList, def := s.directorSkills(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"enabled": s.Images.Enabled(), "usage": u, "skills": skillList, "defaultSkill": def,
		"models":     map[string]string{"flare": s.Images.Model("flare"), "sunburst": s.Images.Model("sunburst"), "gpt2": s.Images.Model("gpt2")},
		"directions": imagegen.DirectionNames(), "roles": imagegen.Roles, "aspects": aspects})
}

type genReq struct {
	Campaign   string  `json:"campaign"`
	Client     string  `json:"client"`
	Product    imgIn   `json:"product"`
	Protect    string  `json:"protect"`
	References []imgIn `json:"references"`
	Direction  string  `json:"direction"`
	Aspect     string  `json:"aspect"`
	Quality    string  `json:"quality"`
	Model      string  `json:"model"` // flare, sunburst or gpt2
	N          int     `json:"n"`
	Brief      string  `json:"brief"`
	Approved   bool    `json:"approved"`
	Skill      string  `json:"skill"` // skill id or name: it writes the prompt (creative director)
}

// maxBrief is the longest creative brief, in characters. OpenAI accepts
// prompts of up to 32,000 characters; the rest of the prompt is ~1,500.
const maxBrief = 20000

const maxImageBody = 40 << 20 // a product photo and three references, base64

// MaxRefs is the most reference images a run takes (the product photo is extra).
const MaxRefs = 8

var tagRe = regexp.MustCompile(`^(Image|Video)\d{1,2}$`)

// tagName keeps only well-formed reference names (Image1, Video2…).
func tagName(t string) string {
	t = strings.TrimPrefix(strings.TrimSpace(t), "@")
	if tagRe.MatchString(t) {
		return t
	}
	return ""
}

func (s *server) genJob(ctx context.Context, in genReq) (imgJob, error) {
	if len(in.References) > MaxRefs {
		return imgJob{}, fmt.Errorf("use at most %d reference images", MaxRefs)
	}
	if strings.TrimSpace(in.Brief) == "" && in.Product.empty() {
		return imgJob{}, errors.New("add a product photo or a creative brief first")
	}
	if n := len([]rune(in.Brief)); n > maxBrief {
		return imgJob{}, fmt.Errorf("the brief is %d characters; keep it under %d", n, maxBrief)
	}
	b := imagegen.Brief{Client: in.Client, Direction: in.Direction, Aspect: in.Aspect, Text: clipStr(in.Brief, maxBrief), Protect: clipStr(in.Protect, 200)}
	var inputs []imagegen.Input
	if !in.Product.empty() {
		img, err := s.loadInput(ctx, in.Product, "The product photo")
		if err != nil {
			return imgJob{}, err
		}
		inputs = append(inputs, img)
		b.HasProduct = true
	}
	for i, ref := range in.References {
		if ref.empty() {
			continue
		}
		img, err := s.loadInput(ctx, ref, fmt.Sprintf("Reference %d", i+1))
		if err != nil {
			return imgJob{}, err
		}
		inputs = append(inputs, img)
		b.Refs = append(b.Refs, ref.Role)
		b.RefTags = append(b.RefTags, tagName(ref.Tag))
	}
	j := imgJob{Kind: "Generate", Campaign: in.Campaign, Client: in.Client, Brief: in.Brief, Prompt: b.Prompt(), Tier: in.Model,
		Quality: in.Quality, Aspect: in.Aspect, N: in.N, Inputs: inputs, Approved: in.Approved, Product: b.HasProduct}
	if id := strings.TrimSpace(in.Skill); id != "" {
		sk, ok := s.findSkill(ctx, id)
		if !ok {
			return imgJob{}, fmt.Errorf("no skill %q; pick one from Skills", id)
		}
		// The skill is the creative director: the preset Direction is
		// dropped so it can't override the skill's own instructions.
		db := b
		db.Direction = ""
		j.Skill, j.SkillText, j.DirBrief = sk.Name, sk.Instructions, imagegen.DirectorBrief(db)
	}
	return j, nil
}

func (s *server) findSkill(ctx context.Context, id string) (skills.Skill, bool) {
	for _, sk := range s.allSkills(ctx) {
		if sk.ID == id || strings.EqualFold(sk.Name, id) {
			return sk, strings.TrimSpace(sk.Instructions) != ""
		}
	}
	return skills.Skill{}, false
}

// directorSkills are the skills offered as creative director: your own and
// imported ones, plus the built-in image skill. The default is a skill whose
// name mentions an ad campaign, if there is one.
func (s *server) directorSkills(ctx context.Context) ([]map[string]string, string) {
	out := []map[string]string{}
	def := ""
	for _, sk := range s.allSkills(ctx) {
		if sk.Src == "Built in" && sk.ID != "b-image" {
			continue
		}
		out = append(out, map[string]string{"id": sk.ID, "name": sk.Name})
		n := strings.ToLower(sk.Name)
		if def == "" && sk.Src != "Built in" && (strings.Contains(n, "campaign") || strings.Contains(n, "ad")) {
			def = sk.ID
		}
	}
	return out, def
}

func (s *server) imagesGenerate(w http.ResponseWriter, r *http.Request) {
	var in genReq
	if err := readJSON(w, r, &in, maxImageBody); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.imgLimit.Allow("studio") {
		writeErr(w, http.StatusTooManyRequests, "Too many image runs in a row. Wait a minute.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 220*time.Second)
	defer cancel()
	j, err := s.genJob(ctx, in)
	if err != nil {
		s.imagesErr(w, err)
		return
	}
	s.respondImages(ctx, w, r, j)
}

type editReq struct {
	Campaign    string `json:"campaign"`
	Client      string `json:"client"`
	Source      imgIn  `json:"source"`  // the image to change
	Product     imgIn  `json:"product"` // optional: the original product photo
	Protect     string `json:"protect"`
	Instruction string `json:"instruction"`
	Final       bool   `json:"final"` // take a draft to final quality
	Aspect      string `json:"aspect"`
	Quality     string `json:"quality"`
	Model       string `json:"model"`
	N           int    `json:"n"`
	Approved    bool   `json:"approved"`
	Parent      string `json:"parent"` // the generation it came from
}

func (s *server) editJob(ctx context.Context, in editReq) (imgJob, error) {
	if in.Source.empty() {
		return imgJob{}, errors.New("choose the image to change")
	}
	instr := strings.TrimSpace(clipStr(in.Instruction, maxBrief))
	kind := "Edit"
	if in.Final {
		kind, instr = "Final", imagegen.FinalInstruction
		if in.Model == "" {
			in.Model = "sunburst"
		}
		if in.Quality == "" {
			in.Quality = "high"
		}
	}
	if instr == "" {
		return imgJob{}, errors.New("say what to change")
	}
	src, err := s.loadInput(ctx, in.Source, "The image to change")
	if err != nil {
		return imgJob{}, err
	}
	inputs := []imagegen.Input{src}
	if !in.Product.empty() {
		p, err := s.loadInput(ctx, in.Product, "The product photo")
		if err != nil {
			return imgJob{}, err
		}
		inputs = append(inputs, p)
	}
	return imgJob{Kind: kind, Campaign: in.Campaign, Client: in.Client, Brief: instr, Prompt: imagegen.EditPrompt(instr, len(inputs) > 1, in.Protect),
		Tier: in.Model, Quality: in.Quality, Aspect: in.Aspect, N: in.N, Inputs: inputs, Approved: in.Approved, Parent: in.Parent}, nil
}

func (s *server) imagesEdit(w http.ResponseWriter, r *http.Request) {
	var in editReq
	if err := readJSON(w, r, &in, maxImageBody); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.imgLimit.Allow("studio") {
		writeErr(w, http.StatusTooManyRequests, "Too many image runs in a row. Wait a minute.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 220*time.Second)
	defer cancel()
	j, err := s.editJob(ctx, in)
	if err != nil {
		s.imagesErr(w, err)
		return
	}
	s.respondImages(ctx, w, r, j)
}

// wantsStream: the Generate page asks for progress events with
// "Accept: application/x-ndjson"; everyone else gets one JSON answer.
func wantsStream(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/x-ndjson")
}

func (s *server) respondImages(ctx context.Context, w http.ResponseWriter, r *http.Request, j imgJob) {
	if !wantsStream(r) {
		out, err := s.runImages(ctx, j, true, nil)
		if err != nil {
			s.imagesErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	nw := &ndjson{w: w, rc: http.NewResponseController(w), n: j.N}
	out, err := s.runImages(ctx, j, true, nw)
	if err != nil {
		if !nw.begun() {
			s.imagesErr(w, err) // refused before OpenAI was called: a normal JSON error (409 for approval)
			return
		}
		s.Log.Warn("image stream", "err", err)
		nw.send(map[string]any{"type": "error", "error": err.Error()})
		return
	}
	nw.send(map[string]any{"type": "result", "result": out})
}

// ndjson streams progress to the Generate page, one JSON object per line.
// The response starts with the first event, so errors before it are plain JSON.
type ndjson struct {
	mu      sync.Mutex
	w       http.ResponseWriter
	rc      *http.ResponseController
	n       int
	started bool
}

func (e *ndjson) begun() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.started }

func (e *ndjson) send(v map[string]any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.started {
		h := e.w.Header()
		h.Set("Content-Type", "application/x-ndjson; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Accel-Buffering", "no")
		e.w.WriteHeader(http.StatusOK)
		e.started = true
		b, _ := json.Marshal(map[string]any{"type": "begin", "images": e.n, "steps": imagegen.PartialSteps})
		_, _ = e.w.Write(append(b, '\n'))
	}
	b, _ := json.Marshal(v)
	_, _ = e.w.Write(append(b, '\n'))
	_ = e.rc.Flush()
}

func (e *ndjson) Started(i int) { e.send(map[string]any{"type": "started", "i": i}) }
func (e *ndjson) Partial(i, step int, jpeg []byte) {
	e.send(map[string]any{"type": "partial", "i": i, "step": step, "data": base64.StdEncoding.EncodeToString(jpeg)})
}
func (e *ndjson) Done(i int) { e.send(map[string]any{"type": "done", "i": i}) }
func (e *ndjson) Saving()    { e.send(map[string]any{"type": "saving"}) }
func (e *ndjson) Directing(skill string) {
	e.send(map[string]any{"type": "directing", "skill": skill})
}
func (e *ndjson) Directed(prompt string) {
	e.send(map[string]any{"type": "directed", "prompt": prompt})
}

// POST /api/images/history/{id}/remove {trash}
// Takes a run out of Generate's history. The record stays (marked removed)
// so its cost still counts toward spend, the monthly cap and the daily limit.
// With trash, its images go to Drive's bin too, except any used by a post.
func (s *server) imagesRemove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Trash bool `json:"trash"`
	}
	_ = readJSON(w, r, &in, 4<<10)
	id := r.PathValue("id")
	list, err := s.listColl(r.Context(), "gens")
	if err != nil {
		s.collErr(w, err)
		return
	}
	var rec coll.Rec
	for _, g := range list {
		if str(g["_id"]) == id {
			rec = g
		}
	}
	if rec == nil {
		writeErr(w, http.StatusNotFound, "That run isn't in the history any more.")
		return
	}
	trashed, kept := 0, 0
	if in.Trash && s.Google != nil && s.Google.Configured() {
		inUse := map[string]bool{}
		if posts, err := s.Coll.List("posts"); err == nil {
			for _, p := range posts {
				for _, l := range strings.Fields(str(p["media"])) {
					inUse[driveID(l)] = true
				}
			}
		}
		for _, l := range strings.Fields(str(rec["files"])) {
			fid := driveID(l)
			if fid == "" || !strings.Contains(l, "drive.google.com") {
				continue
			}
			if inUse[fid] {
				kept++
				continue
			}
			if err := s.Google.Trash(r.Context(), fid); err == nil {
				trashed++
			}
		}
	}
	upd := coll.Rec{}
	for k, v := range rec {
		if !strings.HasPrefix(k, "_") {
			upd[k] = v
		}
	}
	upd["hidden"] = true
	saved, err := s.Coll.Update(r.Context(), "gens", id, upd)
	if err != nil {
		s.collErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"gen": saved, "trashed": trashed, "keptForPosts": kept})
}
