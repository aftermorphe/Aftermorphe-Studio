package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fake(t *testing.T, status int, reply string, check func(map[string]any)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "k" || r.URL.Path != "/v1/messages" {
			t.Errorf("bad request: %s key=%q", r.URL.Path, r.Header.Get("x-api-key"))
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if check != nil {
			check(body)
		}
		w.WriteHeader(status)
		w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return &Client{Key: "k", Model: "m", Base: srv.URL}
}

func TestJSONExtractsObject(t *testing.T) {
	c := fake(t, 200, `{"content":[{"type":"text","text":"Sure:\n{\"a\": 1}\nDone"}],"stop_reason":"end_turn"}`, nil)
	var out struct{ A int }
	if err := c.JSON(context.Background(), "sys", "hi", &out); err != nil || out.A != 1 {
		t.Fatalf("got %+v, %v", out, err)
	}
}

func TestMessagesToolsAndRaw(t *testing.T) {
	c := fake(t, 200, `{"content":[{"type":"text","text":"Let me look."},{"type":"tool_use","id":"t1","name":"get_records","input":{"type":"leads"}}],"stop_reason":"tool_use","usage":{"input_tokens":5,"output_tokens":7}}`,
		func(b map[string]any) {
			if tools, _ := b["tools"].([]any); len(tools) != 1 {
				t.Errorf("tools not sent: %v", b["tools"])
			}
			if b["system"] != "sys" {
				t.Errorf("system = %v", b["system"])
			}
		})
	r, err := c.Messages(context.Background(), Request{System: "sys", Messages: []Message{{Role: "user", Content: "hi"}}, Tools: []Tool{{Name: "get_records", InputSchema: map[string]any{"type": "object"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.StopReason != "tool_use" || len(r.Raw) != 2 || r.Blocks[1].Name != "get_records" || string(r.Blocks[1].Input) != `{"type":"leads"}` || r.Usage.Out != 7 {
		t.Fatalf("unexpected %+v", r)
	}
	if r.Text() != "Let me look." {
		t.Fatalf("text %q", r.Text())
	}
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   string
	}{
		{401, `{"error":{"type":"authentication_error","message":"invalid x-api-key"}}`, "rejected"},
		{529, `{"error":{"type":"overloaded_error","message":"Overloaded"}}`, "busy"},
		{400, `{"error":{"type":"invalid_request_error","message":"Your credit balance is too low"}}`, "out of credit"},
	} {
		c := fake(t, tc.status, tc.body, nil)
		_, err := c.Messages(context.Background(), Request{Messages: []Message{{Role: "user", Content: "x"}}})
		var ae *APIError
		if !errors.As(err, &ae) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%d: %v", tc.status, err)
		}
	}
	var none *Client
	if _, err := none.Messages(context.Background(), Request{}); !errors.Is(err, ErrDisabled) {
		t.Fatal("expected ErrDisabled")
	}
}

func TestFileBlocks(t *testing.T) {
	blocks, skipped := FileBlocks([]File{
		{Name: "brief.md", Data: []byte("# Goals\nGrow")},
		{Name: "logo.png", Type: "image/png", Data: []byte{1, 2, 3}},
		{Name: "deck.pdf", Data: []byte("%PDF-1.4")},
		{Name: "plan.docx", Data: []byte("PK")},
		{Name: "empty.txt"},
		{Name: `x"<y>.txt`, Data: []byte("hi")},
	})
	if len(skipped) != 2 || !strings.Contains(skipped[0], "plan.docx") {
		t.Fatalf("skipped %v", skipped)
	}
	if len(blocks) != 5 { // text, image label + image, document, text
		t.Fatalf("got %d blocks", len(blocks))
	}
	if !strings.Contains(blocks[0]["text"].(string), `<file name="brief.md">`) {
		t.Errorf("text block %v", blocks[0])
	}
	if blocks[2]["type"] != "image" || blocks[3]["type"] != "document" {
		t.Errorf("types %v %v", blocks[2]["type"], blocks[3]["type"])
	}
	if strings.ContainsAny(blocks[4]["text"].(string)[:20], `<>`) && !strings.HasPrefix(blocks[4]["text"].(string), `<file name="x_`) {
		t.Errorf("name not sanitised: %v", blocks[4]["text"])
	}
}
