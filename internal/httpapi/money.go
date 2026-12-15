package httpapi

// The money side of invoices lives in the payments database (package
// ledger), not in Notion:
//
//   - where clients pay (UPI ID, bank account) is the payee row, changed only
//     here, with the Studio password, logged and emailed;
//   - each invoice the client can see is frozen as a hashed version when it
//     is saved in Studio, and the client's link and the amount they pay come
//     from that version, so an edit in Notion can't change what they're asked
//     to pay;
//   - every payment is a permanent ledger row. Online payments are accepted
//     only against an order or QR code Studio created, for its exact amount.
//
// Notion keeps a copy of the payments (with their ledger IDs) so the
// invoice list still shows what's paid; the ledger wins when they differ.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/auth"
	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/invoice"
	"github.com/aftermorphe/aftermorphe-studio/internal/ledger"
)

// pubDoc is what a client's link shows: the part of an invoice that is frozen.
type pubDoc struct {
	Number string      `json:"number"`
	Kind   string      `json:"kind"`
	Cur    string      `json:"cur"`
	Issued string      `json:"issued,omitempty"`
	Due    string      `json:"due,omitempty"`
	Doc    invoice.Doc `json:"doc"`
}

func invCur(rec coll.Rec) string {
	if c := strings.ToUpper(str(rec["cur"])); c != "" {
		return c
	}
	return "INR"
}

func invKind(rec coll.Rec) string {
	if k := str(rec["kind"]); k != "" {
		return k
	}
	return "Invoice"
}

// freezable says whether an invoice is one the client can see.
func freezable(rec coll.Rec) bool {
	st := str(rec["status"])
	return strings.TrimSpace(str(rec["doc"])) != "" && st != "Draft" && st != "Cancelled" && st != ""
}

// versionOf is the version an invoice record would freeze as.
func (s *server) versionOf(rec coll.Rec, by string) (ledger.Version, error) {
	d, err := invoice.Parse(str(rec["doc"]))
	if err != nil {
		return ledger.Version{}, err
	}
	d.Payments = nil // payments live in the ledger
	pd := pubDoc{Number: str(rec["number"]), Kind: invKind(rec), Cur: invCur(rec), Issued: str(rec["issued"]), Due: str(rec["due"]), Doc: d}
	raw, err := json.Marshal(pd)
	if err != nil {
		return ledger.Version{}, err
	}
	t := invoice.Compute(d, bizState(s.bizRec()), pd.Cur)
	return ledger.Version{InvoiceID: str(rec["_id"]), Number: pd.Number, Currency: pd.Cur, Total: t.Total, Doc: raw, SentBy: by}, nil
}

// freeze saves the invoice's current content as its latest version (when it
// changed). Drafts and cancelled invoices aren't frozen.
func (s *server) freeze(ctx context.Context, rec coll.Rec, by string) {
	if !freezable(rec) || str(rec["_id"]) == "" {
		return
	}
	v, err := s.versionOf(rec, by)
	if err == nil {
		_, err = s.Ledger.Freeze(ctx, v)
	}
	if err != nil {
		s.Log.Error("invoice version not saved", "invoice", logStr(str(rec["number"])), "err", logErr(err))
	}
}

// sent is an invoice's latest version, decoded.
func (s *server) sent(ctx context.Context, id string) (ledger.Version, pubDoc, bool) {
	v, ok, err := s.Ledger.Latest(ctx, id)
	if err != nil {
		s.Log.Error("payments database", "err", err)
		return v, pubDoc{}, false
	}
	if !ok {
		return v, pubDoc{}, false
	}
	var pd pubDoc
	if err := json.Unmarshal(v.Doc, &pd); err != nil {
		s.Log.Error("invoice version unreadable", "invoice", id, "err", err)
		return v, pubDoc{}, false
	}
	return v, pd, true
}

// docPayments is the ledger as the invoice shows it.
func docPayments(list []ledger.Payment) []invoice.Payment {
	var out []invoice.Payment
	for _, p := range ledger.Net(list) {
		amt, tds := p.Amount, p.TDS
		if p.Kind == ledger.KindRefund {
			continue // refunds count in the totals; the payment list shows money in
		}
		ref := p.Note
		if p.Provider == ledger.Razorpay {
			ref = p.Ref
		}
		out = append(out, invoice.Payment{ID: p.ID, Date: p.PaidAt.In(ist).Format("2006-01-02"), Amount: amt, TDS: tds, Method: p.Method, Ref: ref, Locked: p.Provider == ledger.Razorpay})
	}
	return out
}

var errPaymentsChanged = errors.New("This invoice's payments changed somewhere else. Reload the page and try again.")

func samePayment(a invoice.Payment, b ledger.Payment) bool {
	return a.Date == b.PaidAt.In(ist).Format("2006-01-02") && ledger.Round(a.Amount) == b.Amount && ledger.Round(a.TDS) == b.TDS &&
		strings.TrimSpace(a.Method) == b.Method && strings.TrimSpace(a.Ref) == b.Note
}

// syncPayments makes the ledger match the payments entered in Studio: new
// lines are recorded, removed or edited ones are reversed (the original row
// stays). Online payments can't be changed here. It returns the invoice's
// payments as the ledger now has them.
func (s *server) syncPayments(ctx context.Context, invID, cur string, want []invoice.Payment, by string) ([]invoice.Payment, error) {
	list, err := s.Ledger.Payments(ctx, invID)
	if err != nil {
		return nil, err
	}
	net := map[int64]ledger.Payment{}
	for _, p := range ledger.Net(list) {
		net[p.ID] = p
	}
	kept := map[int64]bool{}
	var add []invoice.Payment
	var reverse []ledger.Payment
	for _, w := range want {
		if w.ID == 0 {
			add = append(add, w)
			continue
		}
		p, ok := net[w.ID]
		if !ok || kept[w.ID] {
			return nil, errPaymentsChanged
		}
		kept[w.ID] = true
		if p.Provider == ledger.Razorpay || samePayment(w, p) {
			continue
		}
		reverse = append(reverse, p) // edited: reverse the old line, record the new one
		w.ID = 0
		add = append(add, w)
	}
	// A line sent without its ID that matches one already recorded is that
	// line (a page loaded before the IDs were added), not a new payment.
	var fresh []invoice.Payment
	for _, w := range add {
		matched := false
		for id, p := range net {
			if !kept[id] && p.Provider == ledger.Manual && samePayment(w, p) {
				kept[id], matched = true, true
				break
			}
		}
		if !matched {
			fresh = append(fresh, w)
		}
	}
	for id, p := range net {
		if !kept[id] && p.Provider == ledger.Manual {
			reverse = append(reverse, p)
		}
	}
	now := time.Now()
	for _, p := range reverse {
		if _, _, err := s.Ledger.AddPayment(ctx, ledger.Payment{InvoiceID: invID, Kind: ledger.KindReversal, Provider: ledger.Manual,
			Amount: p.Amount, TDS: p.TDS, Currency: p.Currency, PaidAt: now, RecordedBy: by, Reverses: p.ID, Note: "Removed or changed in Studio"}); err != nil && !errors.Is(err, ledger.ErrReversed) {
			return nil, err
		}
	}
	for _, w := range fresh {
		day, err := time.ParseInLocation("2006-01-02", w.Date, ist)
		if err != nil {
			return nil, fmt.Errorf("%w: each payment needs a date", coll.ErrInvalid)
		}
		if w.Amount < 0 || w.TDS < 0 || w.Amount+w.TDS <= 0 || math.IsNaN(w.Amount) {
			return nil, fmt.Errorf("%w: each payment needs an amount more than zero", coll.ErrInvalid)
		}
		if _, _, err := s.Ledger.AddPayment(ctx, ledger.Payment{InvoiceID: invID, Kind: ledger.KindPayment, Provider: ledger.Manual,
			Amount: w.Amount, TDS: w.TDS, Currency: cur, Method: strings.TrimSpace(w.Method), PaidAt: day.Add(12 * time.Hour),
			RecordedBy: by, Note: strings.TrimSpace(w.Ref)}); err != nil {
			return nil, err
		}
	}
	if list, err = s.Ledger.Payments(ctx, invID); err != nil {
		return nil, err
	}
	return docPayments(list), nil
}

// saveInvoice saves an invoice from Studio (or Claude): the payments go to
// the ledger first, then the record to Notion, then the version is frozen.
// Claude can't record or change payments.
func (s *server) saveInvoice(ctx context.Context, id string, in coll.Rec, by string, claude bool) (coll.Rec, error) {
	s.payMu.Lock()
	defer s.payMu.Unlock()
	raw := str(in["doc"])
	var d invoice.Doc
	if strings.TrimSpace(raw) != "" {
		var err error
		if d, err = invoice.Parse(raw); err != nil {
			return nil, fmt.Errorf("%w: invoice details aren't valid: %v", coll.ErrInvalid, err)
		}
	}
	setDoc := func() error {
		if strings.TrimSpace(raw) == "" {
			return nil
		}
		b, err := json.Marshal(d)
		if err != nil {
			return err
		}
		in["doc"] = string(b)
		return nil
	}
	if id != "" && strings.TrimSpace(raw) != "" {
		if claude {
			list, err := s.Ledger.Payments(ctx, id)
			if err != nil {
				return nil, err
			}
			have := docPayments(list)
			if !samePayments(d.Payments, have) {
				return nil, errors.New("payments can only be recorded in Studio (Invoices → the invoice → Record payment), not by Claude")
			}
			d.Payments = have
		} else {
			got, err := s.syncPayments(ctx, id, invCur(in), d.Payments, by)
			if err != nil {
				return nil, err
			}
			d.Payments = got
		}
		if err := setDoc(); err != nil {
			return nil, err
		}
	}
	if id == "" && claude && len(d.Payments) > 0 {
		return nil, errors.New("payments can only be recorded in Studio, not by Claude")
	}
	if err := s.prepInvoice(in); err != nil {
		return nil, fmt.Errorf("%w: %v", coll.ErrInvalid, err)
	}
	var rec coll.Rec
	var err error
	if id == "" {
		pending := d.Payments
		if len(pending) > 0 { // saved to the ledger once the invoice has an ID
			d.Payments = nil
			if err := setDoc(); err != nil {
				return nil, err
			}
			if err := s.prepInvoice(in); err != nil {
				return nil, fmt.Errorf("%w: %v", coll.ErrInvalid, err)
			}
		}
		if rec, err = s.Coll.Create(ctx, "inv", in); err != nil {
			return nil, err
		}
		if len(pending) > 0 {
			got, err := s.syncPayments(ctx, str(rec["_id"]), invCur(rec), pending, by)
			if err != nil {
				return rec, err
			}
			d.Payments = got
			up := plain(rec)
			if err := setDoc(); err != nil {
				return rec, err
			}
			up["doc"] = in["doc"]
			if err := s.prepInvoice(up); err != nil {
				return rec, fmt.Errorf("%w: %v", coll.ErrInvalid, err)
			}
			if rec, err = s.Coll.Update(ctx, "inv", str(rec["_id"]), up); err != nil {
				return nil, err
			}
		}
	} else if rec, err = s.Coll.Update(ctx, "inv", id, in); err != nil {
		return nil, err
	}
	s.freeze(ctx, rec, by)
	return rec, nil
}

func samePayments(a, b []invoice.Payment) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.ID != y.ID || ledger.Round(x.Amount) != ledger.Round(y.Amount) || ledger.Round(x.TDS) != ledger.Round(y.TDS) || x.Date != y.Date {
			return false
		}
	}
	return true
}

func plain(rec coll.Rec) coll.Rec {
	up := coll.Rec{}
	for k, v := range rec {
		if !strings.HasPrefix(k, "_") {
			up[k] = v
		}
	}
	return up
}

// mirror copies an invoice's payments from the ledger to Notion.
func (s *server) mirror(ctx context.Context, invID string) error {
	s.payMu.Lock()
	defer s.payMu.Unlock()
	return s.mirrorLocked(ctx, invID)
}

func (s *server) mirrorLocked(ctx context.Context, invID string) error {
	rec, ok := s.invByID(invID)
	if !ok || strings.TrimSpace(str(rec["doc"])) == "" {
		return nil
	}
	d, err := invoice.Parse(str(rec["doc"]))
	if err != nil {
		return err
	}
	list, err := s.Ledger.Payments(ctx, invID)
	if err != nil {
		return err
	}
	have := docPayments(list)
	if samePayments(d.Payments, have) && sameLocks(d.Payments, have) {
		return nil
	}
	d.Payments = have
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	up := plain(rec)
	up["doc"] = string(b)
	if err := s.prepInvoice(up); err != nil {
		return err
	}
	_, err = s.Coll.Update(ctx, "inv", invID, up)
	return err
}

func sameLocks(a, b []invoice.Payment) bool {
	for i := range a {
		if a[i].Locked != b[i].Locked {
			return false
		}
	}
	return true
}

// ---- the payee ----

var (
	reUPI   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,255}@[a-z][a-z0-9]{1,63}$`)
	reIFSC  = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
	reAccNo = regexp.MustCompile(`^[0-9]{6,20}$`)
	reSWIFT = regexp.MustCompile(`^[A-Z]{6}[A-Z0-9]{2}([A-Z0-9]{3})?$`)
)

func checkPayee(p ledger.Payee) error {
	switch {
	case p.UPI != "" && !reUPI.MatchString(strings.ToLower(strings.TrimSpace(p.UPI))):
		return errors.New("That UPI ID doesn't look right. It should look like name@bank.")
	case p.IFSC != "" && !reIFSC.MatchString(strings.ToUpper(strings.TrimSpace(p.IFSC))):
		return errors.New("That IFSC doesn't look right. It's 11 characters, like HDFC0001234.")
	case p.AccountNo != "" && !reAccNo.MatchString(strings.ReplaceAll(strings.TrimSpace(p.AccountNo), " ", "")):
		return errors.New("The account number should be 6 to 20 digits.")
	case p.SWIFT != "" && !reSWIFT.MatchString(strings.ToUpper(strings.TrimSpace(p.SWIFT))):
		return errors.New("That SWIFT code doesn't look right. It's 8 or 11 characters.")
	case (p.AccountNo != "") != (p.IFSC != "") && p.SWIFT == "":
		return errors.New("Add both the account number and the IFSC.")
	}
	return nil
}

func mask(s string) string {
	if len(s) <= 4 {
		return s
	}
	return strings.Repeat("•", 4) + s[len(s)-4:]
}

func payeeLines(p ledger.Payee) string {
	var b strings.Builder
	for _, x := range [][2]string{{"UPI ID", p.UPI}, {"UPI name", p.UPIName}, {"Bank", p.Bank}, {"Account name", p.AccountName},
		{"Account number", mask(p.AccountNo)}, {"IFSC", p.IFSC}, {"SWIFT", p.SWIFT}} {
		v := x[1]
		if v == "" {
			v = "—"
		}
		fmt.Fprintf(&b, "  %s: %s\n", x[0], v)
	}
	return b.String()
}

// payeeGet: GET /api/payee
func (s *server) payeeGet(w http.ResponseWriter, r *http.Request) {
	p, err := s.Ledger.Payee(r.Context())
	problem := payeeMessage(err)
	if err != nil && problem == "" {
		s.Log.Error("payments database", "err", err)
		writeErr(w, http.StatusBadGateway, "The payments database isn't answering. Try again in a minute.")
		return
	}
	if err != nil {
		s.payeeProblem(err)
	}
	log, _ := s.Ledger.PayeeChanges(r.Context(), 10)
	for i := range log { // the history shows what changed, not full account numbers
		log[i].After.AccountNo = mask(log[i].After.AccountNo)
		if log[i].Before != nil {
			log[i].Before.AccountNo = mask(log[i].Before.AccountNo)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"payee": p, "changes": log, "durable": s.Ledger.Durable(), "problem": problem})
}

// payeeSet: PUT /api/payee {upi, upiName, bank, accName, accNo, ifsc, swift, password}
func (s *server) payeeSet(w http.ResponseWriter, r *http.Request) {
	if !s.loginLimit.Allow("payee|" + s.clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "Too many attempts. Wait a minute and try again.")
		return
	}
	var in struct {
		ledger.Payee
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &in, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cur, err := s.Passwords.Current(r.Context())
	if err != nil || !auth.CheckPassword(in.Password, cur.Hash) {
		writeErr(w, http.StatusForbidden, "That password isn't right. Payment details change only with your Studio password.")
		return
	}
	if err := checkPayee(in.Payee); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	before, _ := s.Ledger.Payee(r.Context())
	who := s.user(r)
	changed, err := s.Ledger.SetPayee(r.Context(), in.Payee, who, s.clientIP(r))
	if errors.Is(err, ledger.ErrNoKey) {
		writeErr(w, http.StatusServiceUnavailable, payeeMessage(err))
		return
	}
	if err != nil {
		s.Log.Error("payee not saved", "err", err)
		writeErr(w, http.StatusBadGateway, "Couldn't save to the payments database. Nothing changed.")
		return
	}
	after, _ := s.Ledger.Payee(r.Context())
	if changed {
		s.Log.Warn("payment details changed", "by", logStr(who)) // the IP goes in the alert email, not the log
		s.alert("Payment details changed in Studio",
			fmt.Sprintf("The details clients pay to were changed in Aftermorphe Studio.\n\nBy: %s\nFrom IP: %s\nAt: %s\n\nBefore:\n%s\nAfter:\n%s\nIf this wasn't you, change your Studio password now and put the right details back in Studio → Invoices → Payment details.",
				who, s.clientIP(r), time.Now().In(ist).Format("2 Jan 2006, 3:04 pm IST"), payeeLines(before), payeeLines(after)))
	}
	writeJSON(w, http.StatusOK, map[string]any{"payee": after, "changed": changed})
}

// alert emails the admin about something that touches money.
func (s *server) alert(subject, body string) {
	if s.AdminEmail == "" {
		s.Log.Warn("alert not emailed (no admin email)", "subject", subject)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var err error
		if s.Mailer != nil {
			err = s.Mailer.Send(ctx, s.AdminEmail, subject, body)
		} else if s.Google.Configured() { // from the connected Gmail, to the admin
			_, err = s.Google.SendEmail(ctx, google.Email{To: []string{s.AdminEmail}, Subject: subject, Body: body, FromName: "Aftermorphe Studio"})
		} else {
			err = errors.New("no way to send email")
		}
		if err != nil {
			s.Log.Error("alert email failed", "subject", subject, "err", err)
		}
	}()
}

// payeePublic is what an invoice shows of the payee.
func (s *server) payeePublic(ctx context.Context) ledger.Payee {
	p, err := s.Ledger.Payee(ctx)
	if err != nil {
		s.payeeProblem(err)
		return ledger.Payee{} // invoices show no payment details rather than doubtful ones
	}
	return p
}

// payeeProblem logs a payee read error and, if the stored details failed
// their check, emails the admin (at most once an hour).
func (s *server) payeeProblem(err error) {
	s.Log.Error("payment details", "err", err)
	if !errors.Is(err, ledger.ErrTampered) {
		return
	}
	now := time.Now().Unix()
	if last := s.tamperAlert.Load(); now-last < 3600 || !s.tamperAlert.CompareAndSwap(last, now) {
		return
	}
	s.alert("Payment details failed their check",
		"The payment details stored for Aftermorphe Studio don't match what Studio saved: they were changed outside Studio, or an older copy was put back.\n\n"+
			"Invoices now show no bank or UPI details, so no client is sent to a wrong account. Online payments through Razorpay still work.\n\n"+
			"To fix it, open Studio → Invoices → Payment details, enter the right details and save. Then check who has access to the Supabase project and change the database password.")
}

// payeeMessage is what Studio shows for a payee read error.
func payeeMessage(err error) string {
	switch {
	case errors.Is(err, ledger.ErrTampered):
		return "The saved payment details failed their check (they were changed outside Studio), so invoices aren’t showing them. Enter the right details and save to put it right."
	case errors.Is(err, ledger.ErrNoKey):
		return "PAYEE_KEY isn’t set on the server, so payment details can’t be read or saved. Add it in Secret Manager and on Cloud Run."
	}
	return ""
}

// ---- moving the money out of Notion ----

// legacyPayee are the Business details fields that used to hold payment details.
var legacyPayee = []string{"bank", "accName", "accNo", "ifsc", "swift", "upi"}

// keepLegacy handles those fields on a Business details save: before the
// move they keep their Notion values, after it they're blank.
func (s *server) keepLegacy(id string, in coll.Rec) {
	var cur coll.Rec
	if id != "" {
		list, _ := s.Coll.List("biz")
		for _, r := range list {
			if str(r["_id"]) == id {
				cur = r
			}
		}
	}
	for _, k := range legacyPayee {
		in[k] = ""
		if !s.payeeMoved.Load() && cur != nil {
			in[k] = cur[k]
		}
	}
}

// moveMoney copies the payment details, sent invoices and payments from
// Notion to the payments database, once, and then keeps Notion's copy of
// the payments in step with the ledger. It runs when the server starts.
func (s *server) moveMoney(ctx context.Context) error {
	if err := s.Coll.Fresh(ctx, "biz", time.Minute); err != nil {
		return err
	}
	if err := s.Coll.Fresh(ctx, "inv", time.Minute); err != nil {
		return err
	}
	if err := s.movePayee(ctx); err != nil {
		return fmt.Errorf("payment details: %w", err)
	}
	list, _ := s.Coll.List("inv")
	moved := 0
	for _, rec := range list {
		if !freezable(rec) {
			continue
		}
		ok, err := s.moveInvoice(ctx, rec)
		if err != nil {
			s.Log.Error("invoice not moved to the payments database", "invoice", str(rec["number"]), "err", err)
			continue
		}
		if ok {
			moved++
		}
	}
	if moved > 0 {
		s.Log.Info("invoices moved to the payments database", "count", moved)
	}
	ids, err := s.Ledger.InvoicesWithPayments(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.mirror(ctx, id); err != nil {
			s.Log.Warn("payments not copied to Notion", "invoice", id, "err", err)
		}
	}
	return nil
}

func (s *server) movePayee(ctx context.Context) error {
	b := s.bizRec()
	legacy := ledger.Payee{UPI: str(b["upi"]), Bank: str(b["bank"]), AccountName: str(b["accName"]), AccountNo: str(b["accNo"]), IFSC: str(b["ifsc"]), SWIFT: str(b["swift"])}
	cur, err := s.Ledger.Payee(ctx)
	if errors.Is(err, ledger.ErrNoKey) || errors.Is(err, ledger.ErrTampered) {
		s.payeeProblem(err) // leave Notion's copy alone until it's sorted
		return nil
	}
	if err != nil {
		return err
	}
	if legacy.Empty() {
		s.payeeMoved.Store(true)
		return nil
	}
	if cur.Empty() {
		if _, err := s.Ledger.SetPayee(ctx, legacy, "Moved from Notion", ""); errors.Is(err, ledger.ErrNoKey) {
			s.Log.Warn("payment details not moved from Notion: PAYEE_KEY isn't set")
			return nil
		} else if err != nil {
			return err
		}
		if cur, err = s.Ledger.Payee(ctx); err != nil {
			return err
		}
		s.Log.Info("payment details moved from Notion to the payments database")
	}
	s.payeeMoved.Store(true)
	if !s.Ledger.Durable() || str(b["_id"]) == "" {
		return nil // keep Notion's copy until there's a real database
	}
	n := legacy
	n.UPI, n.IFSC, n.SWIFT = strings.ToLower(n.UPI), strings.ToUpper(n.IFSC), strings.ToUpper(n.SWIFT)
	n.AccountNo = strings.ReplaceAll(n.AccountNo, " ", "")
	if !cur.Same(ledger.Payee{UPI: n.UPI, UPIName: cur.UPIName, Bank: n.Bank, AccountName: n.AccountName, AccountNo: n.AccountNo, IFSC: n.IFSC, SWIFT: n.SWIFT}) {
		// Notion says something else than the database: the database is
		// right (it changes only in Studio). Leave Notion alone and say so.
		s.Log.Warn("Business details in Notion still hold payment details that differ from Studio's; they are ignored. Clear them in Notion.")
		return nil
	}
	up := plain(b)
	for _, k := range legacyPayee {
		up[k] = ""
	}
	_, err = s.Coll.Update(ctx, "biz", str(b["_id"]), up)
	return err
}

// moveInvoice freezes a sent invoice that has no version yet, with the
// payments Notion lists for it.
func (s *server) moveInvoice(ctx context.Context, rec coll.Rec) (bool, error) {
	id := str(rec["_id"])
	if _, ok, err := s.Ledger.Latest(ctx, id); err != nil || ok {
		return false, err
	}
	v, err := s.versionOf(rec, "Moved from Notion")
	if err != nil {
		return false, err
	}
	d, _ := invoice.Parse(str(rec["doc"]))
	cur := invCur(rec)
	var pays []ledger.Payment
	for _, p := range d.Payments {
		day, err := time.ParseInLocation("2006-01-02", p.Date, ist)
		if err != nil || p.Amount+p.TDS <= 0 {
			continue
		}
		lp := ledger.Payment{Kind: ledger.KindPayment, Provider: ledger.Manual, Amount: p.Amount, TDS: p.TDS, Currency: cur,
			Method: p.Method, PaidAt: day.Add(12 * time.Hour), RecordedBy: "Moved from Notion", Note: p.Ref}
		if strings.HasPrefix(p.Ref, "pay_") && strings.HasPrefix(p.Method, "Razorpay") {
			lp.Provider, lp.Ref, lp.Note = ledger.Razorpay, p.Ref, ""
		}
		pays = append(pays, lp)
	}
	ok, err := s.Ledger.Migrate(ctx, v, pays)
	if err == nil && ok && len(pays) > 0 {
		err = s.mirror(ctx, id)
	}
	return ok, err
}

// moveMoneyLoop runs moveMoney at start, trying again for a while if Notion
// or the database isn't answering yet.
func (s *server) moveMoneyLoop() {
	for i, wait := 0, 30*time.Second; i < 8; i, wait = i+1, wait*2 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		err := s.moveMoney(ctx)
		cancel()
		if err == nil {
			return
		}
		s.Log.Warn("moving payments out of Notion: will try again", "err", err, "in", wait)
		time.Sleep(wait)
	}
}
