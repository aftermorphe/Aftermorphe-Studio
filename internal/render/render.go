// Package render makes a project's final video with ffmpeg: the storyboard's
// clips (and stills) trimmed, fitted to the frame and joined in order, with
// burnt-in captions, an end card, and the clips' own sound mixed with a
// voiceover and music.
package render

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FPS is the output frame rate (Muse Video makes 24 fps clips).
const FPS = 24

// MaxSeconds is the longest video Studio renders.
const MaxSeconds = 180

//go:embed fonts/Inter-Bold.otf
var captionFont []byte

// Available reports whether ffmpeg and ffprobe are installed.
func Available() bool {
	_, a := exec.LookPath("ffmpeg")
	_, b := exec.LookPath("ffprobe")
	return a == nil && b == nil
}

// ErrNoFFmpeg means the server can't render.
var ErrNoFFmpeg = errors.New("this server has no ffmpeg, so it can't render videos")

// Size gives the output frame for an aspect ratio, at 720p.
func Size(ratio string) (w, h int) {
	switch ratio {
	case "16:9":
		return 1280, 720
	case "1:1":
		return 720, 720
	case "4:3":
		return 960, 720
	case "3:4":
		return 720, 960
	case "4:5":
		return 720, 900
	case "21:9":
		return 1680, 720
	default: // 9:16
		return 720, 1280
	}
}

// Item is one shot on the timeline.
type Item struct {
	Path    string
	Still   bool    // an image held for Seconds
	In, Out float64 // trim, for video (Out 0 = to the end)
	Seconds float64 // for a still
	Caption string
	Mute    bool // leave out the clip's own sound
}

// Track is a voiceover or music file.
type Track struct {
	Path   string
	Volume float64 // 1 = as recorded
	Start  float64 // seconds into the video (voiceover)
	Loop   bool    // repeat to fill the video (music)
}

// Plan is everything the render needs. Paths are local files.
type Plan struct {
	W, H      int
	Items     []Item
	ClipVol   float64 // volume of the clips' own sound (default 1)
	Voice     *Track
	Music     *Track
	End       *Item // end card image (Still) shown last
	Out       string
	Font      string // caption font; written to the work dir if empty
	FadeMusic bool
}

// Probe is what ffprobe found in a file.
type Probe struct {
	Seconds  float64
	HasAudio bool
	HasVideo bool
}

// ProbeFile reads a media file's duration and streams.
func ProbeFile(ctx context.Context, path string) (Probe, error) {
	// #nosec G204 -- fixed binary, no shell; the path is a temp file Studio wrote
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "stream=codec_type:format=duration", "-of", "json", path).Output()
	if err != nil {
		return Probe{}, fmt.Errorf("couldn't read %s as audio or video", filepath.Base(path))
	}
	return parseProbe(out)
}

func parseProbe(out []byte) (Probe, error) {
	var r struct {
		Streams []struct {
			Type string `json:"codec_type"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return Probe{}, err
	}
	var p Probe
	p.Seconds, _ = strconv.ParseFloat(r.Format.Duration, 64)
	for _, s := range r.Streams {
		p.HasAudio = p.HasAudio || s.Type == "audio"
		p.HasVideo = p.HasVideo || s.Type == "video"
	}
	return p, nil
}

// ProbeURL reads the length and streams of a file over HTTPS (header is
// extra request headers, such as the Drive authorisation). ffprobe only
// fetches the parts it needs, so a large video isn't downloaded whole.
func ProbeURL(ctx context.Context, u, header string) (Probe, error) {
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://127.0.0.1:") {
		return Probe{}, fmt.Errorf("render: only https sources can be probed")
	}
	// #nosec G204 -- fixed binary, no shell; the URL is Drive's API for a file Studio just saved
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "https,http,tls,tcp", "-headers", header,
		"-show_entries", "stream=codec_type:format=duration", "-of", "json", u).Output()
	if err != nil {
		return Probe{}, fmt.Errorf("couldn't read the file as audio or video")
	}
	return parseProbe(out)
}

// span is one item after probing.
type span struct {
	Item
	dur   float64
	audio bool
}

// Build returns the ffmpeg arguments for a plan and the video's length.
// probe reports each input; it's a parameter so tests can fake it.
func Build(ctx context.Context, p Plan, work string, probe func(context.Context, string) (Probe, error)) ([]string, float64, error) {
	if p.W <= 0 || p.H <= 0 || p.W%2 != 0 || p.H%2 != 0 {
		return nil, 0, errors.New("the frame size must be even")
	}
	if len(p.Items) == 0 {
		return nil, 0, errors.New("add at least one clip to the storyboard")
	}
	if p.ClipVol == 0 {
		p.ClipVol = 1
	}
	if p.ClipVol < 0 {
		p.ClipVol = 0
	}
	items := append([]Item(nil), p.Items...)
	if p.End != nil {
		e := *p.End
		e.Still = true
		if e.Seconds <= 0 {
			e.Seconds = 2.5
		}
		items = append(items, e)
	}
	var spans []span
	total := 0.0
	for i, it := range items {
		s := span{Item: it}
		if it.Still {
			if it.Seconds <= 0 || it.Seconds > 30 {
				return nil, 0, fmt.Errorf("shot %d: a still is shown for 0.5 to 30 seconds", i+1)
			}
			s.dur = math.Max(it.Seconds, .5)
		} else {
			pr, err := probe(ctx, it.Path)
			if err != nil {
				return nil, 0, fmt.Errorf("shot %d: %w", i+1, err)
			}
			if !pr.HasVideo {
				return nil, 0, fmt.Errorf("shot %d has no picture", i+1)
			}
			in, out := math.Max(0, it.In), it.Out
			if out <= 0 || out > pr.Seconds {
				out = pr.Seconds
			}
			if out-in < .2 {
				return nil, 0, fmt.Errorf("shot %d is trimmed to nothing", i+1)
			}
			s.In, s.Out, s.dur = in, out, out-in
			s.audio = pr.HasAudio && !it.Mute
		}
		total += s.dur
		spans = append(spans, s)
	}
	if total > MaxSeconds {
		return nil, 0, fmt.Errorf("the video would be %.0f seconds; Studio renders up to %d", total, MaxSeconds)
	}
	font := p.Font
	if font == "" {
		font = filepath.Join(work, "caption.otf")
		if err := os.WriteFile(font, captionFont, 0o600); err != nil {
			return nil, 0, err
		}
	}

	args := []string{"-hide_banner", "-nostdin", "-y", "-loglevel", "error", "-progress", "pipe:1", "-nostats"}
	var g []string // filter graph
	n := 0         // inputs so far
	fsize := int(math.Round(float64(p.H) * .042))
	if p.W < p.H {
		fsize = int(math.Round(float64(p.W) * .058))
	}
	concat := ""
	for i, s := range spans {
		if s.Still {
			args = append(args, "-loop", "1", "-framerate", strconv.Itoa(FPS), "-t", ff(s.dur), "-i", s.Path)
		} else {
			args = append(args, "-i", s.Path)
		}
		in := n
		n++
		v := fmt.Sprintf("[%d:v]", in)
		if !s.Still {
			v += fmt.Sprintf("trim=start=%s:end=%s,setpts=PTS-STARTPTS,", ff(s.In), ff(s.Out))
		}
		v += fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1,fps=%d,format=yuv420p", p.W, p.H, p.W, p.H, FPS)
		if c := strings.TrimSpace(s.Caption); c != "" {
			// One drawtext per line, each centred, so it works on any ffmpeg.
			lines := strings.Split(wrap(c, maxChars(p.W, fsize)), "\n")
			step := int(float64(fsize) * 1.55)
			top := int(float64(p.H)*.72) - step*len(lines)/2
			for j, ln := range lines {
				tf := filepath.Join(work, fmt.Sprintf("caption%d_%d.txt", i, j))
				if err := os.WriteFile(tf, []byte(ln), 0o600); err != nil {
					return nil, 0, err
				}
				v += fmt.Sprintf(",drawtext=fontfile=%s:textfile=%s:fontsize=%d:fontcolor=white:box=1:boxcolor=black@0.55:boxborderw=%d:x=(w-text_w)/2:y=%d",
					fpath(font), fpath(tf), fsize, fsize/3, top+j*step)
			}
		}
		g = append(g, fmt.Sprintf("%s,trim=duration=%s[v%d]", v, ff(s.dur), i))
		if s.audio {
			g = append(g, fmt.Sprintf("[%d:a]atrim=start=%s:end=%s,asetpts=PTS-STARTPTS,aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,apad=whole_dur=%s[a%d]", in, ff(s.In), ff(s.Out), ff(s.dur), i))
		} else {
			g = append(g, fmt.Sprintf("anullsrc=r=48000:cl=stereo,atrim=duration=%s,aformat=sample_fmts=fltp:channel_layouts=stereo[a%d]", ff(s.dur), i))
		}
		concat += fmt.Sprintf("[v%d][a%d]", i, i)
	}
	g = append(g, fmt.Sprintf("%sconcat=n=%d:v=1:a=1[vout][clips]", concat, len(spans)))
	mix := []string{fmt.Sprintf("[clips]volume=%s[m0]", ff(p.ClipVol))}
	labels := "[m0]"
	if p.Voice != nil {
		args = append(args, "-i", p.Voice.Path)
		d := int(math.Round(math.Max(0, p.Voice.Start) * 1000))
		mix = append(mix, fmt.Sprintf("[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,adelay=%d:all=1,volume=%s,atrim=duration=%s[m1]", n, d, ff(vol(p.Voice.Volume)), ff(total)))
		labels += "[m1]"
		n++
	}
	if p.Music != nil {
		if p.Music.Loop {
			args = append(args, "-stream_loop", "-1")
		}
		args = append(args, "-i", p.Music.Path)
		m := fmt.Sprintf("[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,volume=%s,atrim=duration=%s", n, ff(vol(p.Music.Volume)), ff(total))
		if fade := math.Min(2, total/4); fade > .2 {
			m += fmt.Sprintf(",afade=t=out:st=%s:d=%s", ff(total-fade), ff(fade))
		}
		mix = append(mix, m+"[m2]")
		labels += "[m2]"
		n++
	}
	g = append(g, mix...)
	g = append(g, fmt.Sprintf("%samix=inputs=%d:duration=first:normalize=0,alimiter=limit=0.95[aout]", labels, len(mix)))
	args = append(args, "-filter_complex", strings.Join(g, ";"), "-map", "[vout]", "-map", "[aout]",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "20", "-pix_fmt", "yuv420p", "-r", strconv.Itoa(FPS),
		"-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-movflags", "+faststart", "-threads", "2", "-t", ff(total), p.Out)
	return args, total, nil
}

// Run renders a plan. progress gets 0..1 as ffmpeg works.
func Run(ctx context.Context, p Plan, work string, progress func(float64)) error {
	if !Available() {
		return ErrNoFFmpeg
	}
	args, total, err := Build(ctx, p, work, ProbeFile)
	if err != nil {
		return err
	}
	// #nosec G204 -- fixed binary, no shell; arguments are built above from temp paths and numbers
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var stderr strings.Builder
	cmd.Stderr = &limited{w: &stderr, n: 8 << 10}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if ok && k == "out_time_us" && progress != nil && total > 0 {
			if us, err := strconv.ParseFloat(v, 64); err == nil {
				progress(math.Min(1, us/1e6/total))
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return errors.New("the render took too long and was stopped")
		}
		msg := strings.TrimSpace(stderr.String())
		if i := strings.LastIndex(msg, "\n"); i >= 0 && len(msg)-i > 20 {
			msg = msg[i+1:]
		}
		return fmt.Errorf("ffmpeg couldn't render the video: %s", clip(msg, 300))
	}
	return nil
}

type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(b []byte) (int, error) {
	if l.n > 0 {
		k := min(len(b), l.n)
		_, _ = l.w.Write(b[:k])
		l.n -= k
	}
	return len(b), nil
}

func vol(v float64) float64 {
	if v <= 0 {
		return 1
	}
	return math.Min(v, 4)
}

func ff(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }

// fpath escapes a path for a filter option (temp paths have no quotes).
func fpath(p string) string {
	r := strings.NewReplacer(`\`, `\\\\`, `:`, `\\:`, `'`, `\\\'`, `,`, `\,`, `;`, `\;`, `[`, `\[`, `]`, `\]`)
	return r.Replace(p)
}

func maxChars(w, fsize int) int {
	n := int(float64(w) * .84 / (float64(fsize) * .56))
	return max(n, 12)
}

// wrap breaks a caption into lines of at most n characters; at most 3 lines.
func wrap(s string, n int) string {
	var lines []string
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		line := ""
		for _, w := range strings.Fields(para) {
			if line != "" && utf8.RuneCountInString(line)+1+utf8.RuneCountInString(w) > n {
				lines = append(lines, line)
				line = w
				continue
			}
			if line != "" {
				line += " "
			}
			line += w
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > 3 {
		lines = lines[:3]
		lines[2] = strings.TrimRight(lines[2], ".,;: ") + "…"
	}
	return strings.Join(lines, "\n")
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Faststart rewrites an MP4 with its index at the front, without
// re-encoding, so a browser can start playing before it has the whole file.
func Faststart(ctx context.Context, in, out string) error {
	if !Available() {
		return ErrNoFFmpeg
	}
	// #nosec G204 -- fixed binary, no shell; temp paths Studio made
	if b, err := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-nostdin", "-y", "-loglevel", "error", "-i", in, "-map", "0", "-c", "copy", "-movflags", "+faststart", out).CombinedOutput(); err != nil {
		return fmt.Errorf("couldn't prepare the video for streaming: %s", clip(strings.TrimSpace(string(b)), 200))
	}
	return nil
}

// Poster grabs a JPEG still from a video, about a second in (or the first
// frame of a shorter clip), at most width pixels wide.
func Poster(ctx context.Context, in string, width int) ([]byte, error) {
	if !Available() {
		return nil, ErrNoFFmpeg
	}
	seek := "1"
	if p, err := ProbeFile(ctx, in); err == nil && p.Seconds < 2 {
		seek = "0"
	}
	// #nosec G204 -- fixed binary, no shell; temp paths Studio made
	b, err := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-nostdin", "-loglevel", "error", "-ss", seek, "-i", in,
		"-frames:v", "1", "-vf", fmt.Sprintf("scale='min(%d,iw)':-2", width), "-q:v", "4", "-f", "image2", "-c:v", "mjpeg", "pipe:1").Output()
	if err != nil || len(b) < 100 {
		return nil, errors.New("couldn't read a frame from the video")
	}
	return b, nil
}
