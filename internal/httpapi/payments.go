package httpapi

// Online payments for invoices through Razorpay. The client's invoice link
// offers "Pay online" (Razorpay Checkout) and, for rupee invoices, a
// single-use UPI QR code for the exact balance. Both are created here and
// saved in the payments database, and a payment is accepted only when
// Razorpay confirms it was captured against one of them, in the same
// currency and for the same amount. Checkout's reply and the webhook both
// record it (once, keyed by the Razorpay payment ID), so a payment is kept
// even if the client closes the page straight away.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/invoice"
	"github.com/aftermorphe/aftermorphe-studio/internal/ledger"
	"github.com/aftermorphe/aftermorphe-studio/internal/razorpay"
)

// due is what a sent invoice asks for now: its frozen version, the totals
// with the ledger's payments, and the payments.
type due struct {
	V      ledger.Version
	Doc    pubDoc
	Totals invoice.Totals
	Pays   []ledger.Payment
	OK     bool // there is a version
}

func (s *server) dueOf(ctx context.Context, id string) (due, error) {
	v, pd, ok := s.sent(ctx, id)
	if !ok {
		return due{}, nil
	}
	list, err := s.Ledger.Payments(ctx, id)
	if err != nil {
		return due{}, err
	}
	d := pd.Doc
	d.Payments = docPayments(list)
	t := invoice.Compute(d, bizState(s.bizRec()), pd.Cur)
	t.Total = v.Total // the frozen total is the one owed
	t.Received = ledger.Received(list, pd.Cur)
	t.Balance = ledger.Round(t.Total - t.Received)
	return due{V: v, Doc: pd, Totals: t, Pays: list, OK: true}, nil
}

// payable says whether an invoice can be paid online now.
func (s *server) payable(ctx context.Context, rec coll.Rec) (due, bool) {
	st := str(rec["status"])
	if !s.Razorpay.Ready() || !s.Ledger.Durable() || st == "Draft" || st == "Cancelled" {
		return due{}, false
	}
	du, err := s.dueOf(ctx, str(rec["_id"]))
	if err != nil {
		s.Log.Error("payments database", "err", err)
		return due{}, false
	}
	ok := du.OK && !du.Doc.Doc.NoOnline && du.Doc.Kind == "Invoice" && du.Totals.Balance >= 1
	return du, ok
}

// payInfo is what the invoice page needs to show the button and the QR code.
func (s *server) payInfo(du due, ok bool) map[string]any {
	if !ok {
		return nil
	}
	return map[string]any{"amount": du.Totals.Balance, "test": !s.Razorpay.Live(), "qr": strings.EqualFold(du.V.Currency, "INR")}
}

func (s *server) bizName() string {
	if n := str(s.bizRec()["name"]); n != "" {
		return n
	}
	return "Aftermorphe"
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
	du, ok := s.payable(r.Context(), rec)
	if !ok {
		writeErr(w, http.StatusBadRequest, "This invoice can't be paid online right now.")
		return
	}
	cur := du.V.Currency
	amount := razorpay.Minor(du.Totals.Balance, cur)
	o, err := s.Razorpay.CreateOrder(r.Context(), amount, cur, du.V.Number, map[string]string{"invoice": du.V.InvoiceID, "number": du.V.Number, "version": du.V.ID})
	if err != nil {
		s.Log.Warn("razorpay order failed", "invoice", du.V.InvoiceID, "err", err)
		msg := "Online payment isn't available right now. Please use the bank or UPI details on the invoice."
		var re *razorpay.Error
		if errors.As(err, &re) && cur != "INR" && strings.Contains(strings.ToLower(re.Description), "currency") {
			msg = "Online payment in " + cur + " isn't enabled for this account yet. Please use the bank details on the invoice."
		}
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	if o.Amount != amount || !strings.EqualFold(o.Currency, cur) {
		s.Log.Error("razorpay order doesn't match what was asked", "order", o.ID, "amount", o.Amount, "want", amount)
		writeErr(w, http.StatusBadGateway, "Online payment isn't available right now. Please try again.")
		return
	}
	if err := s.Ledger.AddOrder(r.Context(), ledger.Order{ID: o.ID, Kind: "order", VersionID: du.V.ID, AmountMinor: o.Amount, Currency: cur}); err != nil {
		s.Log.Error("order not saved", "order", o.ID, "err", err)
		writeErr(w, http.StatusBadGateway, "Online payment isn't available right now. Please try again in a minute.")
		return
	}
	d := du.Doc.Doc
	writeJSON(w, http.StatusOK, map[string]any{
		"key": s.Razorpay.KeyID(), "order": o.ID, "amount": o.Amount, "currency": o.Currency,
		"name": s.bizName(), "description": strings.TrimSpace(du.Doc.Kind + " " + du.V.Number),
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
	_, v, err := s.Ledger.Order(r.Context(), in.Order)
	if err != nil || v.InvoiceID != str(rec["_id"]) {
		writeErr(w, http.StatusBadRequest, "That payment doesn't belong to this invoice.")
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
	if _, err := s.recordPayment(r.Context(), p, in.Order, "Razorpay Checkout"); err != nil {
		s.Log.Warn("razorpay payment not recorded", "invoice", logStr(str(rec["_id"])), "payment", logStr(p.ID), "err", logErr(err))
		writeErr(w, http.StatusBadGateway, "Payment received. We'll confirm it on the invoice shortly.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func methodName(m string) string {
	name := map[string]string{"upi": "UPI", "card": "card", "netbanking": "netbanking", "wallet": "wallet", "emi": "EMI"}[m]
	if name == "" {
		name = m
	}
	if name == "" {
		return "Razorpay"
	}
	return "Razorpay (" + name + ")"
}

// recordPayment records a Razorpay payment against the order or QR code
// Studio created for it. It refuses one for another amount or currency.
func (s *server) recordPayment(ctx context.Context, p razorpay.Payment, orderID, by string) (bool, error) {
	o, v, err := s.Ledger.Order(ctx, orderID)
	if err != nil {
		return false, fmt.Errorf("order %s: %w", orderID, err)
	}
	if !strings.EqualFold(p.Currency, o.Currency) || p.Amount != o.AmountMinor {
		s.Log.Error("razorpay payment doesn't match its order", "payment", p.ID, "order", o.ID, "amount", p.Amount, "currency", p.Currency, "want", o.AmountMinor, "wantCurrency", o.Currency)
		s.alert("Payment didn't match its invoice", fmt.Sprintf("Razorpay payment %s (%d %s) arrived for order %s of invoice %s, which was for %d %s. It was not recorded. Check it in the Razorpay dashboard.",
			p.ID, p.Amount, p.Currency, o.ID, v.Number, o.AmountMinor, o.Currency))
		return false, errors.New("payment doesn't match its order")
	}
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
	when := time.Now()
	if p.Created > 0 {
		when = time.Unix(p.Created, 0)
	}
	_, added, err := s.Ledger.AddPayment(ctx, ledger.Payment{InvoiceID: v.InvoiceID, VersionID: v.ID, Kind: ledger.KindPayment, Provider: ledger.Razorpay,
		Ref: p.ID, OrderRef: o.ID, Amount: razorpay.Major(p.Amount, o.Currency), Currency: o.Currency, Method: methodName(p.Method), PaidAt: when, RecordedBy: by})
	if err != nil {
		return false, err
	}
	if added {
		s.Log.Info("razorpay payment recorded", "invoice", v.Number, "payment", p.ID, "amount", razorpay.Major(p.Amount, o.Currency), "currency", o.Currency)
	}
	if err := s.mirror(ctx, v.InvoiceID); err != nil {
		s.Log.Warn("payment not copied to Notion yet", "invoice", v.Number, "err", err)
	}
	return added, nil
}

// ---- QR codes ----

const qrLife = 24 * time.Hour

// POST /api/public/inv/{id}/{sig}/qr: a single-use UPI QR code for the
// balance due, made by Razorpay. The same code is reused while it's valid.
func (s *server) invQR(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.invPublicOK(w, r)
	if !ok {
		return
	}
	du, ok := s.payable(r.Context(), rec)
	if !ok || !strings.EqualFold(du.V.Currency, "INR") {
		writeErr(w, http.StatusBadRequest, "There's no QR code for this invoice.")
		return
	}
	amount := razorpay.Minor(du.Totals.Balance, "INR")
	now := time.Now()
	o, found, err := s.Ledger.OpenQR(r.Context(), du.V.ID, amount, now)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "The QR code isn't available right now.")
		return
	}
	if !found {
		if !s.payLimit.Allow(s.clientIP(r)) {
			writeErr(w, http.StatusTooManyRequests, "Too many attempts. Please wait a minute and try again.")
			return
		}
		q, err := s.Razorpay.CreateQR(r.Context(), amount, s.bizName(), strings.TrimSpace(du.Doc.Kind+" "+du.V.Number), now.Add(qrLife),
			map[string]string{"invoice": du.V.InvoiceID, "number": du.V.Number, "version": du.V.ID})
		if err != nil {
			s.Log.Warn("razorpay QR failed", "invoice", du.V.InvoiceID, "err", err)
			writeErr(w, http.StatusBadGateway, "The QR code isn't available right now. Use Pay online instead.")
			return
		}
		if q.ID == "" || q.Amount != amount || !q.Fixed || q.Usage != "single_use" {
			s.Log.Error("razorpay QR isn't what was asked", "qr", q.ID, "amount", q.Amount, "fixed", q.Fixed, "usage", q.Usage)
			writeErr(w, http.StatusBadGateway, "The QR code isn't available right now. Use Pay online instead.")
			return
		}
		o = ledger.Order{ID: q.ID, Kind: "qr", VersionID: du.V.ID, AmountMinor: amount, Currency: "INR", ExpiresAt: now.Add(qrLife)}
		if err := s.Ledger.AddOrder(r.Context(), o); err != nil {
			s.Log.Error("QR not saved", "qr", q.ID, "err", err)
			writeErr(w, http.StatusBadGateway, "The QR code isn't available right now.")
			return
		}
		s.qrImages.put(q.ID, q.ImageURL)
	}
	base := "/api/public/inv/" + r.PathValue("id") + "/" + r.PathValue("sig")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"image": base + "/qr/" + o.ID + ".png", "amount": razorpay.Major(o.AmountMinor, "INR"),
		"until": o.ExpiresAt.In(ist).Format("2 Jan 2006, 3:04 pm")})
}

// GET /api/public/inv/{id}/{sig}/qr/{qr}.png serves the QR image. It comes
// from Razorpay through Studio, so the page never shows an image from
// anywhere else, and only for a code made for this invoice.
func (s *server) invQRImage(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.invPublicOK(w, r)
	if !ok {
		return
	}
	id := strings.TrimSuffix(r.PathValue("qr"), ".png")
	o, v, err := s.Ledger.Order(r.Context(), id)
	if err != nil || o.Kind != "qr" || v.InvoiceID != str(rec["_id"]) {
		http.NotFound(w, r)
		return
	}
	img, ctype, err := s.qrImages.get(r.Context(), s, id)
	if err != nil {
		s.Log.Warn("QR image", "qr", id, "err", err)
		http.Error(w, "QR image unavailable", http.StatusBadGateway)
		return
	}
	if !strings.HasPrefix(ctype, "image/") || strings.Contains(ctype, "svg") {
		ctype = "image/png" // only ever serve it as a raster image
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(img) // #nosec G705 -- raster image bytes with an image/* type and nosniff
}

// qrCache keeps QR images (and the Razorpay image link) for a while.
type qrCache struct {
	mu   sync.Mutex
	urls map[string]string
	imgs map[string]qrImg
}

type qrImg struct {
	b     []byte
	ctype string
	at    time.Time
}

func (c *qrCache) put(id, url string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.urls == nil {
		c.urls = map[string]string{}
	}
	c.urls[id] = url
}

func (c *qrCache) get(ctx context.Context, s *server, id string) ([]byte, string, error) {
	c.mu.Lock()
	if im, ok := c.imgs[id]; ok && time.Since(im.at) < qrLife {
		c.mu.Unlock()
		return im.b, im.ctype, nil
	}
	url := c.urls[id]
	c.mu.Unlock()
	if url == "" {
		q, err := s.Razorpay.GetQR(ctx, id)
		if err != nil {
			return nil, "", err
		}
		url = q.ImageURL
	}
	if !strings.HasPrefix(url, "https://") {
		return nil, "", errors.New("no image link")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	hc := s.Razorpay.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	ctype := res.Header.Get("Content-Type")
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(ctype, "image/") {
		return nil, "", fmt.Errorf("image link answered %d %s", res.StatusCode, ctype)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return nil, "", err
	}
	c.mu.Lock()
	if c.imgs == nil {
		c.imgs = map[string]qrImg{}
	}
	if len(c.imgs) > 500 {
		c.imgs = map[string]qrImg{}
	}
	c.imgs[id] = qrImg{b: b, ctype: ctype, at: time.Now()}
	c.mu.Unlock()
	return b, ctype, nil
}

// ---- webhook ----

// POST /api/public/razorpay/webhook (events payment.captured, order.paid, qr_code.credited)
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
			QR struct {
				Entity razorpay.QR `json:"entity"`
			} `json:"qr_code"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if ev.Event != "payment.captured" && ev.Event != "order.paid" && ev.Event != "qr_code.credited" {
		writeJSON(w, http.StatusOK, map[string]string{"ignored": ev.Event})
		return
	}
	eid := r.Header.Get("X-Razorpay-Event-Id")
	if eid == "" {
		h := sha256.Sum256(body)
		eid = "sha256:" + hex.EncodeToString(h[:])
	}
	fresh, err := s.Ledger.WebhookSeen(r.Context(), eid, ev.Event, true, body)
	if err != nil {
		s.Log.Error("payments database", "err", err)
		writeErr(w, http.StatusInternalServerError, "try again") // Razorpay retries
		return
	}
	if !fresh {
		writeJSON(w, http.StatusOK, map[string]bool{"duplicate": true})
		return
	}
	res, err := s.webhookPayment(r.Context(), ev.Event, ev.Payload.Payment.Entity, ev.Payload.QR.Entity.ID)
	if err != nil {
		_ = s.Ledger.WebhookDone(r.Context(), eid, err.Error())
		s.Log.Warn("razorpay webhook: payment not recorded", "event", logStr(ev.Event), "payment", logStr(ev.Payload.Payment.Entity.ID), "err", logErr(err))
		writeErr(w, http.StatusInternalServerError, "not recorded") // Razorpay retries
		return
	}
	_ = s.Ledger.WebhookDone(r.Context(), eid, "")
	writeJSON(w, http.StatusOK, map[string]string{"result": res})
}

func (s *server) webhookPayment(ctx context.Context, event string, p razorpay.Payment, qrID string) (string, error) {
	if p.ID == "" {
		return "no payment", nil
	}
	orderID := p.OrderID
	if event == "qr_code.credited" {
		orderID = qrID
	}
	if orderID == "" {
		return "not an invoice payment", nil // QR payments are recorded from qr_code.credited
	}
	if _, _, err := s.Ledger.Order(ctx, orderID); errors.Is(err, ledger.ErrNotFound) {
		return "not an order Studio made", nil
	} else if err != nil {
		return "", err
	}
	// Read the payment back from Razorpay rather than trusting the event.
	real, err := s.Razorpay.Payment(ctx, p.ID)
	if err != nil {
		return "", err
	}
	if event == "qr_code.credited" {
		if ok, err := s.qrHasPayment(ctx, qrID, p.ID); err != nil {
			return "", err
		} else if !ok {
			return "", fmt.Errorf("payment %s isn't on QR %s", p.ID, qrID)
		}
	} else if real.OrderID != orderID {
		return "", fmt.Errorf("payment %s isn't on order %s", p.ID, orderID)
	}
	if _, err := s.recordPayment(ctx, real, orderID, "Razorpay webhook"); err != nil {
		return "", err
	}
	return "recorded", nil
}

func (s *server) qrHasPayment(ctx context.Context, qrID, paymentID string) (bool, error) {
	list, err := s.Razorpay.QRPayments(ctx, qrID)
	if err != nil {
		return false, err
	}
	for _, p := range list {
		if p.ID == paymentID {
			return true, nil
		}
	}
	return false, nil
}

// GET /api/payments/status: whether online payment is set up.
func (s *server) paymentsStatus(w http.ResponseWriter, r *http.Request) {
	dbOK := s.Ledger.Ping(r.Context()) == nil
	writeJSON(w, http.StatusOK, map[string]any{
		"razorpay": map[string]bool{"ready": s.Razorpay.Ready(), "live": s.Razorpay.Live(),
			"webhook": s.Razorpay.WebhookSecret != nil && strings.TrimSpace(s.Razorpay.WebhookSecret()) != ""},
		"database": map[string]bool{"durable": s.Ledger.Durable(), "ok": dbOK},
	})
}

// GET /api/inv/{id}/ledger: the invoice's payments ledger and versions, for Studio.
func (s *server) invLedger(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	list, err := s.Ledger.Payments(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "The payments database isn't answering.")
		return
	}
	v, ok, _ := s.Ledger.Latest(r.Context(), id)
	out := map[string]any{"payments": list, "durable": s.Ledger.Durable()}
	if ok {
		out["version"] = map[string]any{"version": v.Version, "total": v.Total, "currency": v.Currency, "sentAt": v.SentAt, "sentBy": v.SentBy, "sha256": v.SHA256}
	}
	writeJSON(w, http.StatusOK, out)
}
