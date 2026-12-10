// Package invoice works out an invoice's totals: line amounts, discount,
// extra charges, GST split into CGST + SGST (same state) or IGST (another
// state), zero-rated exports, round-off and the total in words. The Studio
// page has the same rules in JavaScript for its live preview; the server's
// result is the one saved.
package invoice

import (
	"encoding/json"
	"math"
	"strings"
)

// Doc is the detail of an invoice, quotation or proforma, saved as JSON.
type Doc struct {
	Title    string    `json:"title,omitempty"` // "Tax Invoice" unless changed
	PO       string    `json:"po,omitempty"`
	To       Party     `json:"to"`
	Supply   string    `json:"supply,omitempty"` // place of supply: "19 West Bengal", or "96 Outside India"
	Items    []Item    `json:"items"`
	Discount Discount  `json:"discount,omitempty"`
	Charges  []Charge  `json:"charges,omitempty"`
	NoTax    bool      `json:"noTax,omitempty"`    // not registered for GST / bill of supply
	LUT      bool      `json:"lut,omitempty"`      // export under LUT: zero-rated
	RoundOff bool      `json:"roundOff,omitempty"` // round the total to whole rupees
	Words    bool      `json:"words"`
	Bank     bool      `json:"bank"`               // show bank details
	UPI      bool      `json:"upi"`                // show UPI ID
	NoOnline bool      `json:"noOnline,omitempty"` // hide "Pay online" (Razorpay) on the client's link
	Notes    string    `json:"notes,omitempty"`
	Terms    string    `json:"terms,omitempty"`
	Sign     bool      `json:"sign,omitempty"`
	Payments []Payment `json:"payments,omitempty"`
	Accent   string    `json:"accent,omitempty"` // colour of the document's headings
	From     string    `json:"from,omitempty"`   // quotation/proforma this was made from
}

type Party struct {
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
	City    string `json:"city,omitempty"`
	State   string `json:"state,omitempty"`
	Pin     string `json:"pin,omitempty"`
	Country string `json:"country,omitempty"`
	GSTIN   string `json:"gstin,omitempty"`
	Email   string `json:"email,omitempty"`
	Phone   string `json:"phone,omitempty"`
}

type Item struct {
	Name string  `json:"name"`
	Desc string  `json:"desc,omitempty"`
	HSN  string  `json:"hsn,omitempty"` // SAC for services, e.g. 998361 for advertising
	Qty  float64 `json:"qty"`
	Unit string  `json:"unit,omitempty"`
	Rate float64 `json:"rate"`
	GST  float64 `json:"gst"` // percent: 0, 5, 12, 18 or 28
}

type Discount struct {
	Pct   bool    `json:"pct,omitempty"` // value is a percentage of the subtotal
	Value float64 `json:"value,omitempty"`
}

type Charge struct {
	Label  string  `json:"label"`
	Amount float64 `json:"amount"`
	GST    float64 `json:"gst,omitempty"`
}

type Payment struct {
	ID     int64   `json:"id,omitempty"` // the payments ledger's row; 0 for one not saved yet
	Date   string  `json:"date"`
	Amount float64 `json:"amount"`
	TDS    float64 `json:"tds,omitempty"` // tax deducted at source by the client; counts as received
	Method string  `json:"method,omitempty"`
	Ref    string  `json:"ref,omitempty"`
	Locked bool    `json:"locked,omitempty"` // an online payment: it can't be edited or removed in Studio
}

// Totals are the worked-out figures.
type Totals struct {
	Subtotal float64 `json:"subtotal"` // items before discount
	Discount float64 `json:"discount"`
	Charges  float64 `json:"charges"`
	Taxable  float64 `json:"taxable"`
	CGST     float64 `json:"cgst"`
	SGST     float64 `json:"sgst"`
	IGST     float64 `json:"igst"`
	Tax      float64 `json:"tax"`
	RoundOff float64 `json:"roundOff"`
	Total    float64 `json:"total"`
	Received float64 `json:"received"` // payments + TDS
	Balance  float64 `json:"balance"`
	Split    string  `json:"split"` // "cgst+sgst", "igst", "lut" or "none"
	Words    string  `json:"words,omitempty"`
}

func r2(v float64) float64 { return math.Round(v*100) / 100 }

// stateCode is the two-digit GST code at the start of "19 West Bengal".
func stateCode(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] >= '0' && s[0] <= '9' && s[1] >= '0' && s[1] <= '9' {
		return s[:2]
	}
	return ""
}

// Compute works out d's totals for a business in bizState, in currency cur.
func Compute(d Doc, bizState, cur string) Totals {
	var t Totals
	type taxLine struct{ base, rate float64 }
	var lines []taxLine
	for _, it := range d.Items {
		amt := r2(it.Qty * it.Rate)
		t.Subtotal += amt
		lines = append(lines, taxLine{amt, it.GST})
	}
	t.Subtotal = r2(t.Subtotal)
	if d.Discount.Value > 0 {
		if d.Discount.Pct {
			t.Discount = r2(t.Subtotal * math.Min(d.Discount.Value, 100) / 100)
		} else {
			t.Discount = r2(math.Min(d.Discount.Value, t.Subtotal))
		}
	}
	// The discount reduces each line's taxable value in proportion.
	if t.Subtotal > 0 && t.Discount > 0 {
		f := (t.Subtotal - t.Discount) / t.Subtotal
		for i := range lines {
			lines[i].base *= f
		}
	}
	for _, c := range d.Charges {
		t.Charges += c.Amount
		lines = append(lines, taxLine{c.Amount, c.GST})
	}
	t.Charges = r2(t.Charges)
	t.Taxable = r2(t.Subtotal - t.Discount + t.Charges)

	sc, bc := stateCode(d.Supply), stateCode(bizState)
	switch {
	case d.NoTax:
		t.Split = "none"
	case d.LUT || sc == "96":
		t.Split = "lut"
	case sc != "" && bc != "" && sc != bc:
		t.Split = "igst"
	default:
		t.Split = "cgst+sgst"
	}
	if t.Split == "cgst+sgst" || t.Split == "igst" {
		var tax float64
		for _, l := range lines {
			tax += l.base * l.rate / 100
		}
		tax = r2(tax)
		if t.Split == "igst" {
			t.IGST = tax
		} else {
			t.CGST = r2(tax / 2)
			t.SGST = r2(tax - t.CGST)
		}
		t.Tax = tax
	}
	t.Total = r2(t.Taxable + t.Tax)
	if d.RoundOff {
		rounded := math.Round(t.Total)
		t.RoundOff = r2(rounded - t.Total)
		t.Total = rounded
	}
	for _, p := range d.Payments {
		t.Received += p.Amount + p.TDS
	}
	t.Received = r2(t.Received)
	t.Balance = r2(math.Max(0, t.Total-t.Received))
	t.Words = Words(t.Total, cur)
	return t
}

// Parse reads a saved doc; an empty string is an empty doc.
func Parse(s string) (Doc, error) {
	var d Doc
	if strings.TrimSpace(s) == "" {
		return d, nil
	}
	err := json.Unmarshal([]byte(s), &d)
	return d, err
}

var ones = []string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "Eleven", "Twelve",
	"Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
var tens = []string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}

func below1000(n int64) string {
	var p []string
	if n >= 100 {
		p = append(p, ones[n/100]+" Hundred")
		n %= 100
	}
	if n >= 20 {
		w := tens[n/10]
		if n%10 > 0 {
			w += "-" + ones[n%10]
		}
		p = append(p, w)
	} else if n > 0 {
		p = append(p, ones[n])
	}
	return strings.Join(p, " ")
}

// indian writes n with crore, lakh and thousand.
func indian(n int64) string {
	if n == 0 {
		return "Zero"
	}
	var p []string
	for _, u := range []struct {
		v    int64
		name string
	}{{10000000, "Crore"}, {100000, "Lakh"}, {1000, "Thousand"}} {
		if n >= u.v {
			q := n / u.v
			if q >= 1000 { // more than 999 crore
				p = append(p, indian(q)+" "+u.name)
			} else {
				p = append(p, below1000(q)+" "+u.name)
			}
			n %= u.v
		}
	}
	if n > 0 {
		p = append(p, below1000(n))
	}
	return strings.Join(p, " ")
}

// international writes n with billion, million and thousand.
func international(n int64) string {
	if n == 0 {
		return "Zero"
	}
	var p []string
	for _, u := range []struct {
		v    int64
		name string
	}{{1000000000, "Billion"}, {1000000, "Million"}, {1000, "Thousand"}} {
		if n >= u.v {
			p = append(p, international(n/u.v)+" "+u.name)
			n %= u.v
		}
	}
	if n > 0 {
		p = append(p, below1000(n))
	}
	return strings.Join(p, " ")
}

// Words is the amount in words: "Rupees One Lakh Eighteen Thousand and
// Fifty Paise Only" or "US Dollars Two Hundred and Five Cents Only".
func Words(v float64, cur string) string {
	if v < 0 {
		v = -v
	}
	whole := int64(v)
	frac := int64(math.Round((v - float64(whole)) * 100))
	if frac == 100 {
		whole, frac = whole+1, 0
	}
	if strings.EqualFold(cur, "USD") {
		s := "US Dollars " + international(whole)
		if frac > 0 {
			s += " and " + below1000(frac) + " Cents"
		}
		return s + " Only"
	}
	s := "Rupees " + indian(whole)
	if frac > 0 {
		s += " and " + below1000(frac) + " Paise"
	}
	return s + " Only"
}
