// Package muse talks to Meta's Model API (dev.meta.ai) for Muse Video 2:
// upload reference files, start a video job, poll it and download the MP4.
//
// A job takes a prompt and up to 20 reference images, 5 reference videos and
// 5 reference audio clips. The prompt names them @Image1, @Video1, @Audio1…
// in the order they're listed. previous_video continues a clip from its last
// frame ("the previous video" in the prompt). Clips are 4–30 seconds at 720p
// with sound, rendered in one to four minutes, and kept by Meta for 30 days.
package muse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Model is the Muse Video model Studio uses.
const Model = "muse-video-2.0"

// PricePerSecond is Meta's price per second of video in and out (USD).
const PricePerSecond = 0.08

// Limits from the API.
const (
	MaxImages   = 20
	MaxVideos   = 5
	MaxAudios   = 5
	MinDuration = 4
	MaxDuration = 30
)

// Ratios are the aspect ratios Muse Video makes (all at 720p).
var Ratios = []string{"9:16", "16:9", "1:1", "4:3", "3:4", "21:9"}

// ErrNoKey means the Meta Model API key isn't set.
var ErrNoKey = errors.New("add your Meta Model API key (dev.meta.ai) in Connections → Meta Muse")

// Client calls the Meta Model API.
type Client struct {
	Key  func() string
	Base string // default https://api.meta.ai/v1
	HTTP *http.Client
}

// Enabled reports whether a key is set.
func (c *Client) Enabled() bool { return c != nil && c.Key != nil && strings.TrimSpace(c.Key()) != "" }

func (c *Client) base() string {
	if c.Base != "" {
		return strings.TrimRight(c.Base, "/")
	}
	return "https://api.meta.ai/v1"
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Minute} // uploads and downloads of large clips
}

// APIError is an error answer from Meta.
type APIError struct {
	Status    int
	Code      string
	Message   string
	Retryable bool
}

func (e *APIError) Error() string {
	m := e.Message
	if m == "" {
		m = http.StatusText(e.Status)
	}
	switch e.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "Meta refused the API key: check it in Connections → Meta Muse (" + m + ")"
	case http.StatusTooManyRequests:
		return "Meta is limiting requests right now; try again in a minute (" + m + ")"
	}
	return "Meta: " + m
}

func (c *Client) do(req *http.Request, out any) error {
	if !c.Enabled() {
		return ErrNoKey
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Key()))
	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("couldn't reach Meta: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error struct {
				Code      any    `json:"code"`
				Message   string `json:"message"`
				Retryable bool   `json:"retryable"`
			} `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		msg := e.Error.Message
		if msg == "" {
			msg = strings.TrimSpace(string(b))
			if len(msg) > 300 {
				msg = msg[:300]
			}
		}
		return &APIError{Status: resp.StatusCode, Code: fmt.Sprint(e.Error.Code), Message: msg, Retryable: e.Error.Retryable}
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return errors.New("Meta sent an answer Studio couldn't read")
		}
	}
	return nil
}

// File is an uploaded file.
type File struct {
	ID    string `json:"id"`
	Bytes int64  `json:"bytes"`
}

// Accepted upload types.
var uploadTypes = map[string]bool{"video/mp4": true, "audio/mpeg": true, "audio/wav": true, "audio/x-wav": true, "audio/wave": true,
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// Upload sends a reference file to Meta's Files API and returns its id.
// Files don't expire unless deleted.
func (c *Client) Upload(ctx context.Context, name, mime string, data io.Reader) (File, error) {
	mime = strings.ToLower(strings.TrimSpace(strings.SplitN(mime, ";", 2)[0]))
	if mime == "audio/mp3" {
		mime = "audio/mpeg"
	}
	if !uploadTypes[mime] {
		return File{}, fmt.Errorf("Muse can't use %s files: use MP4 video, MP3 or WAV audio, or PNG, JPEG, GIF or WebP images", mime)
	}
	if mime == "audio/x-wav" || mime == "audio/wave" {
		mime = "audio/wav"
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("purpose", "user_data")
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, strings.Map(safeName, name)))
	h.Set("Content-Type", mime)
	p, _ := w.CreatePart(h) // the file part goes last, as Meta recommends
	if _, err := io.Copy(p, data); err != nil {
		return File{}, err
	}
	_ = w.Close()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/files", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	var f File
	if err := c.do(req, &f); err != nil {
		return File{}, err
	}
	if f.ID == "" {
		return File{}, errors.New("Meta didn't return a file id")
	}
	return f, nil
}

func safeName(r rune) rune {
	if r < 32 || r == '"' || r == '\\' {
		return '_'
	}
	return r
}

// Ref is one reference: a Meta file id, a public or data URL, or (for
// videos) a Muse video id.
type Ref struct {
	FileID  string
	URL     string
	VideoID string
}

func (r Ref) json(kind string) map[string]string {
	switch {
	case r.FileID != "":
		return map[string]string{"file_id": r.FileID}
	case r.VideoID != "" && kind == "video":
		return map[string]string{"video_id": r.VideoID}
	default:
		return map[string]string{kind + "_url": r.URL}
	}
}

// Request starts a video.
type Request struct {
	Prompt   string
	Images   []Ref
	Videos   []Ref
	Audios   []Ref
	Previous *Ref
	Duration int    // seconds, 4–30
	Ratio    string // 9:16, 16:9, 1:1, 4:3, 3:4, 21:9
	User     string // a stable hashed id for safety reporting
}

// Check reports what's wrong with a request before it's sent.
func (r Request) Check() error {
	if strings.TrimSpace(r.Prompt) == "" {
		return errors.New("describe the shot")
	}
	if len(r.Prompt) > 20000 {
		return errors.New("the prompt is too long")
	}
	if r.Duration < MinDuration || r.Duration > MaxDuration {
		return fmt.Errorf("a clip is %d to %d seconds", MinDuration, MaxDuration)
	}
	ok := false
	for _, x := range Ratios {
		ok = ok || x == r.Ratio
	}
	if !ok {
		return errors.New("choose an aspect ratio Muse supports")
	}
	if len(r.Images) > MaxImages || len(r.Videos) > MaxVideos || len(r.Audios) > MaxAudios {
		return fmt.Errorf("Muse takes at most %d images, %d videos and %d audio clips", MaxImages, MaxVideos, MaxAudios)
	}
	for _, tag := range tagRe.FindAllStringSubmatch(r.Prompt, -1) {
		n, _ := strconv.Atoi(tag[2])
		have := map[string]int{"Image": len(r.Images), "Video": len(r.Videos), "Audio": len(r.Audios)}[tag[1]]
		if n < 1 || n > have {
			return fmt.Errorf("the prompt mentions @%s%s but there's no such reference", tag[1], tag[2])
		}
	}
	return nil
}

// Job is a video job.
type Job struct {
	ID          string `json:"id"`
	Status      string `json:"status"` // queued, in_progress, completed, failed
	Progress    int    `json:"progress"`
	Seconds     any    `json:"seconds"`
	Size        string `json:"size"`
	CreatedAt   int64  `json:"created_at"`
	CompletedAt int64  `json:"completed_at"`
	Error       *struct {
		Code      any    `json:"code"`
		Message   string `json:"message"`
		Retryable bool   `json:"retryable"`
	} `json:"error"`
}

// Done reports whether the job has finished either way.
func (j Job) Done() bool { return j.Status == "completed" || j.Status == "failed" }

// Failure is the job's error message, if it failed.
func (j Job) Failure() string {
	if j.Status != "failed" {
		return ""
	}
	if j.Error != nil && j.Error.Message != "" {
		return j.Error.Message
	}
	return "the video couldn't be made"
}

// Create starts a video job.
func (c *Client) Create(ctx context.Context, r Request) (Job, error) {
	if err := r.Check(); err != nil {
		return Job{}, err
	}
	body := map[string]any{"model": Model, "prompt": r.Prompt, "duration": r.Duration, "ratio": r.Ratio, "resolution": "720p"}
	add := func(key, kind string, refs []Ref) {
		if len(refs) == 0 {
			return
		}
		var out []map[string]string
		for _, x := range refs {
			out = append(out, x.json(kind))
		}
		body[key] = out
	}
	add("reference_images", "image", r.Images)
	add("reference_videos", "video", r.Videos)
	add("reference_audios", "audio", r.Audios)
	if r.Previous != nil {
		body["previous_video"] = r.Previous.json("video")
	}
	if r.User != "" {
		body["safety_identifier"] = r.User
	}
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/videos", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	var j Job
	if err := c.do(req, &j); err != nil {
		return Job{}, err
	}
	if j.ID == "" {
		return Job{}, errors.New("Meta didn't return a job id")
	}
	return j, nil
}

// Get returns a job's current state.
func (c *Client) Get(ctx context.Context, id string) (Job, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+"/videos/"+url.PathEscape(id), nil)
	var j Job
	err := c.do(req, &j)
	return j, err
}

// Content downloads a finished job's MP4. The caller closes it.
func (c *Client) Content(ctx context.Context, id string) (io.ReadCloser, int64, error) {
	if !c.Enabled() {
		return nil, 0, ErrNoKey
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+"/videos/"+url.PathEscape(id)+"/content", nil)
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Key()))
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("couldn't reach Meta: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		return nil, 0, &APIError{Status: resp.StatusCode, Message: strings.TrimSpace(string(b))}
	}
	return resp.Body, resp.ContentLength, nil
}
