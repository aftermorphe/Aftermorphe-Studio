package kling

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func client(t *testing.T, h http.HandlerFunc) *Client {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Client{Key: func() string { return "secret" }, Base: srv.URL}
}

func TestRequests(t *testing.T) {
	var path string
	var body map[string]any
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("no key sent")
		}
		path, body = r.URL.Path, nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"code":0,"message":"ok","data":{"id":"t1","status":"submitted"}}`))
	})
	for _, x := range []struct {
		model, prompt string
		images        []string
		path, want    string
	}{
		{"kling-4.5-draft", "A wave", nil, "/text-to-video/kling-4.5-preview", `{"prompt":"A wave","settings":{"aspect_ratio":"9:16","duration":5,"resolution":"480p"}}`},
		{"kling-4.5-preview", "@Image1 to @Image2", []string{"A", "B"}, "/image-to-video/kling-4.5-preview",
			`{"contents":[{"text":"@frame_1 to @last_frame","type":"prompt"},{"id":"frame_1","type":"first_frame","url":"A"},{"id":"last_frame","type":"last_frame","url":"B"}],"settings":{"duration":5,"resolution":"1080p"}}`},
		{"kling-4.0-flash", "@Image1 waves", []string{"A"}, "/omni-video/kling-4.0-flash",
			`{"contents":[{"text":"@image_1 waves","type":"prompt"},{"id":"image_1","type":"refer_image","url":"A"}],"settings":{"aspect_ratio":"9:16","duration":5,"resolution":"720p"}}`},
	} {
		m, ok := Find(x.model)
		if !ok {
			t.Fatal(x.model)
		}
		j, err := c.Create(t.Context(), Request{Model: m, Prompt: m.Prompt(x.prompt), Images: x.images, Duration: 5, Ratio: "9:16"})
		b, _ := json.Marshal(body)
		if err != nil || j.ID != "t1" || path != x.path || string(b) != x.want {
			t.Errorf("%s: %v %v\n %s %s", x.model, j, err, path, b)
		}
	}
	if _, err := c.Finish(t.Context(), "d1"); err != nil || path != "/draft-to-video/kling-4.5-preview" || body["draft_id"] != "d1" {
		t.Errorf("finish: %v %s %v", err, path, body)
	}
	path = ""
	flash, _ := Find("kling-4.0-flash")
	if _, err := c.Create(t.Context(), Request{Model: flash, Prompt: "x", Duration: 21, Ratio: "9:16"}); err == nil || path != "" {
		t.Error("too long a clip should be refused before it's sent")
	}
}

func TestGetAndContent(t *testing.T) {
	answer := ""
	var c *Client
	c = client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file.mp4" {
			if r.Header.Get("Authorization") != "" {
				t.Error("the key must not go to the file server")
			}
			_, _ = w.Write([]byte("MP4"))
			return
		}
		_, _ = w.Write([]byte(answer))
	})
	task := func(s string) { answer = `{"code":0,"data":[{"id":"t1",` + s + `}]}` }
	task(`"status":"processing"`)
	if j, err := c.Get(t.Context(), "t1"); err != nil || j.Status != "in_progress" {
		t.Fatal(j, err)
	}
	task(`"status":"failed","message":"blocked"`)
	if j, _ := c.Get(t.Context(), "t1"); j.Status != "failed" || j.Message != "blocked" {
		t.Fatal(j)
	}
	exp := time.Now().Add(DraftLife).Truncate(time.Second)
	for _, n := range []int64{exp.Unix(), exp.UnixMilli()} {
		task(fmt.Sprintf(`"status":"succeeded","outputs":[{"type":"video","id":"d1","url":"%s/file.mp4","expires_at":%d}]`, c.Base, n))
		if j, err := c.Get(t.Context(), "t1"); err != nil || j.OutputID != "d1" || !j.Expires.Equal(exp) {
			t.Fatal(j, err)
		}
	}
	rc, _, err := c.Content(t.Context(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()
	task(`"status":"succeeded","outputs":[{"type":"video","id":"d1","url":"http://elsewhere.test/file.mp4"}]`)
	if _, _, err := c.Content(t.Context(), "t1"); err == nil {
		t.Fatal("a plain http link should be refused")
	}
}

func TestErrorsAndCheck(t *testing.T) {
	status, answer := 200, `{"code":1201,"message":"Invalid parameter: prompt"}`
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	})
	if _, err := c.Finish(t.Context(), "d"); err == nil || !strings.Contains(err.Error(), "Invalid parameter") {
		t.Fatal(err)
	}
	if err := c.Check(t.Context()); err != nil {
		t.Fatal("an unknown task means the key worked", err)
	}
	status, answer = 401, `{"code":1002,"message":"bad key"}`
	if err := c.Check(t.Context()); err == nil || !strings.Contains(err.Error(), "refused the API key") {
		t.Fatal(err)
	}
	status = 500
	if c.Check(t.Context()) == nil {
		t.Fatal("an outage isn't a working key")
	}
}
