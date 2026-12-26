package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/audit"
	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/meta"
)

// Instagram publishing. A content-plan post (the "posts" collection) with
// platform Instagram, a caption, media from Drive and a date and time is
// published by Studio: right away with Publish now (Studio, or Claude after
// the user says yes), or when it's due if its status is Scheduled. Meta
// fetches the media from short-lived signed links to this server, because
// Drive files aren't public.

// ---- signed media links ----

const mediaTTL = 2 * time.Hour

func (s *server) mediaSig(id string, exp int64) string {
	m := hmac.New(sha256.New, s.Sessions.Secret)
	fmt.Fprintf(m, "media|%s|%d", id, exp)
	return hex.EncodeToString(m.Sum(nil))[:32]
}

func (s *server) mediaLink(id string, video bool) string {
	name := "media.jpg"
	if video {
		name = "media.mp4"
	}
	return s.mediaLinkNamed(id, name)
}

// coverName is the file name of a reel cover's link: it's served as a JPEG
// of at most 8 MB, Instagram's limit for covers.
const coverName = "cover.jpg"

func (s *server) mediaLinkNamed(id, name string) string {
	exp := time.Now().Add(mediaTTL).Unix()
	return strings.TrimRight(s.PublicURL, "/") + "/m/" + strconv.FormatInt(exp, 10) + "/" + url.PathEscape(id) + "/" + s.mediaSig(id, exp) + "/" + name
}

// publicMedia serves a Drive file to Meta through a signed, expiring link.
// Images are sent as JPEG (the only image format Instagram takes).
func (s *server) publicMedia(w http.ResponseWriter, r *http.Request) {
	id, sig := r.PathValue("id"), r.PathValue("sig")
	exp, err := strconv.ParseInt(r.PathValue("exp"), 10, 64)
	if err != nil || time.Now().Unix() > exp || !hmac.Equal([]byte(sig), []byte(s.mediaSig(id, exp))) {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	if strings.HasSuffix(r.PathValue("name"), ".mp4") {
		body, ctype, size, err := s.Google.Open(r.Context(), id)
		if err != nil {
			s.Log.Warn("public media", "id", id, "err", err)
			http.Error(w, "unavailable", http.StatusBadGateway)
			return
		}
		defer body.Close()
		w.Header().Set("Content-Type", ctype)
		if size > 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		}
		_, _ = io.Copy(w, body)
		return
	}
	data, ctype, err := s.Google.Download(r.Context(), id)
	if err != nil {
		s.Log.Warn("public media", "id", id, "err", err)
		http.Error(w, "unavailable", http.StatusBadGateway)
		return
	}
	if !strings.Contains(ctype, "jpeg") {
		if data, err = toJPEG(data); err != nil {
			http.Error(w, "not an image Instagram can use", http.StatusUnsupportedMediaType)
			return
		}
	}
	if r.PathValue("name") == coverName && len(data) > maxCover {
		data = shrinkJPEG(data, 1920) // a cover is shown at 1080×1920 at most
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data) // #nosec G705 -- JPEG bytes served as image/jpeg with nosniff
}

func toJPEG(data []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---- posts ----

var mediaLine = regexp.MustCompile(`[A-Za-z0-9_-]{20,}`)

// mediaIDs reads a post's media field: one Drive link or file id per line.
func mediaIDs(field string) []string {
	var out []string
	for _, l := range strings.Split(field, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if m := mediaLine.FindString(driveID(l)); m != "" {
			out = append(out, m)
		}
	}
	return out
}

func (s *server) postItems(ctx context.Context, rec coll.Rec) ([]meta.MediaItem, error) {
	ids := mediaIDs(recStr(rec, "media"))
	if len(ids) == 0 {
		return nil, errors.New("add images or a video to the post first")
	}
	ids = s.withEndCard(ctx, rec, ids)
	if strings.TrimSpace(s.PublicURL) == "" || strings.Contains(s.PublicURL, "localhost") {
		return nil, errors.New("PUBLIC_URL must be Studio's public address, so Instagram can fetch the media")
	}
	var items []meta.MediaItem
	for _, id := range ids {
		f, err := s.Google.GetFile(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("couldn't open a media file in Drive: %w", err)
		}
		switch {
		case strings.HasPrefix(f.MimeType, "video/"):
			items = append(items, meta.MediaItem{URL: s.mediaLink(id, true), Video: true})
		case strings.HasPrefix(f.MimeType, "image/"):
			if f.MimeType == "image/webp" || f.MimeType == "image/heic" {
				return nil, fmt.Errorf("%s is %s; Instagram needs JPEG or PNG", f.Name, f.MimeType)
			}
			items = append(items, meta.MediaItem{URL: s.mediaLink(id, false)})
		default:
			return nil, fmt.Errorf("%s isn't an image or a video", f.Name)
		}
	}
	return items, nil
}

// maxCover is Instagram's size limit for a reel cover.
const maxCover = 8 << 20

// postCover sets a reel's cover from the post: an image from Drive (cover),
// or a frame of the video (coverAt, seconds in). Other kinds of post have none.
func (s *server) postCover(ctx context.Context, rec coll.Rec, p *meta.Post) error {
	if p.Kind() != "reel" {
		return nil
	}
	if ids := mediaIDs(recStr(rec, "cover")); len(ids) > 0 {
		f, err := s.Google.GetFile(ctx, ids[0])
		if err != nil {
			return fmt.Errorf("couldn't open the cover image in Drive: %w", err)
		}
		switch f.MimeType {
		case "image/jpeg", "image/png", "image/gif":
		default:
			return fmt.Errorf("the cover %s is %s; use a JPEG or PNG image", f.Name, f.MimeType)
		}
		p.CoverURL = s.mediaLinkNamed(ids[0], coverName)
		return nil
	}
	if at, _ := rec["coverAt"].(float64); at > 0 && at < 3600 {
		p.ThumbOffset = int(at * 1000)
	}
	return nil
}

func (s *server) publishAccount(rec coll.Rec) string {
	if a := recStr(rec, "account"); a != "" {
		return a
	}
	return s.Keys.Get("meta", "account")
}

func (s *server) findPost(id string) (coll.Rec, bool) {
	list, _ := s.Coll.List("posts")
	for _, r := range list {
		if recStr(r, "_id") == id {
			return r, true
		}
	}
	return nil, false
}

// savePost changes some fields of a post (Notion updates take the whole record).
func (s *server) savePost(ctx context.Context, rec, change coll.Rec) (coll.Rec, error) {
	next := coll.Rec{}
	for k, v := range rec {
		if !strings.HasPrefix(k, "_") {
			next[k] = v
		}
	}
	for k, v := range change {
		next[k] = v
	}
	return s.Coll.Update(ctx, "posts", recStr(rec, "_id"), next)
}

// ClaimWait is how long publishPost waits before checking it still holds the claim.
var ClaimWait = 1500 * time.Millisecond

// publishPost publishes a post now. Several Studio instances may try the
// same scheduled post, so it claims the post in Notion first and checks
// the claim held before sending anything to Instagram.
func (s *server) publishPost(ctx context.Context, id string) (coll.Rec, error) {
	if _, busy := s.publishing.LoadOrStore(id, true); busy {
		return nil, errors.New("this post is already being published")
	}
	defer s.publishing.Delete(id)
	if !s.Meta.Configured() {
		return nil, errors.New("Meta isn't connected: paste the system user token in Integrations → Meta")
	}
	_ = s.Coll.Fresh(ctx, "posts", 0)
	rec, ok := s.findPost(id)
	if !ok {
		return nil, errors.New("no such post")
	}
	switch recStr(rec, "status") {
	case "Posted":
		return rec, errors.New("this post is already on Instagram")
	case "Publishing":
		if t, err := time.Parse(time.RFC3339, recStr(rec, "_edited")); err == nil && time.Since(t) < 10*time.Minute {
			return rec, errors.New("this post is already being published")
		}
	}
	account := s.publishAccount(rec)
	if account == "" {
		return rec, errors.New("choose the Instagram account to post to (Integrations → Meta, or the post's Instagram account)")
	}
	post := meta.Post{Caption: recStr(rec, "notes"), Story: recStr(rec, "format") == "Story"}
	post.AI, _ = rec["ai"].(bool)
	items, err := s.postItems(ctx, rec)
	if err == nil {
		post.Items = items
		if err = post.Check(); err == nil {
			err = s.postCover(ctx, rec, &post)
		}
	}
	if err != nil {
		return rec, err // nothing claimed yet: the post stays as it was
	}

	b := make([]byte, 8)
	rand.Read(b)
	claim := "claim:" + hex.EncodeToString(b)
	if rec, err = s.savePost(ctx, rec, coll.Rec{"status": "Publishing", "error": claim}); err != nil {
		return nil, err
	}
	time.Sleep(ClaimWait)
	_ = s.Coll.Fresh(ctx, "posts", 0)
	if cur, ok := s.findPost(id); ok && recStr(cur, "error") != claim {
		return cur, errors.New("another Studio instance is publishing this post")
	}

	res, err := s.Meta.Publish(ctx, account, post)
	if err != nil {
		s.Log.Warn("instagram publish failed", "post", id, "err", err)
		rec, _ = s.savePost(context.WithoutCancel(ctx), rec, coll.Rec{"status": "Failed", "error": clipStr(err.Error(), 490)})
		return rec, err
	}
	change := coll.Rec{"status": "Posted", "igId": res.ID, "error": "", "platform": "Instagram"}
	if res.Permalink != "" {
		change["link"] = res.Permalink
	}
	if recStr(rec, "date") == "" {
		now := time.Now().In(ist)
		change["date"], change["time"] = now.Format("2006-01-02"), now.Format("15:04")
	}
	s.Log.Info("instagram post published", "post", id, "media", res.ID)
	s.igCache.clear()
	return s.savePost(context.WithoutCancel(ctx), rec, change)
}

var hhmm = regexp.MustCompile(`^([01]?\d|2[0-3])[:.]([0-5]\d)$`)

// DefaultPostTime is used for a scheduled post with a date and no time.
const DefaultPostTime = "10:00"

// dueAt is when a scheduled post should go out (India time).
func dueAt(rec coll.Rec) (time.Time, bool) {
	d := recStr(rec, "date")
	if len(d) < 10 {
		return time.Time{}, false
	}
	t := recStr(rec, "time")
	if t == "" {
		t = DefaultPostTime
	}
	m := hhmm.FindStringSubmatch(t)
	if m == nil {
		return time.Time{}, false
	}
	h := m[1]
	if len(h) == 1 {
		h = "0" + h
	}
	at, err := time.ParseInLocation("2006-01-02 15:04", d[:10]+" "+h+":"+m[2], ist)
	return at, err == nil
}

func isInstagram(rec coll.Rec) bool {
	p := recStr(rec, "platform")
	return p == "Instagram" || p == ""
}

// duePosts are scheduled Instagram posts with media whose time has come.
func (s *server) duePosts(now time.Time) []coll.Rec {
	list, _ := s.Coll.List("posts")
	var out []coll.Rec
	for _, r := range list {
		if recStr(r, "status") != "Scheduled" || !isInstagram(r) || len(mediaIDs(recStr(r, "media"))) == 0 {
			continue
		}
		if at, ok := dueAt(r); ok && !at.After(now) && now.Sub(at) < 48*time.Hour {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { a, _ := dueAt(out[i]); b, _ := dueAt(out[j]); return a.Before(b) })
	return out
}

// publishDue publishes every post that's due, one at a time.
func (s *server) publishDue(ctx context.Context) (done []string, failed []string) {
	if !s.Meta.Configured() {
		return nil, nil
	}
	if !s.dueMu.TryLock() {
		return nil, nil
	}
	defer s.dueMu.Unlock()
	_ = s.Coll.Fresh(ctx, "posts", 30*time.Second)
	for _, r := range s.duePosts(time.Now()) {
		title := recStr(r, "title")
		if _, err := s.publishPost(ctx, recStr(r, "_id")); err != nil {
			failed = append(failed, title+": "+err.Error())
		} else {
			done = append(done, title)
		}
	}
	return done, failed
}

// schedulerLoop checks for due posts every minute while this instance runs.
// Cloud Run may stop idle instances, so a Cloud Scheduler job calling the
// cron link (shown on the Instagram page) makes sure nothing is missed.
func (s *server) schedulerLoop(every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for range t.C {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		s.publishDue(ctx)
		s.checkPendingShots(ctx)
		cancel()
	}
}

func (s *server) cronKey() string {
	m := hmac.New(sha256.New, s.Sessions.Secret)
	m.Write([]byte("cron|publish"))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

func (s *server) cronPublish(w http.ResponseWriter, r *http.Request) {
	if !hmac.Equal([]byte(r.PathValue("key")), []byte(s.cronKey())) {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
	defer cancel()
	done, failed := s.publishDue(ctx)
	shots := s.checkPendingShots(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"published": done, "failed": failed, "shotsFinished": shots})
}

func (s *server) postPublish(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
	defer cancel()
	rec, err := s.publishPost(ctx, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "post": rec})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"post": rec})
}

// ---- account overview ----

type igCacheT struct {
	mu  sync.Mutex
	at  time.Time
	key string
	val map[string]any
}

func (c *igCacheT) clear() { c.mu.Lock(); c.at = time.Time{}; c.mu.Unlock() }

type igPost struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Caption   string    `json:"caption"`
	Permalink string    `json:"permalink"`
	Thumb     string    `json:"thumb,omitempty"`
	Time      time.Time `json:"time"`
	Likes     float64   `json:"likes"`
	Comments  float64   `json:"comments"`
	Reach     float64   `json:"reach"`
	Views     float64   `json:"views"`
	Saves     float64   `json:"saves"`
	Shares    float64   `json:"shares"`
}

func igPosts(d audit.Dataset, n int) []igPost {
	ps := append([]audit.Post(nil), d.Posts...)
	sort.Slice(ps, func(i, j int) bool { return ps[i].Time.After(ps[j].Time) })
	var out []igPost
	for _, p := range ps {
		if len(out) == n {
			break
		}
		out = append(out, igPost{ID: p.ID, Type: p.Type, Caption: clipStr(p.Caption, 280), Permalink: p.Permalink, Thumb: p.Thumb, Time: p.Time,
			Likes: p.Likes, Comments: p.Comments, Reach: p.Reach, Views: p.Views, Saves: p.Saves, Shares: p.Shares})
	}
	return out
}

// instagramOverview is the Instagram page's data: the account, today's
// publishing allowance and recent posts with their numbers.
func (s *server) instagramOverview(ctx context.Context, fresh bool) map[string]any {
	account := s.Keys.Get("meta", "account")
	out := map[string]any{"configured": s.Meta.Configured(), "account": account, "cronURL": strings.TrimRight(s.PublicURL, "/") + "/cron/publish/" + s.cronKey(),
		"defaultTime": DefaultPostTime, "google": s.Google.Configured()}
	if !s.Meta.Configured() || account == "" {
		return out
	}
	s.igCache.mu.Lock()
	if !fresh && s.igCache.key == account && time.Since(s.igCache.at) < 10*time.Minute {
		v := s.igCache.val
		s.igCache.mu.Unlock()
		return v
	}
	s.igCache.mu.Unlock()
	var errs []string
	if p, err := s.Meta.Profile(ctx, account); err == nil {
		out["profile"] = p
	} else {
		errs = append(errs, "profile: "+err.Error())
	}
	if l, err := s.Meta.PublishLimit(ctx, account); err == nil {
		out["limit"] = l
	} else {
		errs = append(errs, "publishing: "+err.Error())
	}
	if d, err := s.Meta.Instagram(ctx, account, time.Now().AddDate(0, 0, -60)); err == nil {
		out["recent"] = igPosts(d, 24)
	} else {
		errs = append(errs, "posts: "+err.Error())
	}
	if len(errs) > 0 {
		out["errors"] = errs
	}
	s.igCache.mu.Lock()
	s.igCache.at, s.igCache.key, s.igCache.val = time.Now(), account, out
	s.igCache.mu.Unlock()
	return out
}

func (s *server) instagramGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.instagramOverview(r.Context(), r.URL.Query().Get("fresh") == "1"))
}

// mediaFile is an image or video a post can use.
type mediaFile struct {
	google.File
	Folder string `json:"folder"` // images, videos or brand
}

// brandMedia lists the images and videos in a brand's project folders, newest first.
func (s *server) brandMedia(ctx context.Context, client string) ([]mediaFile, string, error) {
	root, area, err := s.projectRoot(ctx, client, false)
	if err != nil || root == "" {
		return []mediaFile{}, area, err
	}
	var ids []string
	keyOf := map[string]string{}
	for _, k := range []string{"images", "videos", "brand"} {
		name, _ := folderName(k)
		id, err := s.Google.FindFolder(ctx, root, name)
		if err != nil {
			return nil, area, err
		}
		if id != "" {
			ids = append(ids, id)
			keyOf[id] = k
		}
	}
	files, err := s.Google.FilesIn(ctx, ids)
	if err != nil {
		return nil, area, err
	}
	list := []mediaFile{}
	for _, f := range files {
		if !strings.HasPrefix(f.MimeType, "image/") && !strings.HasPrefix(f.MimeType, "video/") {
			continue
		}
		s.assets.add(f.ID)
		m := mediaFile{File: f}
		for _, p := range f.Parents {
			if keyOf[p] != "" {
				m.Folder = keyOf[p]
			}
		}
		list = append(list, m)
	}
	return list, area, nil
}

// mediaLibrary lists a brand's images, videos and brand assets for the post composer.
func (s *server) mediaLibrary(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	list, area, err := s.brandMedia(r.Context(), r.URL.Query().Get("client"))
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"area": area, "files": list})
}

// mediaBrowse lets the post editor pick media from anywhere in the
// "Aftermorphe Studio" Drive folder, not only the brand's own folders: the
// subfolders and the images and videos of one folder.
// GET /api/media/browse?folder=<id> (default: the Studio folder itself).
func (s *server) mediaBrowse(w http.ResponseWriter, r *http.Request) {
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
	path, err := s.studioPath(ctx, id) // refuses anything outside the Studio folder
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	items, err := s.Google.Children(ctx, id)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	folders, files := []google.File{}, []google.File{}
	for _, f := range items {
		switch {
		case f.MimeType == google.FolderMime:
			folders = append(folders, f)
		case strings.HasPrefix(f.MimeType, "image/") || strings.HasPrefix(f.MimeType, "video/"):
			s.assets.add(f.ID) // thumbnails allowed
			files = append(files, f)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "folders": folders, "files": files})
}

// postSummary describes a post for Claude.
func postSummary(rec coll.Rec) map[string]any {
	at, _ := dueAt(rec)
	out := map[string]any{"id": recStr(rec, "_id"), "title": recStr(rec, "title"), "status": recStr(rec, "status"), "format": recStr(rec, "format"),
		"caption": recStr(rec, "notes"), "media": mediaIDs(recStr(rec, "media")), "link": recStr(rec, "link"), "error": recStr(rec, "error")}
	if !at.IsZero() {
		out["publish_at"] = at.Format("2006-01-02 15:04") + " IST"
	}
	return out
}

// ---- Claude connector tools ----

func (s *server) toolInstagram(ctx context.Context, a map[string]any) (any, error) {
	fresh, _ := a["fresh"].(bool)
	out := s.instagramOverview(ctx, fresh)
	list, _ := s.Coll.List("posts")
	var queue []map[string]any
	for _, r := range list {
		switch recStr(r, "status") {
		case "Scheduled", "Ready", "Publishing", "Failed":
			if isInstagram(r) {
				queue = append(queue, postSummary(r))
			}
		}
	}
	sort.Slice(queue, func(i, j int) bool { return str(queue[i]["publish_at"]) < str(queue[j]["publish_at"]) })
	res := map[string]any{}
	for k, v := range out {
		if k != "cronURL" {
			res[k] = v
		}
	}
	res["queue"] = queue
	if f, ok, err := s.endCard(ctx, ""); err == nil {
		ec := endCardJSON(f, ok)
		ec["note"] = "Posts with endCard true get this image as their last slide when published (not reels or stories); don't add it to media yourself."
		res["endCard"] = ec
	}
	if !s.Meta.Configured() {
		res["note"] = "Meta isn't connected: the system user token goes in Studio → Integrations → Meta."
	} else if str(out["account"]) == "" {
		res["note"] = "Choose the Instagram account to post to in Studio → Integrations → Meta."
	}
	return res, nil
}

func (s *server) toolListMedia(ctx context.Context, a map[string]any) (any, error) {
	if tok, _ := s.Google.Status(ctx); !s.Google.Configured() || tok.Refresh == "" {
		return nil, errors.New("Google isn't connected in Studio")
	}
	files, area, err := s.brandMedia(ctx, arg(a, "client"))
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	for _, f := range files {
		list = append(list, map[string]any{"id": f.ID, "name": f.Name, "type": f.MimeType, "folder": f.Folder, "link": f.Link, "modified": f.Modified})
		if len(list) == 60 {
			break
		}
	}
	return map[string]any{"area": area, "files": list}, nil
}

// mediaVideo plays a Drive video in Studio (the reel cover picker seeks
// through it). Only video is served.
func (s *server) mediaVideo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !mediaLine.MatchString(id) || len(id) > 200 {
		writeErr(w, http.StatusBadRequest, "Not a Drive file.")
		return
	}
	if !s.needGoogle(w) {
		return
	}
	res, err := s.Google.Stream(r.Context(), id, r.Header.Get("Range"))
	if err != nil {
		s.googleErr(w, err)
		return
	}
	defer res.Body.Close()
	ct := res.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "video/") {
		writeErr(w, http.StatusUnsupportedMediaType, "That file isn't a video.")
		return
	}
	h := w.Header()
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
	_, _ = io.Copy(w, res.Body)
}
