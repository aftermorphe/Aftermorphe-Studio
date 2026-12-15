package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

// Client projects: every piece of work Studio makes or receives is filed in
// one tidy tree inside the "Aftermorphe Studio" Drive folder:
//
//	Aftermorphe Studio/
//	  Aftermorphe/           our own brand
//	  Prospects/<name>/      work for someone who isn't onboarded yet
//	  Clients/<name>/        set up when a client is onboarded; the
//	                         prospect folder moves here
//
// and each of those holds the same numbered subfolders below.

// MediaFolder is one subfolder of a project.
type MediaFolder struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// ProjectFolders are the subfolders of every project, in order. Videos and
// audio are ready for the video, voice and music providers.
var ProjectFolders = []MediaFolder{
	{"brand", "01 Brand assets"},
	{"images", "02 Images"},
	{"videos", "03 Videos"},
	{"audio", "04 Audio"},
	{"docs", "05 Decks & docs"},
	{"audits", "06 Audits"},
	{"exports", "07 Exports"},
}

const (
	areaOwn       = "Aftermorphe"
	areaProspects = "Prospects"
	areaClients   = "Clients"
)

func folderName(key string) (string, bool) {
	for _, f := range ProjectFolders {
		if f.Key == key {
			return f.Name, true
		}
	}
	return "", false
}

// mediaKey picks the subfolder for a file type.
func mediaKey(mime string) string {
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "images"
	case strings.HasPrefix(mime, "video/"):
		return "videos"
	case strings.HasPrefix(mime, "audio/"):
		return "audio"
	default:
		return "docs"
	}
}

var (
	folderIDRe = regexp.MustCompile(`/folders/([A-Za-z0-9_-]{10,})`)
	bareIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{10,}$`)
)

// folderIDOf takes a Drive folder link (or a bare id).
func folderIDOf(s string) string {
	s = strings.TrimSpace(s)
	if m := folderIDRe.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	if bareIDRe.MatchString(s) {
		return s
	}
	return ""
}

// safeFolder makes a client name usable as a folder name.
func safeFolder(name string) string {
	name = strings.Join(strings.Fields(strings.NewReplacer("/", "-", "\\", "-").Replace(name)), " ")
	return clipStr(name, 100)
}

func isOwnBrand(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return n == "" || n == "aftermorphe" || strings.HasPrefix(n, "aftermorphe (")
}

// clientRec finds a client by name (case-insensitive).
func (s *server) clientRec(name string) (coll.Rec, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return nil, false
	}
	list, _ := s.Coll.List("clients")
	for _, r := range list {
		if n, _ := r["name"].(string); strings.ToLower(strings.TrimSpace(n)) == name {
			return r, true
		}
	}
	return nil, false
}

func recStr(r coll.Rec, k string) string { v, _ := r[k].(string); return strings.TrimSpace(v) }

// projectRoot returns the folder for a name's work: the client's own folder
// once onboarded, else a prospect folder, else Aftermorphe's. With create
// false it returns "" instead of creating anything.
func (s *server) projectRoot(ctx context.Context, client string, create bool) (id string, area string, err error) {
	root, err := s.Google.RootFolder(ctx)
	if err != nil {
		return "", "", err
	}
	get := s.Google.FindFolder
	if create {
		get = s.Google.EnsureFolder
	}
	if isOwnBrand(client) {
		id, err = get(ctx, root, areaOwn)
		return id, areaOwn, err
	}
	if r, ok := s.clientRec(client); ok {
		if fid := folderIDOf(recStr(r, "folder")); fid != "" {
			return fid, areaClients, nil
		}
	}
	p, err := get(ctx, root, areaProspects)
	if err != nil || p == "" {
		return "", areaProspects, err
	}
	id, err = get(ctx, p, safeFolder(client))
	return id, areaProspects, err
}

// mediaFolder returns (creating it if needed) the subfolder key of a name's project.
func (s *server) mediaFolder(ctx context.Context, client, key string) (string, error) {
	name, ok := folderName(key)
	if !ok {
		return "", errors.New("no such folder")
	}
	root, _, err := s.projectRoot(ctx, client, true)
	if err != nil {
		return "", err
	}
	return s.Google.EnsureFolder(ctx, root, name)
}

// saveMedia uploads a file into the right subfolder of a name's project.
func (s *server) saveMedia(ctx context.Context, client, key, name, mime string, data io.Reader) (google.File, error) {
	if key == "" {
		key = mediaKey(mime)
	}
	folder, err := s.mediaFolder(ctx, client, key)
	if err != nil {
		return google.File{}, err
	}
	f, err := s.Google.UploadTo(ctx, folder, name, mime, data)
	if err == nil {
		s.assets.add(f.ID)
	}
	return f, err
}

// setUpClient creates a client's folder tree (moving a prospect folder if
// there is one) and records the folder on the client.
func (s *server) setUpClient(ctx context.Context, rec coll.Rec) (coll.Rec, error) {
	name := recStr(rec, "name")
	if name == "" {
		return nil, errors.New("give the client a name first")
	}
	id := folderIDOf(recStr(rec, "folder"))
	if id == "" {
		root, err := s.Google.RootFolder(ctx)
		if err != nil {
			return nil, err
		}
		clients, err := s.Google.EnsureFolder(ctx, root, areaClients)
		if err != nil {
			return nil, err
		}
		folder := safeFolder(name)
		if id, err = s.Google.FindFolder(ctx, clients, folder); err != nil {
			return nil, err
		}
		if id == "" {
			prospects, err := s.Google.FindFolder(ctx, root, areaProspects)
			if err != nil {
				return nil, err
			}
			if prospects != "" {
				pid, err := s.Google.FindFolder(ctx, prospects, folder)
				if err != nil {
					return nil, err
				}
				if pid != "" {
					if err := s.Google.MoveFolder(ctx, pid, prospects, clients, folder); err != nil {
						return nil, err
					}
					id = pid
				}
			}
		}
		if id == "" {
			if id, err = s.Google.EnsureFolder(ctx, clients, folder); err != nil {
				return nil, err
			}
		}
	}
	for _, f := range ProjectFolders {
		if _, err := s.Google.EnsureFolder(ctx, id, f.Name); err != nil {
			return nil, err
		}
	}
	if recStr(rec, "folder") == google.FolderLink(id) {
		return rec, nil
	}
	next := coll.Rec{}
	for k, v := range rec {
		if !strings.HasPrefix(k, "_") {
			next[k] = v
		}
	}
	next["folder"] = google.FolderLink(id)
	return s.Coll.Update(ctx, "clients", recStr(rec, "_id"), next)
}

// afterCreate runs when a record is added. A new client is onboarded, so
// their folders are set up in the background (when Google is connected).
func (s *server) afterCreate(key string, rec coll.Rec) {
	if key != "clients" || recStr(rec, "status") == "Ended" || !s.Google.Configured() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if tok, _ := s.Google.Status(ctx); tok.Refresh == "" {
			return
		}
		if _, err := s.setUpClient(ctx, rec); err != nil {
			s.Log.Warn("setting up client folders", "client", logStr(recStr(rec, "name")), "err", logErr(err))
		}
	}()
}

// assetSet remembers Drive file ids listed in a project, so the thumbnail
// route can show them (it serves nothing else).
type assetSet struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (a *assetSet) add(id string) {
	if id == "" {
		return
	}
	a.mu.Lock()
	if a.ids == nil {
		a.ids = map[string]bool{}
	}
	if len(a.ids) > 20000 {
		a.ids = map[string]bool{}
	}
	a.ids[id] = true
	a.mu.Unlock()
}

func (a *assetSet) has(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ids[id]
}

type projFolder struct {
	MediaFolder
	ID    string        `json:"id,omitempty"`
	Link  string        `json:"link,omitempty"`
	Files []google.File `json:"files"`
}

type project struct {
	Client  coll.Rec     `json:"client"`
	Google  bool         `json:"google"`
	SetUp   bool         `json:"setUp"` // onboarded: has its own folder under Clients
	Area    string       `json:"area"`  // Clients, Prospects or Aftermorphe
	Root    string       `json:"root,omitempty"`
	Folders []projFolder `json:"folders"`
	Gens    []coll.Rec   `json:"gens"`
	Warning string       `json:"warning,omitempty"`
}

func (s *server) findClient(id string) (coll.Rec, bool) {
	list, _ := s.Coll.List("clients")
	for _, r := range list {
		if recStr(r, "_id") == id {
			return r, true
		}
	}
	return nil, false
}

func (s *server) buildProject(ctx context.Context, rec coll.Rec) project {
	name := recStr(rec, "name")
	p := project{Client: rec, Folders: []projFolder{}, Gens: []coll.Rec{}}
	if gens, err := s.Coll.List("gens"); err == nil {
		for _, g := range gens {
			if strings.EqualFold(recStr(g, "client"), name) {
				p.Gens = append(p.Gens, g)
			}
		}
		sort.Slice(p.Gens, func(i, j int) bool { return recStr(p.Gens[i], "at") > recStr(p.Gens[j], "at") })
	}
	for _, f := range ProjectFolders {
		p.Folders = append(p.Folders, projFolder{MediaFolder: f, Files: []google.File{}})
	}
	tok, _ := s.Google.Status(ctx)
	p.Google = s.Google.Configured() && tok.Refresh != ""
	if !p.Google {
		return p
	}
	root, area, err := s.projectRoot(ctx, name, false)
	p.Area, p.SetUp = area, area == areaClients
	if err != nil {
		p.Warning = "Couldn't read Drive: " + err.Error()
		return p
	}
	if root == "" {
		return p
	}
	p.Root = google.FolderLink(root)
	var ids []string
	byID := map[string]int{}
	for i, f := range ProjectFolders {
		id, err := s.Google.FindFolder(ctx, root, f.Name)
		if err != nil {
			p.Warning = "Couldn't read Drive: " + err.Error()
			return p
		}
		if id != "" {
			p.Folders[i].ID, p.Folders[i].Link = id, google.FolderLink(id)
			ids = append(ids, id)
			byID[id] = i
		}
	}
	if len(ids) == 0 {
		return p
	}
	files, err := s.Google.FilesIn(ctx, ids)
	if err != nil {
		p.Warning = "Couldn't list the files: " + err.Error()
		return p
	}
	for _, f := range files {
		for _, par := range f.Parents {
			if i, ok := byID[par]; ok {
				p.Folders[i].Files = append(p.Folders[i].Files, f)
				s.assets.add(f.ID)
				break
			}
		}
	}
	return p
}

func (s *server) projectGet(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.findClient(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "No such client.")
		return
	}
	writeJSON(w, http.StatusOK, s.buildProject(r.Context(), rec))
}

func (s *server) projectSetup(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	rec, ok := s.findClient(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "No such client.")
		return
	}
	rec, err := s.setUpClient(r.Context(), rec)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	s.Log.Info("client folders set up", "client", recStr(rec, "name"))
	writeJSON(w, http.StatusOK, s.buildProject(r.Context(), rec))
}

func (s *server) projectUpload(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	rec, ok := s.findClient(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "No such client.")
		return
	}
	key := r.URL.Query().Get("folder")
	if key != "" {
		if _, ok := folderName(key); !ok {
			writeErr(w, http.StatusBadRequest, "No such folder.")
			return
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil { // #nosec G120 -- body capped by MaxBytesReader on the line above
		writeErr(w, http.StatusRequestEntityTooLarge, "Files can be up to 25 MB each.")
		return
	}
	defer r.MultipartForm.RemoveAll()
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
		up, err := s.saveMedia(r.Context(), recStr(rec, "name"), key, clipStr(name, 200), fh.Header.Get("Content-Type"), f)
		_ = f.Close()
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
