// Package razorpay takes card, UPI and netbanking payments through Razorpay:
// it creates orders, checks the signature Checkout returns, reads payments
// and verifies webhooks. Keys come from Studio's Integrations page.
package razorpay

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client talks to the Razorpay API. KeyID and KeySecret are read on each
// call, so a key changed in Studio works straight away.
type Client struct {
	KeyID, KeySecret, WebhookSecret func() string
	BaseURL                         string // default https://api.razorpay.com/v1
	HTTP                            *http.Client
}

// Ready reports whether both keys are set.
func (c *Client) Ready() bool {
	return c != nil && c.KeyID != nil && c.KeySecret != nil && strings.TrimSpace(c.KeyID()) != "" && strings.TrimSpace(c.KeySecret()) != ""
}

// Live reports whether the keys are live (not test-mode) keys.
func (c *Client) Live() bool { return c.Ready() && strings.HasPrefix(c.KeyID(), "rzp_live_") }

func (c *Client) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return "https://api.razorpay.com/v1"
}

// Error is an error answer from Razorpay.
type Error struct {
	Status      int
	Code        string
	Description string
}

func (e *Error) Error() string {
	if e.Description != "" {
		return "Razorpay: " + e.Description
	}
	return fmt.Sprintf("Razorpay answered %d", e.Status)
}

func (c *Client) call(ctx context.Context, method, path string, body any, out any) error {
	if !c.Ready() {
		return errors.New("Razorpay isn't connected: add the keys in Studio → Connections → API keys")
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base()+path, rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth(strings.TrimSpace(c.KeyID()), strings.TrimSpace(c.KeySecret()))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("couldn't reach Razorpay: %w", err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode/100 != 2 {
		var e struct {
			Error struct {
				Code        string `json:"code"`
				Description string `json:"description"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return &Error{Status: res.StatusCode, Code: e.Error.Code, Description: e.Error.Description}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// zeroDecimal currencies have no minor unit.
var zeroDecimal = map[string]bool{"JPY": true, "KRW": true, "VND": true, "CLP": true, "PYG": true, "UGX": true, "XAF": true, "XOF": true}

// Minor converts an amount (e.g. 1234.5 INR) to the smallest unit Razorpay
// uses (123450 paise).
func Minor(amount float64, currency string) int64 {
	if zeroDecimal[strings.ToUpper(currency)] {
		return int64(math.Round(amount))
	}
	return int64(math.Round(amount * 100))
}

// Major converts back from the smallest unit.
func Major(minor int64, currency string) float64 {
	if zeroDecimal[strings.ToUpper(currency)] {
		return float64(minor)
	}
	return float64(minor) / 100
}

// Order is a Razorpay order.
type Order struct {
	ID       string            `json:"id"`
	Amount   int64             `json:"amount"`
	Currency string            `json:"currency"`
	Receipt  string            `json:"receipt"`
	Status   string            `json:"status"`
	Notes    map[string]string `json:"notes"`
}

// CreateOrder makes an order for amount (in the smallest unit).
func (c *Client) CreateOrder(ctx context.Context, amount int64, currency, receipt string, notes map[string]string) (Order, error) {
	if amount < 100 && !zeroDecimal[strings.ToUpper(currency)] {
		return Order{}, errors.New("the amount is below Razorpay's minimum of 1.00")
	}
	if len(receipt) > 40 {
		receipt = receipt[:40]
	}
	var o Order
	err := c.call(ctx, http.MethodPost, "/orders", map[string]any{"amount": amount, "currency": strings.ToUpper(currency), "receipt": receipt, "notes": notes}, &o)
	return o, err
}

// Order reads one order.
func (c *Client) Order(ctx context.Context, id string) (Order, error) {
	var o Order
	err := c.call(ctx, http.MethodGet, "/orders/"+url.PathEscape(id), nil, &o)
	return o, err
}

// Payment is a Razorpay payment.
type Payment struct {
	ID       string            `json:"id"`
	Amount   int64             `json:"amount"`
	Currency string            `json:"currency"`
	Status   string            `json:"status"` // created, authorized, captured, refunded, failed
	OrderID  string            `json:"order_id"`
	Method   string            `json:"method"` // card, upi, netbanking, wallet…
	Email    string            `json:"email"`
	Contact  string            `json:"contact"`
	Created  int64             `json:"created_at"`
	Notes    map[string]string `json:"notes"`
}

// Payment reads one payment.
func (c *Client) Payment(ctx context.Context, id string) (Payment, error) {
	var p Payment
	err := c.call(ctx, http.MethodGet, "/payments/"+url.PathEscape(id), nil, &p)
	return p, err
}

// OrderPayments lists the payments made against an order.
func (c *Client) OrderPayments(ctx context.Context, orderID string) ([]Payment, error) {
	var r struct {
		Items []Payment `json:"items"`
	}
	err := c.call(ctx, http.MethodGet, "/orders/"+url.PathEscape(orderID)+"/payments", nil, &r)
	return r.Items, err
}

// Capture captures an authorised payment (for accounts without auto-capture).
func (c *Client) Capture(ctx context.Context, p Payment) (Payment, error) {
	var out Payment
	err := c.call(ctx, http.MethodPost, "/payments/"+url.PathEscape(p.ID)+"/capture", map[string]any{"amount": p.Amount, "currency": p.Currency}, &out)
	return out, err
}

// Check makes a harmless call to see whether the keys work.
func (c *Client) Check(ctx context.Context) error {
	return c.call(ctx, http.MethodGet, "/payments?count=1", nil, nil)
}

func sign(secret, msg string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

// VerifyCheckout checks the signature Checkout hands back after a payment.
func (c *Client) VerifyCheckout(orderID, paymentID, signature string) bool {
	if !c.Ready() || orderID == "" || paymentID == "" {
		return false
	}
	return hmac.Equal([]byte(sign(strings.TrimSpace(c.KeySecret()), orderID+"|"+paymentID)), []byte(strings.TrimSpace(signature)))
}

// VerifyWebhook checks a webhook body against its X-Razorpay-Signature.
func (c *Client) VerifyWebhook(body []byte, signature string) bool {
	if c == nil || c.WebhookSecret == nil || strings.TrimSpace(c.WebhookSecret()) == "" || signature == "" {
		return false
	}
	return hmac.Equal([]byte(sign(strings.TrimSpace(c.WebhookSecret()), string(body))), []byte(strings.TrimSpace(signature)))
}

// QR is a Razorpay UPI QR code.
type QR struct {
	ID       string            `json:"id"`
	ImageURL string            `json:"image_url"`
	Status   string            `json:"status"` // active or closed
	Amount   int64             `json:"payment_amount"`
	Fixed    bool              `json:"fixed_amount"`
	Usage    string            `json:"usage"`
	CloseBy  int64             `json:"close_by"`
	Notes    map[string]string `json:"notes"`
}

// CreateQR makes a single-use UPI QR code for exactly amount (paise) that
// closes at closeBy. The money goes to the Razorpay account, so a QR made
// here can't point anywhere else.
func (c *Client) CreateQR(ctx context.Context, amount int64, name, description string, closeBy time.Time, notes map[string]string) (QR, error) {
	if amount < 100 {
		return QR{}, errors.New("the amount is below Razorpay's minimum of 1.00")
	}
	if len(name) > 40 {
		name = name[:40]
	}
	var q QR
	err := c.call(ctx, http.MethodPost, "/payments/qr_codes", map[string]any{
		"type": "upi_qr", "name": name, "usage": "single_use", "fixed_amount": true, "payment_amount": amount,
		"description": description, "close_by": closeBy.Unix(), "notes": notes,
	}, &q)
	return q, err
}

// GetQR reads a QR code.
func (c *Client) GetQR(ctx context.Context, id string) (QR, error) {
	var q QR
	err := c.call(ctx, http.MethodGet, "/payments/qr_codes/"+url.PathEscape(id), nil, &q)
	return q, err
}

// QRPayments lists the payments made to a QR code.
func (c *Client) QRPayments(ctx context.Context, id string) ([]Payment, error) {
	var r struct {
		Items []Payment `json:"items"`
	}
	err := c.call(ctx, http.MethodGet, "/payments/qr_codes/"+url.PathEscape(id)+"/payments", nil, &r)
	return r.Items, err
}
