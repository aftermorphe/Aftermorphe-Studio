package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/eleven"
	"github.com/aftermorphe/aftermorphe-studio/internal/gemini"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/kling"
	"github.com/aftermorphe/aftermorphe-studio/internal/muse"
	"github.com/aftermorphe/aftermorphe-studio/internal/render"
)

// Video projects. Each project belongs to a client (or is internal work for
// Aftermorphe) and lives in Drive under the client's folder:
//
//	<client>/08 Video projects/<project>/01 Characters … 09 Renders
//
// Its assets (pictures of characters, products and places, reference videos,
// voice samples, voiceovers, music, finished shots) are named @maya,
// @red-bottle and so on. A shot's prompt mentions them by name; Studio
// sends them to the chosen video model (Muse Video 2 as @Image1, @Video1,
// @Audio1; Kling under its own names, see kling.go). Finished shots
// become assets too, so a later shot can use them or continue from them.
// The storyboard puts shots in order with captions, a voiceover, music and
// an end card, and the server renders the final MP4 with ffmpeg.

const vpArea = "08 Video projects"

// vpFolders are a project's subfolders.
var vpFolders = []MediaFolder{
	{"characters", "01 Characters"}, {"products", "02 Products"}, {"places", "03 Places"},
	{"style", "04 Images & style"}, {"videos", "05 Videos"}, {"voices", "06 Voices"},
	{"audio", "07 Audio & music"}, {"shots", "08 Shots"}, {"renders", "09 Renders"},
}

func vpFolderFor(kind string) string {
	switch kind {
	case "Character":
		return "01 Characters"
	case "Product":
		return "02 Products"
	case "Place":
		return "03 Places"
	case "Style", "Image":
		return "04 Images & style"
	case "Video":
		return "05 Videos"
	case "Voice":
		return "06 Voices"
	case "Voiceover", "Music", "Audio":
		return "07 Audio & music"
	case "Clip":
		return "08 Shots"
	case "Render":
		return "09 Renders"
	}
	return "04 Images & style"
}

// museKind is how Muse sees an asset kind: image, video or audio.
func museKind(kind, mime string) string {
	switch {
	case strings.HasPrefix(mime, "image/"):
		return muse.KindImage
	case strings.HasPrefix(mime, "video/"):
		return muse.KindVideo
	case strings.HasPrefix(mime, "audio/"):
		return muse.KindAudio
	}
	switch kind {
	case "Video", "Clip", "Render":
		return muse.KindVideo
	case "Voice", "Voiceover", "Music", "Audio":
		return muse.KindAudio
	}
	return muse.KindImage
}

// kindFor guesses an asset kind from a file type.
func kindFor(mime string) string {
	switch {
	case strings.HasPrefix(mime, "video/"):
		return "Video"
	case strings.HasPrefix(mime, "audio/"):
		return "Audio"
	}
	return "Image"
}

func validKind(k string) bool {
	for _, x := range coll.AssetKinds {
		if x == k {
			return true
		}
	}
	return false
}

// kindFits reports whether a file of this type can be an asset of this kind.
func kindFits(kind, mime string) bool {
	if strings.Contains(mime, "svg") || strings.Contains(mime, "html") || strings.Contains(mime, "xml") {
		return false // could run script if opened from Studio's address
	}
	switch kind {
	case "Character", "Product", "Place", "Style", "Image":
		return strings.HasPrefix(mime, "image/")
	case "Video", "Clip", "Render":
		return strings.HasPrefix(mime, "video/")
	case "Voice", "Voiceover", "Music", "Audio":
		return strings.HasPrefix(mime, "audio/")
	}
	return false
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// slugName makes an @name from a file name: "Maya front.png" -> "maya-front".
func slugName(s string) string {
	s = strings.TrimSuffix(s, path.Ext(s))
	s = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		s = "asset-" + s
	}
	s = strings.Trim(s, "-")
	if len(s) > 32 {
		s = strings.TrimRight(s[:32], "-")
	}
	return s
}

func (s *server) vpProject(id string) (coll.Rec, bool) {
	list, _ := s.Coll.List("projects")
	for _, r := range list {
		if str(r["_id"]) == id {
			return r, true
		}
	}
	return nil, false
}

func (s *server) vpAssets(pid string) []coll.Rec {
	list, _ := s.Coll.List("passets")
	out := []coll.Rec{}
	for _, r := range list {
		if str(r["project"]) == pid {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return str(out[i]["created"]) < str(out[j]["created"]) })
	return out
}

func (s *server) vpAsset(id string) (coll.Rec, bool) {
	list, _ := s.Coll.List("passets")
	for _, r := range list {
		if str(r["_id"]) == id {
			return r, true
		}
	}
	return nil, false
}

// projectFile reports whether a Drive file is a project asset (thumbnails allowed).
func (s *server) projectFile(id string) bool {
	list, _ := s.Coll.List("passets")
	for _, r := range list {
		if recStr(r, "file") == id {
			return true
		}
	}
	return false
}

func (s *server) vpShots(pid string) []coll.Rec {
	list, _ := s.Coll.List("clips")
	out := []coll.Rec{}
	for _, r := range list {
		if str(r["project"]) == pid {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return str(out[i]["at"]) > str(out[j]["at"]) })
	return out
}

// uniqueName returns base, or base-2, base-3… if another asset of the
// project has that name.
func uniqueName(assets []coll.Rec, base, except string) string {
	taken := map[string]bool{}
	for _, a := range assets {
		if str(a["_id"]) != except {
			taken[strings.ToLower(str(a["name"]))] = true
		}
	}
	if !taken[strings.ToLower(base)] {
		return base
	}
	for i := 2; ; i++ {
		n := fmt.Sprintf("%s-%d", base, i)
		if len(n) > 40 {
			n = fmt.Sprintf("%s-%d", base[:40-len(fmt.Sprint(i))-1], i)
		}
		if !taken[strings.ToLower(n)] {
			return n
		}
	}
}

// nextNumbered returns the next free Image1, Image2… (or Video1, Audio1…).
func nextNumbered(assets []coll.Rec, prefix string) string {
	taken := map[string]bool{}
	for _, a := range assets {
		taken[strings.ToLower(recStr(a, "name"))] = true
	}
	for i := 1; ; i++ {
		if n := fmt.Sprintf("%s%d", prefix, i); !taken[strings.ToLower(n)] {
			return n
		}
	}
}

// vpFolder returns (creating it if needed) a subfolder of a project.
func (s *server) vpFolder(ctx context.Context, p coll.Rec, sub string) (string, error) {
	root := recStr(p, "folder")
	if root == "" {
		var err error
		if root, err = s.vpRoot(ctx, p); err != nil {
			return "", err
		}
		if _, err := s.patchRec(ctx, "projects", str(p["_id"]), coll.Rec{"folder": root}); err != nil {
			s.Log.Warn("project folder not saved", "err", err)
		}
	}
	return s.Google.EnsureFolder(ctx, root, sub)
}

// vpRoot creates a project's folder under its client's.
func (s *server) vpRoot(ctx context.Context, p coll.Rec) (string, error) {
	croot, _, err := s.projectRoot(ctx, recStr(p, "client"), true)
	if err != nil {
		return "", err
	}
	area, err := s.Google.EnsureFolder(ctx, croot, vpArea)
	if err != nil {
		return "", err
	}
	return s.Google.EnsureFolder(ctx, area, safeFolder(recStr(p, "name")))
}

func (s *server) vpCaps(ctx context.Context) map[string]any {
	tok, _ := s.Google.Status(ctx)
	return map[string]any{
		"google": s.Google.Configured() && tok.Refresh != "",
		"muse":   s.Muse.Enabled(), "eleven": s.Eleven.Enabled(), "gemini": s.Gemini.Enabled(),
		"render": render.Available(), "pricePerSecond": muse.PricePerSecond,
		"ratios": muse.Ratios, "minSeconds": muse.MinDuration, "maxSeconds": muse.MaxDuration,
		"kinds": coll.AssetKinds, "folders": vpFolders,
		"kling": s.Kling.Enabled(), "klingModels": kling.Models,
	}
}

// ---------- projects ----------

func (s *server) vpList(w http.ResponseWriter, r *http.Request) {
	if err := s.Coll.Fresh(r.Context(), "projects", s.SyncEvery); err != nil {
		s.collErr(w, err)
		return
	}
	list, _ := s.Coll.List("projects")
	writeJSON(w, http.StatusOK, map[string]any{"projects": list, "caps": s.vpCaps(r.Context())})
}

func (s *server) vpGet(w http.ResponseWriter, r *http.Request) {
	for _, k := range []string{"projects", "passets", "clips"} {
		if err := s.Coll.Fresh(r.Context(), k, s.SyncEvery); err != nil {
			s.collErr(w, err)
			return
		}
	}
	p, ok := s.vpProject(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That project no longer exists.")
		return
	}
	assets := s.vpAssets(str(p["_id"]))
	for _, a := range assets {
		if f := recStr(a, "file"); f != "" {
			s.assets.add(f) // thumbnails allowed
		}
	}
	out := map[string]any{"project": p, "assets": assets, "shots": s.vpShots(str(p["_id"])), "caps": s.vpCaps(r.Context())}
	if f := recStr(p, "folder"); f != "" {
		out["folderLink"] = "https://drive.google.com/drive/folders/" + f
	}
	writeJSON(w, http.StatusOK, out)
}

type vpIn struct {
	Name   *string          `json:"name"`
	Client *string          `json:"client"`
	Status *string          `json:"status"`
	Ratio  *string          `json:"ratio"`
	Notes  *string          `json:"notes"`
	Board  *json.RawMessage `json:"board"`
}

func validRatio(r string) bool {
	for _, x := range muse.Ratios {
		if x == r {
			return true
		}
	}
	return false
}

func (s *server) vpCreate(w http.ResponseWriter, r *http.Request) {
	var in vpIn
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	name := ""
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
	}
	if name == "" {
		writeErr(w, http.StatusBadRequest, "Give the project a name.")
		return
	}
	client := ""
	if in.Client != nil {
		client = strings.TrimSpace(*in.Client)
	}
	if strings.EqualFold(client, "Internal") {
		client = ""
	}
	if !isOwnBrand(client) {
		if _, ok := s.clientRec(client); !ok {
			writeErr(w, http.StatusBadRequest, "Choose a client from the list, or Internal.")
			return
		}
	} else {
		client = ""
	}
	ratio := "9:16"
	if in.Ratio != nil && *in.Ratio != "" {
		if !validRatio(*in.Ratio) {
			writeErr(w, http.StatusBadRequest, "Choose an aspect ratio from the list.")
			return
		}
		ratio = *in.Ratio
	}
	for _, p := range must(s.Coll.List("projects")) {
		if strings.EqualFold(recStr(p, "name"), name) && strings.EqualFold(recStr(p, "client"), client) {
			writeErr(w, http.StatusConflict, "There's already a project with that name for this client.")
			return
		}
	}
	rec := coll.Rec{"name": clipStr(name, 120), "client": client, "status": "Planning", "ratio": ratio, "created": today()}
	if in.Notes != nil {
		rec["notes"] = clipStr(*in.Notes, 8000)
	}
	out, err := s.Coll.Create(r.Context(), "projects", rec)
	if err != nil {
		s.collErr(w, err)
		return
	}
	// The Drive folder is made now when Google is connected, else on the first upload.
	if tok, _ := s.Google.Status(r.Context()); s.Google.Configured() && tok.Refresh != "" {
		if f, err := s.vpRoot(r.Context(), out); err == nil {
			if u, err := s.patchRec(r.Context(), "projects", str(out["_id"]), coll.Rec{"folder": f}); err == nil {
				out = u
			}
		} else {
			s.Log.Warn("project folder", "err", err)
		}
	}
	writeJSON(w, http.StatusCreated, out)
}

func must[T any](v T, _ error) T { return v }

var patchMu sync.Mutex // one read-merge-write of a project record at a time

// patchRec changes some fields of a record, keeping the rest (Update
// replaces the whole record).
func (s *server) patchRec(ctx context.Context, key, id string, changes coll.Rec) (coll.Rec, error) {
	patchMu.Lock()
	defer patchMu.Unlock()
	list, err := s.Coll.List(key)
	if err != nil {
		return nil, err
	}
	in := coll.Rec{}
	for _, r := range list {
		if str(r["_id"]) == id {
			for k, v := range r {
				if !strings.HasPrefix(k, "_") {
					in[k] = v
				}
			}
			break
		}
	}
	for k, v := range changes {
		in[k] = v
	}
	return s.Coll.Update(ctx, key, id, in)
}

func (s *server) vpUpdate(w http.ResponseWriter, r *http.Request) {
	p, ok := s.vpProject(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That project no longer exists.")
		return
	}
	var in vpIn
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	up := coll.Rec{}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" {
			writeErr(w, http.StatusBadRequest, "Give the project a name.")
			return
		}
		up["name"] = clipStr(n, 120) // the Drive folder keeps its first name
	}
	if in.Status != nil {
		up["status"] = *in.Status
	}
	if in.Ratio != nil {
		if !validRatio(*in.Ratio) {
			writeErr(w, http.StatusBadRequest, "Choose an aspect ratio from the list.")
			return
		}
		up["ratio"] = *in.Ratio
	}
	if in.Notes != nil {
		up["notes"] = clipStr(*in.Notes, 8000)
	}
	if in.Board != nil {
		b, err := s.vpCheckBoard(str(p["_id"]), *in.Board)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		up["board"] = string(b)
	}
	out, err := s.patchRec(r.Context(), "projects", str(p["_id"]), up)
	if err != nil {
		s.collErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- assets ----------

const maxAssetUpload = 100 << 20

func (s *server) vpUpload(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	p, ok := s.vpProject(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That project no longer exists.")
		return
	}
	// Large videos take longer than the server's usual 30 seconds to arrive.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(10 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(11 * time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, 4*maxAssetUpload)
	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Choose a file to upload.")
		return
	}
	fields := map[string]string{}
	var out []coll.Rec
	assets := s.vpAssets(str(p["_id"]))
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeErr(w, http.StatusRequestEntityTooLarge, "Files can be up to 100 MB each.")
			return
		}
		if part.FormName() != "file" {
			b, _ := io.ReadAll(io.LimitReader(part, 4096))
			fields[part.FormName()] = strings.TrimSpace(string(b))
			continue
		}
		fname := clipStr(strings.TrimSpace(part.FileName()), 200)
		if fname == "" {
			fname = "Untitled"
		}
		ctype := strings.ToLower(strings.TrimSpace(strings.SplitN(part.Header.Get("Content-Type"), ";", 2)[0]))
		if ctype == "" || ctype == "application/octet-stream" {
			ctype = mime.TypeByExtension(strings.ToLower(path.Ext(fname)))
			ctype = strings.SplitN(ctype, ";", 2)[0]
		}
		kind := fields["kind"]
		if kind == "" || kind == "Auto" {
			kind = kindFor(ctype)
		}
		if !validKind(kind) || kind == "Clip" || kind == "Render" {
			writeErr(w, http.StatusBadRequest, "Choose what the file is: a character, product, place, style, video, voice, music…")
			return
		}
		if !kindFits(kind, ctype) {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("%s isn't %s, so it can't be a %s.", fname, kindForArticle(kind), strings.ToLower(kind)))
			return
		}
		folder, err := s.vpFolder(r.Context(), p, vpFolderFor(kind))
		if err != nil {
			s.googleErr(w, err)
			return
		}
		lr := &io.LimitedReader{R: part, N: maxAssetUpload + 1}
		var src io.Reader = lr
		// Videos and audio are also written to a temp file so ffprobe can
		// read their length (Muse prices input video by the second).
		var tmp *os.File
		if render.Available() && (strings.HasPrefix(ctype, "video/") || strings.HasPrefix(ctype, "audio/")) {
			if tmp, err = os.CreateTemp("", "asset-*"); err == nil {
				defer os.Remove(tmp.Name())
				defer tmp.Close()
				src = io.TeeReader(lr, tmp)
			}
		}
		f, err := s.Google.UploadTo(r.Context(), folder, fname, ctype, src)
		if err != nil {
			s.googleErr(w, err)
			return
		}
		if lr.N <= 0 {
			_ = s.Google.Trash(r.Context(), f.ID)
			writeErr(w, http.StatusRequestEntityTooLarge, fname+" is over 100 MB.")
			return
		}
		var secs float64
		if tmp != nil {
			if pr, err := render.ProbeFile(r.Context(), tmp.Name()); err == nil && pr.Seconds > 0 {
				secs = pr.Seconds
			}
		} else if len(out) == 0 {
			secs = parseSeconds(fields["seconds"])
		}
		saved, err := s.vpAddAsset(r.Context(), p, assets, f, kind, ctype, fname, fields, len(out) == 0, secs)
		if err != nil {
			s.collErr(w, err)
			return
		}
		assets = append(assets, saved)
		out = append(out, saved)
	}
	if len(out) == 0 {
		writeErr(w, http.StatusBadRequest, "Choose a file to upload.")
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// vpAddAsset records a file just saved to Drive as a project asset. first is
// whether it's the first file of the upload (only that one takes the name
// typed for it); secs is its length if known.
func (s *server) vpAddAsset(ctx context.Context, p coll.Rec, assets []coll.Rec, f google.File, kind, ctype, fname string, fields map[string]string, first bool, secs float64) (coll.Rec, error) {
	s.assets.add(f.ID)
	var name string
	if fields["numbered"] != "" {
		// From the prompt bar: named like Image mode's references.
		name = nextNumbered(assets, map[string]string{"image": "Image", "video": "Video", "audio": "Audio"}[museKind(kind, ctype)])
	} else {
		base := fields["name"]
		if base == "" || !first {
			base = slugName(fname)
		}
		base = strings.TrimPrefix(base, "@")
		if !muse.ValidName(base) {
			base = slugName(base)
		}
		name = uniqueName(assets, base, "")
	}
	rec := coll.Rec{"name": name, "project": str(p["_id"]), "kind": kind, "file": f.ID, "mime": ctype,
		"note": clipStr(fields["note"], 2000), "source": "Upload", "created": today()}
	if secs > 0 {
		rec["seconds"] = float64(int(secs*10+.5)) / 10
	}
	return s.Coll.Create(ctx, "passets", rec)
}

func kindForArticle(kind string) string {
	switch kind {
	case "Character", "Product", "Place", "Style", "Image":
		return "a picture"
	case "Video":
		return "a video"
	}
	return "audio"
}

func parseSeconds(s string) float64 {
	var f float64
	if _, err := fmt.Sscan(s, &f); err != nil || f <= 0 || f > 3600 {
		return 0
	}
	return float64(int(f*10+.5)) / 10
}

// vpImport adds files already in Studio's Drive folder (images from Generate)
// to a project, without copying them.
func (s *server) vpImport(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	p, ok := s.vpProject(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That project no longer exists.")
		return
	}
	var in struct {
		Files []string `json:"files"`
		Kind  string   `json:"kind"`
		Note  string   `json:"note"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(in.Files) == 0 || len(in.Files) > 20 {
		writeErr(w, http.StatusBadRequest, "Choose 1 to 20 files.")
		return
	}
	assets := s.vpAssets(str(p["_id"]))
	have := map[string]bool{}
	for _, a := range assets {
		have[recStr(a, "file")] = true
	}
	var out []coll.Rec
	for _, id := range in.Files {
		id = strings.TrimSpace(id)
		if !bareIDRe.MatchString(id) || have[id] {
			continue
		}
		f, err := s.Google.GetFile(r.Context(), id)
		if err != nil {
			s.googleErr(w, err)
			return
		}
		kind := in.Kind
		if kind == "" || !kindFits(kind, f.MimeType) {
			kind = kindFor(f.MimeType)
		}
		if !kindFits(kind, f.MimeType) {
			continue
		}
		rec := coll.Rec{"name": uniqueName(assets, slugName(f.Name), ""), "project": str(p["_id"]), "kind": kind, "file": f.ID,
			"mime": f.MimeType, "note": clipStr(in.Note, 2000), "source": "Generate", "created": today()}
		saved, err := s.Coll.Create(r.Context(), "passets", rec)
		if err != nil {
			s.collErr(w, err)
			return
		}
		have[id] = true
		s.assets.add(id)
		assets = append(assets, saved)
		out = append(out, saved)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) vpAssetUpdate(w http.ResponseWriter, r *http.Request) {
	a, ok := s.vpAsset(r.PathValue("aid"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That asset no longer exists.")
		return
	}
	var in struct {
		Name *string `json:"name"`
		Note *string `json:"note"`
		Kind *string `json:"kind"`
	}
	if err := readJSON(w, r, &in, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	up := coll.Rec{}
	if in.Name != nil {
		n := strings.TrimPrefix(strings.TrimSpace(*in.Name), "@")
		if !muse.ValidName(n) {
			writeErr(w, http.StatusBadRequest, "Names are letters, digits, - and _, starting with a letter (like Image1, maya or red-bottle).")
			return
		}
		if uniqueName(s.vpAssets(str(a["project"])), n, str(a["_id"])) != n {
			writeErr(w, http.StatusConflict, "Another asset in this project is called @"+n+".")
			return
		}
		up["name"] = n
	}
	if in.Note != nil {
		up["note"] = clipStr(*in.Note, 2000)
	}
	if in.Kind != nil {
		if !validKind(*in.Kind) || !kindFits(*in.Kind, recStr(a, "mime")) {
			writeErr(w, http.StatusBadRequest, "That kind doesn't fit this file.")
			return
		}
		up["kind"] = *in.Kind
	}
	out, err := s.patchRec(r.Context(), "passets", str(a["_id"]), up)
	if err != nil {
		s.collErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// vpAssetDelete takes an asset out of the project; its file stays in Drive.
func (s *server) vpAssetDelete(w http.ResponseWriter, r *http.Request) {
	a, ok := s.vpAsset(r.PathValue("aid"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That asset no longer exists.")
		return
	}
	if err := s.Coll.Delete(r.Context(), "passets", str(a["_id"])); err != nil {
		s.collErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// vpMedia streams an asset's file so the page can show, play and seek it.
func (s *server) vpMedia(w http.ResponseWriter, r *http.Request) {
	a, ok := s.vpAsset(r.PathValue("aid"))
	if !ok || recStr(a, "file") == "" {
		writeErr(w, http.StatusNotFound, "That asset no longer exists.")
		return
	}
	res, err := s.Google.Stream(r.Context(), recStr(a, "file"), r.Header.Get("Range"))
	if err != nil {
		s.googleErr(w, err)
		return
	}
	defer res.Body.Close()
	h := w.Header()
	ct := res.Header.Get("Content-Type")
	if m := recStr(a, "mime"); m != "" && (ct == "" || strings.HasPrefix(ct, "application/")) {
		ct = m
	}
	if (!strings.HasPrefix(ct, "image/") && !strings.HasPrefix(ct, "video/") && !strings.HasPrefix(ct, "audio/")) || strings.Contains(ct, "svg") || strings.Contains(ct, "xml") {
		ct = "application/octet-stream"
	}
	h.Set("Content-Type", ct)
	for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if v := res.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	if h.Get("Accept-Ranges") == "" {
		h.Set("Accept-Ranges", "bytes")
	}
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Disposition", "inline")
	w.WriteHeader(res.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, res.Body)
	}
}

// ---------- shots (Muse Video 2; Kling in kling.go) ----------

type shotIn struct {
	Model    string   `json:"model"` // "" or "muse", or a Kling model id
	Prompt   string   `json:"prompt"`
	Title    string   `json:"title"`
	Seconds  int      `json:"seconds"`
	Ratio    string   `json:"ratio"`
	After    string   `json:"after"` // shot id to continue from
	Extra    []string `json:"extra"` // asset names to send without naming them
	Approved bool     `json:"approved"`
}

// shotPlan is a checked shot request: what's sent and what it costs.
type shotPlan struct {
	tr      muse.Translated
	assets  map[string]coll.Rec // by lower-case name
	after   coll.Rec
	inVideo float64
	cost    float64
	kling   kling.Model // zero for Muse
	refs    string      // a final: its draft's references
	from    string      // a final: its draft's id
}

func (s *server) vpPlanShot(p coll.Rec, in shotIn) (shotPlan, error) {
	if strings.TrimSpace(in.Prompt) == "" {
		return shotPlan{}, errors.New("describe the shot")
	}
	pl := shotPlan{assets: map[string]coll.Rec{}}
	minSecs, maxSecs := muse.MinDuration, muse.MaxDuration
	if !isMuse(in.Model) {
		m, ok := kling.Find(in.Model)
		if !ok {
			return shotPlan{}, errors.New("choose a video model from the list")
		}
		pl.kling, minSecs, maxSecs = m, m.Min, m.Max
	}
	if in.Seconds < minSecs || in.Seconds > maxSecs {
		return shotPlan{}, fmt.Errorf("a shot is %d to %d seconds with this model", minSecs, maxSecs)
	}
	if !validRatio(in.Ratio) { // Kling makes the same shapes as Muse
		return shotPlan{}, errors.New("choose an aspect ratio from the list")
	}
	var named []muse.Named
	for _, a := range s.vpAssets(str(p["_id"])) {
		if recStr(a, "file") == "" {
			continue
		}
		n := strings.ToLower(recStr(a, "name"))
		pl.assets[n] = a
		named = append(named, muse.Named{Name: n, Kind: museKind(recStr(a, "kind"), recStr(a, "mime"))})
	}
	var extra []string
	for _, e := range in.Extra {
		if e = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(e)), "@"); e != "" {
			extra = append(extra, e)
		}
	}
	tr, err := muse.Translate(in.Prompt, named, extra)
	if err != nil {
		return shotPlan{}, err
	}
	pl.tr = tr
	if pl.kling.ID != "" {
		return planKling(pl, in)
	}
	for _, n := range tr.Videos {
		pl.inVideo += numOf(pl.assets[n]["seconds"])
	}
	if in.After != "" {
		c, ok := s.vpShot(in.After)
		if !ok || str(c["project"]) != str(p["_id"]) || str(c["status"]) != "Done" {
			return shotPlan{}, errors.New("the shot to continue from isn't finished")
		}
		pl.after = c
		pl.inVideo += numOf(c["seconds"])
	}
	if pl.inVideo > 30.5 {
		return shotPlan{}, errors.New("Muse takes at most 30 seconds of input video in all (reference videos plus the shot it continues)")
	}
	pl.cost = muse.Cost(in.Seconds, pl.inVideo)
	return pl, nil
}

func numOf(v any) float64 { f, _ := v.(float64); return f }

func (s *server) vpShot(id string) (coll.Rec, bool) {
	list, _ := s.Coll.List("clips")
	for _, r := range list {
		if str(r["_id"]) == id {
			return r, true
		}
	}
	return nil, false
}

// vpEstimate checks a shot and prices it without starting it.
func (s *server) vpEstimate(w http.ResponseWriter, r *http.Request) {
	p, ok := s.vpProject(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That project no longer exists.")
		return
	}
	var in shotIn
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	pl, err := s.vpPlanShot(p, in)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cost": pl.cost, "prompt": pl.tr.Prompt, "images": pl.tr.Images,
		"videos": pl.tr.Videos, "audios": pl.tr.Audios, "inputVideoSeconds": pl.inVideo})
}

// museRef uploads an asset to Meta's Files API the first time it's used and
// remembers the file id.
func (s *server) museRef(ctx context.Context, a coll.Rec) (muse.Ref, error) {
	if id := recStr(a, "museFile"); id != "" {
		return muse.Ref{FileID: id}, nil
	}
	body, ctype, _, err := s.Google.Open(ctx, recStr(a, "file"))
	if err != nil {
		return muse.Ref{}, fmt.Errorf("couldn't open @%s in Drive: %w", recStr(a, "name"), err)
	}
	defer body.Close()
	if m := recStr(a, "mime"); m != "" {
		ctype = m
	}
	name := recStr(a, "name") + path.Ext(extFor(ctype))
	f, err := s.Muse.Upload(ctx, name, ctype, io.LimitReader(body, 1<<30))
	if err != nil {
		return muse.Ref{}, fmt.Errorf("@%s: %w", recStr(a, "name"), err)
	}
	if _, err := s.patchRec(ctx, "passets", str(a["_id"]), coll.Rec{"museFile": f.ID}); err != nil {
		s.Log.Warn("meta file id not saved", "err", err)
	}
	return muse.Ref{FileID: f.ID}, nil
}

func extFor(ctype string) string {
	switch ctype {
	case "image/png":
		return "x.png"
	case "image/jpeg":
		return "x.jpg"
	case "image/webp":
		return "x.webp"
	case "image/gif":
		return "x.gif"
	case "video/mp4":
		return "x.mp4"
	case "audio/mpeg":
		return "x.mp3"
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "x.wav"
	}
	return "x"
}

func (s *server) vpShotCreate(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	if !s.imgLimit.Allow("video:" + s.user(r)) {
		writeErr(w, http.StatusTooManyRequests, "Easy: a few shots a minute at most. Try again in a moment.")
		return
	}
	p, ok := s.vpProject(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That project no longer exists.")
		return
	}
	var in shotIn
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.videoReady(in.Model); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	pl, err := s.vpPlanShot(p, in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !in.Approved {
		writeJSON(w, http.StatusConflict, map[string]any{"error": fmt.Sprintf("This shot costs about $%.2f. Approve it to start.", pl.cost), "cost": pl.cost, "needsApproval": true})
		return
	}
	// The first use of a reference uploads it to Meta, which can take a while.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(9 * time.Minute))
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Minute)
	defer cancel()
	job, err := s.startShot(ctx, r, in, pl)
	if err != nil {
		writeErr(w, startStatus(err), err.Error())
		return
	}
	s.logShot(w, r, p, in, pl, job)
}

// startShot sends a planned shot to its model.
func (s *server) startShot(ctx context.Context, r *http.Request, in shotIn, pl shotPlan) (videoJob, error) {
	if pl.kling.ID != "" {
		return s.startKling(ctx, in, pl)
	}
	req := muse.Request{Prompt: pl.tr.Prompt, Duration: in.Seconds, Ratio: in.Ratio, User: s.safetyID(r)}
	for _, list := range []struct {
		names []string
		into  *[]muse.Ref
	}{{pl.tr.Images, &req.Images}, {pl.tr.Videos, &req.Videos}, {pl.tr.Audios, &req.Audios}} {
		for _, n := range list.names {
			ref, err := s.museRef(ctx, pl.assets[n])
			if err != nil {
				return videoJob{}, err
			}
			*list.into = append(*list.into, ref)
		}
	}
	if pl.after != nil {
		ref, err := s.prevRef(ctx, pl.after)
		if err != nil {
			return videoJob{}, err
		}
		req.Previous = &ref
	}
	job, err := s.Muse.Create(ctx, req)
	return museJob(job), err
}

// logShot saves a started shot and answers with it.
func (s *server) logShot(w http.ResponseWriter, r *http.Request, p coll.Rec, in shotIn, pl shotPlan, job videoJob) {
	shots := s.vpShots(str(p["_id"]))
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("Shot %d", len(shots)+1)
	}
	refs, _ := json.Marshal(map[string][]string{"images": pl.tr.Images, "videos": pl.tr.Videos, "audios": pl.tr.Audios})
	rec := coll.Rec{"title": clipStr(title, 160), "project": str(p["_id"]), "client": recStr(p, "client"), "prompt": clipStr(in.Prompt, 20000),
		"sent": clipStr(pl.tr.Prompt, 20000), "refs": string(refs), "seconds": float64(in.Seconds), "ratio": in.Ratio,
		"status": "Queued", "model": videoModelID(in.Model), "job": job.ID, "progress": float64(job.Progress), "cost": float64(int(pl.cost*100+.5)) / 100,
		"at": time.Now().UTC().Format(time.RFC3339), "created": today()}
	if pl.after != nil {
		rec["after"] = str(pl.after["_id"])
	}
	if pl.from != "" {
		rec["from"], rec["refs"] = pl.from, pl.refs
	}
	// Save even if the request was cancelled: the job is already paid for.
	saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Second)
	defer cancelSave()
	out, err := s.Coll.Create(saveCtx, "clips", rec)
	if err != nil {
		s.Log.Error("shot started but not logged", "job", logStr(job.ID), "err", err)
		writeErr(w, http.StatusBadGateway, videoName(in.Model)+" started the shot (job "+job.ID+") but Notion couldn't log it: "+err.Error())
		return
	}
	if str(p["status"]) == "Planning" {
		_, _ = s.patchRec(saveCtx, "projects", str(p["_id"]), coll.Rec{"status": "In progress"})
	}
	s.Log.Info("shot started", "model", videoModelID(in.Model), "job", logStr(job.ID))
	writeJSON(w, http.StatusCreated, out)
}

// prevRef points at a finished shot for previous_video: Meta keeps its own
// videos for 30 days; older shots, and Kling's, are uploaded from Drive.
func (s *server) prevRef(ctx context.Context, c coll.Rec) (muse.Ref, error) {
	if at, err := time.Parse(time.RFC3339, str(c["at"])); err == nil && time.Since(at) < 29*24*time.Hour && recStr(c, "job") != "" && isMuse(recStr(c, "model")) {
		return muse.Ref{VideoID: recStr(c, "job")}, nil
	}
	a, ok := s.vpAsset(recStr(c, "asset"))
	if !ok {
		return muse.Ref{}, errors.New("the shot to continue from is no longer in the project")
	}
	return s.museRef(ctx, a)
}

func (s *server) safetyID(r *http.Request) string {
	sum := sha256.Sum256([]byte("aftermorphe-studio:" + s.user(r)))
	return hex.EncodeToString(sum[:12])
}

// vpShotGet returns a shot, first checking on it with its model if it's still
// rendering. A finished shot is downloaded into the project's Shots folder
// and becomes an asset.
func (s *server) vpShotGet(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vpShot(r.PathValue("sid"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That shot no longer exists.")
		return
	}
	st := str(c["status"])
	if st == "Done" || st == "Failed" || recStr(c, "job") == "" || s.videoReady(recStr(c, "model")) != nil || c["hidden"] == true {
		writeJSON(w, http.StatusOK, c)
		return
	}
	id := str(c["_id"])
	if _, busy := s.shotBusy.LoadOrStore(id, true); busy {
		writeJSON(w, http.StatusOK, c)
		return
	}
	defer s.shotBusy.Delete(id)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
	defer cancel()
	out, err := s.checkShot(ctx, c)
	if err != nil {
		s.Log.Warn("shot check", "shot", logStr(id), "err", err)
		c["_warning"] = err.Error()
		writeJSON(w, http.StatusOK, c)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// checkPendingShots finishes shots that were made while nobody had the page
// open: it runs with the scheduler (and the cron call), so finished shots
// reach Drive without waiting for someone to look.
func (s *server) checkPendingShots(ctx context.Context) int {
	list, err := s.Coll.List("clips")
	if err != nil {
		return 0
	}
	n := 0
	for _, c := range list {
		if st := str(c["status"]); (st != "Queued" && st != "Rendering") || recStr(c, "job") == "" || c["hidden"] == true || s.videoReady(recStr(c, "model")) != nil {
			continue
		}
		id := str(c["_id"])
		if _, busy := s.shotBusy.LoadOrStore(id, true); busy {
			continue
		}
		out, err := s.checkShot(ctx, c)
		s.shotBusy.Delete(id)
		if err != nil {
			s.Log.Warn("shot check", "shot", logStr(id), "err", err)
			continue
		}
		if str(out["status"]) == "Done" || str(out["status"]) == "Failed" {
			n++
		}
	}
	return n
}

func (s *server) checkShot(ctx context.Context, c coll.Rec) (coll.Rec, error) {
	id := str(c["_id"])
	job, err := s.videoJob(ctx, c)
	if err != nil {
		return nil, err
	}
	switch job.Status {
	case "failed":
		return s.patchRec(ctx, "clips", id, coll.Rec{"status": "Failed", "error": clipStr(job.Failure, 1000), "cost": 0.0})
	case "completed":
	default:
		st := "Queued"
		if job.Status == "in_progress" {
			st = "Rendering"
		}
		if st != str(c["status"]) || float64(job.Progress)-numOf(c["progress"]) >= 10 {
			return s.patchRec(ctx, "clips", id, coll.Rec{"status": st, "progress": float64(job.Progress)})
		}
		c["progress"] = float64(job.Progress)
		return c, nil
	}
	p, ok := s.vpProject(recStr(c, "project"))
	if !ok {
		return nil, errors.New("the shot's project no longer exists")
	}
	fileID, err := s.saveShotFile(ctx, p, c)
	if err != nil {
		return nil, err
	}
	// The asset may exist from an earlier check that stopped part-way.
	assets := s.vpAssets(str(p["_id"]))
	var a coll.Rec
	for _, x := range assets {
		if recStr(x, "file") == fileID {
			a = x
		}
	}
	if a == nil {
		a, err = s.Coll.Create(ctx, "passets", coll.Rec{"name": uniqueName(assets, slugName(recStr(c, "title")), ""), "project": str(p["_id"]),
			"kind": "Clip", "file": fileID, "mime": "video/mp4", "seconds": numOf(c["seconds"]), "note": clipStr(recStr(c, "prompt"), 2000),
			"source": videoName(recStr(c, "model")), "created": today()})
		if err != nil {
			_, _ = s.patchRec(ctx, "clips", id, coll.Rec{"error": clipStr("Saved to Drive, but couldn't add it to the project: "+err.Error(), 1000)})
			return nil, err
		}
	}
	done := coll.Rec{"status": "Done", "progress": 100.0, "file": fileID, "asset": str(a["_id"]), "error": ""}
	if job.Draft != "" { // what Kling needs to make the 1080p final
		done["draft"], done["draftUntil"] = job.Draft, job.DraftUntil.UTC().Format(time.RFC3339)
	}
	return s.patchRec(ctx, "clips", id, done)
}

// saveShotFile puts a finished shot in the project's Shots folder exactly
// once. The file name carries the model's job id, and the Drive id is kept on the
// shot as soon as it's uploaded, so a check that stops part-way, or two
// checks at once on different servers, never upload it again.
func (s *server) saveShotFile(ctx context.Context, p, c coll.Rec) (string, error) {
	if f := recStr(c, "file"); f != "" {
		return f, nil
	}
	folder, err := s.vpFolder(ctx, p, vpFolderFor("Clip"))
	if err != nil {
		return "", err
	}
	job := recStr(c, "job")
	tag := "(" + job + ").mp4"
	files, err := s.Google.FilesIn(ctx, []string{folder})
	if err != nil {
		return "", err
	}
	var found string
	// Copies saved before file names carried the job id, by an earlier
	// version that kept re-uploading the same shot: keep one, bin the rest.
	legacy := recStr(p, "name") + " – " + recStr(c, "title") + " 2"
	var dupes []string
	for _, f := range files {
		switch {
		case strings.HasSuffix(f.Name, tag):
			found = f.ID
		case strings.HasPrefix(f.Name, legacy) && strings.HasSuffix(f.Name, ".mp4") && !strings.Contains(f.Name, "("):
			dupes = append(dupes, f.ID)
		}
	}
	if found == "" && len(dupes) > 0 {
		found, dupes = dupes[len(dupes)-1], dupes[:len(dupes)-1] // the oldest (newest first)
	}
	for _, d := range dupes {
		if err := s.Google.Trash(ctx, d); err != nil {
			s.Log.Warn("duplicate shot not binned", "err", err)
		}
	}
	if found == "" {
		body, err := s.videoContent(ctx, c)
		if err != nil {
			return "", err
		}
		defer body.Close()
		var src io.Reader = io.LimitReader(body, 1<<30)
		// Index first, so the shot starts playing at once in Studio.
		if render.Available() {
			if fast, cleanup, err := faststartCopy(ctx, src); err == nil {
				defer cleanup()
				src = fast
			} else {
				s.Log.Warn("shot not prepared for streaming", "err", err)
				return "", err
			}
		}
		name := clipStr(fmt.Sprintf("%s – %s", recStr(p, "name"), recStr(c, "title")), 200-len(tag)-1) + " " + tag
		f, err := s.Google.UploadTo(ctx, folder, name, "video/mp4", src)
		if err != nil {
			return "", err
		}
		found = f.ID
	}
	s.assets.add(found)
	if _, err := s.patchRec(ctx, "clips", str(c["_id"]), coll.Rec{"file": found}); err != nil {
		return "", err
	}
	return found, nil
}

// faststartCopy saves a video to a temp file and remuxes it with its index
// first (no re-encode). If the remux fails the original is used.
func faststartCopy(ctx context.Context, r io.Reader) (io.Reader, func(), error) {
	dir, err := os.MkdirTemp("", "shot-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	in, out := filepath.Join(dir, "in.mp4"), filepath.Join(dir, "out.mp4")
	f, err := os.Create(in) // #nosec G304 -- our own temp dir
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		cleanup()
		return nil, nil, fmt.Errorf("couldn't download the shot from Meta: %w", err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return nil, nil, err
	}
	use := out
	if err := render.Faststart(ctx, in, out); err != nil {
		use = in
	}
	g, err := os.Open(use) // #nosec G304 -- our own temp dir
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return g, func() { _ = g.Close(); cleanup() }, nil
}

// vpPoster serves a still frame of a video asset, so pages show shots
// without downloading them. Cached like image thumbnails.
func (s *server) vpPoster(w http.ResponseWriter, r *http.Request) {
	a, ok := s.vpAsset(r.PathValue("aid"))
	if !ok || recStr(a, "file") == "" || !strings.HasPrefix(recStr(a, "mime"), "video/") {
		writeErr(w, http.StatusNotFound, "no such video")
		return
	}
	key := "poster:" + recStr(a, "file")
	b, ok := s.thumbs.get(key)
	if !ok {
		if !render.Available() {
			writeErr(w, http.StatusNotFound, "no ffmpeg on this server")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		body, _, _, err := s.Google.Open(ctx, recStr(a, "file"))
		if err != nil {
			s.googleErr(w, err)
			return
		}
		rd, cleanup, err := faststartCopy(ctx, io.LimitReader(body, 1<<30))
		_ = body.Close()
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		defer cleanup()
		path := ""
		if f, ok := rd.(*os.File); ok {
			path = f.Name()
		}
		if b, err = render.Poster(ctx, path, 640); err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		s.thumbs.put(key, b)
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=604800")
	_, _ = w.Write(b)
}

// vpShotRemove takes a shot out of the history after the user confirms.
// Its cost stays in Expenses. With trash, its video goes to Drive's bin
// (restorable for 30 days) and its clip leaves the project's assets, unless
// the storyboard uses it. A shot still rendering is left to finish at Meta
// (it's already paid for) but isn't saved.
func (s *server) vpShotRemove(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vpShot(r.PathValue("sid"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That shot no longer exists.")
		return
	}
	var in struct {
		Trash bool `json:"trash"`
	}
	if r.ContentLength != 0 {
		if err := readJSON(w, r, &in, 4096); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	out := map[string]any{}
	if in.Trash {
		aid, file := recStr(c, "asset"), recStr(c, "file")
		p, _ := s.vpProject(recStr(c, "project"))
		if aid != "" && p != nil && strings.Contains(recStr(p, "board"), `"`+aid+`"`) {
			out["keptForBoard"] = true
		} else {
			if file != "" {
				if err := s.Google.Trash(r.Context(), file); err != nil {
					s.googleErr(w, err)
					return
				}
				out["trashed"] = true
			}
			if aid != "" {
				if err := s.Coll.Delete(r.Context(), "passets", aid); err != nil {
					s.collErr(w, err)
					return
				}
			}
		}
	}
	rec, err := s.patchRec(r.Context(), "clips", str(c["_id"]), coll.Rec{"hidden": true})
	if err != nil {
		s.collErr(w, err)
		return
	}
	out["shot"] = rec
	writeJSON(w, http.StatusOK, out)
}

// ---------- voices ----------

func (s *server) vpVoices(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"eleven": s.Eleven.Enabled(), "gemini": s.Gemini.Enabled(), "geminiNote": freeTierNote}
	var g []map[string]string
	for _, x := range gemini.Voices {
		g = append(g, map[string]string{"name": x[0], "style": x[1]})
	}
	out["geminiVoices"] = g
	if s.Eleven.Enabled() {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		vs, err := s.Eleven.Voices(ctx)
		if err != nil {
			out["elevenError"] = err.Error()
		}
		out["elevenVoices"] = vs
	}
	writeJSON(w, http.StatusOK, out)
}

// vpClone makes an ElevenLabs voice from a Voice asset (a recording of
// someone speaking) and keeps its id on the asset.
func (s *server) vpClone(w http.ResponseWriter, r *http.Request) {
	if !s.Eleven.Enabled() {
		writeErr(w, http.StatusBadRequest, eleven.ErrNoKey.Error())
		return
	}
	a, ok := s.vpAsset(r.PathValue("aid"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That asset no longer exists.")
		return
	}
	if !strings.HasPrefix(recStr(a, "mime"), "audio/") {
		writeErr(w, http.StatusBadRequest, "Clone a voice from a recording (MP3 or WAV) of the person speaking.")
		return
	}
	var in struct {
		Consent bool `json:"consent"`
	}
	_ = readJSON(w, r, &in, 4096)
	if !in.Consent {
		writeErr(w, http.StatusBadRequest, "Confirm that you have the speaker's permission to clone their voice.")
		return
	}
	p, _ := s.vpProject(recStr(a, "project"))
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	data, ctype, err := s.Google.Download(ctx, recStr(a, "file"))
	if err != nil {
		s.googleErr(w, err)
		return
	}
	if m := recStr(a, "mime"); m != "" {
		ctype = m
	}
	label := clipStr(strings.TrimSpace(fmt.Sprintf("%s @%s", brandOf(recStr(p, "client")), recStr(a, "name"))), 90)
	vid, err := s.Eleven.Clone(ctx, label, "Made in Aftermorphe Studio for "+recStr(p, "name"),
		[]eleven.Sample{{Name: recStr(a, "name") + path.Ext(extFor(ctype)), Mime: ctype, Data: data}})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	out, err := s.patchRec(ctx, "passets", str(a["_id"]), coll.Rec{"voice": vid, "kind": "Voice"})
	if err != nil {
		s.collErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// vpVoiceover reads a script aloud (ElevenLabs or Gemini) and saves it as a
// Voiceover asset.
func (s *server) vpVoiceover(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	p, ok := s.vpProject(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "That project no longer exists.")
		return
	}
	var in struct {
		Provider string `json:"provider"` // eleven or gemini
		Voice    string `json:"voice"`
		Text     string `json:"text"`
		Style    string `json:"style"`
		Name     string `json:"name"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	var data []byte
	var ctype, label string
	var secs float64
	switch in.Provider {
	case "eleven":
		if !s.Eleven.Enabled() {
			writeErr(w, http.StatusBadRequest, eleven.ErrNoKey.Error())
			return
		}
		b, err := s.Eleven.Speak(ctx, strings.TrimSpace(in.Voice), in.Text, "")
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		data, ctype, label = b, "audio/mpeg", "ElevenLabs"
		secs = float64(len(b)) * 8 / 128000 // 128 kbps MP3
	case "gemini", "":
		if !s.Gemini.Enabled() {
			writeErr(w, http.StatusBadRequest, gemini.ErrNoKey.Error())
			return
		}
		sp, err := s.Gemini.Speak(ctx, in.Text, in.Voice, clipStr(in.Style, 200))
		if err != nil {
			var ae *gemini.APIError
			if errors.As(err, &ae) {
				assistErr(w, err)
				return
			}
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		data, ctype, label, secs = sp.WAV, "audio/wav", "Gemini", sp.Seconds
	default:
		writeErr(w, http.StatusBadRequest, "Choose ElevenLabs or Gemini.")
		return
	}
	folder, err := s.vpFolder(ctx, p, vpFolderFor("Voiceover"))
	if err != nil {
		s.googleErr(w, err)
		return
	}
	assets := s.vpAssets(str(p["_id"]))
	base := strings.TrimPrefix(strings.TrimSpace(in.Name), "@")
	if !muse.ValidName(base) {
		base = "voiceover"
	}
	name := uniqueName(assets, base, "")
	fname := clipStr(fmt.Sprintf("%s – @%s (%s) %s%s", recStr(p, "name"), name, label, time.Now().In(ist).Format("2006-01-02 1504"), path.Ext(extFor(ctype))), 200)
	f, err := s.Google.UploadTo(ctx, folder, fname, ctype, strings.NewReader(string(data)))
	if err != nil {
		s.googleErr(w, err)
		return
	}
	s.assets.add(f.ID)
	out, err := s.Coll.Create(ctx, "passets", coll.Rec{"name": name, "project": str(p["_id"]), "kind": "Voiceover", "file": f.ID, "mime": ctype,
		"seconds": float64(int(secs*10+.5)) / 10, "note": clipStr(strings.TrimSpace(in.Text), 2000), "source": label + " · " + clipStr(in.Voice, 30), "created": today()})
	if err != nil {
		s.collErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}
