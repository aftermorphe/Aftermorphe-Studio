package imagegen

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A 1×1 PNG and the start of a JPEG, enough for type sniffing.
var (
	pngBytes, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	jpgBytes    = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0}
)

type fakeOpenAI struct {
	*httptest.Server
	path, model, size, quality, prompt string
	n, images                          int
	refuseSize                         bool
	calls                              int
}

func newFake(t *testing.T) *fakeOpenAI {
	f := &fakeOpenAI{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls++
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"message":"bad key"}}`))
			return
		}
		f.path = r.URL.Path
		switch r.URL.Path {
		case "/images/generations":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			f.model, f.size, f.quality, f.prompt = b["model"].(string), b["size"].(string), b["quality"].(string), b["prompt"].(string)
			f.n = int(b["n"].(float64))
		case "/images/edits":
			if err := r.ParseMultipartForm(32 << 20); err != nil {
				w.WriteHeader(400)
				return
			}
			f.model, f.size, f.quality, f.prompt = r.FormValue("model"), r.FormValue("size"), r.FormValue("quality"), r.FormValue("prompt")
			f.images = len(r.MultipartForm.File["image[]"])
			f.n = 1
			if r.FormValue("n") == "2" {
				f.n = 2
			}
		}
		if f.refuseSize && f.size != "1024x1536" && f.size != "1536x1024" && f.size != "1024x1024" {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"Invalid size '` + f.size + `'"}}`))
			return
		}
		img := base64.StdEncoding.EncodeToString(jpgBytes)
		data := []map[string]string{}
		for i := 0; i < f.n; i++ {
			data = append(data, map[string]string{"b64_json": img})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data, "usage": map[string]any{"input_tokens": 300, "output_tokens": 4000, "input_tokens_details": map[string]int{"text_tokens": 100, "image_tokens": 200}}})
	}))
	t.Cleanup(f.Close)
	return f
}

func TestGenerateTextToImage(t *testing.T) {
	f := newFake(t)
	c := &Client{Key: "sk-test", Base: f.URL}
	res, err := c.Generate(context.Background(), Request{Prompt: "a perfume bottle", N: 2, Size: SizeFor("4:5"), Quality: "low"})
	if err != nil {
		t.Fatal(err)
	}
	if f.path != "/images/generations" || f.model != DefaultDraftModel || f.size != "1024x1280" || f.n != 2 {
		t.Fatalf("request: %+v", f)
	}
	if len(res.Images) != 2 || res.Images[0].Type != "image/jpeg" {
		t.Fatalf("images: %+v", res.Images)
	}
	// 100 text × $5 + 200 image × $8 + 4000 output × $30, per million
	if res.Usage != (Usage{TextIn: 100, ImageIn: 200, Output: 4000}) || res.CostUSD != 0.1221 {
		t.Fatalf("usage %+v cost %v", res.Usage, res.CostUSD)
	}
}

func TestEditSendsImagesAndFallsBackOnSize(t *testing.T) {
	f := newFake(t)
	f.refuseSize = true
	c := &Client{Key: "sk-test", Base: f.URL}
	res, err := c.Generate(context.Background(), Request{Model: c.Model("sunburst"), Prompt: "p", Size: SizeFor("9:16"), Quality: "high",
		Images: []Input{{Data: pngBytes}, {Data: jpgBytes}}})
	if err != nil {
		t.Fatal(err)
	}
	if f.path != "/images/edits" || f.images != 2 || f.model != DefaultFinalModel {
		t.Fatalf("edit request: %+v", f)
	}
	if f.calls != 2 || res.Size != "1024x1536" {
		t.Fatalf("want one retry at a standard portrait size, got %d calls, size %s", f.calls, res.Size)
	}
}

func TestValidate(t *testing.T) {
	c := &Client{Key: "sk-test", Base: "http://127.0.0.1:1"}
	cases := []Request{
		{Prompt: ""},
		{Prompt: "p", N: 9},
		{Prompt: "p", Quality: "ultra"},
		{Prompt: "p", Images: []Input{{Data: []byte("not an image")}}},
	}
	for i, r := range cases {
		if _, err := c.Generate(context.Background(), r); err == nil || strings.Contains(err.Error(), "openai:") {
			t.Fatalf("case %d should fail validation, got %v", i, err)
		}
	}
	if _, err := (&Client{}).Generate(context.Background(), Request{Prompt: "p"}); err != ErrDisabled {
		t.Fatalf("no key: %v", err)
	}
}

func TestAPIErrorMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.WriteHeader(429)
		w.Write([]byte(`{"error":{"message":"You exceeded your current quota"}}`))
	}))
	defer srv.Close()
	_, err := (&Client{Key: "k", Base: srv.URL}).Generate(context.Background(), Request{Prompt: "p"})
	if err == nil || !strings.Contains(err.Error(), "exceeded your current quota") {
		t.Fatalf("got %v", err)
	}
}

func TestPrompt(t *testing.T) {
	p := Brief{Client: "Sunrise Bakery", Direction: "Clean studio", Aspect: "4:5", Text: "Croissant on marble", HasProduct: true, Protect: "box, logo", Refs: []string{"Composition", "Lighting & style"}}.Prompt()
	for _, want := range []string{"for Sunrise Bakery", "Image 1 is the real product", "box, logo", "Image 2 is a reference: use it only for framing", "Image 3 is a reference: use it only for lighting", "Clean studio product photograph", "Brief: Croissant on marble", "4:5 frame"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, p)
		}
	}
	noProduct := Brief{Refs: []string{"Mood & setting"}}.Prompt()
	if !strings.Contains(noProduct, "Image 1 is a reference: use it only for mood") || strings.Contains(noProduct, "real product") {
		t.Fatalf("without a product the first image is a reference:\n%s", noProduct)
	}
	e := EditPrompt("make the background darker", true, "")
	if !strings.Contains(e, "Edit Image 1: make the background darker") || !strings.Contains(e, "Image 2 is the real product") {
		t.Fatalf("edit prompt:\n%s", e)
	}
}

// sseServer streams like OpenAI: partial images, then the completed image.
func sseServer(t *testing.T, refuseStream bool) (*httptest.Server, *int) {
	calls := 0
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		stream := false
		if r.URL.Path == "/images/generations" {
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			stream, _ = b["stream"].(bool)
		} else {
			r.ParseMultipartForm(32 << 20)
			stream = r.FormValue("stream") == "true"
		}
		img := base64.StdEncoding.EncodeToString(jpgBytes)
		if stream && refuseStream {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"stream is not supported for this model"}}`))
			return
		}
		if !stream {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"b64_json": img}}, "usage": map[string]any{"output_tokens": 1000}})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < PartialSteps; i++ {
			fmt.Fprintf(w, "event: image_generation.partial_image\ndata: {\"type\":\"image_generation.partial_image\",\"partial_image_index\":%d,\"b64_json\":%q}\n\n", i, img)
			w.(http.Flusher).Flush()
		}
		fmt.Fprintf(w, "event: image_generation.completed\ndata: {\"type\":\"image_generation.completed\",\"b64_json\":%q,\"usage\":{\"input_tokens\":50,\"output_tokens\":1000,\"input_tokens_details\":{\"text_tokens\":50,\"image_tokens\":0}}}\n\n", img)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

type recProgress struct {
	mu                     sync.Mutex
	started, partial, done int
}

func (p *recProgress) Started(int)              { p.mu.Lock(); p.started++; p.mu.Unlock() }
func (p *recProgress) Partial(int, int, []byte) { p.mu.Lock(); p.partial++; p.mu.Unlock() }
func (p *recProgress) Done(int)                 { p.mu.Lock(); p.done++; p.mu.Unlock() }

func TestGenerateStream(t *testing.T) {
	srv, calls := sseServer(t, false)
	c := &Client{Key: "sk-test", Base: srv.URL}
	p := &recProgress{}
	res, err := c.GenerateStream(context.Background(), Request{Prompt: "p", N: 2}, p)
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 2 || p.started != 2 || p.partial != 2*PartialSteps || p.done != 2 || len(res.Images) != 2 {
		t.Fatalf("calls %d, progress %+v, images %d", *calls, p, len(res.Images))
	}
	// 2 × (50 text × $5 + 1000 output × $30) per million
	if res.Usage.Output != 2000 || res.CostUSD != 0.0605 {
		t.Fatalf("usage %+v cost %v", res.Usage, res.CostUSD)
	}
}

func TestGenerateStreamFallsBack(t *testing.T) {
	srv, _ := sseServer(t, true)
	c := &Client{Key: "sk-test", Base: srv.URL}
	res, err := c.GenerateStream(context.Background(), Request{Prompt: "p", N: 1}, &recProgress{})
	if err != nil || len(res.Images) != 1 {
		t.Fatalf("fallback to a plain request: %v %+v", err, res)
	}
}

func TestPromptLooksPhotographed(t *testing.T) {
	p := Brief{Text: "x", Refs: []string{"Whole look"}}.Prompt()
	if strings.Contains(p, "high detail") || strings.Contains(p, "magazine finish") || !strings.Contains(p, "photographed, not generated") {
		t.Fatalf("template must push for photographic realism:\n%s", p)
	}
	if !strings.Contains(p, "match its overall look") {
		t.Fatalf("whole-look role:\n%s", p)
	}
}

func TestDirect(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			w.WriteHeader(404)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"output":[{"type":"reasoning"},{"type":"message","content":[{"type":"output_text","text":"Prompt: A real flash photograph in a gilded hallway. Image 1 is the exact Hawas bottle."}]}],"usage":{"input_tokens":2400,"output_tokens":350}}`))
	}))
	defer srv.Close()
	c := &Client{Key: "sk-test", Base: srv.URL}
	b := Brief{Text: "Man in a suit, flash photo", HasProduct: true, Protect: "bottle, cap", Refs: []string{"Whole look"}, Aspect: "4:5"}
	prompt, u, err := c.Direct(context.Background(), "# My skill\nRealism first.", DirectorBrief(b), []Input{{Type: "image/png", Data: pngBytes}, {Type: "image/jpeg", Data: jpgBytes}})
	if err != nil {
		t.Fatal(err)
	}
	if prompt != "A real flash photograph in a gilded hallway. Image 1 is the exact Hawas bottle." || u.Model != DefaultDirectorModel || u.Input != 2400 || u.Output != 350 {
		t.Fatalf("prompt %q usage %+v", prompt, u)
	}
	if got["model"] != DefaultDirectorModel || !strings.Contains(got["instructions"].(string), "Realism first.") {
		t.Fatalf("request: %v", got)
	}
	content := got["input"].([]any)[0].(map[string]any)["content"].([]any)
	text := content[0].(map[string]any)["text"].(string)
	if len(content) != 3 || !strings.Contains(text, "Image 1: exact product reference") || !strings.Contains(text, "Must not change: bottle, cap") || !strings.Contains(text, "Image 2: whole look reference") {
		t.Fatalf("director input: %v", content)
	}
}
