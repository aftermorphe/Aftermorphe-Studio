package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/imagegen"
)

// liveMCP is a connector client on a Studio with Drive and (fake) OpenAI.
func liveMCP(t *testing.T) (*mcpClient, *fakeImages) {
	f := newFakeImages(t)
	e, _ := driveEnv(t, func(d *Deps) { d.Images = &imagegen.Client{Key: "sk-test", Base: f.URL} })
	_, info := e.do(t, "GET", "/api/connector", nil, true)
	return &mcpClient{e: e, t: t, token: info["token"].(string)}, f
}

// callFull returns a tool's whole result: data (the JSON text), the card and the error text.
func (c *mcpClient) callFull(name string, args map[string]any) (data, card map[string]any, errText string) {
	c.t.Helper()
	code, out := c.raw("tools/call", map[string]any{"name": name, "arguments": args}, map[string]string{"Mcp-Name": name}, "")
	res, _ := out["result"].(map[string]any)
	if code != 200 || res == nil {
		c.t.Fatalf("%s: %d %v", name, code, out)
	}
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"] == true {
		return nil, nil, text
	}
	_ = json.Unmarshal([]byte(text), &data)
	card, _ = res["structuredContent"].(map[string]any)
	return data, card, ""
}

// waitDone long-polls like the card until the run finishes.
func (c *mcpClient) waitDone(job string) map[string]any {
	c.t.Helper()
	for i := 0; i < 20; i++ {
		_, card, errText := c.callFull("studio_card", map[string]any{"op": "wait", "job_id": job})
		if errText != "" {
			c.t.Fatalf("wait: %s", errText)
		}
		if card["pending"] != true {
			return card
		}
	}
	c.t.Fatal("the run never finished")
	return nil
}

func TestLiveGeneration(t *testing.T) {
	c, f := liveMCP(t)

	start := time.Now()
	data, card, errText := c.callFull("generate_images", map[string]any{"brief": "perfume on wet stone", "n": 2, "campaign": "Launch"})
	if errText != "" {
		t.Fatal(errText)
	}
	job, _ := data["job_id"].(string)
	if data["status"] != "started" || !strings.HasPrefix(job, "g_") || !strings.Contains(data["note"].(string), "generation_status") {
		t.Fatalf("start: %v", data)
	}
	if card["kind"] != "gen" || card["job_id"] != job || card["n"] != float64(2) || card["campaign"] != "Launch" {
		t.Fatalf("pending card: %v", card)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("generate_images waited for the images")
	}

	done := c.waitDone(job)
	if imgs, _ := done["images"].([]any); len(imgs) != 2 || done["generation_id"] == nil || done["job_id"] != job {
		t.Fatalf("finished card: %v", done)
	}
	f.mu.Lock()
	calls := f.calls
	f.mu.Unlock()
	if calls == 0 {
		t.Fatal("OpenAI was never asked")
	}

	// Claude can look at the finished run.
	st, _, errText := c.callFull("generation_status", map[string]any{"job_id": job})
	if errText != "" || len(st["images"].([]any)) != 2 {
		t.Fatalf("status: %v %s", st, errText)
	}
	if _, _, errText := c.callFull("generation_status", map[string]any{"job_id": "g_nope"}); !strings.Contains(errText, "isn't on this Studio") {
		t.Fatalf("unknown job: %s", errText)
	}

	// Final quality without the user's yes is refused at once, before any run starts.
	if _, _, errText := c.callFull("generate_images", map[string]any{"brief": "x", "model": "sunburst"}); !strings.Contains(errText, "approval") {
		t.Fatalf("sunburst without approval: %s", errText)
	}
	time.Sleep(50 * time.Millisecond)
	f.mu.Lock()
	after := f.calls
	f.mu.Unlock()
	if after != calls {
		t.Fatal("an unapproved run reached OpenAI")
	}

	// The card's More like this runs live too.
	_, card, errText = c.callFull("studio_card", map[string]any{"op": "more", "args": map[string]any{"brief": "perfume on wet stone", "n": 1}})
	if errText != "" || card["pending"] != true || card["op"] != "more" {
		t.Fatalf("more: %v %s", card, errText)
	}
	if more := c.waitDone(card["job_id"].(string)); len(more["images"].([]any)) != 1 || more["op"] != "more" {
		t.Fatalf("more finished: %v", more)
	}
}

func TestLiveGenerationFailure(t *testing.T) {
	c, f := liveMCP(t)
	f.Close() // OpenAI is unreachable
	_, card, errText := c.callFull("generate_images", map[string]any{"brief": "x"})
	if errText != "" {
		t.Fatal(errText)
	}
	done := c.waitDone(card["job_id"].(string))
	if done["failed"] != true || done["error"] == "" {
		t.Fatalf("failed run: %v", done)
	}
	if _, _, errText := c.callFull("generation_status", map[string]any{"job_id": card["job_id"]}); !strings.Contains(errText, "failed") {
		t.Fatalf("status of a failed run: %s", errText)
	}
}
