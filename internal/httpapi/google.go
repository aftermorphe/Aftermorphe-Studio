package httpapi

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

const gStateCookie = "am_gstate"

func (s *server) googleErr(w http.ResponseWriter, err error) {
	var api *google.APIError
	switch {
	case errors.Is(err, google.ErrNotConnected):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.As(err, &api):
		s.Log.Warn("google api", "status", api.Status, "err", api.Message)
		writeErr(w, http.StatusBadGateway, err.Error())
	default:
		msg := err.Error()
		if strings.HasPrefix(msg, "google") || strings.Contains(msg, "Reconnect") || strings.Contains(msg, "saving the Google") {
			s.Log.Error("google", "err", err)
			writeErr(w, http.StatusBadGateway, msg)
			return
		}
		writeErr(w, http.StatusBadRequest, msg) // validation messages
	}
}

func (s *server) needGoogle(w http.ResponseWriter) bool {
	if !s.Google.Configured() {
		writeErr(w, http.StatusServiceUnavailable, "Google sign-in isn't set up on the server yet.")
		return false
	}
	return true
}

func (s *server) googleStatus(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"configured": s.Google.Configured(), "connected": false}
	if s.Google.Configured() {
		t, err := s.Google.Status(r.Context())
		if err != nil {
			out["error"] = "Couldn't read the saved Google connection."
			s.Log.Error("google status", "err", err)
		}
		if t.Refresh != "" {
			out["connected"], out["email"], out["connectedAt"] = true, t.Email, t.ConnectedAt
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// googleStart sends the admin to Google to approve access.
func (s *server) googleStart(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	state := google.NewState()
	http.SetCookie(w, &http.Cookie{Name: gStateCookie, Value: state, Path: "/api/google/", MaxAge: 600, HttpOnly: true, Secure: s.Sessions.Secure, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, s.Google.AuthCodeURL(state), http.StatusFound)
}

// googleCallback is where Google sends the admin back.
func (s *server) googleCallback(w http.ResponseWriter, r *http.Request) {
	back := func(q string) {
		http.Redirect(w, r, "/studio/?google="+url.QueryEscape(q)+"#conn", http.StatusSeeOther)
	}
	if !s.Google.Configured() {
		back("Google sign-in isn't set up on the server yet.")
		return
	}
	c, err := r.Cookie(gStateCookie)
	http.SetCookie(w, &http.Cookie{Name: gStateCookie, Value: "", Path: "/api/google/", MaxAge: -1, HttpOnly: true, Secure: s.Sessions.Secure, SameSite: http.SameSiteLaxMode})
	st := r.URL.Query().Get("state")
	if err != nil || st == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(st)) != 1 {
		back("That sign-in link expired. Click Connect Google again.")
		return
	}
	if e := r.URL.Query().Get("error"); e != "" {
		back("Google sign-in was cancelled.")
		return
	}
	tok, err := s.Google.Exchange(r.Context(), r.URL.Query().Get("code"))
	if err != nil {
		s.Log.Error("google exchange", "err", err)
		back(err.Error())
		return
	}
	s.Log.Info("google connected", "email", tok.Email)
	back("ok")
}

func (s *server) googleDisconnect(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	if err := s.Google.Disconnect(r.Context()); err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) googleEmail(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	var in google.Email
	if err := readJSON(w, r, &in, 128<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := s.Google.SendEmail(r.Context(), in)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}

func (s *server) googleMeet(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	var in struct {
		Title, Description, Date, Time, TimeZone string
		Minutes                                  int
		Attendees                                []string
		Meet                                     *bool
	}
	if err := readJSON(w, r, &in, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	loc, err := time.LoadLocation(in.TimeZone)
	if err != nil || in.TimeZone == "" {
		loc, _ = time.LoadLocation("Asia/Kolkata")
		in.TimeZone = "Asia/Kolkata"
	}
	start, err := time.ParseInLocation("2006-01-02 15:04", in.Date+" "+in.Time, loc)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Pick a date and a time.")
		return
	}
	meet := in.Meet == nil || *in.Meet
	ev, err := s.Google.CreateMeeting(r.Context(), google.Meeting{Title: in.Title, Description: in.Description, Start: start, Minutes: in.Minutes, TimeZone: in.TimeZone, Attendees: in.Attendees, Meet: meet})
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (s *server) googleEvents(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	ev, err := s.Google.Upcoming(r.Context(), 14)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (s *server) googleFiles(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	f, err := s.Google.Files(r.Context())
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

const maxUpload = 25 << 20

func (s *server) googleUpload(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "Files can be up to 25 MB each.")
		return
	}
	defer r.MultipartForm.RemoveAll()
	// Into the folder being browsed; from the top level, into Aftermorphe's
	// folder for the file's type (02 Images, 03 Videos, …).
	folder := r.URL.Query().Get("folder")
	if folder != "" {
		path, err := s.studioPath(r.Context(), folder)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if len(path) == 1 {
			folder = ""
		}
	}
	var out []google.File
	for _, fh := range r.MultipartForm.File["file"] {
		if fh.Size > maxUpload {
			writeErr(w, http.StatusRequestEntityTooLarge, fh.Filename+" is over 25 MB.")
			return
		}
		f, err := fh.Open()
		if err != nil {
			writeErr(w, http.StatusBadRequest, "Couldn't read "+fh.Filename)
			return
		}
		name := strings.TrimSpace(fh.Filename)
		if name == "" {
			name = "Untitled"
		}
		var up google.File
		if folder != "" {
			up, err = s.Google.UploadTo(r.Context(), folder, name, fh.Header.Get("Content-Type"), f)
		} else {
			up, err = s.saveMedia(r.Context(), "", "", name, fh.Header.Get("Content-Type"), f)
		}
		f.Close()
		if err != nil {
			s.googleErr(w, err)
			return
		}
		out = append(out, up)
	}
	if len(out) == 0 {
		writeErr(w, http.StatusBadRequest, "Choose a file to upload.")
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *server) googleTrash(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	if err := s.Google.Trash(r.Context(), r.PathValue("id")); err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) googleSheet(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	var in struct {
		Title string
		Rows  [][]any
	}
	if err := readJSON(w, r, &in, 4<<20); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(in.Title) == "" {
		in.Title = "Studio export " + time.Now().Format("2 Jan 2006")
	}
	if len(in.Rows) > 5000 {
		writeErr(w, http.StatusBadRequest, "That's more than 5,000 rows; filter first.")
		return
	}
	// Cells starting with = + - @ would run as formulas in Sheets: store them as text.
	for _, row := range in.Rows {
		for i, v := range row {
			if str, ok := v.(string); ok && str != "" && strings.ContainsRune("=+-@", rune(str[0])) {
				row[i] = "'" + str
			}
		}
	}
	folder, err := s.mediaFolder(r.Context(), "", "exports")
	if err != nil {
		s.googleErr(w, err)
		return
	}
	f, err := s.Google.ExportSheetTo(r.Context(), folder, in.Title, in.Rows)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}
