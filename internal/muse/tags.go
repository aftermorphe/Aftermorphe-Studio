package muse

import (
	"fmt"
	"regexp"
	"strings"
)

// Muse's own tags: @Image1, @Video2, @Audio1 (case-sensitive).
var tagRe = regexp.MustCompile(`@(Image|Video|Audio)(\d+)\b`)

// NameRe matches a Studio asset name in a prompt: @maya, @red-bottle,
// @voice_1. Names are lowercase letters, digits, - and _, starting with a
// letter, up to 40 characters.
// The @ must start a word, so email addresses aren't read as names.
var NameRe = regexp.MustCompile(`(^|[^A-Za-z0-9_.@])@([A-Za-z][A-Za-z0-9_-]{0,39})\b`)

var nameOnly = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,39}$`)

// ValidName reports whether s can be an asset name.
func ValidName(s string) bool { return nameOnly.MatchString(s) }

// Names lists the @names a prompt mentions, in order, without repeats.
func Names(prompt string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range NameRe.FindAllStringSubmatch(prompt, -1) {
		if !seen[m[2]] {
			seen[m[2]] = true
			out = append(out, m[2])
		}
	}
	return out
}

// Kind of a reference.
const (
	KindImage = "image"
	KindVideo = "video"
	KindAudio = "audio"
)

// Named is a project asset a prompt can mention by name.
type Named struct {
	Name string
	Kind string // image, video or audio
}

// Translated is a prompt rewritten for Muse.
type Translated struct {
	Prompt string
	Images []string // asset names in @Image order
	Videos []string
	Audios []string
}

// Names match whatever their case (@Image1 is @image1). An asset may be
// called Image1 like Muse's own tags: Studio numbers what it sends anyway,
// so @Image1 in a prompt always means the project's asset of that name.
//
// Translate rewrites @names in a prompt to Muse's @Image1, @Video1 and
// @Audio1 tags, numbering each kind in the order the names first appear.
// extra lists assets to send even though the prompt doesn't name them (they
// come after the named ones). Unknown names are an error, so a typo doesn't
// quietly drop a reference.
func Translate(prompt string, assets []Named, extra []string) (Translated, error) {
	byName := map[string]Named{}
	for _, a := range assets {
		byName[strings.ToLower(a.Name)] = a
	}
	var t Translated
	tag := map[string]string{}
	use := func(orig string) (string, error) {
		name := strings.ToLower(orig)
		if s, ok := tag[name]; ok {
			return s, nil
		}
		a, ok := byName[name]
		if !ok {
			return "", fmt.Errorf("there's no asset called @%s in this project", orig)
		}
		switch a.Kind {
		case KindImage:
			t.Images = append(t.Images, name)
			tag[name] = fmt.Sprintf("@Image%d", len(t.Images))
		case KindVideo:
			t.Videos = append(t.Videos, name)
			tag[name] = fmt.Sprintf("@Video%d", len(t.Videos))
		case KindAudio:
			t.Audios = append(t.Audios, name)
			tag[name] = fmt.Sprintf("@Audio%d", len(t.Audios))
		default:
			return "", fmt.Errorf("@%s can't be used as a reference", orig)
		}
		return tag[name], nil
	}
	var firstErr error
	t.Prompt = NameRe.ReplaceAllStringFunc(prompt, func(m string) string {
		sub := NameRe.FindStringSubmatch(m)
		s, err := use(sub[2])
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return m
		}
		return sub[1] + s
	})
	if firstErr != nil {
		return Translated{}, firstErr
	}
	for _, n := range extra {
		if _, err := use(n); err != nil {
			return Translated{}, err
		}
	}
	if len(t.Images) > MaxImages || len(t.Videos) > MaxVideos || len(t.Audios) > MaxAudios {
		return Translated{}, fmt.Errorf("Muse takes at most %d images, %d videos and %d audio clips per shot", MaxImages, MaxVideos, MaxAudios)
	}
	return t, nil
}

// Cost estimates a job's price in USD: Meta charges per second of video
// out and per second of video in (reference videos and the previous clip).
func Cost(outSeconds int, inVideoSeconds float64) float64 {
	return float64(outSeconds)*PricePerSecond + inVideoSeconds*PricePerSecond
}
