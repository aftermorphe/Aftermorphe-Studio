package muse

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTranslate(t *testing.T) {
	assets := []Named{{"maya", KindImage}, {"bottle", KindImage}, {"street", KindImage}, {"pan", KindVideo}, {"voice", KindAudio}}
	tr, err := Translate("Maya from @maya holds @bottle in @street, camera move of @pan. @maya speaks with the voice of @voice and says \"hi\".", assets, []string{"street"})
	if err != nil {
		t.Fatal(err)
	}
	want := "Maya from @Image1 holds @Image2 in @Image3, camera move of @Video1. @Image1 speaks with the voice of @Audio1 and says \"hi\"."
	if tr.Prompt != want || strings.Join(tr.Images, ",") != "maya,bottle,street" || tr.Videos[0] != "pan" || tr.Audios[0] != "voice" {
		t.Fatalf("got %+v", tr)
	}
	if _, err := Translate("with @nobody", assets, nil); err == nil || !strings.Contains(err.Error(), "@nobody") {
		t.Fatalf("unknown name: %v", err)
	}
	if _, err := Translate("opens on @Image1", assets, nil); err == nil {
		t.Fatal("@Image1 with no asset of that name should be refused")
	}
	// Assets named like Image mode's references, in any order and case.
	tr2, err := Translate("@Image2 next to @image1, voice @Audio1", []Named{{"Image1", KindImage}, {"Image2", KindImage}, {"Audio1", KindAudio}}, nil)
	if err != nil || tr2.Prompt != "@Image1 next to @Image2, voice @Audio1" || strings.Join(tr2.Images, ",") != "image2,image1" {
		t.Fatalf("Image1 names: %+v %v", tr2, err)
	}
	tr, _ = Translate("email me at hi@studio.com about @maya", assets, nil)
	if tr.Prompt != "email me at hi@studio.com about @Image1" {
		t.Fatalf("email kept: %q", tr.Prompt)
	}
	if !ValidName("red-bottle_2") || !ValidName("Image1") || ValidName("2cool") || ValidName("a b") || ValidName("@x") {
		t.Fatal("names")
	}
	if c := Cost(10, 5); c < 1.19 || c > 1.21 {
		t.Fatalf("cost %v", c)
	}
}

func TestClient(t *testing.T) {
	var created map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
			return
		}
		switch {
		case r.Method == "POST" && r.URL.Path == "/files":
			_ = r.ParseMultipartForm(1 << 20)
			f, h, _ := r.FormFile("file")
			b, _ := io.ReadAll(f)
			if r.FormValue("purpose") != "user_data" || h.Header.Get("Content-Type") != "image/png" || string(b) != "PNG" {
				w.WriteHeader(400)
				return
			}
			_, _ = w.Write([]byte(`{"id":"file-1","bytes":3}`))
		case r.Method == "POST" && r.URL.Path == "/videos":
			_ = json.NewDecoder(r.Body).Decode(&created)
			_, _ = w.Write([]byte(`{"id":"vid-1","status":"queued"}`))
		case r.URL.Path == "/videos/vid-1":
			_, _ = w.Write([]byte(`{"id":"vid-1","status":"completed","progress":100}`))
		case r.URL.Path == "/videos/vid-1/content":
			_, _ = w.Write([]byte("MP4"))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := &Client{Key: func() string { return "k" }, Base: srv.URL}
	f, err := c.Upload(t.Context(), "a.png", "image/png", strings.NewReader("PNG"))
	if err != nil || f.ID != "file-1" {
		t.Fatalf("upload %v %v", f, err)
	}
	if _, err := c.Upload(t.Context(), "a.mov", "video/quicktime", strings.NewReader("x")); err == nil {
		t.Fatal("mov should be refused")
	}
	req := Request{Prompt: "@Image1 walks, continuing the previous video", Images: []Ref{{FileID: "file-1"}}, Previous: &Ref{VideoID: "vid-0"}, Duration: 8, Ratio: "9:16", User: "u"}
	j, err := c.Create(t.Context(), req)
	if err != nil || j.ID != "vid-1" {
		t.Fatalf("create %v %v", j, err)
	}
	if created["model"] != Model || created["ratio"] != "9:16" || created["duration"].(float64) != 8 ||
		created["reference_images"].([]any)[0].(map[string]any)["file_id"] != "file-1" || created["previous_video"].(map[string]any)["video_id"] != "vid-0" {
		t.Fatalf("body %v", created)
	}
	if _, err := c.Create(t.Context(), Request{Prompt: "@Image2", Images: []Ref{{FileID: "x"}}, Duration: 8, Ratio: "9:16"}); err == nil {
		t.Fatal("missing reference should fail before sending")
	}
	if _, err := c.Create(t.Context(), Request{Prompt: "x", Duration: 40, Ratio: "9:16"}); err == nil {
		t.Fatal("too long")
	}
	j, _ = c.Get(t.Context(), "vid-1")
	if !j.Done() || j.Failure() != "" {
		t.Fatalf("get %v", j)
	}
	rc, _, err := c.Content(t.Context(), "vid-1")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if string(b) != "MP4" {
		t.Fatal("content")
	}
	bad := &Client{Key: func() string { return "nope" }, Base: srv.URL}
	if _, err := bad.Get(t.Context(), "vid-1"); err == nil || !strings.Contains(err.Error(), "refused the API key") {
		t.Fatalf("bad key: %v", err)
	}
	if (&Client{}).Enabled() {
		t.Fatal("no key")
	}
}
