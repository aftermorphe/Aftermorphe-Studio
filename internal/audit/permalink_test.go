package audit

import "testing"

func TestNormPermalinkHost(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.instagram.com/p/ABC123/?igsh=x":   "ig:ABC123",
		"instagram.com/aftermorphe/reel/XyZ_9/":        "ig:XyZ_9",
		"https://instagram.com/tv/q-1":                 "ig:q-1",
		"https://evil.example/instagram.com/p/ABC123/": "https://evil.example/instagram.com/p/ABC123/",
		"https://instagram.com.evil.example/p/ABC123":  "https://instagram.com.evil.example/p/ABC123/",
	} {
		if got := NormPermalink(in); got != want {
			t.Errorf("NormPermalink(%q) = %q, want %q", in, got, want)
		}
	}
}

func FuzzNormPermalink(f *testing.F) {
	for _, s := range []string{"https://www.instagram.com/p/ABC/", "instagram.com/x/reel/Y", "", "://", "https://a/b?c#d"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		a := NormPermalink(s)
		if NormPermalink(s) != a {
			t.Fatalf("not stable for %q", s)
		}
	})
}
