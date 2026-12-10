package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestInvoiceTotalsPaymentsAndClientLink(t *testing.T) {
	e := setup(t)
	e.login(t)
	e.do(t, "POST", "/api/c/biz", map[string]any{"name": "Aftermorphe", "state": "19 West Bengal"}, true)
	// Payment details change only with the Studio password, and are logged and emailed.
	payee := map[string]any{"upi": "aftermorphe@upi", "accNo": "123456789", "ifsc": "HDFC0000123", "password": "wrong"}
	if res, _ := e.do(t, "PUT", "/api/payee", payee, true); res.StatusCode != 403 {
		t.Fatalf("payee without the password: %d", res.StatusCode)
	}
	payee["password"] = "a long test password"
	if res, out := e.do(t, "PUT", "/api/payee", payee, true); res.StatusCode != 200 || out["changed"] != true {
		t.Fatalf("payee: %d %v", res.StatusCode, out)
	}
	if m := e.mail.last(t); !strings.Contains(m, "Payment details") && !strings.Contains(m, "aftermorphe@upi") {
		t.Fatalf("change alert: %s", m)
	}
	payee["upi"] = "not a upi id"
	if res, _ := e.do(t, "PUT", "/api/payee", payee, true); res.StatusCode != 400 {
		t.Fatalf("bad UPI ID accepted: %d", res.StatusCode)
	}
	doc := map[string]any{"to": map[string]any{"name": "Tallyfield", "state": "27 Maharashtra"}, "supply": "27 Maharashtra", "upi": true,
		"items": []any{map[string]any{"name": "Meta ads", "qty": 1, "rate": 20000, "gst": 18}}, "words": true}
	raw, _ := json.Marshal(doc)
	resp, inv := e.do(t, "POST", "/api/c/inv", map[string]any{"number": "INV-2026-001", "client": "Tallyfield", "cur": "INR", "status": "Sent",
		"issued": "2026-12-01", "due": "2026-12-16", "amount": 1, "doc": string(raw)}, true)
	if resp.StatusCode != 201 || inv["amount"].(float64) != 23600 || inv["kind"] != "Invoice" {
		t.Fatalf("create: %d %v", resp.StatusCode, inv)
	}
	id := inv["_id"].(string)
	// A part payment, then the rest with TDS: Partially paid, then Paid.
	doc["payments"] = []any{map[string]any{"date": "2026-12-05", "amount": 10000}}
	raw, _ = json.Marshal(doc)
	inv["doc"] = string(raw)
	_, up := e.do(t, "PUT", "/api/c/inv/"+id, inv, true)
	if up["status"] != "Partially paid" || up["paid"].(float64) != 10000 {
		t.Fatalf("part paid: %v", up)
	}
	doc["payments"] = append(doc["payments"].([]any), map[string]any{"date": "2026-12-09", "amount": 11600, "tds": 2000})
	raw, _ = json.Marshal(doc)
	up["doc"] = string(raw)
	_, up = e.do(t, "PUT", "/api/c/inv/"+id, up, true)
	if up["status"] != "Paid" || up["paidOn"] != "2026-12-09" {
		t.Fatalf("paid: %v", up)
	}

	// The client link shows the invoice without the payment notes; a wrong signature is refused.
	_, l := e.do(t, "GET", "/api/inv/"+id+"/link", nil, true)
	u := l["url"].(string)
	path := u[strings.Index(u, "/i/"):]
	res, err := http.Get(e.srv.URL + path)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("client page: %v %v", err, res)
	}
	res.Body.Close()
	parts := strings.Split(path, "/")
	res, _ = http.Get(e.srv.URL + "/api/public/inv/" + parts[2] + "/" + parts[3])
	var pub map[string]any
	json.NewDecoder(res.Body).Decode(&pub)
	res.Body.Close()
	tot := pub["totals"].(map[string]any)
	if tot["igst"].(float64) != 3600 || pub["status"] != "Paid" || pub["doc"].(map[string]any)["payments"] != nil || pub["biz"].(map[string]any)["accNo"] != nil || pub["biz"].(map[string]any)["upi"] != "aftermorphe@upi" {
		t.Fatalf("public: %v", pub)
	}
	if res, _ := http.Get(e.srv.URL + "/api/public/inv/" + parts[2] + "/bad"); res.StatusCode != 404 {
		t.Fatalf("bad signature: %d", res.StatusCode)
	}
}

func TestQuotationAcceptAndNumbers(t *testing.T) {
	e := setup(t)
	e.login(t)
	_, q := e.do(t, "POST", "/api/c/inv", map[string]any{"number": "QUO-2026-004", "kind": "Quotation", "client": "Minted", "status": "Sent", "cur": "USD",
		"doc": `{"to":{"name":"Minted","country":"USA"},"supply":"96 Outside India","items":[{"name":"Website","qty":1,"rate":1200,"gst":18}]}`}, true)
	if q["amount"].(float64) != 1200 {
		t.Fatalf("export quote: %v", q)
	}
	_, l := e.do(t, "GET", "/api/inv/"+q["_id"].(string)+"/link", nil, true)
	u := l["url"].(string)
	parts := strings.Split(u[strings.Index(u, "/i/"):], "/")
	res, _ := http.Post(e.srv.URL+"/api/public/inv/"+parts[2]+"/"+parts[3]+"/respond", "application/json", bytes.NewBufferString(`{"accept":true}`))
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	if out["status"] != "Accepted" {
		t.Fatalf("accept: %v", out)
	}
	_, sum := e.do(t, "GET", "/api/inv/summary", nil, true)
	next := sum["next"].(map[string]any)
	if next["Quotation"] != "QUO-"+time.Now().Format("2006")+"-005" && time.Now().Year() == 2026 {
		t.Fatalf("next: %v", next)
	}
	if next["Invoice"] != "INV-"+time.Now().Format("2006")+"-001" {
		t.Fatalf("next invoice: %v", next)
	}
}
