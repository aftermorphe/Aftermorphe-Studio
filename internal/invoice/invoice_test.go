package invoice

import "testing"

func TestComputeSplitsGST(t *testing.T) {
	d := Doc{Supply: "19 West Bengal", Items: []Item{{Name: "Meta ads management", Qty: 1, Rate: 25000, GST: 18}, {Name: "AI ad creatives", Qty: 4, Rate: 2500, GST: 18}},
		Discount: Discount{Pct: true, Value: 10}}
	tot := Compute(d, "19 West Bengal", "INR")
	// 35,000 − 10% = 31,500; GST 18% = 5,670 split 2,835 + 2,835.
	if tot.Subtotal != 35000 || tot.Discount != 3500 || tot.Taxable != 31500 || tot.CGST != 2835 || tot.SGST != 2835 || tot.IGST != 0 || tot.Total != 37170 || tot.Split != "cgst+sgst" {
		t.Fatalf("same state: %+v", tot)
	}
	if tot.Words != "Rupees Thirty-Seven Thousand One Hundred Seventy Only" {
		t.Fatalf("words: %q", tot.Words)
	}
	d.Supply = "27 Maharashtra"
	if tot := Compute(d, "19 West Bengal", "INR"); tot.IGST != 5670 || tot.CGST != 0 || tot.Split != "igst" {
		t.Fatalf("another state: %+v", tot)
	}
	d.Supply = "96 Outside India"
	if tot := Compute(d, "19 West Bengal", "USD"); tot.Tax != 0 || tot.Split != "lut" || tot.Total != 31500 {
		t.Fatalf("export: %+v", tot)
	}
}

func TestPaymentsRoundOffAndWords(t *testing.T) {
	d := Doc{Items: []Item{{Qty: 3, Rate: 333.33, GST: 18}}, RoundOff: true,
		Payments: []Payment{{Amount: 900, Date: "2026-12-01"}, {Amount: 0, TDS: 20}}}
	tot := Compute(d, "19 West Bengal", "INR")
	// 999.99 + 180.00 = 1179.99 → 1180, round-off +0.01; received 920.
	if tot.Total != 1180 || tot.RoundOff != 0.01 || tot.Received != 920 || tot.Balance != 260 {
		t.Fatalf("%+v", tot)
	}
	for v, want := range map[float64]string{
		118000.5: "Rupees One Lakh Eighteen Thousand and Fifty Paise Only",
		25000000: "Rupees Two Crore Fifty Lakh Only",
		0:        "Rupees Zero Only",
	} {
		if got := Words(v, "INR"); got != want {
			t.Errorf("%v: %q", v, got)
		}
	}
	if got := Words(1205.05, "USD"); got != "US Dollars One Thousand Two Hundred Five and Five Cents Only" {
		t.Errorf("usd: %q", got)
	}
}
