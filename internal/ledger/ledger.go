// Package ledger keeps the money side of invoices in Postgres, away from
// Notion: where clients pay (the payee), each invoice exactly as it was sent
// (a frozen, hashed version), the orders and QR codes Studio created at
// Razorpay, and every payment, refund and reversal. Payment rows, versions,
// orders and payee changes are permanent (the database refuses to change or
// delete them), so the record can only grow.
package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
)

// Payee is where clients pay.
type Payee struct {
	UPI         string    `json:"upi"`
	UPIName     string    `json:"upiName"`
	Bank        string    `json:"bank"`
	AccountName string    `json:"accName"`
	AccountNo   string    `json:"accNo"`
	IFSC        string    `json:"ifsc"`
	SWIFT       string    `json:"swift"`
	UpdatedAt   time.Time `json:"updatedAt,omitzero"`
	UpdatedBy   string    `json:"updatedBy,omitempty"`
}

// Empty says whether no payment detail is set.
func (p Payee) Empty() bool {
	return p.UPI == "" && p.UPIName == "" && p.Bank == "" && p.AccountName == "" && p.AccountNo == "" && p.IFSC == "" && p.SWIFT == ""
}

// Same compares the payment details only.
func (p Payee) Same(q Payee) bool {
	return p.UPI == q.UPI && p.UPIName == q.UPIName && p.Bank == q.Bank && p.AccountName == q.AccountName &&
		p.AccountNo == q.AccountNo && p.IFSC == q.IFSC && p.SWIFT == q.SWIFT
}

func (p Payee) details() Payee { p.UpdatedAt, p.UpdatedBy = time.Time{}, ""; return p }

// Change is one edit to the payee.
type Change struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	By     string    `json:"by"`
	IP     string    `json:"ip,omitempty"`
	Before *Payee    `json:"before,omitempty"`
	After  Payee     `json:"after"`
}

// Version is an invoice as the client saw it. Doc is the public document;
// SHA256 is the hash of exactly those bytes.
type Version struct {
	ID        string          `json:"id"`
	InvoiceID string          `json:"invoiceId"`
	Number    string          `json:"number"`
	Version   int             `json:"version"`
	Currency  string          `json:"currency"`
	Total     float64         `json:"total"`
	Doc       json.RawMessage `json:"doc"`
	SHA256    string          `json:"sha256"`
	SentAt    time.Time       `json:"sentAt"`
	SentBy    string          `json:"sentBy"`
}

// Hash is the hex SHA-256 of a version's document.
func Hash(doc []byte) string { h := sha256.Sum256(doc); return hex.EncodeToString(h[:]) }

// Order is a Razorpay order or QR code that Studio created for a version.
type Order struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"` // order or qr
	VersionID   string    `json:"versionId"`
	AmountMinor int64     `json:"amountMinor"`
	Currency    string    `json:"currency"`
	CreatedAt   time.Time `json:"createdAt"`
	ExpiresAt   time.Time `json:"expiresAt,omitzero"`
}

// Payment kinds and providers.
const (
	KindPayment  = "payment"
	KindRefund   = "refund"
	KindReversal = "reversal" // cancels a payment entered by mistake
	Razorpay     = "razorpay"
	Manual       = "manual"
)

// Payment is one row of the ledger.
type Payment struct {
	ID         int64     `json:"id"`
	InvoiceID  string    `json:"invoiceId"`
	VersionID  string    `json:"versionId,omitempty"`
	Kind       string    `json:"kind"`
	Provider   string    `json:"provider"`
	Ref        string    `json:"ref,omitempty"`   // Razorpay payment ID; empty for manual entries
	OrderRef   string    `json:"order,omitempty"` // the Razorpay order or QR code it paid
	Amount     float64   `json:"amount"`
	TDS        float64   `json:"tds,omitempty"`
	Currency   string    `json:"currency"`
	Method     string    `json:"method,omitempty"`
	PaidAt     time.Time `json:"paidAt"`
	RecordedAt time.Time `json:"recordedAt"`
	RecordedBy string    `json:"recordedBy"`
	Note       string    `json:"note,omitempty"`
	Reverses   int64     `json:"reverses,omitempty"`
}

// Signed is what the row adds to the money received.
func (p Payment) Signed() float64 {
	if p.Kind == KindPayment {
		return p.Amount + p.TDS
	}
	return -(p.Amount + p.TDS)
}

// Errors.
var (
	ErrInvalid  = errors.New("ledger: invalid")
	ErrNotFound = errors.New("ledger: not found")
	ErrReversed = errors.New("ledger: that payment is already reversed")
)

// Store is the ledger. Postgres is the real one; Memory is for tests and
// for running Studio on a laptop.
type Store interface {
	// Durable says whether rows survive a restart. Studio takes online
	// payments only with a durable store.
	Durable() bool
	Ping(ctx context.Context) error

	Payee(ctx context.Context) (Payee, error)
	// SetPayee saves new details and logs the change. It returns false (and
	// logs nothing) when nothing changed.
	SetPayee(ctx context.Context, p Payee, by, ip string) (bool, error)
	PayeeChanges(ctx context.Context, limit int) ([]Change, error)

	// Freeze saves v as the invoice's next version, unless the latest one
	// already has the same document; either way it returns the latest.
	Freeze(ctx context.Context, v Version) (Version, error)
	Latest(ctx context.Context, invoiceID string) (Version, bool, error)
	// Migrate freezes a first version and its earlier payments in one go;
	// it does nothing (false) if the invoice already has a version.
	Migrate(ctx context.Context, v Version, pays []Payment) (bool, error)

	AddOrder(ctx context.Context, o Order) error
	// Order returns an order with the version it was made for.
	Order(ctx context.Context, id string) (Order, Version, error)
	// OpenQR is a QR code for this version and amount that is still valid at now.
	OpenQR(ctx context.Context, versionID string, amountMinor int64, now time.Time) (Order, bool, error)

	// AddPayment records a payment, refund or reversal. A Razorpay payment
	// that is already recorded is returned with false.
	AddPayment(ctx context.Context, p Payment) (Payment, bool, error)
	Payments(ctx context.Context, invoiceID string) ([]Payment, error)
	// InvoicesWithPayments lists the invoices that have ledger rows.
	InvoicesWithPayments(ctx context.Context) ([]string, error)

	// WebhookSeen notes a webhook delivery; false means it was processed before.
	WebhookSeen(ctx context.Context, id, event string, signatureOK bool, payload []byte) (bool, error)
	WebhookDone(ctx context.Context, id, errMsg string) error
}

// Net is what stands on the invoice: payments and refunds with the
// reversed entries (and their reversals) left out.
func Net(list []Payment) []Payment {
	gone := map[int64]bool{}
	for _, p := range list {
		if p.Kind == KindReversal {
			gone[p.Reverses] = true
		}
	}
	var out []Payment
	for _, p := range list {
		if p.Kind != KindReversal && !gone[p.ID] {
			out = append(out, p)
		}
	}
	return out
}

// Received is the money received in cur (TDS counts), after refunds and reversals.
func Received(list []Payment, cur string) float64 {
	t := 0.0
	for _, p := range list {
		if strings.EqualFold(p.Currency, cur) {
			t += p.Signed()
		}
	}
	return Round(t)
}

// Round rounds to paise / cents.
func Round(x float64) float64 { return math.Round(x*100) / 100 }

func clean(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) > max {
		s = s[:max]
	}
	return s
}

func (p Payee) normal() Payee {
	return Payee{
		UPI: strings.ToLower(clean(p.UPI, 60)), UPIName: clean(p.UPIName, 80), Bank: clean(p.Bank, 80),
		AccountName: clean(p.AccountName, 120), AccountNo: strings.ReplaceAll(clean(p.AccountNo, 30), " ", ""),
		IFSC: strings.ToUpper(clean(p.IFSC, 11)), SWIFT: strings.ToUpper(clean(p.SWIFT, 11)),
	}
}

func validPayment(p *Payment) error {
	p.Currency = strings.ToUpper(strings.TrimSpace(p.Currency))
	p.Amount, p.TDS = Round(p.Amount), Round(p.TDS)
	switch {
	case p.InvoiceID == "":
		return errors.Join(ErrInvalid, errors.New("no invoice"))
	case len(p.Currency) != 3:
		return errors.Join(ErrInvalid, errors.New("currency must be a 3-letter code"))
	case p.Kind != KindPayment && p.Kind != KindRefund && p.Kind != KindReversal:
		return errors.Join(ErrInvalid, errors.New("unknown kind"))
	case p.Provider != Razorpay && p.Provider != Manual:
		return errors.Join(ErrInvalid, errors.New("unknown provider"))
	case p.Provider == Razorpay && p.Ref == "":
		return errors.Join(ErrInvalid, errors.New("a Razorpay payment needs its payment ID"))
	case p.Amount < 0 || p.TDS < 0 || p.Amount+p.TDS <= 0 || math.IsNaN(p.Amount) || math.IsInf(p.Amount, 0):
		return errors.Join(ErrInvalid, errors.New("amount must be more than zero"))
	case (p.Kind == KindReversal) != (p.Reverses != 0):
		return errors.Join(ErrInvalid, errors.New("a reversal must name the entry it cancels"))
	case p.RecordedBy == "":
		return errors.Join(ErrInvalid, errors.New("who recorded it?"))
	case p.PaidAt.IsZero():
		return errors.Join(ErrInvalid, errors.New("no payment date"))
	}
	return nil
}

func validVersion(v *Version) error {
	v.Currency = strings.ToUpper(strings.TrimSpace(v.Currency))
	v.Total = Round(v.Total)
	switch {
	case v.InvoiceID == "" || v.SentBy == "":
		return errors.Join(ErrInvalid, errors.New("version needs an invoice and who sent it"))
	case len(v.Currency) != 3:
		return errors.Join(ErrInvalid, errors.New("currency must be a 3-letter code"))
	case v.Total < 0:
		return errors.Join(ErrInvalid, errors.New("total can't be negative"))
	case !json.Valid(v.Doc):
		return errors.Join(ErrInvalid, errors.New("document isn't valid JSON"))
	}
	v.SHA256 = Hash(v.Doc)
	return nil
}
