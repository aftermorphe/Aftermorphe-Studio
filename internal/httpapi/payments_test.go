package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/razorpay"
)

func hmacHex(secret, msg string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

// fakeRZP is a tiny Razorpay: orders, payments and capture.
type fakeRZP struct {
	*httptest.Server
	mu       sync.Mutex
	orders   map[string]map[string]any
	payments map[string]map[string]any
}

func newFakeRZP(t *testing.T) *fakeRZP {
	f := &fakeRZP{orders: map[string]map[string]any{}, payments: map[string]map[string]any{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if u, p, ok := r.BasicAuth(); !ok || u != "rzp_test_abc" || p != "keysecret" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"code":"BAD_REQUEST_ERROR","description":"Authentication failed"}}`))
			return
		}
		switch {
		case r.Method == "POST" && r.URL.Path == "/orders":
			var o map[string]any
			json.NewDecoder(r.Body).Decode(&o)
			o["id"] = "order_1"
			o["status"] = "created"
			f.orders["order_1"] = o
			json.NewEncoder(w).Encode(o)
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

func TestRazorpayInvoicePayment(t *testing.T) {
	f := newFakeRZP(t)
	e := setupWith(t, func(d *Deps) {
		d.Razorpay = &razorpay.Client{KeyID: func() string { return "rzp_test_abc" }, KeySecret: func() string { return "keysecret" }, WebhookSecret: func() string { return "hooksecret" }, BaseURL: f.URL}
	})
	e.login(t)
	e.do(t, "POST", "/api/c/biz", map[string]any{"name": "Aftermorphe", "state": "19 West Bengal"}, true)
	doc := map[string]any{"to": map[string]any{"name": "Tallyfield", "state": "19 West Bengal", "email": "info@tallyfield.in"}, "supply": "19 West Bengal",
		"items": []any{map[string]any{"name": "Meta ads", "qty": 1, "rate": 10000, "gst": 18}}, "words": true}
	raw, _ := json.Marshal(doc)
	_, inv := e.do(t, "POST", "/api/c/inv", map[string]any{"number": "INV-2026-009", "client": "Tallyfield", "cur": "INR", "status": "Sent", "issued": "2026-12-01", "due": "2026-12-16", "amount": 1, "doc": string(raw)}, true)
	id := inv["_id"].(string)
	_, l := e.do(t, "GET", "/api/inv/"+id+"/link", nil, true)
	u := l["url"].(string)
	parts := strings.Split(u[strings.Index(u, "/i/"):], "/")
	api := e.srv.URL + "/api/public/inv/" + parts[2] + "/" + parts[3]
	get := func() map[string]any {
		res, _ := http.Get(api)
		var m map[string]any
		json.NewDecoder(res.Body).Decode(&m)
		res.Body.Close()
		return m
	}
	post := func(path string, body any, hdr map[string]string) (int, map[string]any) {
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

	pub := get()
	if pay, ok := pub["pay"].(map[string]any); !ok || pay["amount"].(float64) != 11800 || pay["test"] != true {
		t.Fatalf("pay info: %v", pub["pay"])
	}
	code, o := post(api+"/pay", nil, nil)
	if code != 200 || o["order"] != "order_1" || o["amount"].(float64) != 1180000 || o["currency"] != "INR" || o["key"] != "rzp_test_abc" {
		t.Fatalf("order: %d %v", code, o)
	}
	if f.orders["order_1"]["notes"].(map[string]any)["invoice"] != id {
		t.Fatal("the order must carry the invoice id")
	}

	// Pay part of it (authorised, not yet captured): Studio captures and records it.
	f.payments["pay_1"] = map[string]any{"id": "pay_1", "amount": 500000, "currency": "INR", "status": "authorized", "order_id": "order_1", "method": "upi", "created_at": 1796800000}
	if code, _ := post(api+"/paid", map[string]string{"razorpay_order_id": "order_1", "razorpay_payment_id": "pay_1", "razorpay_signature": "nope"}, nil); code != 400 {
		t.Fatalf("bad signature must be refused: %d", code)
	}
	good := map[string]string{"razorpay_order_id": "order_1", "razorpay_payment_id": "pay_1", "razorpay_signature": hmacHex("keysecret", "order_1|pay_1")}
	if code, m := post(api+"/paid", good, nil); code != 200 {
		t.Fatalf("paid: %d %v", code, m)
	}
	post(api+"/paid", good, nil) // twice: recorded once
	pub = get()
	if pub["status"] != "Partially paid" || pub["totals"].(map[string]any)["received"].(float64) != 5000 || pub["pay"].(map[string]any)["amount"].(float64) != 6800 {
		t.Fatalf("after part payment: %v %v %v", pub["status"], pub["totals"], pub["pay"])
	}

	// The rest arrives by webhook only (client closed the page).
	f.payments["pay_2"] = map[string]any{"id": "pay_2", "amount": 680000, "currency": "INR", "status": "captured", "order_id": "order_1", "method": "card"}
	hook, _ := json.Marshal(map[string]any{"event": "payment.captured", "payload": map[string]any{"payment": map[string]any{"entity": f.payments["pay_2"]}}})
	if code, _ := post(e.srv.URL+"/api/public/razorpay/webhook", json.RawMessage(hook), map[string]string{"X-Razorpay-Signature": "bad"}); code != 401 {
		t.Fatalf("webhook signature: %d", code)
	}
	if code, m := post(e.srv.URL+"/api/public/razorpay/webhook", json.RawMessage(hook), map[string]string{"X-Razorpay-Signature": hmacHex("hooksecret", string(hook))}); code != 200 {
		t.Fatalf("webhook: %d %v", code, m)
	}
	post(e.srv.URL+"/api/public/razorpay/webhook", json.RawMessage(hook), map[string]string{"X-Razorpay-Signature": hmacHex("hooksecret", string(hook))})
	pub = get()
	if pub["status"] != "Paid" || pub["pay"] != nil {
		t.Fatalf("after webhook: %v %v", pub["status"], pub["pay"])
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/c/inv", nil)
	req.Header.Set("X-Studio", "1")
	res, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	json.NewDecoder(res.Body).Decode(&list)
	res.Body.Close()
	var rec map[string]any
	for _, x := range list {
		if x["_id"] == id {
			rec = x
		}
	}
	if s := rec["doc"].(string); strings.Count(s, "pay_1") != 1 || strings.Count(s, "pay_2") != 1 || !strings.Contains(s, "Razorpay (UPI)") || !strings.Contains(s, "Razorpay (card)") {
		t.Fatalf("payments on the invoice: %s", s)
	}
}
