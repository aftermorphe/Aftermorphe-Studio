package httpapi

import (
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/audit"
)

func TestByIG(t *testing.T) {
	d := audit.Dataset{
		Ads:     []audit.AdRow{{ID: "a", IGUser: "1", Spend: 10}, {ID: "b", IGUser: "2", Spend: 5}, {ID: "c", Spend: 1}},
		AdDaily: []audit.AdDay{{AdID: "a", Day: "2026-12-01", Spend: 10}, {AdID: "b", Day: "2026-12-01", Spend: 5}, {AdID: "c", Day: "2026-12-02", Spend: 1}},
	}
	one := byIG(d, "1")
	if len(one.Ads) != 1 || one.Ads[0].ID != "a" || len(one.AdDaily) != 1 || one.AdDaily[0].AdID != "a" {
		t.Fatalf("%+v", one)
	}
	none := byIG(d, "none")
	if len(none.Ads) != 1 || none.Ads[0].ID != "c" || len(none.AdDaily) != 1 {
		t.Fatalf("%+v", none)
	}
	if len(d.Ads) != 3 {
		t.Fatal("original changed")
	}
}
