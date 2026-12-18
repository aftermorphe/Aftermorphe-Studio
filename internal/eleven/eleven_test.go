package eleven

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("xi-api-key") != "k" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"detail":{"message":"invalid key"}}`))
			return
		}
		switch {
		case r.URL.Path == "/voices":
			_, _ = w.Write([]byte(`{"voices":[{"voice_id":"v1","name":"Rachel","category":"premade","labels":{"accent":"american"}},{"voice_id":"v2","name":"Sagnik","category":"cloned"}]}`))
		case r.URL.Path == "/voices/add":
			_ = r.ParseMultipartForm(1 << 20)
			if r.FormValue("name") != "Maya" || len(r.MultipartForm.File["files"]) != 2 {
				w.WriteHeader(400)
				return
			}
			_, _ = w.Write([]byte(`{"voice_id":"v3"}`))
		case r.URL.Path == "/text-to-speech/v1":
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["model_id"] != DefaultModel || r.URL.Query().Get("output_format") != "mp3_44100_128" {
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte(strings.Repeat("A", 200)))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := &Client{Key: func() string { return "k" }, Base: srv.URL}
	vs, err := c.Voices(t.Context())
	if err != nil || len(vs) != 2 || vs[0].Name != "Rachel" || vs[1].Category != "cloned" {
		t.Fatalf("voices %v %v", vs, err)
	}
	id, err := c.Clone(t.Context(), "Maya", "", []Sample{{Name: "a.mp3", Data: []byte("x")}, {Name: "b.wav", Mime: "audio/wav", Data: []byte("y")}})
	if err != nil || id != "v3" {
		t.Fatalf("clone %v %v", id, err)
	}
	b, err := c.Speak(t.Context(), "v1", "Hello there", "")
	if err != nil || len(b) != 200 {
		t.Fatalf("speak %v", err)
	}
	if _, err := c.Speak(t.Context(), "v1", " ", ""); err == nil {
		t.Fatal("empty script")
	}
	bad := &Client{Key: func() string { return "x" }, Base: srv.URL}
	if _, err := bad.Voices(t.Context()); err == nil || !strings.Contains(err.Error(), "refused the API key") {
		t.Fatalf("bad key %v", err)
	}
	_ = io.EOF
}
