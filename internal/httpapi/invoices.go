package httpapi

// Invoices, quotations and proformas. The page in Studio builds the
// document; on every save the server works out the totals from its details
// (so the amount, the money received and Paid / Partially paid always match
// the line items and payments), and a signed link shows the client a
// read-only copy they can print, pay by UPI, or accept (quotations).

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/invoice"
)

// bizRec is the agency's own details for invoices (the first Business details record).
func (s *server) bizRec() coll.Rec {
	list, _ := s.Coll.List("biz")
	if len(list) == 0 {
		return coll.Rec{"name": "Aftermorphe", "state": "19 West Bengal"}
	}
	return list[0]
}

func bizState(b coll.Rec) string {
	if st := str(b["state"]); st != "" {
		return st
	}
	return "19 West Bengal"
}

// prepInvoice fills in what follows from an invoice's details: the amount,
// the money received, Paid / Partially paid and the date it was paid.
func (s *server) prepInvoice(rec coll.Rec) error {
	raw := str(rec["doc"])
	if strings.TrimSpace(raw) == "" {
		return nil // an invoice entered by amount only
	}
	d, err := invoice.Parse(raw)
	if err != nil {
		return fmt.Errorf("invoice details aren't valid: %w", err)
	}
	cur := str(rec["cur"])
	if cur == "" {
		cur = "INR"
	}
	t := invoice.Compute(d, bizState(s.bizRec()), cur)
	rec["amount"] = t.Total
	rec["paid"] = t.Received
	if str(rec["kind"]) == "" {
		rec["kind"] = "Invoice"
	}
	if str(rec["kind"]) != "Invoice" {
		return nil
	}
	switch status := str(rec["status"]); {
	case status == "Cancelled":
	case t.Total > 0 && t.Received >= t.Total:
		rec["status"] = "Paid"
		last := ""
		for _, p := range d.Payments {
			if p.Date > last {
				last = p.Date
			}
		}
		if last != "" {
			rec["paidOn"] = last
		} else if str(rec["paidOn"]) == "" {
			rec["paidOn"] = time.Now().In(ist).Format("2006-01-02")
		}
	case t.Received > 0:
		rec["status"] = "Partially paid"
		rec["paidOn"] = ""
	case status == "Paid" || status == "Partially paid":
		if len(d.Payments) > 0 || status == "Partially paid" {
			rec["status"] = "Sent" // payments were removed
			rec["paidOn"] = ""
		}
	}
	return nil
}

// ---- client links ----

func (s *server) invSig(id string) string {
	m := hmac.New(sha256.New, s.Sessions.Secret)
	fmt.Fprintf(m, "invoice|%s", id)
	return hex.EncodeToString(m.Sum(nil))[:32]
}

func (s *server) invLink(id string) string {
	return strings.TrimRight(s.PublicURL, "/") + "/i/" + id + "/" + s.invSig(id)
}

func (s *server) invByID(id string) (coll.Rec, bool) {
	list, _ := s.Coll.List("inv")
	for _, r := range list {
		if str(r["_id"]) == id {
			return r, true
		}
	}
	return nil, false
}

// invLinkGet: GET /api/inv/{id}/link
func (s *server) invLinkGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.invByID(id); !ok {
		writeErr(w, http.StatusNotFound, "No such invoice.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": s.invLink(id)})
}

func (s *server) invPublicOK(w http.ResponseWriter, r *http.Request) (coll.Rec, bool) {
	id, sig := r.PathValue("id"), r.PathValue("sig")
	rec, ok := s.invByID(id)
	if !ok || !hmac.Equal([]byte(sig), []byte(s.invSig(id))) || str(rec["status"]) == "Cancelled" {
		writeErr(w, http.StatusNotFound, "This link isn't valid any more.")
		return nil, false
	}
	return rec, true
}

// invPage: GET /i/{id}/{sig} is the client's copy (the page loads the data below).
func (s *server) invPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.invPublicOK(w, r); !ok {
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex")
	s.site.serve(w, r, "invoice.html")
}

var bizPublic = []string{"name", "address", "city", "state", "pin", "gstin", "pan", "email", "phone", "signatory"}

// invPublicData: GET /api/public/inv/{id}/{sig}. A sent invoice shows its
// frozen version with the payments ledger's totals, and the payee from the
// payments database; a draft shows what's in Notion and can't be paid.
func (s *server) invPublicData(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.invPublicOK(w, r)
	if !ok {
		return
	}
	biz := s.bizRec()
	pub := map[string]any{}
	for _, k := range bizPublic {
		if v := str(biz[k]); v != "" {
			pub[k] = v
		}
	}
	du, payOK := s.payable(r.Context(), rec)
	if !du.OK {
		var err error
		if du, err = s.dueOf(r.Context(), str(rec["_id"])); err != nil {
			writeErr(w, http.StatusBadGateway, "This invoice can't be shown right now. Please try again in a minute.")
			return
		}
	}
	var d invoice.Doc
	var t invoice.Totals
	number, kind, cur, issued, dueOn := str(rec["number"]), invKind(rec), invCur(rec), str(rec["issued"]), str(rec["due"])
	status := str(rec["status"])
	if du.OK {
		d, t = du.Doc.Doc, du.Totals
		number, kind, cur, issued, dueOn = du.Doc.Number, du.Doc.Kind, du.Doc.Cur, du.Doc.Issued, du.Doc.Due
		if kind == "Invoice" && status != "Cancelled" {
			switch {
			case t.Total > 0 && t.Balance <= 0:
				status = "Paid"
			case t.Received > 0:
				status = "Partially paid"
			case status == "Paid" || status == "Partially paid":
				status = "Sent"
			}
		}
	} else {
		if status != "Draft" && freezable(rec) {
			s.Log.Warn("sent invoice has no frozen version yet; showing Notion's copy without payment", "invoice", number)
		}
		d, _ = invoice.Parse(str(rec["doc"]))
		d.Payments = nil
		t = invoice.Compute(d, bizState(biz), cur)
	}
	py := s.payeePublic(r.Context())
	if d.Bank {
		for k, v := range map[string]string{"bank": py.Bank, "accName": py.AccountName, "accNo": py.AccountNo, "ifsc": py.IFSC, "swift": py.SWIFT} {
			if v != "" {
				pub[k] = v
			}
		}
	}
	if d.UPI && py.UPI != "" {
		pub["upi"] = py.UPI
		if py.UPIName != "" {
			pub["upiName"] = py.UPIName
		}
	}
	if status == "Sent" || status == "Partially paid" {
		if dueOn != "" && dueOn < time.Now().In(ist).Format("2006-01-02") {
			status = "Overdue"
		}
	}
	d.Payments = nil // the client sees the total received, not the agency's payment notes
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"number": number, "kind": kind, "status": status, "cur": cur,
		"issued": issued, "due": dueOn, "doc": d, "totals": t, "biz": pub,
		"pay": s.payInfo(du, payOK),
	})
	// First open by the client: note it (not for the agency's own preview).
	if str(rec["viewed"]) == "" && s.user(r) == "" && status != "Draft" {
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
			defer cancel()
			cur, ok := s.invByID(id)
			if !ok {
				return
			}
			up := coll.Rec{}
			for k, v := range cur {
				if !strings.HasPrefix(k, "_") {
					up[k] = v
				}
			}
			up["viewed"] = time.Now().In(ist).Format("2006-01-02")
			if _, err := s.Coll.Update(ctx, "inv", id, up); err != nil {
				s.Log.Warn("invoice view not saved", "err", err)
			}
		}(str(rec["_id"]))
	}
}

// invRespond: POST /api/public/inv/{id}/{sig}/respond {accept} lets the
// client accept or decline a quotation from its link.
func (s *server) invRespond(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.invPublicOK(w, r)
	if !ok {
		return
	}
	if str(rec["kind"]) != "Quotation" {
		writeErr(w, http.StatusBadRequest, "Only quotations can be accepted.")
		return
	}
	if st := str(rec["status"]); st != "Sent" && st != "Accepted" && st != "Declined" {
		writeErr(w, http.StatusBadRequest, "This quotation isn't open for a reply.")
		return
	}
	var in struct {
		Accept bool `json:"accept"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	up := coll.Rec{}
	for k, v := range rec {
		if !strings.HasPrefix(k, "_") {
			up[k] = v
		}
	}
	up["status"] = map[bool]string{true: "Accepted", false: "Declined"}[in.Accept]
	if _, err := s.Coll.Update(r.Context(), "inv", str(rec["_id"]), up); err != nil {
		s.collErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": str(up["status"])})
}

// invNextNumber suggests the next number for a kind, e.g. INV-2026-007.
func invNextNumber(list []coll.Rec, kind string, now time.Time) string {
	prefix := map[string]string{"Quotation": "QUO", "Proforma": "PRO"}[kind]
	if prefix == "" {
		prefix = "INV"
	}
	p := fmt.Sprintf("%s-%d-", prefix, now.Year())
	n := 0
	for _, r := range list {
		num := str(r["number"])
		if strings.HasPrefix(num, p) {
			var k int
			_, _ = fmt.Sscanf(num[len(p):], "%d", &k)
			n = max(n, k)
		}
	}
	return fmt.Sprintf("%s%03d", p, n+1)
}

// invAgeing buckets the unpaid balance of sent invoices by days past due.
func invAgeing(list []coll.Rec, today string) []map[string]any {
	b := []map[string]any{{"label": "Not due yet"}, {"label": "1–15 days"}, {"label": "16–30 days"}, {"label": "31–60 days"}, {"label": "60+ days"}}
	for i := range b {
		b[i]["INR"], b[i]["USD"], b[i]["count"] = 0.0, 0.0, 0
	}
	t, _ := time.Parse("2006-01-02", today)
	for _, r := range list {
		st := str(r["status"])
		if str(r["kind"]) != "" && str(r["kind"]) != "Invoice" || (st != "Sent" && st != "Partially paid") {
			continue
		}
		amt, _ := r["amount"].(float64)
		paid, _ := r["paid"].(float64)
		bal := amt - paid
		if bal <= 0 {
			continue
		}
		i := 0
		if due, err := time.Parse("2006-01-02", str(r["due"])); err == nil && t.After(due) {
			days := int(t.Sub(due).Hours() / 24)
			switch {
			case days <= 15:
				i = 1
			case days <= 30:
				i = 2
			case days <= 60:
				i = 3
			default:
				i = 4
			}
		}
		cur := str(r["cur"])
		if cur != "USD" {
			cur = "INR"
		}
		b[i][cur] = b[i][cur].(float64) + bal
		b[i]["count"] = b[i]["count"].(int) + 1
	}
	return b
}

// invSummary: GET /api/inv/summary gives next numbers and the ageing of what's owed.
func (s *server) invSummary(w http.ResponseWriter, r *http.Request) {
	list, err := s.listColl(r.Context(), "inv")
	if err != nil {
		s.collErr(w, err)
		return
	}
	now := time.Now().In(ist)
	next := map[string]string{}
	for _, k := range coll.InvoiceKinds {
		var same []coll.Rec
		for _, x := range list {
			kk := str(x["kind"])
			if kk == "" {
				kk = "Invoice"
			}
			if kk == k {
				same = append(same, x)
			}
		}
		next[k] = invNextNumber(same, k, now)
	}
	writeJSON(w, http.StatusOK, map[string]any{"next": next, "ageing": invAgeing(list, now.Format("2006-01-02")), "states": coll.IndianStates, "bizState": bizState(s.bizRec())})
}
