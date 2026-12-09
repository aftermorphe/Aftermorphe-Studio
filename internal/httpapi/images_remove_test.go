package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

func TestRemoveFromHistoryKeepsCostAndPostImages(t *testing.T) {
	var mu sync.Mutex
	var trashed []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			w.Write([]byte(`{"access_token":"at","expires_in":3600}`))
		case strings.HasPrefix(r.URL.Path, "/drive/files/") && r.Method == "PATCH":
			mu.Lock()
			trashed = append(trashed, strings.TrimPrefix(r.URL.Path, "/drive/files/"))
			mu.Unlock()
			w.Write([]byte(`{}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	var store *coll.Store
	e := setupWith(t, func(d *Deps) {
		d.Google = &google.Client{ClientID: "id", ClientSecret: "sec", Store: &google.MemStore{}, TokenURL: srv.URL + "/token", DriveURL: srv.URL + "/drive"}
		d.Google.Store.Save(context.Background(), google.Token{Refresh: "r", Email: "a@b.co"})
		store = d.Coll
	})
	e.login(t)
	ctx := context.Background()
	used, free := "1usedUsedUsedUsed", "1freeFreeFreeFree"
	g, err := store.Create(ctx, "gens", coll.Rec{"title": "Run", "cost": 0.06, "images": float64(2), "created": today(),
		"files": "https://drive.google.com/file/d/" + used + "/view\nhttps://drive.google.com/file/d/" + free + "/view"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(ctx, "posts", coll.Rec{"title": "Oakley", "media": "https://drive.google.com/file/d/" + used + "/view"}); err != nil {
		t.Fatal(err)
	}
	_, before := e.do(t, "GET", "/api/images/usage", nil, true)
	resp, out := e.do(t, "POST", "/api/images/history/"+str(g["_id"])+"/remove", map[string]any{"trash": true}, true)
	if resp.StatusCode != 200 || out["trashed"].(float64) != 1 || out["keptForPosts"].(float64) != 1 {
		t.Fatalf("remove: %d %v", resp.StatusCode, out)
	}
	if len(trashed) != 1 || trashed[0] != free {
		t.Fatalf("only the unused image goes to the bin: %v", trashed)
	}
	list, _ := store.List("gens")
	if len(list) != 1 || list[0]["hidden"] != true {
		t.Fatalf("record must stay, marked removed: %v", list)
	}
	if _, after := e.do(t, "GET", "/api/images/usage", nil, true); after["usage"].(map[string]any)["monthUSD"] != before["usage"].(map[string]any)["monthUSD"] || before["usage"].(map[string]any)["monthUSD"].(float64) == 0 {
		t.Fatalf("spend must still count: %v vs %v", after["monthUSD"], before["monthUSD"])
	}
}
