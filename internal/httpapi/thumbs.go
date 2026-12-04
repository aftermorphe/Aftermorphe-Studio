package httpapi

import (
	"bytes"
	"image"
	"image/jpeg"
	_ "image/png" // Drive files may be PNG
	"net/http"
	"strings"
	"sync"
)

// thumbMax is the longest side of a history thumbnail.
const thumbMax = 640

// thumbCache keeps recent thumbnails in memory so paging the history doesn't
// download the same Drive files again. Bounded: oldest entries are dropped.
type thumbCache struct {
	mu    sync.Mutex
	order []string
	data  map[string][]byte
}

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
	for len(c.order) > 300 {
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

// imagesThumb serves a small JPEG of a generated image from Drive.
func (s *server) imagesThumb(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" || strings.ContainsAny(id, "/?&") || !s.loggedFile(id) {
		writeErr(w, http.StatusNotFound, "no such image")
		return
	}
	b, ok := s.thumbs.get(id)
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
		b = shrinkJPEG(data, thumbMax)
		s.thumbs.put(id, b)
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=604800")
	w.Write(b)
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
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = uint8(rs/n>>8), uint8(gs/n>>8), uint8(bs/n>>8), 255
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 82}); err != nil {
		return data
	}
	return out.Bytes()
}
