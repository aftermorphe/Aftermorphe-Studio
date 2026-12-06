package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/aftermorphe/aftermorphe-studio/internal/integrations"
)

// The Integrations page: API keys for generative providers, pasted in
// Studio and kept in Secret Manager (see package integrations). Keys are
// never sent back to the browser, only their last 4 characters.

func (s *server) keysView(r *http.Request) map[string]any {
	return map[string]any{"providers": s.Keys.List(r.Context()), "persistent": s.Keys.Persistent()}
}

func (s *server) keysList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.keysView(r))
}

func (s *server) keysSet(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var in map[string]string
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "Send the values as JSON.")
		return
	}
	if err := s.Keys.Set(r.Context(), r.PathValue("id"), in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Log.Info("integration key saved", "provider", r.PathValue("id"))
	writeJSON(w, http.StatusOK, s.keysView(r))
}

func (s *server) keysClear(w http.ResponseWriter, r *http.Request) {
	if err := s.Keys.Clear(r.Context(), r.PathValue("id")); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Log.Info("integration key removed", "provider", r.PathValue("id"))
	writeJSON(w, http.StatusOK, s.keysView(r))
}

func (s *server) keysTest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := integrations.Find(id); !ok {
		writeErr(w, http.StatusNotFound, "No such integration.")
		return
	}
	if err := s.Keys.Test(r.Context(), id); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
