package imagegen

import (
	"fmt"
	"strings"
)

// Directions are the creative presets on the Generate page, each with the
// line it adds to the prompt.
var Directions = []struct{ Name, Line string }{
	{"Luxury editorial", "Luxury editorial product photography: refined, quiet composition, rich natural materials, soft directional light, shallow depth of field, magazine finish."},
	{"Clean studio", "Clean studio product shot: seamless background, even soft lighting, crisp detail, true-to-life colour, e-commerce ready."},
	{"Lifestyle", "Lifestyle photography: the product in a real, lived-in setting that fits its audience, natural light, candid and believable."},
	{"Bold flat colour", "Bold graphic look: saturated flat colour background, hard light and clean shadows, strong simple shapes, scroll-stopping."},
	{"UGC phone shot", "User-generated look: shot on a phone, handheld, natural home or street setting, imperfect framing, authentic and unpolished."},
}

// DirectionNames lists the preset names.
func DirectionNames() []string {
	out := make([]string, len(Directions))
	for i, d := range Directions {
		out[i] = d.Name
	}
	return out
}

func directionLine(name string) string {
	for _, d := range Directions {
		if strings.EqualFold(d.Name, strings.TrimSpace(name)) {
			return d.Line
		}
	}
	return ""
}

// Reference roles a reference image can play.
var Roles = []string{"Composition", "Lighting & style", "Mood & setting"}

func roleLine(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "lighting & style", "lighting", "style":
		return "use it only for lighting, colour grade and visual style"
	case "mood & setting", "mood", "setting":
		return "use it only for mood, setting and props"
	default:
		return "use it only for framing, camera angle and where things sit in the frame"
	}
}

// Brief is what the Generate page (or Claude) describes.
type Brief struct {
	Client     string
	Direction  string   // one of Directions, or empty
	Aspect     string   // e.g. "4:5"
	Text       string   // the creative brief
	HasProduct bool     // Image 1 is the product photo
	Protect    string   // what must not change, e.g. "bottle, label, cap"
	Refs       []string // roles of the reference images, in order after the product
}

// Prompt turns a brief into the prompt sent to the model. The product image
// and the references get different jobs: the product is preserved, the
// references only guide the look.
func (b Brief) Prompt() string {
	var p strings.Builder
	subject := "an advertising image"
	if c := strings.TrimSpace(b.Client); c != "" {
		subject += " for " + c
	}
	p.WriteString("Create " + subject + ".\n")
	n := 1
	if b.HasProduct {
		protect := strings.TrimSpace(b.Protect)
		if protect == "" {
			protect = "shape, proportions, label text, logo and colours"
		}
		fmt.Fprintf(&p, "Image %d is the real product. Keep it exactly as it is: the same %s. Do not redraw, restyle, rename or add text to the product; only place and light it in the new scene.\n", n, protect)
		n++
	}
	for _, role := range b.Refs {
		fmt.Fprintf(&p, "Image %d is a reference: %s. Do not copy its objects, people, logos or text.\n", n, roleLine(role))
		n++
	}
	if l := directionLine(b.Direction); l != "" {
		p.WriteString("Direction: " + l + "\n")
	}
	if t := strings.TrimSpace(b.Text); t != "" {
		p.WriteString("Brief: " + t + "\n")
	}
	if a := strings.TrimSpace(b.Aspect); a != "" {
		p.WriteString("Format: " + a + " frame; compose for it, with nothing important cut off at the edges.\n")
	}
	p.WriteString("No added words, logos or watermarks unless the brief asks for them. Photorealistic, high detail.")
	return p.String()
}

// EditPrompt is the prompt for editing an existing image (Image 1). When
// hasProduct is true, Image 2 is the original product photo to stay true to.
func EditPrompt(instruction string, hasProduct bool, protect string) string {
	var p strings.Builder
	p.WriteString("Edit Image 1: " + strings.TrimSpace(instruction) + "\n")
	p.WriteString("Change only what is asked. Keep everything else the same: composition, product, lighting and colours.\n")
	if hasProduct {
		if strings.TrimSpace(protect) == "" {
			protect = "shape, proportions, label text, logo and colours"
		}
		p.WriteString("Image 2 is the real product: make the product in the result match it exactly (" + strings.TrimSpace(protect) + ").\n")
	}
	p.WriteString("No added words, logos or watermarks unless asked.")
	return p.String()
}

// FinalInstruction turns a chosen draft into the final image.
const FinalInstruction = "Recreate this image at final production quality. Keep the composition, product placement, lighting and colours. Sharpen fine detail and textures, and correct any errors in the product's shape, label text or logo."
