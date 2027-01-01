package httpapi

// Live generations: image runs started from Claude (generate_images,
// edit_image and the card's More / Edit / Make final buttons) return at once
// with a job id, and the Studio card shows the run filling in: what it's
// doing, live previews as OpenAI draws, then the finished images with their
// buttons. The run carries on by itself; the card asks for news with the
// app-only studio_card op "wait" (a long poll), and Claude can look at the
// finished images with generation_status.
//
// Jobs live in this instance's memory for a couple of hours. Finished runs
// are saved to Drive and logged under generations either way.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/imagegen"
)

// liveTimeout is how long a run may take, art direction and saving included.
const liveTimeout = 5 * time.Minute

// liveKeep is how long a finished run stays here for the card and Claude.
const liveKeep = 2 * time.Hour

type liveGen struct {
	mu       sync.Mutex
	changed  chan struct{} // closed and replaced on every change
	id, op   string
	started  time.Time
	n        int
	expect   int // typical seconds for this kind of run
	phase    string
	skill    string
	previews []string // latest preview of each image, as a data: URL
	done     []bool
	model    string
	quality  string
	size     string
	client   string
	campaign string
	finished time.Time
	result   *cardResult // when done
	errMsg   string      // when it failed
}

var liveGens = struct {
	sync.Mutex
	m map[string]*liveGen
}{m: map[string]*liveGen{}}

func newLiveID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "g_" + hex.EncodeToString(b)
}

func findLive(id string) *liveGen {
	liveGens.Lock()
	defer liveGens.Unlock()
	return liveGens.m[id]
}

func (g *liveGen) bump() { // under g.mu
	close(g.changed)
	g.changed = make(chan struct{})
}

func (g *liveGen) set(f func()) {
	g.mu.Lock()
	f()
	g.bump()
	g.mu.Unlock()
}

// imagegen.Progress, saver and directorProgress: the run tells the job what it's doing.
func (g *liveGen) Started(v int) {
	g.set(func() { g.phase = "drawing" })
}

func (g *liveGen) Partial(v, step int, jpeg []byte) {
	small := shrinkJPEG(jpeg, 360)
	if !isJPEG(small) {
		return
	}
	url := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(small)
	g.set(func() {
		if v >= 0 && v < len(g.previews) {
			g.previews[v] = url
		}
		g.phase = "drawing"
	})
}

func (g *liveGen) Done(v int) {
	g.set(func() {
		if v >= 0 && v < len(g.done) {
			g.done[v] = true
		}
	})
}

func (g *liveGen) Saving()            { g.set(func() { g.phase = "saving" }) }
func (g *liveGen) Directing(s string) { g.set(func() { g.phase, g.skill = "directing", s }) }
func (g *liveGen) Directed(_ string)  { g.set(func() { g.phase = "drawing" }) }

// expectSecs is a rough "usually takes" for the card: finals and skills take longer.
func (s *server) expectSecs(j imgJob) int {
	secs := 45
	if s.Images.IsFinal(s.Images.Model(j.Tier)) {
		secs = 90
	}
	if j.SkillText != "" {
		secs += 20
	}
	if j.Quality == "high" {
		secs += 30
	}
	return secs
}

// imgPreflight runs the checks runImages would refuse on, so a run that can't
// go ahead (needs approval, over a limit) is refused at once rather than in the card.
func (s *server) imgPreflight(ctx context.Context, j imgJob) error {
	if !s.Images.Enabled() {
		return errImagesOff
	}
	n := j.N
	if n <= 0 {
		n = 1
	}
	if n > imagegen.MaxImages {
		return fmt.Errorf("ask for 1 to %d images at a time", imagegen.MaxImages)
	}
	model := s.Images.Model(j.Tier)
	usage, err := s.imageUsage(ctx)
	if err != nil {
		return fmt.Errorf("couldn't read this month's image spend from Notion, so nothing was generated: %w", err)
	}
	q := j.Quality
	if q == "" {
		q = "medium"
	}
	if s.Images.IsFinal(model) && !j.Approved {
		return &needApproval{Model: model, N: n, EstimateUSD: usage.estimate(model, q, n)}
	}
	if s.ImageCapUSD > 0 && usage.MonthUSD >= s.ImageCapUSD {
		return fmt.Errorf("this month's image budget of $%.2f is used up ($%.2f spent). Raise IMAGE_MONTHLY_CAP_USD to continue", s.ImageCapUSD, usage.MonthUSD)
	}
	s.imgMu.Lock()
	defer s.imgMu.Unlock()
	if s.ImageDaily > 0 && usage.TodayImages+s.imgPending+n > s.ImageDaily {
		left := s.ImageDaily - usage.TodayImages - s.imgPending
		return fmt.Errorf("that would pass today's limit of %d images (%d left). Raise IMAGE_DAILY_LIMIT to continue", s.ImageDaily, max(left, 0))
	}
	return nil
}

// startLive checks the run can go ahead, then starts it in the background and
// returns the job. op is gen, more, edit or final.
func (s *server) startLive(ctx context.Context, op string, j imgJob, client, campaign string, data func(imgOut) any) (*liveGen, error) {
	if err := s.imgPreflight(ctx, j); err != nil {
		return nil, err
	}
	n := j.N
	if n <= 0 {
		n = 1
	}
	g := &liveGen{changed: make(chan struct{}), id: newLiveID(), op: op, started: time.Now(), n: n, expect: s.expectSecs(j),
		phase: "starting", previews: make([]string, n), done: make([]bool, n), model: s.Images.Model(j.Tier), quality: j.Quality,
		size: j.Aspect, client: client, campaign: campaign}
	if g.quality == "" {
		g.quality = "medium"
	}
	liveGens.Lock()
	for id, old := range liveGens.m { // forget runs finished a while ago
		old.mu.Lock()
		stale := !old.finished.IsZero() && time.Since(old.finished) > liveKeep
		old.mu.Unlock()
		if stale {
			delete(liveGens.m, id)
		}
	}
	liveGens.m[g.id] = g
	liveGens.Unlock()

	go func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), liveTimeout)
		defer cancel()
		defer func() {
			if r := recover(); r != nil {
				s.Log.Error("image run crashed", "err", fmt.Sprint(r))
				g.set(func() {
					g.phase, g.errMsg, g.finished = "failed", "Studio hit an error making these images.", time.Now()
				})
			}
		}()
		out, err := s.runImages(rctx, j, true, g)
		if err != nil {
			s.Log.Info("image run failed", "job", g.id, "err", logErr(err))
			msg := err.Error()
			if errors.Is(err, context.DeadlineExceeded) {
				msg = "OpenAI took too long; nothing was saved. Try again, maybe with fewer images."
			}
			g.set(func() { g.phase, g.errMsg, g.finished = "failed", msg, time.Now() })
			return
		}
		res := s.genResult(out, data(out), client, campaign)
		res.Card["op"], res.Card["job_id"] = op, g.id
		g.set(func() { g.phase, g.result, g.finished = "done", &res, time.Now() })
	}()
	return g, nil
}

// status is the job as the card draws it: pending with progress, or the
// finished generate card, or the failure.
func (g *liveGen) status() map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.result != nil {
		return g.result.Card
	}
	c := map[string]any{"kind": "gen", "pending": true, "job_id": g.id, "op": g.op, "phase": g.phase, "skill": g.skill,
		"n": g.n, "expect_secs": g.expect, "elapsed_secs": int(time.Since(g.started).Seconds()), "started": g.started.UnixMilli(),
		"previews": append([]string(nil), g.previews...), "done": append([]bool(nil), g.done...),
		"model": g.model, "quality": g.quality, "size": g.size, "client": g.client, "campaign": g.campaign}
	if g.errMsg != "" {
		c["pending"], c["failed"], c["error"] = false, true, g.errMsg
	}
	return c
}

// wait blocks until the job changes, finishes, or d passes.
func (g *liveGen) wait(ctx context.Context, d time.Duration) {
	g.mu.Lock()
	if g.result != nil || g.errMsg != "" {
		g.mu.Unlock()
		return
	}
	ch := g.changed
	g.mu.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ch:
	case <-t.C:
	case <-ctx.Done():
	}
}

// startedResult is what a tool returns when a run starts: Claude is told the
// card shows it, the card gets the pending view.
func (g *liveGen) startedResult(what string) cardResult {
	return cardResult{
		Data: map[string]any{"job_id": g.id, "status": "started", "images": g.n,
			"note": what + " started. The Studio card shows the progress and then the images, where Sagnik approves, edits and makes posts. " +
				"Don't call the tool again for the same request and don't poll. To look at the finished images yourself, call generation_status with this job_id."},
		Card: g.status(),
	}
}

func notFoundLive() error {
	return errors.New("that run isn't on this Studio server any more (it finished over two hours ago, or Studio restarted); the images are in Drive and under list_records type generations")
}

// toolGenerationStatus lets Claude see a run's images once it's done. It waits
// up to a minute for a run still going.
func (s *server) toolGenerationStatus(ctx context.Context, a map[string]any) (any, error) {
	g := findLive(arg(a, "job_id"))
	if g == nil {
		return nil, notFoundLive()
	}
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		g.mu.Lock()
		res, failed := g.result, g.errMsg
		g.mu.Unlock()
		if res != nil {
			return *res, nil
		}
		if failed != "" {
			return nil, errors.New("the run failed: " + failed)
		}
		g.wait(ctx, time.Until(deadline))
		if ctx.Err() != nil {
			break
		}
	}
	st := g.status()
	return map[string]any{"job_id": g.id, "status": "running", "phase": st["phase"], "elapsed_secs": st["elapsed_secs"],
		"note": "Still running; the card will show the images. Check again later only if you need to see them."}, nil
}

// cardWait is the card's long poll: the job's state now, or after the next
// change (at most about 25 seconds).
func (s *server) cardWait(ctx context.Context, id string) (any, error) {
	g := findLive(id)
	if g == nil {
		return nil, notFoundLive()
	}
	g.wait(ctx, 25*time.Second)
	g.mu.Lock()
	res := g.result
	g.mu.Unlock()
	if res != nil {
		return cardResult{Data: res.Data, Card: res.Card}, nil
	}
	return cardResult{Data: map[string]any{"job_id": id, "status": "running"}, Card: g.status()}, nil
}
