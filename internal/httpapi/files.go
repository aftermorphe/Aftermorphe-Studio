package httpapi

// Studio files as folders: browse the "Aftermorphe Studio" Drive folder
// tree, make folders, upload into the folder you're in, and tidy loose
// files at the top into their brand's folders:
//
//	Aftermorphe Studio/
//	  Aftermorphe/            Aftermorphe's own work
//	  Clients/<client>/       a client's folder (or the client's own Drive folder)
//	  Prospects/<name>/       before someone becomes a client
//	    01 Brand assets, 02 Images, 03 Videos, 04 Audio, 05 Decks & docs, 06 Audits, 07 Exports
//
// Folders are made the first time something needs them.

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

type crumb struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// studioPath returns the folders from the Studio root down to id, or an
// error if id isn't inside the Studio folder.
func (s *server) studioPath(ctx context.Context, id string) ([]crumb, error) {
	root, err := s.Google.RootFolder(ctx)
	if err != nil {
		return nil, err
	}
	path := []crumb{}
	cur := id
	for i := 0; i < 10; i++ {
		if cur == root {
			out := []crumb{{root, google.FolderName}}
			for j := len(path) - 1; j >= 0; j-- {
				out = append(out, path[j])
			}
			return out, nil
		}
		f, err := s.Google.GetFile(ctx, cur)
		if err != nil {
			return nil, err
		}
		if f.MimeType != google.FolderMime && cur == id {
			return nil, errors.New("that isn't a folder")
		}
		path = append(path, crumb{f.ID, f.Name})
		if len(f.Parents) == 0 {
			break
		}
		cur = f.Parents[0]
	}
	return nil, errors.New("that folder isn't in the Aftermorphe Studio folder")
}

// filesBrowse: GET /api/google/browse?folder=ID
func (s *server) filesBrowse(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	ctx := r.Context()
	id := r.URL.Query().Get("folder")
	if id == "" {
		root, err := s.Google.RootFolder(ctx)
		if err != nil {
			s.googleErr(w, err)
			return
		}
		id = root
	}
	path, err := s.studioPath(ctx, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	items, err := s.Google.Children(ctx, id)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	loose := 0
	if len(path) == 1 {
		for _, f := range items {
			if f.MimeType != google.FolderMime {
				loose++
			}
		}
	}
	locked := map[string]string{}
	for _, f := range items {
		if f.MimeType == google.FolderMime {
			if why := folderLock(path, f.Name); why != "" {
				locked[f.ID] = why
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"folder": path[len(path)-1], "path": path, "items": items, "loose": loose, "locked": locked})
}

// folderLock says why a folder can't be renamed: Studio finds it by its
// name (the brand areas, prospects' folders and the standard subfolders),
// so a new name would make Studio start an empty one. parent is the path
// from the Studio folder down to the folder's parent.
func folderLock(parent []crumb, name string) string {
	if len(parent) == 1 && (name == areaOwn || name == areaProspects || name == areaClients) {
		return "Studio keeps each brand's work in this folder by name, so it can't be renamed."
	}
	if len(parent) == 2 && parent[1].Name == areaProspects {
		return "Studio finds a prospect's folder by their name; rename the prospect instead."
	}
	std := []string{vpArea}
	for _, f := range ProjectFolders {
		std = append(std, f.Name)
	}
	for _, f := range vpFolders {
		std = append(std, f.Name)
	}
	for _, n := range std {
		if name == n {
			return "Studio saves into this folder by name, so it can't be renamed."
		}
	}
	return ""
}

// filesRename: POST /api/google/folders/{id}/rename {name}
func (s *server) filesRename(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	var in struct{ Name string }
	if err := readJSON(w, r, &in, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	name := safeFolder(in.Name)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "Give the folder a name.")
		return
	}
	path, err := s.studioPath(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	if len(path) < 2 {
		writeErr(w, http.StatusBadRequest, "The Studio folder itself can't be renamed.")
		return
	}
	cur := path[len(path)-1]
	if why := folderLock(path[:len(path)-1], cur.Name); why != "" {
		writeErr(w, http.StatusConflict, why)
		return
	}
	if folderLock(path[:len(path)-1], name) != "" {
		writeErr(w, http.StatusConflict, "That name is one Studio uses for its own folders; choose another.")
		return
	}
	f, err := s.Google.Rename(r.Context(), cur.ID, name)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// filesNewFolder: POST /api/google/folders {parent, name}
func (s *server) filesNewFolder(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	var in struct{ Parent, Name string }
	if err := readJSON(w, r, &in, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	name := safeFolder(in.Name)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "Give the folder a name.")
		return
	}
	if _, err := s.studioPath(r.Context(), in.Parent); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := s.Google.EnsureFolder(r.Context(), in.Parent, name)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id, "name": name})
}

var auditFileRe = regexp.MustCompile(`^Audit (?:data|report) – (.+) – \d{4}-\d{2}-\d{2} \d{4}\.json$`)

// tidyTarget says which brand and folder a loose file belongs in.
func (s *server) tidyTarget(f google.File, audits []coll.Rec) (brand, key string) {
	if m := auditFileRe.FindStringSubmatch(f.Name); m != nil {
		for _, a := range audits {
			if auditName(a) == m[1] {
				return auditBrand(a), "audits"
			}
		}
		n := strings.TrimSpace(regexp.MustCompile(`\s*@\S+$`).ReplaceAllString(m[1], ""))
		if n == "" {
			n = m[1]
		}
		return n, "audits"
	}
	low := strings.ToLower(f.Name)
	switch {
	case f.MimeType == "application/vnd.google-apps.spreadsheet":
		return "", "exports"
	case strings.Contains(low, "audit") && (strings.HasSuffix(low, ".pptx") || strings.HasSuffix(low, ".pdf")):
		return "", "audits"
	case strings.HasPrefix(low, "end card"):
		return "", "brand"
	}
	return "", mediaKey(f.MimeType)
}

// filesTidy: POST /api/google/tidy moves loose files at the top of the
// Studio folder into their brand's folder.
func (s *server) filesTidy(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	ctx := r.Context()
	root, err := s.Google.RootFolder(ctx)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	items, err := s.Google.Children(ctx, root)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	audits, _ := s.Coll.List("audits")
	type moved struct {
		Name string `json:"name"`
		To   string `json:"to"`
	}
	var done []moved
	var failed []string
	for _, f := range items {
		if f.MimeType == google.FolderMime {
			continue
		}
		brand, key := s.tidyTarget(f, audits)
		folder, err := s.mediaFolder(ctx, brand, key)
		if err == nil {
			err = s.Google.Move(ctx, f.ID, root, folder)
		}
		if err != nil {
			failed = append(failed, f.Name)
			continue
		}
		area := areaOwn
		if !isOwnBrand(brand) {
			area = brand
		}
		name, _ := folderName(key)
		done = append(done, moved{f.Name, area + " / " + name})
	}
	writeJSON(w, http.StatusOK, map[string]any{"moved": done, "failed": failed})
}
