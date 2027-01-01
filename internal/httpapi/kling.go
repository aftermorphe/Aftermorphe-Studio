package httpapi

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/kling"
	"github.com/aftermorphe/aftermorphe-studio/internal/muse"
)

// Video models. A shot is made by Muse Video 2 or by one of Kling's models;
// this file holds what differs between them, and Kling's draft → final step.

func isMuse(model string) bool { return model == "" || model == "muse" }

func videoModelID(model string) string {
	if isMuse(model) {
		return "muse"
	}
	return model
}

// videoName is a model's name for people.
func videoName(model string) string {
	if isMuse(model) {
		return "Muse Video 2"
	}
	if m, ok := kling.Find(model); ok {
		return m.Name
	}
	return "Kling"
}

func videoVendor(model string) string {
	if isMuse(model) {
		return "Meta"
	}
	return "Kling"
}

// videoReady says what's missing before a model can be used.
func (s *server) videoReady(model string) error {
	if isMuse(model) {
		if !s.Muse.Enabled() {
			return muse.ErrNoKey
		}
		return nil
	}
	if !s.Kling.Enabled() {
		return kling.ErrNoKey
	}
	return nil
}

// videoJob is a job's state, whichever model runs it.
type videoJob struct {
	ID         string
	Status     string // queued, in_progress, completed, failed
	Progress   int
	Failure    string
	Draft      string // Kling 4.5 drafts: the id their final is made from
	DraftUntil time.Time
}

func museJob(j muse.Job) videoJob {
	return videoJob{ID: j.ID, Status: j.Status, Progress: j.Progress, Failure: j.Failure()}
}

func (s *server) videoJob(ctx context.Context, c coll.Rec) (videoJob, error) {
	if isMuse(recStr(c, "model")) {
		j, err := s.Muse.Get(ctx, recStr(c, "job"))
		return museJob(j), err
	}
	j, err := s.Kling.Get(ctx, recStr(c, "job"))
	if err != nil {
		return videoJob{}, err
	}
	out := videoJob{ID: j.ID, Status: j.Status, Failure: j.Message}
	if m, _ := kling.Find(recStr(c, "model")); m.Draft && j.Status == "completed" {
		out.Draft, out.DraftUntil = j.OutputID, j.Expires
		if out.DraftUntil.IsZero() {
			at, err := time.Parse(time.RFC3339, recStr(c, "at"))
			if err != nil {
				at = time.Now()
			}
			out.DraftUntil = at.Add(kling.DraftLife)
		}
	}
	return out, nil
}

func (s *server) videoContent(ctx context.Context, c coll.Rec) (io.ReadCloser, error) {
	get := s.Muse.Content
	if !isMuse(recStr(c, "model")) {
		get = s.Kling.Content
	}
	body, _, err := get(ctx, recStr(c, "job"))
	return body, err
}

// startStatus is the HTTP status for a shot that couldn't start.
func startStatus(err error) int {
	var me *muse.APIError
	var ke *kling.APIError
	if (errors.As(err, &me) && me.Status == http.StatusTooManyRequests) || (errors.As(err, &ke) && ke.Status == http.StatusTooManyRequests) {
		return http.StatusTooManyRequests
	}
	return http.StatusBadGateway
}

// planKling checks a shot against what its Kling model takes, and prices it.
func planKling(pl shotPlan, in shotIn) (shotPlan, error) {
	m := pl.kling
	if in.After != "" {
		return shotPlan{}, fmt.Errorf("%s can't continue from another shot. Choose “A new shot”, or use Muse Video 2", m.Name)
	}
	if len(pl.tr.Videos)+len(pl.tr.Audios) > 0 {
		names := append(append([]string{}, pl.tr.Videos...), pl.tr.Audios...)
		return shotPlan{}, fmt.Errorf("Studio sends only pictures to Kling for now. Take out @%s, or use Muse Video 2", strings.Join(names, ", @"))
	}
	if len(pl.tr.Images) > m.MaxImages {
		return shotPlan{}, m.TooManyImages()
	}
	pl.tr.Prompt = m.Prompt(pl.tr.Prompt)
	pl.cost = m.Cost(in.Seconds)
	return pl, nil
}

// klingImageSide is the longest side sent to Kling: plenty for a 1080p
// video, and small enough for ten pictures in one request.
const klingImageSide = 2048

// klingImage is a picture asset as Kling takes it: base64 JPEG or PNG.
func (s *server) klingImage(ctx context.Context, a coll.Rec) (string, error) {
	name := recStr(a, "name")
	body, _, _, err := s.Google.Open(ctx, recStr(a, "file"))
	if err != nil {
		return "", fmt.Errorf("couldn't open @%s in Drive: %w", name, err)
	}
	defer body.Close()
	const limit = 30 << 20
	b, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return "", fmt.Errorf("couldn't read @%s from Drive: %w", name, err)
	}
	if len(b) > limit {
		return "", fmt.Errorf("@%s is over 30 MB, the most Kling takes", name)
	}
	b = shrinkJPEG(b, klingImageSide)
	if t := http.DetectContentType(b); t != "image/jpeg" && t != "image/png" {
		if b, err = toJPEG(b); err != nil {
			return "", fmt.Errorf("Kling takes JPG or PNG pictures: save @%s as one of those and upload it again", name)
		}
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

func (s *server) startKling(ctx context.Context, in shotIn, pl shotPlan) (videoJob, error) {
	req := kling.Request{Model: pl.kling, Prompt: pl.tr.Prompt, Duration: in.Seconds, Ratio: in.Ratio}
	for _, n := range pl.tr.Images {
		img, err := s.klingImage(ctx, pl.assets[n])
		if err != nil {
			return videoJob{}, err
		}
		req.Images = append(req.Images, img)
	}
	j, err := s.Kling.Create(ctx, req)
	return videoJob{ID: j.ID, Status: j.Status}, err
}

// vpShotFinal turns a finished Kling 4.5 draft into its 1080p final, as a
// new shot. Like any shot it costs money, so it needs approved: true.
func (s *server) vpShotFinal(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vpShot(r.PathValue("sid"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That shot no longer exists.")
		return
	}
	var in struct {
		Approved bool `json:"approved"`
	}
	if err := readJSON(w, r, &in, 4096); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.Kling.Enabled() {
		writeErr(w, http.StatusBadRequest, kling.ErrNoKey.Error())
		return
	}
	if !s.needGoogle(w) {
		return
	}
	if recStr(c, "draft") == "" || str(c["status"]) != "Done" {
		writeErr(w, http.StatusBadRequest, "Only a finished Kling 4.5 draft can be made into a final.")
		return
	}
	if until, err := time.Parse(time.RFC3339, recStr(c, "draftUntil")); err == nil && time.Now().After(until) {
		writeErr(w, http.StatusBadRequest, "Kling keeps drafts for 14 days and this one has expired. Reuse its prompt to make it again.")
		return
	}
	p, ok := s.vpProject(recStr(c, "project"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That project no longer exists.")
		return
	}
	m, _ := kling.Find(kling.FinalID)
	secs := int(numOf(c["seconds"]))
	pl := shotPlan{kling: m, cost: m.Cost(secs)}
	if !in.Approved {
		writeJSON(w, http.StatusConflict, map[string]any{"error": fmt.Sprintf("The 1080p final costs about $%.2f. Approve it to start.", pl.cost), "cost": pl.cost, "needsApproval": true})
		return
	}
	if !s.imgLimit.Allow("video:" + s.user(r)) {
		writeErr(w, http.StatusTooManyRequests, "Easy: a few shots a minute at most. Try again in a moment.")
		return
	}
	// A double click mustn't pay for two finals.
	key := "final:" + str(c["_id"])
	if _, busy := s.shotBusy.LoadOrStore(key, true); busy {
		writeErr(w, http.StatusConflict, "This draft's final is already being started.")
		return
	}
	defer s.shotBusy.Delete(key)
	for _, x := range s.vpShots(str(p["_id"])) {
		if recStr(x, "from") == str(c["_id"]) && str(x["status"]) != "Failed" && x["hidden"] != true {
			writeErr(w, http.StatusConflict, "This draft already has a final in the history.")
			return
		}
	}
	job, err := s.Kling.Finish(r.Context(), recStr(c, "draft"))
	if err != nil {
		writeErr(w, startStatus(err), err.Error())
		return
	}
	pl.tr.Prompt, pl.refs, pl.from = recStr(c, "sent"), recStr(c, "refs"), str(c["_id"])
	s.logShot(w, r, p, shotIn{Model: m.ID, Prompt: recStr(c, "prompt"), Title: recStr(c, "title") + " – final", Seconds: secs, Ratio: recStr(c, "ratio")}, pl,
		videoJob{ID: job.ID, Status: job.Status})
}
