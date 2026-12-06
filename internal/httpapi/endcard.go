package httpapi

// End card: a brand's closing slide (for Aftermorphe, "Your brand, after the
// morph"), added as the last image of every post that has "Add end card"
// ticked. It's an image in the brand's "01 Brand assets" Drive folder whose
// name starts with "End card"; the newest one wins. It can be imported from a
// slide of an Instagram post that's already live.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

const endCardPrefix = "end card"

// endCard finds the brand's end card image, if it has one.
func (s *server) endCard(ctx context.Context, client string) (google.File, bool, error) {
	if s.Google == nil || !s.Google.Configured() {
		return google.File{}, false, nil
	}
	root, _, err := s.projectRoot(ctx, client, false)
	if err != nil || root == "" {
		return google.File{}, false, err
	}
	name, _ := folderName("brand")
	folder, err := s.Google.FindFolder(ctx, root, name)
	if err != nil || folder == "" {
		return google.File{}, false, err
	}
	files, err := s.Google.FilesIn(ctx, []string{folder})
	if err != nil {
		return google.File{}, false, err
	}
	for _, f := range files { // newest first
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(f.Name)), endCardPrefix) && (f.MimeType == "image/jpeg" || f.MimeType == "image/png") {
			s.assets.add(f.ID)
			return f, true, nil
		}
	}
	return google.File{}, false, nil
}

// withEndCard adds the end card to a post's media ids when the post asks for
// it: not for reels or stories, not twice, and not past 10 items.
func (s *server) withEndCard(ctx context.Context, rec map[string]any, ids []string) []string {
	if on, _ := rec["endCard"].(bool); !on || len(ids) == 0 || len(ids) >= 10 {
		return ids
	}
	switch recStr(rec, "format") {
	case "Reel", "Story":
		return ids
	}
	f, ok, err := s.endCard(ctx, recStr(rec, "brand"))
	if err != nil {
		s.Log.Warn("end card not found", "err", err)
	}
	if !ok {
		return ids
	}
	for _, id := range ids {
		if id == f.ID {
			return ids
		}
	}
	return append(append([]string(nil), ids...), f.ID)
}

func endCardJSON(f google.File, ok bool) map[string]any {
	if !ok {
		return map[string]any{"set": false}
	}
	return map[string]any{"set": true, "id": f.ID, "name": f.Name, "link": f.Link, "modified": f.Modified}
}

// endCardGet: GET /api/instagram/endcard?client=
func (s *server) endCardGet(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	f, ok, err := s.endCard(r.Context(), r.URL.Query().Get("client"))
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, endCardJSON(f, ok))
}

// endCardImport: POST /api/instagram/endcard {media, slide, client} saves
// slide N (from 1) of a live Instagram post as the brand's end card.
func (s *server) endCardImport(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	var in struct {
		Media  string `json:"media"`
		Slide  int    `json:"slide"`
		Client string `json:"client"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	f, err := s.importEndCard(r.Context(), in.Media, in.Slide, in.Client)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, endCardJSON(f, true))
}

func (s *server) importEndCard(ctx context.Context, media string, slide int, client string) (google.File, error) {
	media = strings.TrimSpace(media)
	if !mediaLine.MatchString(media) && !digitsOnly(media) {
		return google.File{}, errors.New("choose a post")
	}
	if slide < 1 || slide > 10 {
		return google.File{}, errors.New("slide must be 1 to 10")
	}
	if !s.Meta.Configured() {
		return google.File{}, errors.New("Meta isn't connected")
	}
	slides, err := s.Meta.Slides(ctx, media)
	if err != nil {
		return google.File{}, fmt.Errorf("couldn't read the post from Instagram: %w", err)
	}
	if slide > len(slides) {
		return google.File{}, fmt.Errorf("that post has %d slide(s)", len(slides))
	}
	sl := slides[slide-1]
	if sl.Type == "VIDEO" || sl.URL == "" {
		return google.File{}, errors.New("that slide is a video; the end card must be an image")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sl.URL, nil)
	if err != nil {
		return google.File{}, err
	}
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return google.File{}, fmt.Errorf("couldn't download the slide: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return google.File{}, fmt.Errorf("couldn't download the slide: %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 20<<20))
	if err != nil {
		return google.File{}, err
	}
	if jp, err := toJPEG(data); err == nil {
		data = jp
	} else if !bytes.HasPrefix(data, []byte{0xFF, 0xD8}) {
		return google.File{}, errors.New("the slide isn't a JPEG or PNG image")
	}
	return s.saveMedia(ctx, client, "brand", "End card "+time.Now().In(ist).Format("2006-01-02 1504")+".jpg", "image/jpeg", bytes.NewReader(data))
}

func digitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
