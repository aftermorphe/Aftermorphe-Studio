package httpapi

import (
	"bytes"
	"image"
	"image/jpeg"
	_ "image/png" // Drive files may be PNG
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// thumbMax is the longest side of a history thumbnail.
const thumbMax = 640

// thumbCache keeps recent thumbnails in memory so paging the history doesn't
// download the same Drive files again. Bounded to thumbCacheBytes: oldest
// entries are dropped first.
type thumbCache struct {
	mu    sync.Mutex
	order []string
	data  map[string][]byte
	bytes int
}

const thumbCacheBytes = 48 << 20

func (c *thumbCache) get(id string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.data[id]
	return b, ok
}

func (c *thumbCache) put(id string, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data == nil {
		c.data = map[string][]byte{}
	}
	if _, ok := c.data[id]; ok {
		return
	}
	c.data[id] = b
	c.order = append(c.order, id)
	c.bytes += len(b)
	for c.bytes > thumbCacheBytes && len(c.order) > 1 {
		c.bytes -= len(c.data[c.order[0]])
		delete(c.data, c.order[0])
		c.order = c.order[1:]
	}
}

// loggedFile reports whether a Drive file id appears in a Generations record,
// so the thumbnail route can only show images Studio made.
func (s *server) loggedFile(id string) bool {
	list, err := s.Coll.List("gens")
	if err != nil {
		return false
	}
	for _, r := range list {
		f, _ := r["files"].(string)
		for _, l := range strings.Split(f, "\n") {
			if l = strings.TrimSpace(l); l != "" && driveID(l) == id {
				return true
			}
		}
	}
	return false
}

// postMedia reports whether a file is attached to a content-plan post.
func (s *server) postMedia(id string) bool {
	list, _ := s.Coll.List("posts")
	for _, r := range list {
		for _, m := range mediaIDs(recStr(r, "media")) {
			if m == id {
				return true
			}
		}
	}
	return false
}

// imagesThumb serves a JPEG of a generated image from Drive: 640 px on the
// long side by default, or ?w= up to 2048 for the full-screen viewer.
func (s *server) imagesThumb(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" || strings.ContainsAny(id, "/?&") || !(s.assets.has(id) || s.loggedFile(id) || s.postMedia(id) || s.swipeImage(id) || s.projectFile(id)) {
		writeErr(w, http.StatusNotFound, "no such image")
		return
	}
	size := thumbMax
	if n, err := strconv.Atoi(r.URL.Query().Get("w")); err == nil && n >= 64 {
		size = min(n, 2048)
	}
	key := id + ":" + strconv.Itoa(size)
	b, ok := s.thumbs.get(key)
	if !ok {
		if s.Google == nil || !s.Google.Configured() {
			writeErr(w, http.StatusServiceUnavailable, "Google isn't connected")
			return
		}
		data, _, err := s.Google.Download(r.Context(), id)
		if err != nil {
			s.Log.Warn("thumbnail download", "id", id, "err", err)
			writeErr(w, http.StatusBadGateway, "couldn't read the image from Drive")
			return
		}
		b = shrinkJPEG(data, size)
		s.thumbs.put(key, b)
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=604800")
	_, _ = w.Write(b)
}

// shrinkJPEG scales an image down so its longest side is at most max, by
// averaging boxes of source pixels. Anything it can't decode is returned as is.
func shrinkJPEG(data []byte, max int) []byte {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= max && h <= max {
		return data
	}
	nw, nh := max, h*max/w
	if h > w {
		nw, nh = w*max/h, max
	}
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := b.Min.Y+y*h/nh, b.Min.Y+(y+1)*h/nh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < nw; x++ {
			x0, x1 := b.Min.X+x*w/nw, b.Min.X+(x+1)*w/nw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var rs, gs, bs, n uint64
			for yy := y0; yy < y1; yy += 2 { // every other pixel is plenty for a thumbnail
				for xx := x0; xx < x1; xx += 2 {
					r, g, bb, _ := src.At(xx, yy).RGBA()
					rs, gs, bs, n = rs+uint64(r), gs+uint64(g), bs+uint64(bb), n+1
				}
			}
			i := dst.PixOffset(x, y)
			// RGBA() channels are 0–65535, so an average >>8 always fits in a byte.
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = uint8(min(rs/n>>8, 255)), uint8(min(gs/n>>8, 255)), uint8(min(bs/n>>8, 255)), 255 // #nosec G115 -- clamped to 255 above
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 82}); err != nil {
		return data
	}
	return out.Bytes()
}
