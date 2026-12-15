package httpapi

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/gemini"
)

func testWAV(n int) []byte {
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+n))
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, []any{uint32(16), uint16(1), uint16(1), uint32(16000), uint32(32000), uint16(2), uint16(16)})
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(n))
	b.Write(make([]byte, n))
	return b.Bytes()
}

func TestDictateBrief(t *testing.T) {
	var gotMime string
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"mimeType":"audio/wav"`) {
			gotMime = "audio/wav"
		}
		json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": `{"text":"Headphones on a woman in a Mumbai local train, cinematic."}`}}}}}})
	}))
	defer g.Close()
	e := setupWith(t, func(d *Deps) { d.Gemini = &gemini.Client{KeyFunc: func() string { return "k" }, Base: g.URL} })
	e.login(t)
	post := func(ct string, body []byte) (*http.Response, map[string]any) {
		req, _ := http.NewRequest("POST", e.srv.URL+"/api/assist/dictate", bytes.NewReader(body))
		req.Header.Set("Content-Type", ct)
		req.Header.Set("X-Studio", "1")
		resp, err := e.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out := map[string]any{}
		json.NewDecoder(resp.Body).Decode(&out)
		return resp, out
	}
	resp, out := post("audio/wav", testWAV(32000))
	if resp.StatusCode != 200 || !strings.Contains(out["text"].(string), "Mumbai local train") || gotMime != "audio/wav" {
		t.Fatalf("dictate: %d %v %q", resp.StatusCode, out, gotMime)
	}
	if resp, _ := post("audio/webm", testWAV(32000)); resp.StatusCode != 400 {
		t.Fatalf("webm accepted: %d", resp.StatusCode)
	}
	if resp, _ := post("audio/wav", []byte(strings.Repeat("x", 2000))); resp.StatusCode != 400 {
		t.Fatalf("not wav accepted: %d", resp.StatusCode)
	}
	if resp, _ := post("audio/wav", testWAV(dictateMax)); resp.StatusCode != 413 {
		t.Fatalf("too long accepted: %d", resp.StatusCode)
	}
}

// Studio's own pages may use the microphone (dictation); nothing else may.
func TestMicrophoneAllowedForStudioOnly(t *testing.T) {
	e := setup(t)
	resp, err := e.c.Get(e.srv.URL + "/studio/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if pp := resp.Header.Get("Permissions-Policy"); !strings.Contains(pp, "microphone=(self)") || !strings.Contains(pp, "camera=()") {
		t.Fatalf("Permissions-Policy %q", pp)
	}
}
