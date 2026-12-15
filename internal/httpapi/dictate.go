package httpapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/gemini"
)

// dictateMax is the largest recording Studio accepts: about 3 minutes of
// 16 kHz mono WAV, well under Gemini's inline limit.
const dictateMax = 6 << 20

const dictateSystem = `You turn a spoken recording into the written brief for an advertising image or video.
The speaker may use English, Hindi, Bengali or a mix of them. Write the result in clear, natural English.
Keep every detail they said: product, brand names, people, setting, lighting, camera, mood, colours, format, quality, numbers.
Drop filler words, false starts and repeated words. Do not add anything they did not say, and do not answer or comment on it.
If the recording is silent or has no speech, return an empty text.
Answer with JSON: {"text": "..."}`

// assistDictate transcribes a dictated brief (a WAV recording made in the
// browser) with Gemini, cleaned up into written English.
func (s *server) assistDictate(w http.ResponseWriter, r *http.Request) {
	if !s.assistReady(w) {
		return
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	if ct != "audio/wav" && ct != "audio/x-wav" {
		writeErr(w, http.StatusBadRequest, "Send the recording as audio/wav.")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, dictateMax))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "That recording is too long; keep it under about 3 minutes.")
		return
	}
	if len(raw) < 1000 || string(raw[:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		writeErr(w, http.StatusBadRequest, "That isn't a WAV recording.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	ans, err := s.Gemini.Generate(ctx, gemini.Ask{System: dictateSystem, Parts: []gemini.Part{gemini.Text("Write the brief from this recording."), gemini.Media("audio/wav", raw)}, JSON: true, MaxOut: 2000})
	if err != nil {
		assistErr(w, err)
		return
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := gemini.JSONOut(ans.Text, &out); err != nil {
		writeErr(w, http.StatusBadGateway, "Gemini's transcript didn't come back; try again")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"text": strings.TrimSpace(out.Text), "model": ans.Model})
}
