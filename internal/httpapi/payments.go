package httpapi

// Online payments for invoices through Razorpay. The client's invoice link
// shows "Pay online" when Razorpay is connected; Studio creates an order for
// the balance due, Razorpay Checkout takes the payment, and Studio checks
// the signature, reads the payment back from Razorpay and records it on the
// invoice (once, keyed by the payment ID). A webhook does the same, so a
// payment is recorded even if the client closes the page straight away.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/invoice"
	"github.com/aftermorphe/aftermorphe-studio/internal/razorpay"
)

// payable says whether an invoice can be paid online now, and how much.
func (s *server) payable(rec coll.Rec) (invoice.Doc, invoice.Totals, bool) {
	d, err := invoice.Parse(str(rec["doc"]))
	if err != nil || strings.TrimSpace(str(rec["doc"])) == "" {
		return d, invoice.Totals{}, false
	}
	t := invoice.Compute(d, bizState(s.bizRec()), str(rec["cur"]))
	st := str(rec["status"])
	ok := s.Razorpay.Ready() && !d.NoOnline && str(rec["kind"]) == "Invoice" && t.Balance >= 1 &&
		st != "Draft" && st != "Cancelled" && st != "Paid"
	return d, t, ok
}

// payInfo is what the invoice page needs to show the button.
func (s *server) payInfo(rec coll.Rec) map[string]any {
	_, t, ok := s.payable(rec)
	if !ok {
		return nil
	}
	return map[string]any{"amount": t.Balance, "test": !s.Razorpay.Live()}
}

// POST /api/public/inv/{id}/{sig}/pay: an order for the balance due.
func (s *server) invPayStart(w http.ResponseWriter, r *http.Request) {
	if !s.payLimit.Allow(s.clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "Too many attempts. Please wait a minute and try again.")
		return
	}
	rec, ok := s.invPublicOK(w, r)
	if !ok {
		return
	}
	d, t, ok := s.payable(rec)
	if !ok {
		writeErr(w, http.StatusBadRequest, "This invoice can't be paid online right now.")
		return
	}
	cur := strings.ToUpper(str(rec["cur"]))
	if cur == "" {
		cur = "INR"
	}
	id := str(rec["_id"])
	o, err := s.Razorpay.CreateOrder(r.Context(), razorpay.Minor(t.Balance, cur), cur, str(rec["number"]), map[string]string{"invoice": id, "number": str(rec["number"])})
	if err != nil {
		s.Log.Warn("razorpay order failed", "invoice", id, "err", err)
		msg := "Online payment isn't available right now. Please use the bank or UPI details on the invoice."
		var re *razorpay.Error
		if errors.As(err, &re) && cur != "INR" && strings.Contains(strings.ToLower(re.Description), "currency") {
			msg = "Online payment in " + cur + " isn't enabled for this account yet. Please use the bank details on the invoice."
		}
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	biz := s.bizRec()
	name := str(biz["name"])
	if name == "" {
		name = "Aftermorphe"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key": s.Razorpay.KeyID(), "order": o.ID, "amount": o.Amount, "currency": o.Currency,
		"name": name, "description": strings.TrimSpace(str(rec["kind"]) + " " + str(rec["number"])),
		"prefill": map[string]string{"name": d.To.Name, "email": d.To.Email, "contact": d.To.Phone},
	})
}

// POST /api/public/inv/{id}/{sig}/paid {razorpay_order_id, razorpay_payment_id, razorpay_signature}
func (s *server) invPayDone(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.invPublicOK(w, r)
	if !ok {
		return
	}
	var in struct {
		Order     string `json:"razorpay_order_id"`
		Payment   string `json:"razorpay_payment_id"`
		Signature string `json:"razorpay_signature"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if !s.Razorpay.VerifyCheckout(in.Order, in.Payment, in.Signature) {
		writeErr(w, http.StatusBadRequest, "We couldn't confirm this payment. If money left your account, it will be recorded within a few minutes, or reply to the invoice email.")
		return
	}
	p, err := s.Razorpay.Payment(r.Context(), in.Payment)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "Payment received. We'll confirm it on the invoice in a few minutes.")
		return
	}
	if p.OrderID != in.Order {
		writeErr(w, http.StatusBadRequest, "That payment doesn't belong to this invoice.")
		return
	}
	if _, err := s.recordPayment(r.Context(), str(rec["_id"]), p); err != nil {
		s.Log.Warn("razorpay payment not recorded", "invoice", str(rec["_id"]), "payment", p.ID, "err", err)
		writeErr(w, http.StatusBadGateway, "Payment received. We'll confirm it on the invoice shortly.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// recordPayment adds a Razorpay payment to its invoice, once. An authorised
// payment is captured first (for accounts without auto-capture).
func (s *server) recordPayment(ctx context.Context, invID string, p razorpay.Payment) (bool, error) {
	if p.Status == "authorized" {
		c, err := s.Razorpay.Capture(ctx, p)
		if err != nil {
			return false, fmt.Errorf("capture: %w", err)
		}
		p.Status = c.Status
	}
	if p.Status != "captured" {
		return false, fmt.Errorf("payment is %s", p.Status)
	}
	s.payMu.Lock()
	defer s.payMu.Unlock()
	rec, ok := s.invByID(invID)
	if !ok {
		return false, errors.New("no such invoice")
	}
	d, err := invoice.Parse(str(rec["doc"]))
	if err != nil {
		return false, err
	}
	for _, x := range d.Payments {
		if x.Ref == p.ID {
			return false, nil // already recorded
		}
	}
	cur := str(rec["cur"])
	if cur == "" {
		cur = "INR"
	}
	if !strings.EqualFold(p.Currency, cur) {
		return false, fmt.Errorf("payment in %s for a %s invoice", p.Currency, cur)
	}
	when := time.Now().In(ist)
	if p.Created > 0 {
		when = time.Unix(p.Created, 0).In(ist)
	}
	method := "Razorpay"
	if p.Method != "" {
		name := map[string]string{"upi": "UPI", "card": "card", "netbanking": "netbanking", "wallet": "wallet", "emi": "EMI"}[p.Method]
		if name == "" {
			name = p.Method
		}
		method += " (" + name + ")"
	}
	d.Payments = append(d.Payments, invoice.Payment{Date: when.Format("2006-01-02"), Amount: razorpay.Major(p.Amount, cur), Method: method, Ref: p.ID})
	raw, err := json.Marshal(d)
	if err != nil {
		return false, err
	}
	up := coll.Rec{}
	for k, v := range rec {
		if !strings.HasPrefix(k, "_") {
			up[k] = v
		}
	}
	up["doc"] = string(raw)
	if err := s.prepInvoice(up); err != nil {
		return false, err
	}
	if _, err := s.Coll.Update(ctx, "inv", invID, up); err != nil {
		return false, err
	}
	s.Log.Info("razorpay payment recorded", "invoice", str(rec["number"]), "payment", p.ID, "amount", razorpay.Major(p.Amount, cur), "currency", cur)
	return true, nil
}

// POST /api/public/razorpay/webhook (events payment.captured, order.paid)
func (s *server) razorpayWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if !s.Razorpay.VerifyWebhook(body, r.Header.Get("X-Razorpay-Signature")) {
		writeErr(w, http.StatusUnauthorized, "bad signature")
		return
	}
	var ev struct {
		Event   string `json:"event"`
		Payload struct {
			Payment struct {
				Entity razorpay.Payment `json:"entity"`
			} `json:"payment"`
			Order struct {
				Entity razorpay.Order `json:"entity"`
			} `json:"order"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if ev.Event != "payment.captured" && ev.Event != "order.paid" {
		writeJSON(w, http.StatusOK, map[string]string{"ignored": ev.Event})
		return
	}
	p := ev.Payload.Payment.Entity
	inv := p.Notes["invoice"]
	if inv == "" {
		inv = ev.Payload.Order.Entity.Notes["invoice"]
	}
	if inv == "" && p.OrderID != "" {
		// Payment notes are usually empty with Checkout: read the order's.
		if o, err := s.Razorpay.Order(r.Context(), p.OrderID); err == nil {
			inv = o.Notes["invoice"]
		} else {
			writeErr(w, http.StatusBadGateway, "couldn't read the order") // Razorpay retries
			return
		}
	}
	if inv == "" || p.ID == "" {
		writeJSON(w, http.StatusOK, map[string]string{"ignored": "not an invoice payment"})
		return
	}
	if _, ok := s.invByID(inv); !ok {
		writeJSON(w, http.StatusOK, map[string]string{"ignored": "unknown invoice"})
		return
	}
	if _, err := s.recordPayment(r.Context(), inv, p); err != nil {
		s.Log.Warn("razorpay webhook: payment not recorded", "invoice", inv, "payment", p.ID, "err", err)
		writeErr(w, http.StatusInternalServerError, "not recorded") // Razorpay retries
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// GET /api/payments/status: whether online payment is set up.
func (s *server) paymentsStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"razorpay": map[string]bool{"ready": s.Razorpay.Ready(), "live": s.Razorpay.Live(),
		"webhook": s.Razorpay.WebhookSecret != nil && strings.TrimSpace(s.Razorpay.WebhookSecret()) != ""}})
}
