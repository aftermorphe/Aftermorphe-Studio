package httpapi

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/imagegen"
)

var (
	testPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	testJPG    = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0}
)

// fakeImages answers OpenAI's image endpoints and records the last request.
type fakeImages struct {
	*httptest.Server
	mu                  sync.Mutex // requests arrive in parallel (one per variation)
	path, model, prompt string
	inputs, calls       int
	director            int    // calls to the Responses API (creative director)
	dirInstructions     string // the instructions it got
	dirInput            string // the brief text it got
}

func newFakeImages(t *testing.T) *fakeImages {
	f := &fakeImages{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path == "/responses" {
			f.director++
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			f.dirInstructions, _ = b["instructions"].(string)
			raw, _ := json.Marshal(b["input"])
			f.dirInput = string(raw)
			w.Write([]byte(`{"output":[{"type":"message","content":[{"type":"output_text","text":"DIRECTOR PROMPT: candid flash photograph in a gilded hallway"}]}],"usage":{"input_tokens":2000,"output_tokens":300}}`))
			return
		}
		f.calls++
		f.path = r.URL.Path
		n, stream := 1, false
		if r.URL.Path == "/images/edits" {
			r.ParseMultipartForm(32 << 20)
			f.model, f.prompt = r.FormValue("model"), r.FormValue("prompt")
			f.inputs = len(r.MultipartForm.File["image[]"])
			if r.FormValue("n") == "2" {
				n = 2
			}
			stream = r.FormValue("stream") == "true"
		} else {
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			f.model, f.prompt, f.inputs = b["model"].(string), b["prompt"].(string), 0
			n = int(b["n"].(float64))
			stream, _ = b["stream"].(bool)
		}
		if stream {
			img := base64.StdEncoding.EncodeToString(testJPG)
			w.Header().Set("Content-Type", "text/event-stream")
			for i := 0; i < imagegen.PartialSteps; i++ {
				fmt.Fprintf(w, "data: {\"type\":\"image_generation.partial_image\",\"partial_image_index\":%d,\"b64_json\":%q}\n\n", i, img)
			}
			fmt.Fprintf(w, "data: {\"type\":\"image_generation.completed\",\"b64_json\":%q,\"usage\":{\"output_tokens\":1000}}\n\n", img)
			return
		}
		data := []map[string]string{}
		for i := 0; i < n; i++ {
			data = append(data, map[string]string{"b64_json": base64.StdEncoding.EncodeToString(testJPG)})
		}
		// 1000 output tokens per image × $30/M = $0.03 an image
		json.NewEncoder(w).Encode(map[string]any{"data": data, "usage": map[string]any{"input_tokens": 0, "output_tokens": 1000 * n, "input_tokens_details": map[string]int{}}})
	}))
	t.Cleanup(f.Close)
	return f
}

func imageEnv(t *testing.T, cap float64, daily int) (env, *fakeImages) {
	f := newFakeImages(t)
	e := setupWith(t, func(d *Deps) {
		d.Images = &imagegen.Client{Key: "sk-test", Base: f.URL}
		d.ImageCapUSD, d.ImageDaily = cap, daily
	})
	e.login(t)
	return e, f
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func TestImagesOffWithoutKey(t *testing.T) {
	e := setup(t)
	e.login(t)
	_, u := e.do(t, "GET", "/api/images/usage", nil, true)
	if u["enabled"] != false {
		t.Fatalf("usage %v", u)
	}
	resp, out := e.do(t, "POST", "/api/images/generate", map[string]any{"brief": "a bottle"}, true)
	if resp.StatusCode != 503 || !strings.Contains(out["error"].(string), "OPENAI_API_KEY") {
		t.Fatalf("want 503 off, got %d %v", resp.StatusCode, out)
	}
}

func TestGenerateDraftWithProductAndReference(t *testing.T) {
	e, f := imageEnv(t, 25, 50)
	resp, out := e.do(t, "POST", "/api/images/generate", map[string]any{
		"client": "Sunrise Bakery", "campaign": "Winter", "brief": "Croissant on marble", "direction": "Clean studio", "aspect": "4:5",
		"model": "flare", "quality": "low", "n": 2, "protect": "box, logo",
		"product":    map[string]string{"name": "box.png", "data": "data:image/png;base64," + b64(testPNG)},
		"references": []map[string]string{{"data": b64(testJPG), "role": "Lighting & style"}},
	}, true)
	if resp.StatusCode != 200 {
		t.Fatalf("generate: %d %v", resp.StatusCode, out)
	}
	if f.path != "/images/edits" || f.inputs != 2 || f.model != imagegen.DefaultDraftModel {
		t.Fatalf("request to OpenAI: %+v", f)
	}
	if !strings.Contains(f.prompt, "Image 1 is the real product") || !strings.Contains(f.prompt, "box, logo") || !strings.Contains(f.prompt, "Image 2 is a reference: use it only for lighting") {
		t.Fatalf("prompt:\n%s", f.prompt)
	}
	if len(out["data"].([]any)) != 2 || out["costUSD"].(float64) != 0.06 {
		t.Fatalf("result: %v", out)
	}
	if !strings.Contains(out["warning"].(string), "weren't saved to Drive") {
		t.Fatalf("without Google the images can't be saved: %v", out["warning"])
	}
	g := out["generation"].(map[string]any)
	if g["kind"] != "Generate" || g["images"].(float64) != 2 || g["client"] != "Sunrise Bakery" || g["size"] != "1024x1280" {
		t.Fatalf("generation record: %v", g)
	}
	_, u := e.do(t, "GET", "/api/images/usage", nil, true)
	usage := u["usage"].(map[string]any)
	if usage["monthUSD"].(float64) != 0.06 || usage["todayImages"].(float64) != 2 {
		t.Fatalf("usage after one run: %v", usage)
	}
}

func TestSunburstNeedsApproval(t *testing.T) {
	e, f := imageEnv(t, 25, 50)
	body := map[string]any{"brief": "Bottle on travertine", "model": "sunburst", "quality": "high"}
	resp, out := e.do(t, "POST", "/api/images/generate", body, true)
	if resp.StatusCode != 409 || out["needsApproval"] != true || f.calls != 0 {
		t.Fatalf("unapproved sunburst must not run: %d %v (calls %d)", resp.StatusCode, out, f.calls)
	}
	body["approved"] = true
	if resp, out := e.do(t, "POST", "/api/images/generate", body, true); resp.StatusCode != 200 || f.model != imagegen.DefaultFinalModel {
		t.Fatalf("approved sunburst: %d %v", resp.StatusCode, out)
	}
	// Now there's history, so the next approval request carries an estimate.
	delete(body, "approved")
	body["n"] = 2
	_, out = e.do(t, "POST", "/api/images/generate", body, true)
	if out["estimateUSD"] == nil || out["estimateUSD"].(float64) != 0.06 {
		t.Fatalf("estimate from history: %v", out)
	}
}

func TestFinalFromDraft(t *testing.T) {
	e, f := imageEnv(t, 25, 50)
	body := map[string]any{"final": true, "source": map[string]string{"data": b64(testJPG)}, "product": map[string]string{"data": b64(testPNG)}, "aspect": "4:5"}
	if resp, _ := e.do(t, "POST", "/api/images/edit", body, true); resp.StatusCode != 409 {
		t.Fatalf("final needs approval, got %d", resp.StatusCode)
	}
	body["approved"] = true
	resp, out := e.do(t, "POST", "/api/images/edit", body, true)
	if resp.StatusCode != 200 || out["generation"].(map[string]any)["kind"] != "Final" || f.inputs != 2 || f.model != imagegen.DefaultFinalModel {
		t.Fatalf("final: %d %v %+v", resp.StatusCode, out, f)
	}
	if !strings.Contains(f.prompt, "final production quality") || !strings.Contains(f.prompt, "Image 2 is the real product") {
		t.Fatalf("final prompt:\n%s", f.prompt)
	}
	if resp, out := e.do(t, "POST", "/api/images/edit", map[string]any{"source": map[string]string{"data": b64(testJPG)}}, true); resp.StatusCode != 400 {
		t.Fatalf("an edit needs an instruction: %d %v", resp.StatusCode, out)
	}
}

func TestImageDailyLimit(t *testing.T) {
	e, f := imageEnv(t, 25, 3)
	brief := map[string]any{"brief": "x", "n": 2}
	if resp, out := e.do(t, "POST", "/api/images/generate", brief, true); resp.StatusCode != 200 {
		t.Fatalf("first run: %d %v", resp.StatusCode, out)
	}
	// 2 made today, limit 3: asking for 2 more is refused before calling OpenAI.
	calls := f.calls
	resp, out := e.do(t, "POST", "/api/images/generate", brief, true)
	if resp.StatusCode != 400 || !strings.Contains(out["error"].(string), "today's limit of 3") || f.calls != calls {
		t.Fatalf("daily limit: %d %v", resp.StatusCode, out)
	}
}

func TestImageMonthlyCap(t *testing.T) {
	e, f := imageEnv(t, 0.05, 50)
	if resp, out := e.do(t, "POST", "/api/images/generate", map[string]any{"brief": "x", "n": 2}, true); resp.StatusCode != 200 {
		t.Fatalf("first run: %d %v", resp.StatusCode, out)
	}
	// $0.06 spent against a $0.05 cap: no more runs this month.
	calls := f.calls
	resp, out := e.do(t, "POST", "/api/images/generate", map[string]any{"brief": "x"}, true)
	if resp.StatusCode != 400 || !strings.Contains(out["error"].(string), "budget") || f.calls != calls {
		t.Fatalf("monthly cap: %d %v", resp.StatusCode, out)
	}
}

func TestLongBrief(t *testing.T) {
	e, f := imageEnv(t, 25, 50)
	long := strings.Repeat("Warm window light from the left, soft shadows. ", 300) // ~14,000 characters
	if resp, out := e.do(t, "POST", "/api/images/generate", map[string]any{"brief": long}, true); resp.StatusCode != 200 {
		t.Fatalf("a 14k brief should work: %d %v", resp.StatusCode, out)
	}
	if !strings.Contains(f.prompt, long[len(long)-200:]) {
		t.Fatal("the end of a long brief must reach OpenAI")
	}
	resp, out := e.do(t, "POST", "/api/images/generate", map[string]any{"brief": strings.Repeat("x", 20001)}, true)
	if resp.StatusCode != 400 || !strings.Contains(out["error"].(string), "under 20000") {
		t.Fatalf("too long: %d %v", resp.StatusCode, out)
	}
}

func TestImageInputValidation(t *testing.T) {
	e, _ := imageEnv(t, 25, 50)
	cases := []map[string]any{
		{},
		{"brief": "x", "product": map[string]string{"data": b64([]byte("this is not an image"))}},
		{"brief": "x", "references": []map[string]string{{"data": "x"}, {"data": "x"}, {"data": "x"}, {"data": "x"}}},
		{"brief": "x", "n": 9},
	}
	for i, c := range cases {
		if resp, out := e.do(t, "POST", "/api/images/generate", c, true); resp.StatusCode != 400 {
			t.Fatalf("case %d: want 400, got %d %v", i, resp.StatusCode, out)
		}
	}
}

func TestDriveID(t *testing.T) {
	for in, want := range map[string]string{
		"https://drive.google.com/file/d/1AbC_defGhijKLmn/view?usp=drivesdk": "1AbC_defGhijKLmn",
		"https://drive.google.com/open?id=1AbC_defGhijKLmn":                  "1AbC_defGhijKLmn",
		"1AbC_defGhijKLmn": "1AbC_defGhijKLmn",
	} {
		if got := driveID(in); got != want {
			t.Fatalf("driveID(%q) = %q", in, got)
		}
	}
}

func TestMCPImageToolsNeedGoogle(t *testing.T) {
	c := newMCP(t)
	r, ok := c.call("generate_images", map[string]any{"brief": "x"})
	if ok || !strings.Contains(r["error"].(string), "Google isn't connected") {
		t.Fatalf("generate_images without Google: %v", r)
	}
}

func TestGenerateStreamsProgress(t *testing.T) {
	e, _ := imageEnv(t, 25, 50)
	body, _ := json.Marshal(map[string]any{"brief": "Bottle on travertine", "n": 2})
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/images/generate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Studio", "1")
	req.Header.Set("Accept", "application/x-ndjson")
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/x-ndjson") || resp.Header.Get("Content-Encoding") != "" {
		t.Fatalf("stream response: %d %v", resp.StatusCode, resp.Header)
	}
	count := map[string]int{}
	var last map[string]any
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var ev map[string]any
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			t.Fatalf("bad line %q", sc.Text())
		}
		count[ev["type"].(string)]++
		last = ev
	}
	if count["begin"] != 1 || count["started"] != 2 || count["partial"] != 2*imagegen.PartialSteps || count["done"] != 2 || count["saving"] != 1 || count["result"] != 1 {
		t.Fatalf("events: %v", count)
	}
	res := last["result"].(map[string]any)
	if len(res["data"].([]any)) != 2 || res["costUSD"].(float64) != 0.06 {
		t.Fatalf("result: %v", res)
	}
}

func TestStreamedSunburstStillAsksApproval(t *testing.T) {
	e, f := imageEnv(t, 25, 50)
	body, _ := json.Marshal(map[string]any{"brief": "x", "model": "sunburst"})
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/images/generate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Studio", "1")
	req.Header.Set("Accept", "application/x-ndjson")
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 409 || out["needsApproval"] != true || f.calls != 0 {
		t.Fatalf("want a plain 409 before streaming: %d %v", resp.StatusCode, out)
	}
}

func TestSkillAsCreativeDirector(t *testing.T) {
	e, f := imageEnv(t, 25, 50)
	_, sk := e.do(t, "POST", "/api/c/skills", map[string]any{"name": "premium-product-ad-campaign", "desc": "ads", "instructions": "Realism first. Product truth second.", "src": "Imported"}, true)
	_, u := e.do(t, "GET", "/api/images/usage", nil, true)
	if u["defaultSkill"] != sk["_id"] {
		t.Fatalf("the ad-campaign skill should be the default director: %v", u["defaultSkill"])
	}
	body, _ := json.Marshal(map[string]any{"brief": "Man in a suit, flash", "direction": "Luxury editorial", "skill": sk["_id"], "n": 1, "product": map[string]string{"data": b64(testPNG)}})
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/images/generate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Studio", "1")
	req.Header.Set("Accept", "application/x-ndjson")
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var types []string
	var result map[string]any
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var ev map[string]any
		json.Unmarshal(sc.Bytes(), &ev)
		types = append(types, ev["type"].(string))
		if ev["type"] == "result" {
			result = ev["result"].(map[string]any)
		}
	}
	if len(types) < 3 || types[1] != "directing" || types[2] != "directed" {
		t.Fatalf("director events should come first: %v", types)
	}
	if f.director != 1 || !strings.Contains(f.dirInstructions, "Realism first.") {
		t.Fatalf("director calls %d, instructions %q", f.director, f.dirInstructions)
	}
	if strings.Contains(f.dirInput, "Luxury") || strings.Contains(f.dirInput, "DIRECTION PRESET") {
		t.Fatalf("a preset direction must not reach the skill director: %s", f.dirInput)
	}
	if !strings.HasPrefix(f.prompt, "DIRECTOR PROMPT: candid flash") || !strings.Contains(f.prompt, "Image 1 is the exact product") {
		t.Fatalf("image prompt should be the director's, plus the product guard:\n%s", f.prompt)
	}
	g := result["generation"].(map[string]any)
	if result["skill"] != "premium-product-ad-campaign" || g["skill"] != "premium-product-ad-campaign" || !strings.Contains(g["director"].(string), "2000 input") {
		t.Fatalf("result %v", g)
	}
}

func TestDirectorNotRunWhenRefused(t *testing.T) {
	e, f := imageEnv(t, 25, 50)
	_, sk := e.do(t, "POST", "/api/c/skills", map[string]any{"name": "ads", "instructions": "x", "src": "Custom"}, true)
	resp, _ := e.do(t, "POST", "/api/images/generate", map[string]any{"brief": "x", "skill": sk["_id"], "model": "sunburst"}, true)
	if resp.StatusCode != 409 || f.director != 0 {
		t.Fatalf("an unapproved run must not pay for art direction: %d, director calls %d", resp.StatusCode, f.director)
	}
	if resp, out := e.do(t, "POST", "/api/images/generate", map[string]any{"brief": "x", "skill": "nope"}, true); resp.StatusCode != 400 {
		t.Fatalf("unknown skill: %d %v", resp.StatusCode, out)
	}
}

func TestImportSkillsFromZip(t *testing.T) {
	e := setup(t)
	e.login(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("premium-product-ad-campaign/SKILL.md")
	w.Write([]byte("---\nname: premium-product-ad-campaign\ndescription: Premium ads\n---\n# Realism first"))
	w2, _ := zw.Create("premium-product-ad-campaign/assets/logo.png")
	w2.Write([]byte("png"))
	zw.Close()
	resp, out := e.do(t, "POST", "/api/skills/import", map[string]any{"zips": []map[string]string{{"name": "premium.zip", "data": b64(buf.Bytes())}}}, true)
	if resp.StatusCode != 200 || len(out["saved"].([]any)) != 1 {
		t.Fatalf("zip import: %d %v", resp.StatusCode, out)
	}
	sk := out["saved"].([]any)[0].(map[string]any)
	if sk["name"] != "premium-product-ad-campaign" || sk["src"] != "Imported" || !strings.Contains(sk["instructions"].(string), "Realism first") {
		t.Fatalf("saved skill: %v", sk)
	}
	if resp, out := e.do(t, "POST", "/api/skills/import", map[string]any{"zips": []map[string]string{{"name": "bad.zip", "data": b64([]byte("nope"))}}}, true); resp.StatusCode != 400 || !strings.Contains(out["error"].(string), "bad.zip") {
		t.Fatalf("bad zip: %d %v", resp.StatusCode, out)
	}
}

func TestGPT2ModelAndRunTime(t *testing.T) {
	e, f := imageEnv(t, 25, 50)
	_, u := e.do(t, "GET", "/api/images/usage", nil, true)
	if m := u["models"].(map[string]any); m["gpt2"] != "gpt-image-2" {
		t.Fatalf("models %v", m)
	}
	resp, out := e.do(t, "POST", "/api/images/generate", map[string]any{"brief": "a bottle", "model": "gpt2", "n": 1}, true)
	if resp.StatusCode != 200 {
		t.Fatalf("gpt2 run: %d %v", resp.StatusCode, out)
	}
	if f.model != "gpt-image-2" {
		t.Fatalf("sent model %q", f.model)
	}
	g := out["generation"].(map[string]any)
	if at, _ := g["at"].(string); len(at) < 20 || !strings.Contains(at, "T") {
		t.Fatalf("the run should carry its exact time: %v", g["at"])
	}
}

func TestThumbOnlyForLoggedFiles(t *testing.T) {
	e, _ := imageEnv(t, 25, 50)
	resp, _ := e.do(t, "GET", "/api/images/thumb/notInTheLog123", nil, true)
	if resp.StatusCode != 404 {
		t.Fatalf("an id that isn't in Generations must not be served: %d", resp.StatusCode)
	}
}
