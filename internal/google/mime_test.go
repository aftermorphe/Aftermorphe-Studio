package google

import (
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
)

// The designed HTML must be the last alternative, so mail apps show it; the
// calendar invite sits beside it as its own part.
func TestInviteEmailShowsHTML(t *testing.T) {
	var b strings.Builder
	b.WriteString("Subject: x\r\n")
	Email{Body: "plain", HTML: "<b>designed</b>", Calendar: "BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nEND:VCALENDAR\r\n", CalMethod: "REQUEST"}.body(&b)
	msg, err := mail.ReadMessage(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	mt, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if mt != "multipart/mixed" {
		t.Fatalf("top: %s", mt)
	}
	r := multipart.NewReader(msg.Body, params["boundary"])
	var top []string
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		ct, pp, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		top = append(top, ct)
		if ct == "multipart/alternative" {
			ar := multipart.NewReader(p, pp["boundary"])
			var alts []string
			for {
				ap, err := ar.NextPart()
				if err != nil {
					break
				}
				act, _, _ := mime.ParseMediaType(ap.Header.Get("Content-Type"))
				alts = append(alts, act)
			}
			if strings.Join(alts, ",") != "text/plain,text/html" {
				t.Fatalf("alternatives must end with the HTML: %v", alts)
			}
		}
		if ct == "text/calendar" && pp["method"] != "REQUEST" {
			t.Fatalf("calendar part needs its method: %v", pp)
		}
	}
	if strings.Join(top, ",") != "multipart/alternative,text/calendar" {
		t.Fatalf("parts: %v", top)
	}
}
