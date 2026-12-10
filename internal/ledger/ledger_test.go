package ledger

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

//go:embed schema.sql
var schema string

// stores runs f on the memory ledger and, when LEDGER_TEST_DSN names a
// scratch Postgres database, on a fresh copy of the real schema there.
func stores(t *testing.T, f func(t *testing.T, s Store)) {
	t.Run("memory", func(t *testing.T) { f(t, &Memory{Keep: true}) })
	dsn := os.Getenv("LEDGER_TEST_DSN")
	if dsn == "" {
		return
	}
	for _, sealed := range []bool{false, true} {
		name := "postgres"
		if sealed {
			name = "postgres-sealed"
		}
		t.Run(name, func(t *testing.T) { f(t, freshPG(t, dsn, sealed)) })
	}
}

const testKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=" // 32 bytes

func freshPG(t *testing.T, dsn string, sealed bool) *Postgres {
	pg, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if sealed {
		if pg.Seal, err = NewSealer(testKey); err != nil {
			t.Fatal(err)
		}
		pg.NeedSeal = true
	}
	{
		t.Cleanup(func() { pg.DB.Close() })
		if _, err := pg.DB.Exec(`drop schema if exists studio cascade`); err != nil {
			t.Fatal(err)
		}
		if _, err := pg.DB.Exec(schema); err != nil {
			t.Fatal("schema:", err)
		}
	}
	return pg
}

var ctx = context.Background()

func doc(s string) json.RawMessage { return json.RawMessage(`{"items":"` + s + `"}`) }

func TestPayee(t *testing.T) {
	stores(t, func(t *testing.T, s Store) {
		p, _ := s.Payee(ctx)
		if !p.Empty() {
			t.Fatal("new payee should be empty")
		}
		if ch, err := s.SetPayee(ctx, Payee{}, "a@x", ""); err != nil || ch {
			t.Fatal("empty first save should change nothing", ch, err)
		}
		if _, err := s.SetPayee(ctx, Payee{UPI: "x@y"}, "", ""); !errors.Is(err, ErrInvalid) {
			t.Fatal("needs who")
		}
		ch, err := s.SetPayee(ctx, Payee{UPI: " Agency@OKAXIS ", AccountNo: "1234 5678", IFSC: "hdfc0001234"}, "a@x", "1.2.3.4")
		if err != nil || !ch {
			t.Fatal(ch, err)
		}
		p, _ = s.Payee(ctx)
		if p.UPI != "agency@okaxis" || p.AccountNo != "12345678" || p.IFSC != "HDFC0001234" || p.UpdatedBy != "a@x" {
			t.Fatalf("%+v", p)
		}
		if ch, _ := s.SetPayee(ctx, p, "b@x", ""); ch {
			t.Fatal("same details should not log a change")
		}
		s.SetPayee(ctx, Payee{UPI: "new@ybl"}, "b@x", "5.6.7.8")
		log, err := s.PayeeChanges(ctx, 10)
		if err != nil || len(log) != 2 {
			t.Fatal(log, err)
		}
		if log[0].By != "b@x" || log[0].Before == nil || log[0].Before.UPI != "agency@okaxis" || log[0].After.UPI != "new@ybl" || log[0].IP != "5.6.7.8" {
			t.Fatalf("%+v", log[0])
		}
		if log[1].Before != nil {
			t.Fatal("first change has no before")
		}
	})
}

func TestFreezeAndMigrate(t *testing.T) {
	stores(t, func(t *testing.T, s Store) {
		v1, err := s.Freeze(ctx, Version{InvoiceID: "inv1", Number: "INV-1", Currency: "inr", Total: 1180, Doc: doc("a"), SentBy: "a@x"})
		if err != nil || v1.Version != 1 || v1.Currency != "INR" || v1.SHA256 != Hash(doc("a")) {
			t.Fatalf("%+v %v", v1, err)
		}
		same, _ := s.Freeze(ctx, Version{InvoiceID: "inv1", Number: "INV-1", Currency: "INR", Total: 1180, Doc: doc("a"), SentBy: "b@x"})
		if same.ID != v1.ID {
			t.Fatal("same document should not make a new version")
		}
		v2, _ := s.Freeze(ctx, Version{InvoiceID: "inv1", Number: "INV-1", Currency: "INR", Total: 2360, Doc: doc("b"), SentBy: "a@x"})
		if v2.Version != 2 || v2.ID == v1.ID {
			t.Fatalf("%+v", v2)
		}
		got, ok, _ := s.Latest(ctx, "inv1")
		if !ok || got.ID != v2.ID || got.Total != 2360 {
			t.Fatalf("%+v", got)
		}
		if _, ok, _ := s.Latest(ctx, "none"); ok {
			t.Fatal("no version expected")
		}
		if _, err := s.Freeze(ctx, Version{InvoiceID: "x", Currency: "INR", Doc: []byte("{"), SentBy: "a"}); !errors.Is(err, ErrInvalid) {
			t.Fatal("bad JSON accepted")
		}
		// Migrate: once only, with its payments.
		pays := []Payment{{Kind: KindPayment, Provider: Manual, Amount: 500, TDS: 20, Currency: "INR", Method: "UPI", PaidAt: time.Now(), RecordedBy: "migration"}}
		ok, err = s.Migrate(ctx, Version{InvoiceID: "inv2", Number: "INV-2", Currency: "INR", Total: 1000, Doc: doc("c"), SentBy: "migration"}, pays)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		if ok, _ := s.Migrate(ctx, Version{InvoiceID: "inv2", Number: "INV-2", Currency: "INR", Total: 1000, Doc: doc("c"), SentBy: "migration"}, pays); ok {
			t.Fatal("migrated twice")
		}
		list, _ := s.Payments(ctx, "inv2")
		if len(list) != 1 || Received(list, "INR") != 520 || list[0].VersionID == "" {
			t.Fatalf("%+v", list)
		}
	})
}

func TestPaymentsAndOrders(t *testing.T) {
	stores(t, func(t *testing.T, s Store) {
		v, _ := s.Freeze(ctx, Version{InvoiceID: "inv1", Number: "INV-1", Currency: "INR", Total: 1000, Doc: doc("a"), SentBy: "a@x"})
		if err := s.AddOrder(ctx, Order{ID: "order_1", Kind: "order", VersionID: v.ID, AmountMinor: 100000, Currency: "inr"}); err != nil {
			t.Fatal(err)
		}
		o, ov, err := s.Order(ctx, "order_1")
		if err != nil || o.AmountMinor != 100000 || o.Currency != "INR" || ov.ID != v.ID {
			t.Fatalf("%+v %+v %v", o, ov, err)
		}
		if _, _, err := s.Order(ctx, "order_nope"); !errors.Is(err, ErrNotFound) {
			t.Fatal("unknown order found")
		}
		now := time.Now()
		s.AddOrder(ctx, Order{ID: "qr_old", Kind: "qr", VersionID: v.ID, AmountMinor: 100000, Currency: "INR", ExpiresAt: now.Add(5 * time.Minute)})
		s.AddOrder(ctx, Order{ID: "qr_ok", Kind: "qr", VersionID: v.ID, AmountMinor: 100000, Currency: "INR", ExpiresAt: now.Add(24 * time.Hour)})
		if q, ok, _ := s.OpenQR(ctx, v.ID, 100000, now); !ok || q.ID != "qr_ok" {
			t.Fatalf("open QR: %+v %v", q, ok)
		}
		if _, ok, _ := s.OpenQR(ctx, v.ID, 50000, now); ok {
			t.Fatal("QR for another amount")
		}

		pay := Payment{InvoiceID: "inv1", VersionID: v.ID, Kind: KindPayment, Provider: Razorpay, Ref: "pay_1", OrderRef: "qr_ok", Amount: 1000, Currency: "INR", Method: "upi", PaidAt: now, RecordedBy: "razorpay"}
		p1, added, err := s.AddPayment(ctx, pay)
		if err != nil || !added || p1.ID == 0 {
			t.Fatal(added, err)
		}
		if again, added, err := s.AddPayment(ctx, pay); err != nil || added || again.ID != p1.ID {
			t.Fatal("same Razorpay payment recorded twice", added, err)
		}
		if _, ok, _ := s.OpenQR(ctx, v.ID, 100000, now); ok {
			t.Fatal("a paid QR is not open")
		}
		if _, _, err := s.AddPayment(ctx, Payment{InvoiceID: "inv1", Kind: KindPayment, Provider: Razorpay, Amount: 1, Currency: "INR", PaidAt: now, RecordedBy: "x"}); !errors.Is(err, ErrInvalid) {
			t.Fatal("Razorpay payment without ID accepted")
		}
		if _, _, err := s.AddPayment(ctx, Payment{InvoiceID: "inv1", Kind: KindPayment, Provider: Manual, Amount: 0, Currency: "INR", PaidAt: now, RecordedBy: "x"}); !errors.Is(err, ErrInvalid) {
			t.Fatal("zero payment accepted")
		}

		m, _, err := s.AddPayment(ctx, Payment{InvoiceID: "inv1", Kind: KindPayment, Provider: Manual, Amount: 200, Currency: "INR", Method: "Cash", PaidAt: now, RecordedBy: "a@x"})
		if err != nil {
			t.Fatal(err)
		}
		list, _ := s.Payments(ctx, "inv1")
		if Received(list, "INR") != 1200 {
			t.Fatal(Received(list, "INR"))
		}
		rev := Payment{InvoiceID: "inv1", Kind: KindReversal, Provider: Manual, Amount: 200, Currency: "INR", PaidAt: now, RecordedBy: "a@x", Reverses: m.ID}
		if _, _, err := s.AddPayment(ctx, rev); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.AddPayment(ctx, rev); !errors.Is(err, ErrReversed) {
			t.Fatal("reversed twice:", err)
		}
		other := rev
		other.InvoiceID, other.Reverses = "inv9", p1.ID
		if _, _, err := s.AddPayment(ctx, other); !errors.Is(err, ErrNotFound) {
			t.Fatal("reversed a payment on another invoice:", err)
		}
		list, _ = s.Payments(ctx, "inv1")
		if Received(list, "INR") != 1000 || len(Net(list)) != 1 || Net(list)[0].Ref != "pay_1" {
			t.Fatalf("%v %+v", Received(list, "INR"), Net(list))
		}
		ids, _ := s.InvoicesWithPayments(ctx)
		if strings.Join(ids, ",") != "inv1" {
			t.Fatal(ids)
		}
	})
}

func TestWebhooks(t *testing.T) {
	stores(t, func(t *testing.T, s Store) {
		if n, err := s.WebhookSeen(ctx, "evt_1", "payment.captured", true, []byte(`{"a":1}`)); err != nil || !n {
			t.Fatal(n, err)
		}
		// Not processed yet (failed): a retry is new again.
		s.WebhookDone(ctx, "evt_1", "boom")
		if n, _ := s.WebhookSeen(ctx, "evt_1", "payment.captured", true, []byte(`{}`)); !n {
			t.Fatal("retry of a failed event should be processed")
		}
		s.WebhookDone(ctx, "evt_1", "")
		if n, _ := s.WebhookSeen(ctx, "evt_1", "payment.captured", true, []byte(`{}`)); n {
			t.Fatal("processed event delivered again should be skipped")
		}
	})
}

// The database itself refuses to change money rows.
func TestPostgresRowsArePermanent(t *testing.T) {
	stores(t, func(t *testing.T, s Store) {
		pg, ok := s.(*Postgres)
		if !ok {
			t.Skip("database rule")
		}
		v, _ := s.Freeze(ctx, Version{InvoiceID: "inv1", Number: "INV-1", Currency: "INR", Total: 10, Doc: doc("a"), SentBy: "a"})
		s.AddPayment(ctx, Payment{InvoiceID: "inv1", Kind: KindPayment, Provider: Manual, Amount: 5, Currency: "INR", PaidAt: time.Now(), RecordedBy: "a"})
		s.SetPayee(ctx, Payee{UPI: "a@b"}, "a", "")
		for _, q := range []string{
			`update studio.payments set amount = 1`, `delete from studio.payments`,
			`update studio.invoice_versions set total = 1`, `delete from studio.invoice_versions where id = '` + v.ID + `'`,
			`delete from studio.payee_changes`,
		} {
			if _, err := pg.DB.Exec(q); err == nil || !strings.Contains(err.Error(), "permanent") {
				t.Errorf("%s: %v", q, err)
			}
		}
	})
}

func TestSealer(t *testing.T) {
	if _, err := NewSealer("short"); err == nil {
		t.Fatal("bad key accepted")
	}
	a, _ := NewSealer(testKey)
	b, _ := NewSealer("ZmVkY2JhOTg3NjU0MzIxMGZlZGNiYTk4NzY1NDMyMTA=")
	v, _ := a.seal(aadPayee, Payee{AccountNo: "123456789"})
	if strings.Contains(v, "123456789") {
		t.Fatal("not encrypted")
	}
	var p Payee
	if err := a.open(aadPayee, v, &p); err != nil || p.AccountNo != "123456789" {
		t.Fatal(p, err)
	}
	if b.open(aadPayee, v, &p) == nil {
		t.Fatal("opened with another key")
	}
	if a.open(aadChange, v, &p) == nil {
		t.Fatal("a value moved to another place still opened")
	}
	if a.open(aadPayee, v[:len(v)-4]+"AAAA", &p) == nil {
		t.Fatal("altered value opened")
	}
}

// With the key, the database holds no payment detail in the clear, and a
// change made without the key is caught.
func TestPayeeSealedInPostgres(t *testing.T) {
	dsn := os.Getenv("LEDGER_TEST_DSN")
	if dsn == "" {
		t.Skip("set LEDGER_TEST_DSN")
	}
	pg := freshPG(t, dsn, true)
	s := Store(pg)
	s.SetPayee(ctx, Payee{UPI: "old@okaxis", AccountNo: "111111111", IFSC: "HDFC0000001"}, "a", "")
	var oldSealed string
	pg.DB.QueryRow(`select sealed from studio.payee`).Scan(&oldSealed)
	s.SetPayee(ctx, Payee{UPI: "agency@okaxis", AccountNo: "123456789", IFSC: "HDFC0001234"}, "a", "")

	var dump string
	pg.DB.QueryRow(`select coalesce(string_agg(t::text, ' '), '') from (select * from studio.payee) t`).Scan(&dump)
	var log string
	pg.DB.QueryRow(`select string_agg(before::text || after::text, ' ') from studio.payee_changes`).Scan(&log)
	if strings.Contains(dump+log, "123456789") || strings.Contains(dump+log, "agency@okaxis") {
		t.Fatalf("details stored in the clear: %s %s", dump, log)
	}
	if p, err := s.Payee(ctx); err != nil || p.AccountNo != "123456789" {
		t.Fatal(p, err)
	}
	if ch, _ := s.PayeeChanges(ctx, 5); len(ch) != 2 || ch[0].After.UPI != "agency@okaxis" || ch[0].Before.UPI != "old@okaxis" {
		t.Fatalf("log: %+v", ch)
	}

	check := func(what, q string, args ...any) {
		t.Helper()
		if _, err := pg.DB.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if _, err := s.Payee(ctx); !errors.Is(err, ErrTampered) {
			t.Fatalf("%s not caught: %v", what, err)
		}
	}
	var good string
	pg.DB.QueryRow(`select sealed from studio.payee`).Scan(&good)
	check("an older genuine value copied back", `update studio.payee set sealed = $1`, oldSealed)
	check("a changed value", `update studio.payee set sealed = $1`, good[:len(good)-6]+"AAAAA=")
	var logged string
	pg.DB.QueryRow(`select after->>'sealed' from studio.payee_changes order by id desc limit 1`).Scan(&logged)
	check("a change-log value moved in", `update studio.payee set sealed = $1`, logged)
	check("no sealed value", `update studio.payee set sealed = null, account_no = '999999999'`)
	if _, err := pg.DB.Exec(`update studio.payee set sealed = $1, account_no = '9'`, good); err == nil {
		t.Fatal("clear details stored next to a sealed value")
	}

	// Saving genuine details in Studio puts it right.
	if ch, err := s.SetPayee(ctx, Payee{UPI: "agency@okaxis", AccountNo: "123456789", IFSC: "HDFC0001234"}, "a", ""); err != nil || !ch {
		t.Fatal(ch, err)
	}
	if p, err := s.Payee(ctx); err != nil || p.UPI != "agency@okaxis" {
		t.Fatal(p, err)
	}
	// Without the key nothing is read or saved.
	nokey := &Postgres{DB: pg.DB, NeedSeal: true}
	if _, err := nokey.Payee(ctx); !errors.Is(err, ErrNoKey) {
		t.Fatal(err)
	}
	if _, err := nokey.SetPayee(ctx, Payee{UPI: "x@y"}, "a", ""); !errors.Is(err, ErrNoKey) {
		t.Fatal(err)
	}
}
