package httpapi

// Studio cards (MCP Apps). Some connector tools come with an interactive
// card that Claude shows in the chat: the images from a generation (approve,
// edit, more like this, make final, discard, make a post), a post (edit the
// caption, check it, schedule or publish it) and the Instagram queue.
//
// The card's buttons call the app-only tool studio_card. Hosts never let the
// model call an app-only tool, so a post is scheduled or published only when
// Sagnik clicks the button in the card, the same as in the Studio panel.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
)

// cardURI is the one card resource; the data decides which view it shows.
const cardURI = "ui://aftermorphe/studio-card.html"

// cardMIME is what tells a host the resource is an MCP App.
const cardMIME = "text/html;profile=mcp-app"

//go:embed cards/studio-card.html
var cardHTML string

// cardResult is a tool result with a card: Data goes to the model as JSON
// text, Images as picture blocks (so Claude sees them too), Card as the
// structured content the card draws.
type cardResult struct {
	Data   any
	Images []string // base64 JPEGs
	Card   map[string]any
}

func uiMeta(visibility ...string) map[string]any {
	ui := map[string]any{"resourceUri": cardURI}
	if len(visibility) > 0 {
		ui["visibility"] = visibility
	}
	return map[string]any{"ui": ui, "ui/resourceUri": cardURI}
}

// cardResource is the resources/list entry and resources/read content.
func (s *server) cardResource(withText bool) map[string]any {
	origin := ""
	if u, err := url.Parse(s.PublicURL); err == nil && u.Scheme != "" && u.Host != "" {
		origin = u.Scheme + "://" + u.Host
	}
	csp := map[string]any{"connectDomains": []string{}, "resourceDomains": []string{}}
	if origin != "" {
		csp["resourceDomains"] = []string{origin}
	}
	r := map[string]any{"uri": cardURI, "name": "Studio card", "title": "Aftermorphe Studio", "mimeType": cardMIME,
		"description": "Images, posts and the Instagram queue, with buttons to approve, edit, schedule and publish.",
		"_meta":       map[string]any{"ui": map[string]any{"csp": csp, "prefersBorder": false}}}
	if withText {
		r["text"] = cardHTML
		delete(r, "name")
		delete(r, "title")
		delete(r, "description")
	}
	return r
}

// ---- signed card pictures ----

const cardImgTTL = 24 * time.Hour

func (s *server) cardSig(id string, exp int64) string {
	m := hmac.New(sha256.New, s.Sessions.Secret)
	fmt.Fprintf(m, "card|%s|%d", id, exp)
	return hex.EncodeToString(m.Sum(nil))[:32]
}

// cardImg is a signed, expiring link to a JPEG of a Drive image, small
// (thumbnail) or large (viewer), served from Studio's own origin so the
// card's sandbox can load it.
func (s *server) cardImg(id string, large bool) string {
	exp := time.Now().Add(cardImgTTL).Unix()
	w := "640"
	if large {
		w = "1600"
	}
	return strings.TrimRight(s.PublicURL, "/") + "/c/" + strconv.FormatInt(exp, 10) + "/" + url.PathEscape(id) + "/" + s.cardSig(id, exp) + "/" + w + ".jpg"
}

func (s *server) cardPicture(w http.ResponseWriter, r *http.Request) {
	id, sig := r.PathValue("id"), r.PathValue("sig")
	exp, err := strconv.ParseInt(r.PathValue("exp"), 10, 64)
	if err != nil || time.Now().Unix() > exp || !hmac.Equal([]byte(sig), []byte(s.cardSig(id, exp))) {
		http.NotFound(w, r)
		return
	}
	size := thumbMax
	if r.PathValue("w") == "1600.jpg" {
		size = 1600
	}
	key := id + ":" + strconv.Itoa(size)
	b, ok := s.thumbs.get(key)
	if !ok {
		if s.Google == nil || !s.Google.Configured() {
			http.Error(w, "Google isn't connected", http.StatusServiceUnavailable)
			return
		}
		data, _, err := s.Google.Download(r.Context(), id)
		if err != nil {
			s.Log.Warn("card picture", "id", id, "err", err)
			http.Error(w, "unavailable", http.StatusBadGateway)
			return
		}
		b = shrinkJPEG(data, size)
		if !isJPEG(b) {
			if j, err := toJPEG(b); err == nil {
				b = shrinkJPEG(j, size)
			}
		}
		s.thumbs.put(key, b)
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(b)
}

func isJPEG(b []byte) bool { return len(b) > 2 && b[0] == 0xFF && b[1] == 0xD8 }

type cardPic struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	Link  string `json:"link,omitempty"` // Drive
	Thumb string `json:"thumb"`
	Src   string `json:"src"`
	Data  string `json:"data,omitempty"` // small inline copy, so the card never depends on a picture link
}

func (s *server) cardPics(ids []string, names map[string]string) []cardPic {
	out := []cardPic{}
	for _, id := range ids {
		if !fileIDRe.MatchString(id) {
			continue
		}
		out = append(out, cardPic{ID: id, Name: names[id], Link: "https://drive.google.com/file/d/" + id + "/view", Thumb: s.cardImg(id, false), Src: s.cardImg(id, true)})
	}
	return out
}

// ---- card data ----

// genCard is the generate card's data for a finished run.
func (s *server) genCard(out imgOut, client, campaign string) map[string]any {
	var ids []string
	names := map[string]string{}
	for _, f := range out.Images {
		if f.ID != "" {
			ids = append(ids, f.ID)
			names[f.ID] = f.Name
		}
	}
	return map[string]any{"kind": "gen", "generation_id": out.Generation["_id"], "model": out.Generation["model"], "quality": out.Generation["quality"],
		"size": out.Generation["size"], "cost_usd": out.CostUSD, "month_spend_usd": out.Usage.MonthUSD, "cap_usd": out.Usage.CapUSD,
		"client": client, "campaign": campaign, "warning": out.Warning, "images": s.cardPics(ids, names), "gemini": s.Gemini.Enabled()}
}

// genResult is a finished run as a card result: the model gets small copies
// to look at, and the card gets the same copies inline (data: URLs), so the
// pictures show even where the host blocks or can't reach Studio's links.
func (s *server) genResult(out imgOut, data any, client, campaign string) cardResult {
	pics := s.modelPictures(out)
	card := s.genCard(out, client, campaign)
	byID := map[string]string{}
	k := 0
	for i, d := range out.Data {
		raw, err := base64.StdEncoding.DecodeString(d)
		if err != nil || !isJPEG(shrinkJPEG(raw, 512)) {
			continue
		}
		if i < len(out.Images) && out.Images[i].ID != "" && k < len(pics) {
			byID[out.Images[i].ID] = pics[k]
		}
		k++
	}
	if imgs, ok := card["images"].([]cardPic); ok {
		for i := range imgs {
			if b := byID[imgs[i].ID]; b != "" {
				imgs[i].Data = "data:image/jpeg;base64," + b
			}
		}
	}
	return cardResult{Data: data, Images: pics, Card: card}
}

// modelPictures are small JPEGs of a run's images for the model to look at.
// They also warm the card's thumbnail cache.
func (s *server) modelPictures(out imgOut) []string {
	var pics []string
	for i, d := range out.Data {
		raw, err := base64.StdEncoding.DecodeString(d)
		if err != nil {
			continue
		}
		if i < len(out.Images) && out.Images[i].ID != "" {
			s.thumbs.put(out.Images[i].ID+":"+strconv.Itoa(thumbMax), shrinkJPEG(raw, thumbMax))
			s.thumbs.put(out.Images[i].ID+":1600", shrinkJPEG(raw, 1600))
		}
		small := shrinkJPEG(raw, 512)
		if !isJPEG(small) {
			continue
		}
		pics = append(pics, base64.StdEncoding.EncodeToString(small))
	}
	return pics
}

func (s *server) postCard(rec coll.Rec) map[string]any {
	ids := mediaIDs(recStr(rec, "media"))
	endCard, _ := rec["endCard"].(bool)
	ai, _ := rec["ai"].(bool)
	p := map[string]any{"id": recStr(rec, "_id"), "title": recStr(rec, "title"), "status": recStr(rec, "status"), "date": recStr(rec, "date"),
		"time": recStr(rec, "time"), "format": recStr(rec, "format"), "caption": recStr(rec, "notes"), "brand": recStr(rec, "brand"),
		"platform": recStr(rec, "platform"), "link": recStr(rec, "link"), "error": recStr(rec, "error"), "endCard": endCard, "ai": ai,
		"media": s.cardPics(ids, nil)}
	if p["format"] == "" {
		p["format"] = map[bool]string{true: "Carousel", false: "Static"}[len(ids) > 1]
	}
	return p
}

func (s *server) queueCard(ctx context.Context) (map[string]any, error) {
	list, err := s.listColl(ctx, "posts")
	if err != nil {
		return nil, err
	}
	today := time.Now().In(ist).Format("2006-01-02")
	var up []coll.Rec
	for _, r := range list {
		if !isInstagram(r) {
			continue
		}
		switch recStr(r, "status") {
		case "Scheduled", "Ready", "Failed", "Publishing", "Drafting":
			up = append(up, r)
		case "Posted":
			if recStr(r, "date") >= today {
				up = append(up, r)
			}
		}
	}
	sort.Slice(up, func(i, j int) bool {
		a, b := recStr(up[i], "date")+" "+recStr(up[i], "time"), recStr(up[j], "date")+" "+recStr(up[j], "time")
		return a < b
	})
	if len(up) > 30 {
		up = up[:30]
	}
	var posts []map[string]any
	for _, r := range up {
		posts = append(posts, s.postCard(r))
	}
	return map[string]any{"kind": "queue", "today": today, "posts": posts, "gemini": s.Gemini.Enabled()}, nil
}

// nextFreeDay is the first day from tomorrow with no Instagram post planned.
func (s *server) nextFreeDay(ctx context.Context) string {
	list, _ := s.listColl(ctx, "posts")
	taken := map[string]bool{}
	for _, r := range list {
		if isInstagram(r) && recStr(r, "status") != "Idea" {
			taken[recStr(r, "date")] = true
		}
	}
	d := time.Now().In(ist).AddDate(0, 0, 1)
	for i := 0; i < 60 && taken[d.Format("2006-01-02")]; i++ {
		d = d.AddDate(0, 0, 1)
	}
	return d.Format("2006-01-02")
}

// ---- model-visible card tools ----

func (s *server) toolShowPost(ctx context.Context, a map[string]any) (any, error) {
	if err := s.Coll.Fresh(ctx, "posts", 0); err != nil {
		return nil, err
	}
	rec, ok := s.findPost(arg(a, "post_id"))
	if !ok {
		return nil, errors.New("no post with that id; list_records type posts gives the ids")
	}
	card := s.postCard(rec)
	card["kind"], card["gemini"] = "post", s.Gemini.Enabled()
	return cardResult{Data: map[string]any{"post": postSummary(rec), "card": "shown: Sagnik can edit the caption, check the images, and schedule or publish from the card"}, Card: map[string]any{"kind": "post", "post": card, "gemini": s.Gemini.Enabled()}}, nil
}

func (s *server) toolShowQueue(ctx context.Context, _ map[string]any) (any, error) {
	_ = s.Coll.Fresh(ctx, "posts", 0)
	q, err := s.queueCard(ctx)
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	for _, p := range q["posts"].([]map[string]any) {
		rows = append(rows, map[string]any{"id": p["id"], "title": p["title"], "status": p["status"], "date": p["date"], "time": p["time"]})
	}
	return cardResult{Data: map[string]any{"queue": rows, "card": "shown: Sagnik can publish, schedule, reschedule or unschedule from the card"}, Card: q}, nil
}

// ---- the app-only tool behind the card's buttons ----

func (s *server) toolStudioCard(ctx context.Context, a map[string]any) (any, error) {
	op := arg(a, "op")
	done := func(card map[string]any, note string) (any, error) {
		return cardResult{Data: map[string]any{"ok": true, "note": note}, Card: card}, nil
	}
	switch op {
	case "refresh":
		// Fresh picture links for images or a post (links last a day).
		if id := arg(a, "post_id"); id != "" {
			return s.cardPost(ctx, id, "")
		}
		return done(map[string]any{"kind": "pics", "images": s.cardPics(argList(a, "file_ids"), nil)}, "")
	case "more", "edit", "final":
		if err := s.needDriveForImages(); err != nil {
			return nil, err
		}
		if !s.imgLimit.Allow("mcp") {
			return nil, errors.New("too many image runs in a row; wait a minute")
		}
		var j imgJob
		var err error
		client, campaign := arg(a, "client"), arg(a, "campaign")
		switch op {
		case "more":
			src, _ := a["args"].(map[string]any)
			if src == nil {
				return nil, errors.New("the card lost the original request; ask Claude to run it again")
			}
			in := genReq{Campaign: arg(src, "campaign"), Client: arg(src, "client"), Product: imgIn{FileID: arg(src, "product_file_id")}, Protect: arg(src, "protect"),
				Direction: arg(src, "direction"), Aspect: arg(src, "aspect"), Quality: arg(src, "quality"), Model: arg(src, "model"), N: argInt(src, "n"),
				Brief: arg(src, "brief"), Skill: arg(src, "skill")}
			if in.Model == "sunburst" || in.Model == "" {
				in.Model = "flare" // more drafts; finals stay a separate click
			}
			if in.Aspect == "" {
				in.Aspect = "4:5"
			}
			if refs, ok := src["references"].([]any); ok {
				for _, x := range refs {
					m, _ := x.(map[string]any)
					in.References = append(in.References, imgIn{FileID: arg(m, "file_id"), Role: arg(m, "role")})
				}
			}
			client, campaign = in.Client, in.Campaign
			j, err = s.genJob(ctx, in)
		case "edit", "final":
			in := editReq{Campaign: campaign, Client: client, Source: imgIn{FileID: arg(a, "file_id")}, Instruction: arg(a, "instruction"),
				Aspect: arg(a, "aspect"), Parent: arg(a, "file_id"), Product: imgIn{FileID: arg(a, "product_file_id")}, Protect: arg(a, "protect")}
			if in.Aspect == "" {
				in.Aspect = "4:5"
			}
			if op == "final" {
				in.Final, in.Approved, in.Model = true, true, "sunburst" // the click on "Make final" is the approval
			} else {
				if strings.TrimSpace(in.Instruction) == "" {
					return nil, errors.New("say what to change")
				}
				in.Model = "flare"
			}
			j, err = s.editJob(ctx, in)
		}
		if err != nil {
			return nil, err
		}
		g, err := s.startLive(ctx, op, j, client, campaign, func(out imgOut) any {
			return map[string]any{"ok": true, "op": op, "cost_usd": out.CostUSD, "images": out.Images}
		})
		if err != nil {
			return nil, err
		}
		return cardResult{Data: map[string]any{"ok": true, "job_id": g.id, "status": "started"}, Card: g.status()}, nil
	case "wait":
		return s.cardWait(ctx, arg(a, "job_id"))
	case "make_post":
		ids := argList(a, "file_ids")
		if len(ids) == 0 {
			return nil, errors.New("approve at least one image first")
		}
		if len(ids) > 10 {
			ids = ids[:10]
		}
		var links []string
		for _, id := range ids {
			if fileIDRe.MatchString(id) {
				links = append(links, "https://drive.google.com/file/d/"+id+"/view")
			}
		}
		brand := arg(a, "client")
		if brand == "" {
			brand = "Aftermorphe"
		}
		title := clipStr(strings.TrimSpace(arg(a, "title")), 120)
		if title == "" {
			title = strings.TrimSpace(arg(a, "campaign"))
		}
		if title == "" {
			title = "New post " + time.Now().In(ist).Format("2 Jan")
		}
		format := "Static"
		if len(links) > 1 {
			format = "Carousel"
		}
		rec := coll.Rec{"title": title, "platform": "Instagram", "brand": brand, "format": format, "media": strings.Join(links, "\n"),
			"status": "Drafting", "date": s.nextFreeDay(ctx), "time": "19:00", "endCard": true, "ai": true}
		note := ""
		if s.Gemini.Enabled() {
			cctx, cancel := context.WithTimeout(ctx, 100*time.Second)
			opts, _, _, _, err := s.captionOptions(cctx, assistIn{Media: ids, Brand: brand, Format: format, Title: title, Angle: arg(a, "angle")})
			cancel()
			if err == nil && len(opts.Options) > 0 {
				o := opts.Options[0]
				c := strings.TrimSpace(o.Caption)
				if len(o.Hashtags) > 0 {
					c += "\n\n#" + strings.Join(o.Hashtags, " #")
				}
				rec["notes"] = c
			} else if err != nil {
				note = "Caption not written: " + err.Error()
			}
		}
		saved, err := s.Coll.Create(ctx, "posts", rec)
		if err != nil {
			return nil, err
		}
		s.afterCreate("posts", saved)
		return s.cardPost(ctx, recStr(saved, "_id"), note)
	case "post":
		return s.cardPost(ctx, arg(a, "post_id"), "")
	case "save_post", "schedule", "unschedule":
		id := arg(a, "post_id")
		_ = s.Coll.Fresh(ctx, "posts", 0)
		rec, ok := s.findPost(id)
		if !ok {
			return nil, errors.New("that post is gone; refresh the card")
		}
		switch recStr(rec, "status") {
		case "Posted", "Publishing":
			return nil, errors.New("this post is already on Instagram (or going out now)")
		}
		change := coll.Rec{}
		for _, k := range []string{"title", "date", "time", "format"} {
			if v, ok := a[k]; ok {
				change[k] = strings.TrimSpace(str(v))
			}
		}
		if v, ok := a["caption"]; ok {
			c := str(v)
			if len([]rune(c)) > 2200 {
				return nil, errors.New("Instagram captions are at most 2,200 characters")
			}
			change["notes"] = c
		}
		if t, ok := change["time"]; ok && t != "" && !hhmm.MatchString(str(t)) {
			return nil, errors.New("time must be HH:MM (24-hour, India time)")
		}
		if d, ok := change["date"]; ok && d != "" {
			if _, err := time.Parse("2006-01-02", str(d)); err != nil {
				return nil, errors.New("date must be YYYY-MM-DD")
			}
		}
		note := ""
		switch op {
		case "schedule":
			next := coll.Rec{}
			for k, v := range rec {
				next[k] = v
			}
			for k, v := range change {
				next[k] = v
			}
			at, ok := dueAt(next)
			if !ok {
				return nil, errors.New("pick a date and time")
			}
			if at.Before(time.Now().Add(2 * time.Minute)) {
				return nil, errors.New("that time has passed: pick a later one, or use Publish now")
			}
			if len(mediaIDs(recStr(next, "media"))) == 0 {
				return nil, errors.New("add at least one image or video first")
			}
			change["status"], change["platform"], change["error"] = "Scheduled", "Instagram", ""
			note = "Scheduled for " + at.Format("Mon 2 Jan, 15:04") + " India time."
		case "unschedule":
			change["status"] = "Ready"
			note = "Unscheduled: it's Ready, and won't go out until it's scheduled again."
		}
		saved, err := s.savePost(ctx, rec, change)
		if err != nil {
			return nil, err
		}
		s.igCache.clear()
		s.Log.Info("card post change", "post", id, "op", op)
		return s.cardPost(ctx, recStr(saved, "_id"), note)
	case "publish":
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
		defer cancel()
		rec, err := s.publishPost(pctx, arg(a, "post_id"))
		if err != nil {
			return nil, err
		}
		s.Log.Info("card publish", "post", recStr(rec, "_id"))
		return s.cardPost(ctx, recStr(rec, "_id"), "Published on Instagram.")
	case "captions", "check":
		if !s.Gemini.Enabled() {
			return nil, errors.New("add a Gemini API key in Connections → API keys → Google AI first")
		}
		_ = s.Coll.Fresh(ctx, "posts", 0)
		rec, ok := s.findPost(arg(a, "post_id"))
		if !ok {
			return nil, errors.New("that post is gone; refresh the card")
		}
		in := assistIn{Media: mediaIDs(recStr(rec, "media")), Brand: recStr(rec, "brand"), Format: recStr(rec, "format"), Title: recStr(rec, "title"),
			Caption: recStr(rec, "notes"), Angle: arg(a, "angle"), Search: argBool(a, "search")}
		if c, ok := a["caption"]; ok {
			in.Caption = str(c)
		}
		gctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		if op == "check" {
			rv, notes, _, err := s.reviewPost(gctx, in)
			if err != nil {
				return nil, err
			}
			return done(map[string]any{"kind": "review", "review": rv, "notes": notes}, "")
		}
		opts, sources, notes, _, err := s.captionOptions(gctx, in)
		if err != nil {
			return nil, err
		}
		return done(map[string]any{"kind": "captions", "options": opts.Options, "sources": sources, "notes": notes}, "")
	case "queue":
		_ = s.Coll.Fresh(ctx, "posts", 0)
		q, err := s.queueCard(ctx)
		if err != nil {
			return nil, err
		}
		return done(q, "")
	}
	return nil, fmt.Errorf("unknown card action %q", op)
}

func (s *server) cardPost(ctx context.Context, id, note string) (any, error) {
	_ = s.Coll.Fresh(ctx, "posts", 0)
	rec, ok := s.findPost(id)
	if !ok {
		return nil, errors.New("that post is gone")
	}
	return cardResult{Data: map[string]any{"ok": true, "post": postSummary(rec), "note": note},
		Card: map[string]any{"kind": "post", "post": s.postCard(rec), "note": note, "gemini": s.Gemini.Enabled()}}, nil
}
