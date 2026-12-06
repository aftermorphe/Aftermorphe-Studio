package imagegen

import (
	"strings"
	"testing"
)

func TestPromptNamesTaggedReferences(t *testing.T) {
	b := Brief{Text: "Model wearing the jacket from @Image2, lit like @Video1", HasProduct: true,
		Refs: []string{"Whole look", "Model & styling", "Lighting & style"}, RefTags: []string{"Image1", "Image2", "Video1"}}
	p := b.Prompt()
	for _, want := range []string{"Image 2 (called @Image1 in the brief)", "Image 3 (called @Image2 in the brief)", "Image 4 (called @Video1 in the brief; a still frame from a video)", "@Image2"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt missing %q:\n%s", want, p)
		}
	}
	if d := DirectorBrief(b); !strings.Contains(d, "Image 4 (called @Video1") {
		t.Fatalf("director brief: %s", d)
	}
	b.RefTags = nil
	if strings.Contains(b.Prompt(), "called @") {
		t.Fatal("untagged references got tags")
	}
}
