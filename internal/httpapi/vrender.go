package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/render"
)

// Board is a project's storyboard: the order of the final video.
type Board struct {
	Items     []BoardItem `json:"items"`
	Voice     *BoardTrack `json:"voice,omitempty"`
	Music     *BoardTrack `json:"music,omitempty"`
	End       *BoardItem  `json:"end,omitempty"`
	ClipVol   *float64    `json:"clipVolume,omitempty"` // the shots' own sound; default 1
	Ratio     string      `json:"ratio,omitempty"`      // output frame; default the project's
	Captions  bool        `json:"captions"`             // burn captions in
	FileTitle string      `json:"title,omitempty"`
}

// BoardItem is one shot (a video asset) or still (an image asset).
type BoardItem struct {
	Asset   string  `json:"asset"`
	In      float64 `json:"in,omitempty"`
	Out     float64 `json:"out,omitempty"`
	Seconds float64 `json:"seconds,omitempty"` // stills
	Caption string  `json:"caption,omitempty"`
	Mute    bool    `json:"mute,omitempty"`
}

// BoardTrack is a voiceover or music track.
type BoardTrack struct {
	Asset  string  `json:"asset"`
	Volume float64 `json:"volume"`
	Start  float64 `json:"start,omitempty"`
}

const maxBoardItems = 40

// vpCheckBoard validates a storyboard against the project's assets and
// returns it tidied.
func (s *server) vpCheckBoard(pid string, raw json.RawMessage) ([]byte, error) {
	var b Board
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, errors.New("the storyboard isn't valid")
	}
	if len(b.Items) > maxBoardItems {
		return nil, fmt.Errorf("a storyboard holds up to %d shots", maxBoardItems)
	}
	if b.Ratio != "" && !validRatio(b.Ratio) && b.Ratio != "4:5" {
		return nil, errors.New("choose an aspect ratio for the video")
	}
	byID := map[string]coll.Rec{}
	for _, a := range s.vpAssets(pid) {
		byID[str(a["_id"])] = a
	}
	is := func(id, what string) (coll.Rec, error) {
		a, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("the storyboard uses an asset that isn't in this project")
		}
		m := recStr(a, "mime")
		if (what == "picture" && !strings.HasPrefix(m, "image/")) || (what == "sound" && !strings.HasPrefix(m, "audio/")) ||
			(what == "shot" && !strings.HasPrefix(m, "video/") && !strings.HasPrefix(m, "image/")) {
			return nil, fmt.Errorf("@%s can't be used as a %s", recStr(a, "name"), what)
		}
		return a, nil
	}
	for i := range b.Items {
		it := &b.Items[i]
		a, err := is(it.Asset, "shot")
		if err != nil {
			return nil, err
		}
		it.Caption = clipStr(strings.TrimSpace(it.Caption), 200)
		if strings.HasPrefix(recStr(a, "mime"), "image/") {
			it.In, it.Out = 0, 0
			if it.Seconds <= 0 {
				it.Seconds = 3
			}
			if it.Seconds > 30 {
				it.Seconds = 30
			}
		} else {
			it.Seconds = 0
			if it.In < 0 {
				it.In = 0
			}
			if it.Out != 0 && it.Out <= it.In+.2 {
				return nil, fmt.Errorf("shot %d ends before it starts", i+1)
			}
		}
	}
	for _, t := range []*BoardTrack{b.Voice, b.Music} {
		if t == nil {
			continue
		}
		if _, err := is(t.Asset, "sound"); err != nil {
			return nil, err
		}
		t.Volume = clamp(t.Volume, 0, 4)
		t.Start = clamp(t.Start, 0, render.MaxSeconds)
	}
	if b.End != nil {
		if b.End.Asset == "" {
			b.End = nil
		} else {
			if _, err := is(b.End.Asset, "picture"); err != nil {
				return nil, err
			}
			b.End.Seconds = clamp(b.End.Seconds, .5, 10)
			b.End.Caption, b.End.In, b.End.Out = "", 0, 0
		}
	}
	if b.ClipVol != nil {
		v := clamp(*b.ClipVol, 0, 4)
		b.ClipVol = &v
	}
	b.FileTitle = clipStr(strings.TrimSpace(b.FileTitle), 80)
	return json.Marshal(b)
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

var renderMu sync.Mutex // one render at a time on an instance: ffmpeg uses both CPUs

// vpRender renders the storyboard into the project's Renders folder,
// streaming progress (NDJSON) as it goes.
func (s *server) vpRender(w http.ResponseWriter, r *http.Request) {
	if !render.Available() {
		writeErr(w, http.StatusServiceUnavailable, render.ErrNoFFmpeg.Error())
		return
	}
	if !s.needGoogle(w) {
		return
	}
	p, ok := s.vpProject(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That project no longer exists.")
		return
	}
	raw := []byte(recStr(p, "board"))
	var in struct {
		Board json.RawMessage `json:"board"`
	}
	if r.ContentLength != 0 {
		if err := readJSON(w, r, &in, 64<<10); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if len(in.Board) > 0 {
		b, err := s.vpCheckBoard(str(p["_id"]), in.Board)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		raw = b
		if _, err := s.patchRec(r.Context(), "projects", str(p["_id"]), coll.Rec{"board": string(b)}); err != nil {
			s.collErr(w, err)
			return
		}
	} else if len(raw) == 0 {
		writeErr(w, http.StatusBadRequest, "Add shots to the storyboard first.")
		return
	} else if b, err := s.vpCheckBoard(str(p["_id"]), raw); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	} else {
		raw = b
	}
	var b Board
	_ = json.Unmarshal(raw, &b)
	if len(b.Items) == 0 {
		writeErr(w, http.StatusBadRequest, "Add shots to the storyboard first.")
		return
	}
	if !renderMu.TryLock() {
		writeErr(w, http.StatusConflict, "Another video is rendering. Try again when it's done.")
		return
	}
	defer renderMu.Unlock()

	// Renders run longer than the server's usual write timeout.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(16 * time.Minute))
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	started := false
	send := func(v map[string]any) {
		if !started {
			h := w.Header()
			h.Set("Content-Type", "application/x-ndjson; charset=utf-8")
			h.Set("Cache-Control", "no-store")
			h.Set("X-Accel-Buffering", "no")
			w.WriteHeader(http.StatusOK)
			started = true
		}
		bb, _ := json.Marshal(v)
		_, _ = w.Write(append(bb, '\n'))
		_ = rc.Flush()
	}
	fail := func(err error) {
		s.Log.Warn("render", "project", logStr(str(p["_id"])), "err", err)
		send(map[string]any{"type": "error", "error": err.Error()})
	}

	work, err := os.MkdirTemp("", "render-")
	if err != nil {
		fail(err)
		return
	}
	defer os.RemoveAll(work)
	byID := map[string]coll.Rec{}
	for _, a := range s.vpAssets(str(p["_id"])) {
		byID[str(a["_id"])] = a
	}
	local := map[string]string{}
	fetch := func(id string) (string, error) {
		if f, ok := local[id]; ok {
			return f, nil
		}
		a := byID[id]
		send(map[string]any{"type": "step", "text": "Fetching @" + recStr(a, "name") + " from Drive"})
		body, _, _, err := s.Google.Open(ctx, recStr(a, "file"))
		if err != nil {
			return "", fmt.Errorf("couldn't open @%s in Drive: %w", recStr(a, "name"), err)
		}
		defer body.Close()
		f := filepath.Join(work, fmt.Sprintf("in%d%s", len(local), path.Ext(extFor(recStr(a, "mime")))))
		out, err := os.Create(f) // #nosec G304 -- a new file in our own temp dir
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(out, io.LimitReader(body, 1<<30)); err != nil {
			_ = out.Close()
			return "", fmt.Errorf("couldn't download @%s: %w", recStr(a, "name"), err)
		}
		if err := out.Close(); err != nil {
			return "", err
		}
		local[id] = f
		return f, nil
	}
	ratio := b.Ratio
	if ratio == "" {
		ratio = recStr(p, "ratio")
	}
	pw, ph := render.Size(ratio)
	plan := render.Plan{W: pw, H: ph, ClipVol: 1, Out: filepath.Join(work, "final.mp4")}
	if b.ClipVol != nil {
		plan.ClipVol = *b.ClipVol
		if plan.ClipVol == 0 {
			plan.ClipVol = -1 // muted on purpose (render treats 0 as "as recorded")
		}
	}
	for _, it := range b.Items {
		f, err := fetch(it.Asset)
		if err != nil {
			fail(err)
			return
		}
		ri := render.Item{Path: f, In: it.In, Out: it.Out, Mute: it.Mute}
		if b.Captions {
			ri.Caption = it.Caption
		}
		if strings.HasPrefix(recStr(byID[it.Asset], "mime"), "image/") {
			ri.Still, ri.Seconds = true, it.Seconds
		}
		plan.Items = append(plan.Items, ri)
	}
	for _, t := range []struct {
		b    *BoardTrack
		into **render.Track
		loop bool
	}{{b.Voice, &plan.Voice, false}, {b.Music, &plan.Music, true}} {
		if t.b == nil {
			continue
		}
		f, err := fetch(t.b.Asset)
		if err != nil {
			fail(err)
			return
		}
		*t.into = &render.Track{Path: f, Volume: t.b.Volume, Start: t.b.Start, Loop: t.loop}
	}
	if b.End != nil {
		f, err := fetch(b.End.Asset)
		if err != nil {
			fail(err)
			return
		}
		plan.End = &render.Item{Path: f, Still: true, Seconds: b.End.Seconds}
	}
	send(map[string]any{"type": "step", "text": "Rendering"})
	last := -1
	err = render.Run(ctx, plan, work, func(f float64) {
		if pc := int(f * 100); pc >= last+3 {
			last = pc
			send(map[string]any{"type": "progress", "p": f})
		}
	})
	if err != nil {
		fail(err)
		return
	}
	send(map[string]any{"type": "step", "text": "Saving to Drive"})
	pr, _ := render.ProbeFile(ctx, plan.Out)
	folder, err := s.vpFolder(ctx, p, vpFolderFor("Render"))
	if err != nil {
		fail(err)
		return
	}
	title := b.FileTitle
	if title == "" {
		title = recStr(p, "name")
	}
	out, err := os.Open(plan.Out) // #nosec G304 -- the render's own output in our temp dir
	if err != nil {
		fail(err)
		return
	}
	defer out.Close()
	fname := clipStr(fmt.Sprintf("%s – %s – final %s %s.mp4", brandOf(recStr(p, "client")), title, strings.ReplaceAll(ratio, ":", "x"), time.Now().In(ist).Format("2006-01-02 1504")), 200)
	f, err := s.Google.UploadTo(ctx, folder, fname, "video/mp4", out)
	if err != nil {
		fail(err)
		return
	}
	s.assets.add(f.ID)
	a, err := s.Coll.Create(ctx, "passets", coll.Rec{"name": uniqueName(s.vpAssets(str(p["_id"])), "final", ""), "project": str(p["_id"]), "kind": "Render",
		"file": f.ID, "mime": "video/mp4", "seconds": float64(int(pr.Seconds*10+.5)) / 10, "note": clipStr(title, 2000), "source": "Studio render", "created": today()})
	if err != nil {
		fail(err)
		return
	}
	if st := str(p["status"]); st == "Planning" || st == "In progress" {
		_, _ = s.patchRec(ctx, "projects", str(p["_id"]), coll.Rec{"status": "Review"})
	}
	s.Log.Info("render done", "project", logStr(str(p["_id"])), "seconds", pr.Seconds)
	send(map[string]any{"type": "result", "asset": a, "link": f.Link})
}
