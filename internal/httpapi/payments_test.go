package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/ledger"
	"github.com/aftermorphe/aftermorphe-studio/internal/razorpay"
)

func hmacHex(secret, msg string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

// fakeRZP is a tiny Razorpay: orders, QR codes, payments and capture.
type fakeRZP struct {
	*httptest.Server
	mu       sync.Mutex
	n        int
	orders   map[string]map[string]any
	qrs      map[string]map[string]any
	payments map[string]map[string]any
}

func newFakeRZP(t *testing.T) *fakeRZP {
	f := &fakeRZP{orders: map[string]map[string]any{}, qrs: map[string]map[string]any{}, payments: map[string]map[string]any{}}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/img/") { // QR images (public links)
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("\x89PNG fake " + r.URL.Path))
			return
		}
		if u, p, ok := r.BasicAuth(); !ok || u != "rzp_test_abc" || p != "keysecret" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"code":"BAD_REQUEST_ERROR","description":"Authentication failed"}}`))
			return
		}
		switch {
		case r.Method == "POST" && r.URL.Path == "/orders":
			var o map[string]any
			json.NewDecoder(r.Body).Decode(&o)
			f.n++
			o["id"] = fmt.Sprintf("order_%d", f.n)
			o["status"] = "created"
			f.orders[o["id"].(string)] = o
			json.NewEncoder(w).Encode(o)
		case r.Method == "POST" && r.URL.Path == "/payments/qr_codes":
			var q map[string]any
			json.NewDecoder(r.Body).Decode(&q)
			f.n++
			id := fmt.Sprintf("qr_%d", f.n)
			q["id"], q["status"], q["image_url"] = id, "active", f.URL+"/img/"+id+".png"
			f.qrs[id] = q
			json.NewEncoder(w).Encode(q)
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/payments") && strings.HasPrefix(r.URL.Path, "/payments/qr_codes/"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/payments/qr_codes/"), "/payments")
			var items []map[string]any
			for _, p := range f.payments {
				if p["qr"] == id {
					items = append(items, p)
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"items": items})
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/payments/qr_codes/"):
			json.NewEncoder(w).Encode(f.qrs[strings.TrimPrefix(r.URL.Path, "/payments/qr_codes/")])
		case strings.HasPrefix(r.URL.Path, "/orders/"):
			json.NewEncoder(w).Encode(f.orders[strings.TrimPrefix(r.URL.Path, "/orders/")])
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/payments/"):
			json.NewEncoder(w).Encode(f.payments[strings.TrimPrefix(r.URL.Path, "/payments/")])
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/capture"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/payments/"), "/capture")
			f.payments[id]["status"] = "captured"
			json.NewEncoder(w).Encode(f.payments[id])
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeRZP) pay(id string, p map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p["id"] = id
	f.payments[id] = p
}

type payEnv struct {
	env
	f    *fakeRZP
	api  string // the client link's API base
	id   string // invoice id
	coll *coll.Store
	led  *ledger.Memory
}

// payFixture: an INR invoice for 11,800 sent to the client, Razorpay connected.
func payFixture(t *testing.T) payEnv {
	f := newFakeRZP(t)
	var cs *coll.Store
	led := &ledger.Memory{Keep: true}
	e := setupWith(t, func(d *Deps) {
		d.Razorpay = &razorpay.Client{KeyID: func() string { return "rzp_test_abc" }, KeySecret: func() string { return "keysecret" }, WebhookSecret: func() string { return "hooksecret" }, BaseURL: f.URL, HTTP: f.Client()}
		d.Ledger = led
		cs = d.Coll
	})
	e.login(t)
	e.do(t, "POST", "/api/c/biz", map[string]any{"name": "Aftermorphe", "state": "19 West Bengal"}, true)
	doc := map[string]any{"to": map[string]any{"name": "Tallyfield", "state": "19 West Bengal", "email": "info@tallyfield.in"}, "supply": "19 West Bengal",
		"items": []any{map[string]any{"name": "Meta ads", "qty": 1, "rate": 10000, "gst": 18}}, "words": true, "upi": true}
	raw, _ := json.Marshal(doc)
	_, inv := e.do(t, "POST", "/api/c/inv", map[string]any{"number": "INV-2026-009", "client": "Tallyfield", "cur": "INR", "status": "Sent", "issued": "2026-12-01", "due": time.Now().AddDate(0, 1, 0).Format("2006-01-02"), "amount": 1, "doc": string(raw)}, true)
	id := inv["_id"].(string)
	_, l := e.do(t, "GET", "/api/inv/"+id+"/link", nil, true)
	u := l["url"].(string)
	parts := strings.Split(u[strings.Index(u, "/i/"):], "/")
	return payEnv{env: e, f: f, api: e.srv.URL + "/api/public/inv/" + parts[2] + "/" + parts[3], id: id, coll: cs, led: led}
}

func (p payEnv) get(t *testing.T) map[string]any {
	res, err := http.Get(p.api)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.NewDecoder(res.Body).Decode(&m)
	res.Body.Close()
	return m
}

func post(t *testing.T, path string, body any, hdr map[string]string) (int, map[string]any) {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	json.Unmarshal(data, &m)
	return res.StatusCode, m
}

func (p payEnv) hook(t *testing.T, id string, ev map[string]any) (int, map[string]any) {
	b, _ := json.Marshal(ev)
	return post(t, p.srv.URL+"/api/public/razorpay/webhook", json.RawMessage(b), map[string]string{"X-Razorpay-Signature": hmacHex("hooksecret", string(b)), "X-Razorpay-Event-Id": id})
}

func (p payEnv) rec(t *testing.T) map[string]any {
	req, _ := http.NewRequest("GET", p.srv.URL+"/api/c/inv", nil)
	req.Header.Set("X-Studio", "1")
	res, err := p.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	json.NewDecoder(res.Body).Decode(&list)
	res.Body.Close()
	for _, x := range list {
		if x["_id"] == p.id {
			return x
		}
	}
	t.Fatal("invoice not listed")
	return nil
}

func TestRazorpayCheckoutAndWebhook(t *testing.T) {
	p := payFixture(t)
	pub := p.get(t)
	if pay, ok := pub["pay"].(map[string]any); !ok || pay["amount"].(float64) != 11800 || pay["test"] != true || pay["qr"] != true {
		t.Fatalf("pay info: %v", pub["pay"])
	}
	code, o := post(t, p.api+"/pay", nil, nil)
	if code != 200 || o["order"] != "order_1" || o["amount"].(float64) != 1180000 || o["currency"] != "INR" || o["key"] != "rzp_test_abc" {
		t.Fatalf("order: %d %v", code, o)
	}
	if p.f.orders["order_1"]["notes"].(map[string]any)["invoice"] != p.id {
		t.Fatal("the order must carry the invoice id")
	}

	// Authorised, not yet captured: Studio captures and records it, once.
	p.f.pay("pay_1", map[string]any{"amount": 1180000, "currency": "INR", "status": "authorized", "order_id": "order_1", "method": "upi", "created_at": 1796800000})
	if code, _ := post(t, p.api+"/paid", map[string]string{"razorpay_order_id": "order_1", "razorpay_payment_id": "pay_1", "razorpay_signature": "nope"}, nil); code != 400 {
		t.Fatalf("bad signature must be refused: %d", code)
	}
	good := map[string]string{"razorpay_order_id": "order_1", "razorpay_payment_id": "pay_1", "razorpay_signature": hmacHex("keysecret", "order_1|pay_1")}
	if code, m := post(t, p.api+"/paid", good, nil); code != 200 {
		t.Fatalf("paid: %d %v", code, m)
	}
	post(t, p.api+"/paid", good, nil)
	ev := map[string]any{"event": "payment.captured", "payload": map[string]any{"payment": map[string]any{"entity": p.f.payments["pay_1"]}}}
	if code, m := p.hook(t, "evt_1", ev); code != 200 || m["result"] != "recorded" {
		t.Fatalf("webhook: %d %v", code, m)
	}
	if code, m := p.hook(t, "evt_1", ev); code != 200 || m["duplicate"] != true {
		t.Fatalf("redelivered webhook: %d %v", code, m)
	}
	pub = p.get(t)
	if pub["status"] != "Paid" || pub["pay"] != nil || pub["totals"].(map[string]any)["received"].(float64) != 11800 {
		t.Fatalf("after payment: %v %v %v", pub["status"], pub["totals"], pub["pay"])
	}
	list, _ := p.led.Payments(context.Background(), p.id)
	if len(list) != 1 || list[0].Ref != "pay_1" || list[0].OrderRef != "order_1" || list[0].Method != "Razorpay (UPI)" {
		t.Fatalf("ledger: %+v", list)
	}
	// Notion's copy lists it, with its ledger ID, locked.
	if s := p.rec(t)["doc"].(string); strings.Count(s, "pay_1") != 1 || !strings.Contains(s, `"locked":true`) || !strings.Contains(s, `"id":1`) {
		t.Fatalf("payments on the invoice: %s", s)
	}
}

func TestPaymentMustMatchItsOrder(t *testing.T) {
	p := payFixture(t)
	post(t, p.api+"/pay", nil, nil) // order_1 for 11,800
	// Signed by Checkout, but for less than the order (e.g. a tampered order).
	p.f.pay("pay_low", map[string]any{"amount": 100, "currency": "INR", "status": "captured", "order_id": "order_1", "method": "upi"})
	sig := hmacHex("keysecret", "order_1|pay_low")
	if code, _ := post(t, p.api+"/paid", map[string]string{"razorpay_order_id": "order_1", "razorpay_payment_id": "pay_low", "razorpay_signature": sig}, nil); code == 200 {
		t.Fatal("a payment for another amount was accepted")
	}
	// An order Studio didn't make is ignored, even with a good webhook signature.
	p.f.orders["order_x"] = map[string]any{"id": "order_x", "amount": 100, "currency": "INR", "notes": map[string]any{"invoice": p.id}}
	p.f.pay("pay_x", map[string]any{"amount": 100, "currency": "INR", "status": "captured", "order_id": "order_x"})
	if _, m := p.hook(t, "evt_x", map[string]any{"event": "payment.captured", "payload": map[string]any{"payment": map[string]any{"entity": p.f.payments["pay_x"]}}}); m["result"] != "not an order Studio made" {
		t.Fatalf("foreign order: %v", m)
	}
	if list, _ := p.led.Payments(context.Background(), p.id); len(list) != 0 {
		t.Fatalf("nothing should be recorded: %+v", list)
	}
	if p.get(t)["status"] != "Sent" {
		t.Fatal("status changed")
	}
}

func TestRazorpayQR(t *testing.T) {
	p := payFixture(t)
	code, q := post(t, p.api+"/qr", nil, nil)
	if code != 200 || q["amount"].(float64) != 11800 || !strings.HasSuffix(q["image"].(string), "/qr/qr_1.png") {
		t.Fatalf("qr: %d %v", code, q)
	}
	made := p.f.qrs["qr_1"]
	if made["usage"] != "single_use" || made["fixed_amount"] != true || made["payment_amount"].(float64) != 1180000 {
		t.Fatalf("QR asked for: %v", made)
	}
	if _, again := post(t, p.api+"/qr", nil, nil); again["image"] != q["image"] {
		t.Fatal("a valid QR should be reused")
	}
	res, err := http.Get(p.srv.URL + q["image"].(string))
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("qr image: %v %v", err, res)
	}
	res.Body.Close()
	// Another invoice's link can't load this QR.
	if res, _ := http.Get(p.srv.URL + "/api/public/inv/" + p.id + "/bad/qr/qr_1.png"); res.StatusCode != 404 {
		t.Fatalf("QR via a bad link: %d", res.StatusCode)
	}
	// Paid by scanning: recorded from qr_code.credited after checking the QR's payments.
	p.f.pay("pay_q", map[string]any{"amount": 1180000, "currency": "INR", "status": "captured", "method": "upi", "qr": "qr_1"})
	ev := map[string]any{"event": "qr_code.credited", "payload": map[string]any{"payment": map[string]any{"entity": p.f.payments["pay_q"]}, "qr_code": map[string]any{"entity": made}}}
	if code, m := p.hook(t, "evt_q", ev); code != 200 || m["result"] != "recorded" {
		t.Fatalf("qr webhook: %d %v", code, m)
	}
	if pub := p.get(t); pub["status"] != "Paid" {
		t.Fatalf("after QR payment: %v", pub["status"])
	}
	// A payment that isn't on the QR is refused.
	p.f.pay("pay_other", map[string]any{"amount": 1180000, "currency": "INR", "status": "captured", "method": "upi"})
	ev["payload"].(map[string]any)["payment"] = map[string]any{"entity": p.f.payments["pay_other"]}
	if code, _ := p.hook(t, "evt_other", ev); code == 200 {
		t.Fatal("payment not on the QR was accepted")
	}
}

// What the client sees and pays comes from the version frozen when it was
// saved in Studio, not from Notion.
func TestNotionEditDoesNotChangeTheClientLink(t *testing.T) {
	p := payFixture(t)
	rec := p.rec(t)
	up := plain(rec)
	up["doc"] = strings.Replace(rec["doc"].(string), `"rate":10000`, `"rate":10`, 1)
	if _, err := p.coll.Update(context.Background(), "inv", p.id, up); err != nil { // straight to Notion
		t.Fatal(err)
	}
	pub := p.get(t)
	if pub["totals"].(map[string]any)["total"].(float64) != 11800 || pub["pay"].(map[string]any)["amount"].(float64) != 11800 {
		t.Fatalf("Notion edit leaked to the client link: %v %v", pub["totals"], pub["pay"])
	}
	// Saved in Studio, it's a new version.
	if res, _ := p.do(t, "PUT", "/api/c/inv/"+p.id, up, true); res.StatusCode != 200 {
		t.Fatalf("save: %d", res.StatusCode)
	}
	if got := p.get(t)["totals"].(map[string]any)["total"].(float64); got != 11.8 {
		t.Fatalf("after saving in Studio: %v", got)
	}
	_, l := p.do(t, "GET", "/api/inv/"+p.id+"/ledger", nil, true)
	if v := l["version"].(map[string]any); v["version"].(float64) != 2 || v["sentBy"] != "me@aftermorphe.com" {
		t.Fatalf("version: %v", l["version"])
	}
}

func TestManualPaymentsAreLedgerRows(t *testing.T) {
	p := payFixture(t)
	save := func(pays []any) (*http.Response, map[string]any) {
		rec := p.rec(t)
		var d map[string]any
		json.Unmarshal([]byte(rec["doc"].(string)), &d)
		d["payments"] = pays
		raw, _ := json.Marshal(d)
		up := plain(rec)
		up["doc"] = string(raw)
		return p.do(t, "PUT", "/api/c/inv/"+p.id, up, true)
	}
	res, out := save([]any{map[string]any{"date": "2026-12-05", "amount": 5000, "method": "UPI", "ref": "UTR123"}})
	if res.StatusCode != 200 || out["status"] != "Partially paid" {
		t.Fatalf("record: %d %v", res.StatusCode, out)
	}
	if pay := p.get(t)["pay"].(map[string]any); pay["amount"].(float64) != 6800 {
		t.Fatalf("balance due online: %v", pay)
	}
	// Change it (5000 → 6000): the old row is reversed, a new one added.
	res, _ = save([]any{map[string]any{"id": 1, "date": "2026-12-05", "amount": 6000, "method": "UPI", "ref": "UTR123"}})
	if res.StatusCode != 200 {
		t.Fatalf("edit: %d", res.StatusCode)
	}
	// A stale page (an ID that's gone) is refused rather than guessed.
	if res, _ := save([]any{map[string]any{"id": 1, "date": "2026-12-05", "amount": 5000}}); res.StatusCode != 409 {
		t.Fatalf("stale payments: %d", res.StatusCode)
	}
	// Remove it: reversed.
	if res, _ := save(nil); res.StatusCode != 200 {
		t.Fatalf("remove: %d", res.StatusCode)
	}
	list, _ := p.led.Payments(context.Background(), p.id)
	kinds := []string{}
	for _, x := range list {
		kinds = append(kinds, x.Kind)
	}
	if strings.Join(kinds, ",") != "payment,reversal,payment,reversal" || ledger.Received(list, "INR") != 0 {
		t.Fatalf("ledger: %v %v", kinds, ledger.Received(list, "INR"))
	}
	if p.get(t)["status"] != "Sent" {
		t.Fatal("status after removing the payment")
	}
}

func TestMoveMoneyFromNotion(t *testing.T) {
	led := &ledger.Memory{Keep: true}
	var srv *server
	cs := coll.NewStore(coll.NewMemBackend(), nil)
	srv = &server{Deps: Deps{Coll: cs, Ledger: led, Log: testLog()}}
	ctx := context.Background()
	cs.Fresh(ctx, "biz", 0)
	cs.Fresh(ctx, "inv", 0)
	b, _ := cs.Create(ctx, "biz", coll.Rec{"name": "Aftermorphe", "state": "19 West Bengal", "upi": "Agency@OKAXIS", "accNo": "123456789", "ifsc": "hdfc0000123"})
	doc := `{"to":{"name":"Tallyfield","state":"19 West Bengal"},"supply":"19 West Bengal","items":[{"name":"Ads","qty":1,"rate":1000,"gst":18}],"payments":[{"date":"2026-12-02","amount":500,"method":"UPI","ref":"UTR9"},{"date":"2026-12-03","amount":680,"method":"Razorpay (card)","ref":"pay_old"}]}`
	inv, _ := cs.Create(ctx, "inv", coll.Rec{"number": "INV-1", "status": "Paid", "cur": "INR", "doc": doc})
	cs.Create(ctx, "inv", coll.Rec{"number": "INV-2", "status": "Draft", "cur": "INR", "doc": doc})
	for i := 0; i < 2; i++ { // twice: the second run changes nothing
		if err := srv.moveMoney(ctx); err != nil {
			t.Fatal(err)
		}
	}
	py, _ := led.Payee(ctx)
	if py.UPI != "agency@okaxis" || py.AccountNo != "123456789" || py.IFSC != "HDFC0000123" || py.UpdatedBy != "Moved from Notion" {
		t.Fatalf("payee: %+v", py)
	}
	list, _ := cs.List("biz")
	for _, r := range list {
		if r["_id"] == b["_id"] && (str(r["upi"]) != "" || str(r["accNo"]) != "") {
			t.Fatalf("Notion still holds payment details: %v", r)
		}
	}
	pays, _ := led.Payments(ctx, inv["_id"].(string))
	if len(pays) != 2 || pays[1].Provider != ledger.Razorpay || pays[1].Ref != "pay_old" || ledger.Received(pays, "INR") != 1180 {
		t.Fatalf("payments: %+v", pays)
	}
	if v, ok, _ := led.Latest(ctx, inv["_id"].(string)); !ok || v.Version != 1 || v.Total != 1180 {
		t.Fatalf("version: %+v %v", v, ok)
	}
	invs, _ := cs.List("inv")
	for _, r := range invs {
		if r["number"] == "INV-1" && !strings.Contains(r["doc"].(string), `"id":2`) {
			t.Fatalf("Notion copy has no ledger IDs: %s", r["doc"])
		}
		if r["number"] == "INV-2" {
			if _, ok, _ := led.Latest(ctx, r["_id"].(string)); ok {
				t.Fatal("drafts aren't frozen")
			}
		}
	}
	// Business details saved after the move can't put them back in Notion.
	srv.keepLegacy(b["_id"].(string), coll.Rec{"upi": "evil@upi"})
	in := coll.Rec{"name": "Aftermorphe", "upi": "evil@upi"}
	srv.keepLegacy(b["_id"].(string), in)
	if in["upi"] != "" {
		t.Fatal("legacy field kept after the move")
	}
}

func testLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// tamperedLedger is a ledger whose stored payee details fail their check.
type tamperedLedger struct{ *ledger.Memory }

func (tamperedLedger) Payee(context.Context) (ledger.Payee, error) {
	return ledger.Payee{}, ledger.ErrTampered
}

func TestTamperedPayeeIsNotShown(t *testing.T) {
	mem := &ledger.Memory{Keep: true}
	mem.SetPayee(context.Background(), ledger.Payee{UPI: "agency@okaxis", AccountNo: "123456789", IFSC: "HDFC0001234"}, "a", "")
	e := setupWith(t, func(d *Deps) { d.Ledger = tamperedLedger{mem} })
	e.login(t)
	e.do(t, "POST", "/api/c/biz", map[string]any{"name": "Aftermorphe", "state": "19 West Bengal"}, true)
	doc := `{"to":{"name":"Tallyfield","state":"19 West Bengal"},"supply":"19 West Bengal","items":[{"name":"Ads","qty":1,"rate":1000,"gst":18}],"bank":true,"upi":true}`
	_, inv := e.do(t, "POST", "/api/c/inv", map[string]any{"number": "INV-7", "cur": "INR", "status": "Sent", "doc": doc}, true)
	_, l := e.do(t, "GET", "/api/inv/"+inv["_id"].(string)+"/link", nil, true)
	u := l["url"].(string)
	parts := strings.Split(u[strings.Index(u, "/i/"):], "/")
	res, _ := http.Get(e.srv.URL + "/api/public/inv/" + parts[2] + "/" + parts[3])
	var pub map[string]any
	json.NewDecoder(res.Body).Decode(&pub)
	res.Body.Close()
	biz := pub["biz"].(map[string]any)
	if biz["upi"] != nil || biz["accNo"] != nil {
		t.Fatalf("doubtful payment details shown to the client: %v", biz)
	}
	_, got := e.do(t, "GET", "/api/payee", nil, true)
	if !strings.Contains(fmt.Sprint(got["problem"]), "failed their check") {
		t.Fatalf("Studio not told: %v", got)
	}
	time.Sleep(200 * time.Millisecond) // the alert is sent in the background
	if m := e.mail.last(t); !strings.Contains(m, "changed outside Studio") {
		t.Fatalf("no alert email: %s", m)
	}
}
