// Package kling talks to Kling AI's developer API: start a video, check on
// it, turn a 480p draft into its 1080p final and download the MP4.
//
// The API has one path per kind of job and model, e.g.
// /text-to-video/kling-4.0, and one /tasks query for all of them. Pictures
// travel inside the request as base64. Videos always come with sound.
package kling

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// How a model uses the pictures a prompt mentions.
const (
	UseFrames     = "frames"     // the first is the opening frame, the second the closing one
	UseReferences = "references" // characters, products and places to keep consistent
)

// Model is a choice in Studio's model list: a Kling model at one resolution.
type Model struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	API        string  `json:"-"` // Kling's own model name
	Resolution string  `json:"resolution"`
	Price      float64 `json:"pricePerSecond"` // USD list price, without an input video
	Min        int     `json:"minSeconds"`
	Max        int     `json:"maxSeconds"`
	MaxImages  int     `json:"maxImages"`
	Images     string  `json:"imageUse"`
	Draft      bool    `json:"draft"` // can be finished in 1080p afterwards
}

const (
	api45 = "kling-4.5-preview"
	// FinalID is the model a finished draft becomes.
	FinalID = "kling-4.5-preview"
)

// DraftLife is how long Kling can turn a draft into its final.
const DraftLife = 14 * 24 * time.Hour

// Models are the choices, newest first. Prices: Kling's developer price list, December 2026.
var Models = []Model{
	{ID: "kling-4.5-draft", Name: "Kling 4.5 Draft", API: api45, Resolution: "480p", Price: 0.066, Min: 3, Max: 45, MaxImages: 2, Images: UseFrames, Draft: true},
	{ID: FinalID, Name: "Kling 4.5 Preview", API: api45, Resolution: "1080p", Price: 0.246, Min: 3, Max: 45, MaxImages: 2, Images: UseFrames},
	{ID: "kling-4.0", Name: "Kling 4.0", API: "kling-4.0", Resolution: "1080p", Price: 0.235, Min: 3, Max: 30, MaxImages: 10, Images: UseReferences},
	{ID: "kling-4.0-720p", Name: "Kling 4.0 (720p)", API: "kling-4.0", Resolution: "720p", Price: 0.157, Min: 3, Max: 30, MaxImages: 10, Images: UseReferences},
	{ID: "kling-4.0-flash", Name: "Kling 4.0 Flash", API: "kling-4.0-flash", Resolution: "720p", Price: 0.094, Min: 3, Max: 20, MaxImages: 10, Images: UseReferences},
}

// Find returns the model with this id.
func Find(id string) (Model, bool) {
	for _, m := range Models {
		if m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}

// Cost is a clip's list price in USD.
func (m Model) Cost(seconds int) float64 { return float64(seconds) * m.Price }

var studioTag = regexp.MustCompile(`@Image(\d+)\b`)

// imageID is the name a prompt uses for the nth picture (from 1).
func (m Model) imageID(n int) string {
	if m.Images == UseFrames {
		if n == 1 {
			return "frame_1"
		}
		return "last_frame"
	}
	return "image_" + strconv.Itoa(n)
}

// Prompt rewrites Studio's numbered @Image1 tags to the names Kling is given.
func (m Model) Prompt(p string) string {
	return studioTag.ReplaceAllStringFunc(p, func(tag string) string {
		n, _ := strconv.Atoi(strings.TrimPrefix(tag, "@Image"))
		return "@" + m.imageID(n)
	})
}

// ErrNoKey means the Kling API key isn't set.
var ErrNoKey = errors.New("add your Kling API key (kling.ai/dev) in Connections → Kling")

// Client calls the Kling API.
type Client struct {
	Key  func() string
	Base string // default https://api-singapore.klingai.com
	HTTP *http.Client
}

// Enabled reports whether a key is set.
func (c *Client) Enabled() bool { return c != nil && c.Key != nil && strings.TrimSpace(c.Key()) != "" }

// DefaultBase is Kling's address for servers outside mainland China.
const DefaultBase = "https://api-singapore.klingai.com"

func (c *Client) base() string {
	if c.Base != "" {
		return strings.TrimRight(c.Base, "/")
	}
	return DefaultBase
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

// APIError is an error answer from Kling.
type APIError struct {
	Status  int
	Code    int
	Message string
}

func (e *APIError) Error() string {
	m := e.Message
	if m == "" {
		m = http.StatusText(e.Status)
	}
	switch e.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "Kling refused the API key: check it in Connections → Kling (" + m + ")"
	case http.StatusTooManyRequests:
		return "Kling is limiting requests, or the account is out of credit (" + m + ")"
	}
	return "Kling: " + m
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	if !c.Enabled() {
		return ErrNoKey
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base()+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Key()))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("couldn't reach Kling: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("couldn't read Kling's answer: %w", err)
	}
	var env struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	bad := json.Unmarshal(b, &env)
	if resp.StatusCode/100 != 2 || (bad == nil && env.Code != 0) {
		return &APIError{Status: resp.StatusCode, Code: env.Code, Message: env.Message}
	}
	if bad != nil || json.Unmarshal(env.Data, out) != nil {
		return errors.New("Kling sent an answer Studio couldn't read")
	}
	return nil
}

// Check tries the key by asking for a job that doesn't exist, which costs
// nothing. Only a refusal of the key itself, or no answer, is a failure.
func (c *Client) Check(ctx context.Context) error {
	var any json.RawMessage
	err := c.do(ctx, http.MethodGet, "/tasks?task_ids=studio-key-check", nil, &any)
	var ae *APIError
	if errors.As(err, &ae) && (ae.Status == http.StatusOK || ae.Status == http.StatusBadRequest || ae.Status == http.StatusNotFound) {
		// Kling's 1000s are about the key.
		if ae.Code < 1000 || ae.Code > 1099 {
			return nil
		}
	}
	return err
}

// Request starts a video.
type Request struct {
	Model    Model
	Prompt   string   // with Kling's own picture names (see Model.Prompt)
	Images   []string // base64 JPEG or PNG, in order
	Duration int
	Ratio    string
}

// Check reports what's wrong with a request before it's sent.
func (r Request) Check() error {
	m := r.Model
	switch {
	case m.API == "":
		return errors.New("choose a Kling model")
	case strings.TrimSpace(r.Prompt) == "":
		return errors.New("describe the shot")
	case utf8.RuneCountInString(r.Prompt) > 20000:
		return errors.New("the prompt is too long")
	case r.Duration < m.Min || r.Duration > m.Max:
		return fmt.Errorf("%s makes %d to %d seconds", m.Name, m.Min, m.Max)
	case len(r.Images) > m.MaxImages:
		return m.TooManyImages()
	}
	return nil
}

// TooManyImages explains a model's picture limit.
func (m Model) TooManyImages() error {
	if m.Images == UseFrames {
		return fmt.Errorf("%s takes at most 2 pictures: the opening frame and the closing frame. Use Kling 4.0 for character and product references", m.Name)
	}
	return fmt.Errorf("%s takes at most %d pictures", m.Name, m.MaxImages)
}

func (r Request) build() (path string, body map[string]any) {
	m := r.Model
	settings := map[string]any{"resolution": m.Resolution, "duration": r.Duration}
	if len(r.Images) == 0 {
		settings["aspect_ratio"] = r.Ratio
		return "/text-to-video/" + m.API, map[string]any{"prompt": r.Prompt, "settings": settings}
	}
	contents := []map[string]any{{"type": "prompt", "text": r.Prompt}}
	kind := "omni-video"
	if m.Images == UseFrames {
		kind = "image-to-video" // takes its shape from the opening frame
	} else {
		settings["aspect_ratio"] = r.Ratio
	}
	for i, img := range r.Images {
		typ := "refer_image"
		if m.Images == UseFrames {
			typ = []string{"first_frame", "last_frame"}[i]
		}
		contents = append(contents, map[string]any{"type": typ, "id": m.imageID(i + 1), "url": img})
	}
	return "/" + kind + "/" + m.API, map[string]any{"contents": contents, "settings": settings}
}

// Job is a video job, with the same statuses Studio uses for Muse.
type Job struct {
	ID       string
	Status   string // queued, in_progress, completed, failed
	Message  string // why it failed
	OutputID string // the finished video's id; a draft's final is made from it
	URL      string
	Expires  time.Time // when a draft can no longer be finished, if Kling said
}

func (c *Client) start(ctx context.Context, path string, body any) (Job, error) {
	var d struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, path, body, &d); err != nil {
		return Job{}, err
	}
	if d.ID == "" {
		return Job{}, errors.New("Kling didn't return a job id")
	}
	return Job{ID: d.ID, Status: "queued"}, nil
}

// Create starts a video. It's never retried: a repeat would be billed again.
func (c *Client) Create(ctx context.Context, r Request) (Job, error) {
	if err := r.Check(); err != nil {
		return Job{}, err
	}
	path, body := r.build()
	return c.start(ctx, path, body)
}

// Finish makes the 1080p final of a draft, from the draft's output id.
func (c *Client) Finish(ctx context.Context, draftID string) (Job, error) {
	if draftID == "" {
		return Job{}, errors.New("that draft has no Kling id, so it can't be finished")
	}
	return c.start(ctx, "/draft-to-video/"+api45, map[string]any{"draft_id": draftID, "settings": map[string]any{"resolution": "1080p"}})
}

// Get returns a job's current state.
func (c *Client) Get(ctx context.Context, id string) (Job, error) {
	var tasks []struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Message string `json:"message"`
		Outputs []struct {
			Type    string `json:"type"`
			ID      string `json:"id"`
			URL     string `json:"url"`
			Expires int64  `json:"expires_at"`
		} `json:"outputs"`
	}
	if err := c.do(ctx, http.MethodGet, "/tasks?task_ids="+url.QueryEscape(id), nil, &tasks); err != nil {
		return Job{}, err
	}
	for _, t := range tasks {
		if t.ID != id {
			continue
		}
		j := Job{ID: id, Message: t.Message}
		switch t.Status {
		case "submitted":
			j.Status = "queued"
		case "processing":
			j.Status = "in_progress"
		case "failed":
			j.Status = "failed"
			if j.Message == "" {
				j.Message = "the video couldn't be made"
			}
		case "succeeded":
			for _, o := range t.Outputs {
				if o.URL != "" && (o.Type == "" || o.Type == "video") {
					j.Status, j.OutputID, j.URL, j.Expires = "completed", o.ID, o.URL, unix(o.Expires)
					return j, nil
				}
			}
			return Job{}, errors.New("Kling finished the video but sent no link to it")
		default:
			return Job{}, fmt.Errorf("Kling sent a status Studio doesn't know (%q)", t.Status)
		}
		return j, nil
	}
	return Job{}, errors.New("Kling doesn't list this video yet")
}

// unix reads a time in seconds or milliseconds.
func unix(n int64) time.Time {
	switch {
	case n <= 0:
		return time.Time{}
	case n > 1e11:
		return time.UnixMilli(n)
	}
	return time.Unix(n, 0)
}

// Content downloads a finished job's MP4. The caller closes it. The link is
// on Kling's file servers, so the API key isn't sent with it.
func (c *Client) Content(ctx context.Context, id string) (io.ReadCloser, int64, error) {
	j, err := c.Get(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	if j.Status != "completed" {
		return nil, 0, errors.New("the video isn't ready yet")
	}
	u, err := url.Parse(j.URL)
	if err != nil || (u.Scheme != "https" && !strings.HasPrefix(j.URL, c.base()+"/")) {
		return nil, 0, errors.New("Kling sent a video link Studio can't use")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, j.URL, nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("couldn't download from Kling: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		_ = resp.Body.Close()
		return nil, 0, &APIError{Status: resp.StatusCode, Message: "the video link didn't work"}
	}
	return resp.Body, resp.ContentLength, nil
}
