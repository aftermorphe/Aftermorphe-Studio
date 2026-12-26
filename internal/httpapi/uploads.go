package httpapi

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/render"
)

// Large uploads go to Drive in 8 MB pieces through Studio, so no request is
// over Cloud Run's 32 MB limit and a dropped piece can be sent again:
//
//	POST /api/uploads         {target, name, mime, size, …} → {ticket, chunk}
//	PUT  /api/uploads/chunk   ?offset=N, header X-Upload-Ticket, body = the piece
//	                          → {next} or, after the last piece, {done, file | asset}
//	POST /api/uploads/status  header X-Upload-Ticket → {next}
//
// The ticket is the Drive session sealed with the server's key, with where
// the file goes and what to do once it's in, so pieces can reach any Studio
// instance and the browser never sees or changes the session.

// MaxBigUpload is the largest file Studio takes.
const MaxBigUpload = 2 << 30

const ticketLife = 24 * time.Hour

type uploadTicket struct {
	Session  string `json:"s"`
	Size     int64  `json:"z"`
	Target   string `json:"t"` // files | client | vp
	Name     string `json:"n"`
	Mime     string `json:"m"`
	Project  string `json:"p,omitempty"` // vp
	Kind     string `json:"k,omitempty"` // vp
	Numbered bool   `json:"u,omitempty"` // vp: named @Image1, @Video1…
	AsName   string `json:"a,omitempty"` // vp: the @name typed for it
	Note     string `json:"o,omitempty"` // vp
	Exp      int64  `json:"e"`
}

func (s *server) ticketAEAD() (cipher.AEAD, error) {
	m := hmac.New(sha256.New, s.Sessions.Secret)
	m.Write([]byte("studio upload tickets v1"))
	b, err := aes.NewCipher(m.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func (s *server) sealTicket(t uploadTicket) (string, error) {
	g, err := s.ticketAEAD()
	if err != nil {
		return "", err
	}
	plain, _ := json.Marshal(t)
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(g.Seal(nonce, nonce, plain, nil)), nil
}

var errTicket = errors.New("this upload has expired or isn't valid; start it again")

func (s *server) openTicket(raw string) (uploadTicket, error) {
	var t uploadTicket
	g, err := s.ticketAEAD()
	if err != nil {
		return t, err
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(b) < g.NonceSize() {
		return t, errTicket
	}
	plain, err := g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], nil)
	if err != nil || json.Unmarshal(plain, &t) != nil || time.Now().Unix() > t.Exp {
		return uploadTicket{}, errTicket
	}
	return t, nil
}

// uploadStart works out where the file goes (with the same checks as the
// one-request uploads), opens a Drive upload session and returns its ticket.
func (s *server) uploadStart(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	var in struct {
		Target   string `json:"target"`
		Folder   string `json:"folder"`  // files: the folder being browsed
		Client   string `json:"client"`  // client: the client's id
		Key      string `json:"key"`     // client: 02 Images, 03 Videos… ("" by type)
		Project  string `json:"project"` // vp: the project's id
		Kind     string `json:"kind"`    // vp
		Numbered bool   `json:"numbered"`
		AsName   string `json:"asName"`
		Note     string `json:"note"`
		Name     string `json:"name"`
		Mime     string `json:"mime"`
		Size     int64  `json:"size"`
	}
	if err := readJSON(w, r, &in, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	name := clipStr(strings.TrimSpace(path.Base(strings.ReplaceAll(in.Name, `\`, "/"))), 200)
	if name == "" || name == "." || name == "/" {
		name = "Untitled"
	}
	if in.Size <= 0 {
		writeErr(w, http.StatusBadRequest, name+" is empty.")
		return
	}
	if in.Size > MaxBigUpload {
		writeErr(w, http.StatusRequestEntityTooLarge, name+" is over 2 GB.")
		return
	}
	ctype := strings.ToLower(strings.TrimSpace(strings.SplitN(in.Mime, ";", 2)[0]))
	if ctype == "" || ctype == "application/octet-stream" {
		ctype = strings.SplitN(mime.TypeByExtension(strings.ToLower(path.Ext(name))), ";", 2)[0]
	}
	t := uploadTicket{Size: in.Size, Target: in.Target, Name: name, Mime: ctype, Exp: time.Now().Add(ticketLife).Unix()}
	ctx := r.Context()
	var folder string
	var err error
	switch in.Target {
	case "files":
		if in.Folder != "" {
			crumbs, err := s.studioPath(ctx, in.Folder)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			if len(crumbs) > 1 {
				folder = in.Folder
			}
		}
		if folder == "" { // from the top level: Aftermorphe's folder for the file's type
			folder, err = s.mediaFolder(ctx, "", mediaKey(ctype))
		}
	case "client":
		rec, ok := s.findClient(in.Client)
		if !ok {
			writeErr(w, http.StatusNotFound, "No such client.")
			return
		}
		key := in.Key
		if key != "" {
			if _, ok := folderName(key); !ok {
				writeErr(w, http.StatusBadRequest, "No such folder.")
				return
			}
		} else {
			key = mediaKey(ctype)
		}
		folder, err = s.mediaFolder(ctx, recStr(rec, "name"), key)
	case "vp":
		p, ok := s.vpProject(in.Project)
		if !ok {
			writeErr(w, http.StatusNotFound, "That project no longer exists.")
			return
		}
		kind := in.Kind
		if kind == "" || kind == "Auto" {
			kind = kindFor(ctype)
		}
		if !validKind(kind) || kind == "Clip" || kind == "Render" {
			writeErr(w, http.StatusBadRequest, "Choose what the file is: a character, product, place, style, video, voice, music…")
			return
		}
		if !kindFits(kind, ctype) {
			writeErr(w, http.StatusBadRequest, name+" isn't "+kindForArticle(kind)+", so it can't be a "+strings.ToLower(kind)+".")
			return
		}
		t.Project, t.Kind, t.Numbered, t.AsName, t.Note = str(p["_id"]), kind, in.Numbered, clipStr(in.AsName, 60), clipStr(in.Note, 2000)
		folder, err = s.vpFolder(ctx, p, vpFolderFor(kind))
	default:
		writeErr(w, http.StatusBadRequest, "Say where the file goes.")
		return
	}
	if err != nil {
		s.googleErr(w, err)
		return
	}
	if t.Session, err = s.Google.StartUpload(ctx, folder, name, ctype, in.Size); err != nil {
		s.googleErr(w, err)
		return
	}
	tok, err := s.sealTicket(t)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Couldn't start the upload.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ticket": tok, "chunk": google.ChunkSize})
}

// uploadChunk passes one piece on to Drive. After the last one it records
// the file as the one-request uploads do.
func (s *server) uploadChunk(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	t, err := s.openTicket(r.Header.Get("X-Upload-Ticket"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	off, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || off < 0 || off >= t.Size {
		writeErr(w, http.StatusBadRequest, "That piece doesn't fit the file.")
		return
	}
	// A piece takes a while on a slow connection; the server's usual limit is 30 seconds.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(5 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(6 * time.Minute))
	want := min(int64(google.ChunkSize), t.Size-off)
	buf, err := io.ReadAll(http.MaxBytesReader(w, r.Body, want+1))
	if err != nil || int64(len(buf)) != want {
		// Every piece is exactly ChunkSize, except the last, which is what's left.
		writeErr(w, http.StatusBadRequest, "That piece didn't arrive whole; it will be sent again.")
		return
	}
	next, f, err := s.Google.UploadChunk(r.Context(), t.Session, off, t.Size, bytes.NewReader(buf), want)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	if f == nil {
		writeJSON(w, http.StatusOK, map[string]any{"next": next})
		return
	}
	s.uploadDone(w, r.Context(), t, *f)
}

// uploadStatus says where to carry on from after a piece failed.
func (s *server) uploadStatus(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	t, err := s.openTicket(r.Header.Get("X-Upload-Ticket"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	next, f, err := s.Google.UploadStatus(r.Context(), t.Session, t.Size)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	if f != nil { // it finished, but the answer didn't reach the browser
		s.uploadDone(w, r.Context(), t, *f)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"next": next})
}

func (s *server) uploadDone(w http.ResponseWriter, ctx context.Context, t uploadTicket, f google.File) {
	if t.Target != "vp" {
		s.assets.add(f.ID)
		writeJSON(w, http.StatusCreated, map[string]any{"done": true, "file": f})
		return
	}
	p, ok := s.vpProject(t.Project)
	if !ok {
		_ = s.Google.Trash(ctx, f.ID)
		writeErr(w, http.StatusNotFound, "That project was deleted while the file was uploading.")
		return
	}
	// The same file can finish twice (status asked after a lost answer):
	// don't add it to the project again.
	assets := s.vpAssets(t.Project)
	for _, a := range assets {
		if str(a["file"]) == f.ID {
			writeJSON(w, http.StatusCreated, map[string]any{"done": true, "asset": a})
			return
		}
	}
	var secs float64
	if render.Available() && (strings.HasPrefix(t.Mime, "video/") || strings.HasPrefix(t.Mime, "audio/")) {
		// Muse prices input video by the second. ffprobe reads only what it needs from Drive.
		if u, h, err := s.Google.MediaSource(ctx, f.ID); err == nil {
			pctx, cancel := context.WithTimeout(ctx, 45*time.Second)
			if pr, err := render.ProbeURL(pctx, u, h); err == nil {
				secs = pr.Seconds
			}
			cancel()
		}
	}
	fields := map[string]string{"name": t.AsName, "note": t.Note}
	if t.Numbered {
		fields["numbered"] = "1"
	}
	saved, err := s.vpAddAsset(ctx, p, assets, f, t.Kind, t.Mime, t.Name, fields, true, secs)
	if err != nil {
		s.collErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"done": true, "asset": saved})
}
