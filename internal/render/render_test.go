package render

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildArgs(t *testing.T) {
	probe := func(_ context.Context, p string) (Probe, error) {
		return Probe{Seconds: 10, HasVideo: true, HasAudio: !strings.Contains(p, "silent")}, nil
	}
	dir := t.TempDir()
	p := Plan{W: 720, H: 1280, Items: []Item{{Path: "/x/a.mp4", In: 1, Out: 4, Caption: "Meet Maya"}, {Path: "/x/silent.mp4"}},
		Voice: &Track{Path: "/x/vo.mp3", Volume: 1.2, Start: .5}, Music: &Track{Path: "/x/m.mp3", Volume: .3, Loop: true},
		End: &Item{Path: "/x/end.png", Seconds: 2}, Out: filepath.Join(dir, "o.mp4")}
	args, total, err := Build(t.Context(), p, dir, probe)
	if err != nil {
		t.Fatal(err)
	}
	if total != 3+10+2 {
		t.Fatalf("total %v", total)
	}
	a := strings.Join(args, " ")
	for _, want := range []string{"trim=start=1.000:end=4.000", "anullsrc", "concat=n=3:v=1:a=1", "adelay=500", "-stream_loop -1", "amix=inputs=3", "drawtext=", "-loop 1"} {
		if !strings.Contains(a, want) {
			t.Errorf("missing %q in %s", want, a)
		}
	}
	if _, _, err := Build(t.Context(), Plan{W: 720, H: 1280, Out: "x"}, dir, probe); err == nil {
		t.Fatal("empty storyboard")
	}
	long := Plan{W: 720, H: 1280, Out: "x"}
	for range 20 {
		long.Items = append(long.Items, Item{Path: "/x/a.mp4"})
	}
	if _, _, err := Build(t.Context(), long, dir, probe); err == nil {
		t.Fatal("too long")
	}
	if got := wrap("one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen", 12); strings.Count(got, "\n") != 2 || !strings.HasSuffix(got, "…") {
		t.Fatalf("wrap %q", got)
	}
}

// TestRender makes a real video when ffmpeg is installed.
func TestRender(t *testing.T) {
	if !Available() {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	mk := func(name string, args ...string) string {
		p := filepath.Join(dir, name)
		if out, err := exec.Command("ffmpeg", append(append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...), p)...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		return p
	}
	a := mk("a.mp4", "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=24:d=3", "-f", "lavfi", "-i", "sine=f=440:d=3", "-shortest", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac")
	b := mk("b.mp4", "-f", "lavfi", "-i", "testsrc=s=720x1280:r=30:d=2", "-c:v", "libx264", "-pix_fmt", "yuv420p")
	end := mk("end.png", "-f", "lavfi", "-i", "color=c=red:s=600x600", "-frames:v", "1")
	vo := mk("vo.wav", "-f", "lavfi", "-i", "sine=f=220:d=2")
	out := filepath.Join(dir, "out.mp4")
	var last float64
	err := Run(t.Context(), Plan{W: 720, H: 1280, Items: []Item{{Path: a, In: .5, Caption: "Hello there, this is a caption that wraps onto a second line"}, {Path: b}},
		Voice: &Track{Path: vo}, Music: &Track{Path: vo, Volume: .2, Loop: true}, End: &Item{Path: end, Seconds: 1}, Out: out}, dir, func(f float64) { last = f })
	if err != nil {
		t.Fatal(err)
	}
	pr, err := ProbeFile(t.Context(), out)
	if err != nil || !pr.HasAudio || !pr.HasVideo || pr.Seconds < 5.3 || pr.Seconds > 5.8 {
		t.Fatalf("probe %+v %v", pr, err)
	}
	if last < .9 {
		t.Fatalf("progress %v", last)
	}
}

func TestFaststartAndPoster(t *testing.T) {
	if !Available() {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.mp4"), filepath.Join(dir, "out.mp4")
	if b, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=720x1280:r=24:d=3", "-f", "lavfi", "-i", "sine=d=3", "-shortest", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", in).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	if err := Faststart(t.Context(), in, out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if i, j := strings.Index(string(b[:4096]), "moov"), strings.Index(string(b), "mdat"); i < 0 || i > j {
		t.Fatalf("moov not before mdat (%d, %d)", i, j)
	}
	jpg, err := Poster(t.Context(), out, 320)
	if err != nil || jpg[0] != 0xFF || jpg[1] != 0xD8 {
		t.Fatalf("poster %v", err)
	}
}
