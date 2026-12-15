package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
)

// Postgres is the ledger in a Postgres database (schema "studio").
type Postgres struct {
	DB *sql.DB
	// Seal encrypts the payee details. With NeedSeal and no Seal, payee
	// details can't be saved or read (they're never stored in the clear).
	Seal     *Sealer
	NeedSeal bool
}

// Open connects to url (a postgres:// connection string). With Supabase use
// the session pooler address; TLS is required unless the URL says otherwise.
func Open(url string) (*Postgres, error) {
	if !strings.Contains(url, "sslmode=") {
		sep := "?"
		if strings.Contains(url, "?") {
			sep = "&"
		}
		url += sep + "sslmode=require"
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(5) // the session pooler on Supabase's free plan allows few clients
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	db.SetConnMaxLifetime(30 * time.Minute)
	return &Postgres{DB: db}, nil
}

func (*Postgres) Durable() bool                    { return true }
func (s *Postgres) Ping(ctx context.Context) error { return s.DB.PingContext(ctx) }

func ns(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func num(b []byte) float64 { f, _ := strconv.ParseFloat(string(b), 64); return f }

func (s *Postgres) tx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := f(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ---- payee ----

const payeeCols = `coalesce(upi_id,''), coalesce(upi_name,''), coalesce(bank_name,''), coalesce(account_name,''), coalesce(account_no,''), coalesce(ifsc,''), coalesce(swift,''), updated_at, updated_by`

func scanPayee(row interface{ Scan(...any) error }) (Payee, error) {
	var p Payee
	err := row.Scan(&p.UPI, &p.UPIName, &p.Bank, &p.AccountName, &p.AccountNo, &p.IFSC, &p.SWIFT, &p.UpdatedAt, &p.UpdatedBy)
	return p, err
}

func (s *Postgres) sealed() bool { return s.Seal != nil || s.NeedSeal }

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// readPayee reads the payee; with sealing it opens the sealed value and
// checks it was saved by the latest change.
func (s *Postgres) readPayee(ctx context.Context, q rowQuerier) (Payee, bool, error) {
	if !s.sealed() {
		p, err := scanPayee(q.QueryRowContext(ctx, `select `+payeeCols+` from studio.payee where id = 1`))
		if errors.Is(err, sql.ErrNoRows) {
			return Payee{}, false, nil
		}
		return p, err == nil, err
	}
	var sealed sql.NullString
	var at time.Time
	var by string
	var last int64
	err := q.QueryRowContext(ctx, `select sealed, updated_at, updated_by, (select coalesce(max(id), 0) from studio.payee_changes) from studio.payee where id = 1`).Scan(&sealed, &at, &by, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return Payee{}, false, nil
	}
	if err != nil {
		return Payee{}, false, err
	}
	if s.Seal == nil {
		return Payee{}, true, ErrNoKey
	}
	var sp sealedPayee
	if !sealed.Valid {
		return Payee{}, true, ErrTampered
	}
	if err := s.Seal.open(aadPayee, sealed.String, &sp); err != nil {
		return Payee{}, true, err
	}
	if sp.Change != last {
		return Payee{}, true, fmt.Errorf("%w: saved by change %d, but the latest change is %d", ErrTampered, sp.Change, last)
	}
	p := sp.Payee
	p.UpdatedAt, p.UpdatedBy = at, by
	return p, true, nil
}

func (s *Postgres) Payee(ctx context.Context) (Payee, error) {
	p, _, err := s.readPayee(ctx, s.DB)
	return p, err
}

func (s *Postgres) SetPayee(ctx context.Context, p Payee, by, ip string) (bool, error) {
	if strings.TrimSpace(by) == "" {
		return false, errors.Join(ErrInvalid, errors.New("who is changing it?"))
	}
	if s.NeedSeal && s.Seal == nil {
		return false, ErrNoKey
	}
	p = p.normal()
	changed := false
	err := s.tx(ctx, func(tx *sql.Tx) error {
		// The lock makes two saves at once take turns, so the log's "before" is right.
		if _, err := tx.ExecContext(ctx, `select pg_advisory_xact_lock(hashtext('studio.payee'))`); err != nil {
			return err
		}
		cur, had, err := s.readPayee(ctx, tx)
		tampered := errors.Is(err, ErrTampered)
		if err != nil && !tampered {
			return err
		}
		if tampered { // saving genuine details is how it's put right
			had = false
		} else if had && cur.Same(p) || !had && p.Empty() {
			return nil
		}
		var before, after any
		if s.Seal != nil {
			after = sealJSON(s.Seal, p)
			if had {
				before = sealJSON(s.Seal, cur.details())
			}
		} else {
			b, _ := json.Marshal(p)
			after = b
			if had {
				b, _ := json.Marshal(cur.details())
				before = b
			}
		}
		if after == nil {
			return errors.New("couldn't encrypt the payment details")
		}
		var change int64
		if err := tx.QueryRowContext(ctx, `insert into studio.payee_changes (changed_by, before, after, ip) values ($1, $2, $3, $4) returning id`,
			by, before, after, ns(ip)).Scan(&change); err != nil {
			return err
		}
		if s.Seal != nil {
			sealed, err := s.Seal.seal(aadPayee, sealedPayee{Payee: p, Change: change})
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `insert into studio.payee (id, sealed, updated_at, updated_by) values (1, $1, now(), $2)
				on conflict (id) do update set sealed = excluded.sealed, upi_id = null, upi_name = null, bank_name = null, account_name = null,
				  account_no = null, ifsc = null, swift = null, updated_at = excluded.updated_at, updated_by = excluded.updated_by`, sealed, by)
			if err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `insert into studio.payee (id, upi_id, upi_name, bank_name, account_name, account_no, ifsc, swift, updated_at, updated_by)
			values (1, $1, $2, $3, $4, $5, $6, $7, now(), $8)
			on conflict (id) do update set upi_id = excluded.upi_id, upi_name = excluded.upi_name, bank_name = excluded.bank_name,
			  account_name = excluded.account_name, account_no = excluded.account_no, ifsc = excluded.ifsc, swift = excluded.swift,
			  updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			ns(p.UPI), ns(p.UPIName), ns(p.Bank), ns(p.AccountName), ns(p.AccountNo), ns(p.IFSC), ns(p.SWIFT), by); err != nil {
			return err
		}
		changed = true
		return nil
	})
	return changed, err
}

// sealJSON is a change-log value: {"sealed": "v1:…"}.
func sealJSON(s *Sealer, p Payee) any {
	v, err := s.seal(aadChange, p)
	if err != nil {
		return nil
	}
	b, _ := json.Marshal(map[string]string{"sealed": v})
	return b
}

// openJSON reads a change-log value, sealed or not.
func (s *Postgres) openJSON(b []byte) *Payee {
	var w struct {
		Sealed string `json:"sealed"`
	}
	_ = json.Unmarshal(b, &w)
	p := &Payee{}
	if w.Sealed == "" {
		_ = json.Unmarshal(b, p)
		return p
	}
	if s.Seal == nil || s.Seal.open(aadChange, w.Sealed, p) != nil {
		return &Payee{UPI: "(can't be read)"}
	}
	return p
}

func nullJSON(b []byte) any {
	if b == nil {
		return nil
	}
	return b
}

func (s *Postgres) PayeeChanges(ctx context.Context, limit int) ([]Change, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	rows, err := s.DB.QueryContext(ctx, `select id, changed_at, changed_by, coalesce(ip,''), before, after from studio.payee_changes order by id desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Change
	for rows.Next() {
		var c Change
		var before, after []byte
		if err := rows.Scan(&c.ID, &c.At, &c.By, &c.IP, &before, &after); err != nil {
			return nil, err
		}
		if before != nil {
			c.Before = s.openJSON(before)
		}
		c.After = *s.openJSON(after)
		out = append(out, c)
	}
	return out, rows.Err()
}

// ---- versions ----

const versionCols = `id, invoice_id, number, version, currency, total, doc, sha256, sent_at, sent_by`

func scanVersion(row interface{ Scan(...any) error }) (Version, error) {
	var v Version
	var total, doc []byte
	err := row.Scan(&v.ID, &v.InvoiceID, &v.Number, &v.Version, &v.Currency, &total, &doc, &v.SHA256, &v.SentAt, &v.SentBy)
	v.Total, v.Doc, v.Currency = num(total), doc, strings.TrimSpace(v.Currency)
	return v, err
}

func latestTx(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, invoiceID string) (Version, bool, error) {
	v, err := scanVersion(q.QueryRowContext(ctx, `select `+versionCols+` from studio.invoice_versions where invoice_id = $1 order by version desc limit 1`, invoiceID))
	if errors.Is(err, sql.ErrNoRows) {
		return Version{}, false, nil
	}
	return v, err == nil, err
}

func (s *Postgres) Latest(ctx context.Context, invoiceID string) (Version, bool, error) {
	return latestTx(ctx, s.DB, invoiceID)
}

func lockInvoice(ctx context.Context, tx *sql.Tx, invoiceID string) error {
	_, err := tx.ExecContext(ctx, `select pg_advisory_xact_lock(hashtext('studio.invoice:' || $1))`, invoiceID)
	return err
}

func insertVersion(ctx context.Context, tx *sql.Tx, v Version) (Version, error) {
	return scanVersion(tx.QueryRowContext(ctx, `insert into studio.invoice_versions (invoice_id, number, version, currency, total, doc, sha256, sent_by)
		values ($1, $2, $3, $4, $5, $6, $7, $8) returning `+versionCols,
		v.InvoiceID, v.Number, v.Version, v.Currency, strconv.FormatFloat(v.Total, 'f', 2, 64), []byte(v.Doc), v.SHA256, v.SentBy))
}

func (s *Postgres) Freeze(ctx context.Context, v Version) (Version, error) {
	if err := validVersion(&v); err != nil {
		return Version{}, err
	}
	var out Version
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := lockInvoice(ctx, tx, v.InvoiceID); err != nil {
			return err
		}
		cur, ok, err := latestTx(ctx, tx, v.InvoiceID)
		if err != nil {
			return err
		}
		if ok && cur.SHA256 == v.SHA256 && cur.Number == v.Number && cur.Currency == v.Currency {
			out = cur
			return nil
		}
		v.Version = cur.Version + 1
		out, err = insertVersion(ctx, tx, v)
		return err
	})
	return out, err
}

func (s *Postgres) Migrate(ctx context.Context, v Version, pays []Payment) (bool, error) {
	if err := validVersion(&v); err != nil {
		return false, err
	}
	for i := range pays {
		pays[i].InvoiceID = v.InvoiceID
		if err := validPayment(&pays[i]); err != nil {
			return false, err
		}
	}
	done := false
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := lockInvoice(ctx, tx, v.InvoiceID); err != nil {
			return err
		}
		if _, ok, err := latestTx(ctx, tx, v.InvoiceID); err != nil || ok {
			return err
		}
		v.Version = 1
		nv, err := insertVersion(ctx, tx, v)
		if err != nil {
			return err
		}
		for _, p := range pays {
			p.VersionID = nv.ID
			if _, _, err := insertPayment(ctx, tx, p); err != nil {
				return err
			}
		}
		done = true
		return nil
	})
	return done, err
}

// ---- orders ----

func (s *Postgres) AddOrder(ctx context.Context, o Order) error {
	if o.ID == "" || (o.Kind != "order" && o.Kind != "qr") || o.AmountMinor <= 0 || o.VersionID == "" {
		return errors.Join(ErrInvalid, errors.New("order needs an ID, kind, amount and version"))
	}
	var exp sql.NullTime
	if !o.ExpiresAt.IsZero() {
		exp = sql.NullTime{Time: o.ExpiresAt, Valid: true}
	}
	_, err := s.DB.ExecContext(ctx, `insert into studio.razorpay_orders (id, kind, invoice_version, amount_minor, currency, expires_at) values ($1, $2, $3, $4, $5, $6)`,
		o.ID, o.Kind, o.VersionID, o.AmountMinor, strings.ToUpper(o.Currency), exp)
	return err
}

const orderCols = `o.id, o.kind, o.invoice_version, o.amount_minor, o.currency, o.created_at, o.expires_at`

func scanOrder(row interface{ Scan(...any) error }, extra ...any) (Order, error) {
	var o Order
	var exp sql.NullTime
	err := row.Scan(append([]any{&o.ID, &o.Kind, &o.VersionID, &o.AmountMinor, &o.Currency, &o.CreatedAt, &exp}, extra...)...)
	o.Currency = strings.TrimSpace(o.Currency)
	if exp.Valid {
		o.ExpiresAt = exp.Time
	}
	return o, err
}

func (s *Postgres) Order(ctx context.Context, id string) (Order, Version, error) {
	o, err := scanOrder(s.DB.QueryRowContext(ctx, `select `+orderCols+` from studio.razorpay_orders o where o.id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, Version{}, ErrNotFound
	}
	if err != nil {
		return Order{}, Version{}, err
	}
	v, err := scanVersion(s.DB.QueryRowContext(ctx, `select `+versionCols+` from studio.invoice_versions where id = $1`, o.VersionID))
	return o, v, err
}

func (s *Postgres) OpenQR(ctx context.Context, versionID string, amountMinor int64, now time.Time) (Order, bool, error) {
	o, err := scanOrder(s.DB.QueryRowContext(ctx, `select `+orderCols+` from studio.razorpay_orders o
		where o.kind = 'qr' and o.invoice_version = $1 and o.amount_minor = $2 and o.expires_at > $3
		  and not exists (select 1 from studio.payments p where p.order_ref = o.id)
		order by o.created_at desc limit 1`, versionID, amountMinor, now.Add(10*time.Minute)))
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, false, nil
	}
	return o, err == nil, err
}

// ---- payments ----

const paymentCols = `id, invoice_id, coalesce(invoice_version::text,''), kind, provider, coalesce(provider_ref,''), coalesce(order_ref,''), amount, tds, currency, coalesce(method,''), paid_at, recorded_at, recorded_by, coalesce(note,''), coalesce(reverses,0)`

func scanPayment(row interface{ Scan(...any) error }) (Payment, error) {
	var p Payment
	var amt, tds []byte
	err := row.Scan(&p.ID, &p.InvoiceID, &p.VersionID, &p.Kind, &p.Provider, &p.Ref, &p.OrderRef, &amt, &tds, &p.Currency, &p.Method, &p.PaidAt, &p.RecordedAt, &p.RecordedBy, &p.Note, &p.Reverses)
	p.Amount, p.TDS, p.Currency = num(amt), num(tds), strings.TrimSpace(p.Currency)
	return p, err
}

func insertPayment(ctx context.Context, tx *sql.Tx, p Payment) (Payment, bool, error) {
	var ver, rev any
	if p.VersionID != "" {
		ver = p.VersionID
	}
	if p.Reverses != 0 {
		rev = p.Reverses
	}
	out, err := scanPayment(tx.QueryRowContext(ctx, `insert into studio.payments
		(invoice_id, invoice_version, kind, provider, provider_ref, order_ref, amount, tds, currency, method, paid_at, recorded_by, note, reverses)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		on conflict (provider, provider_ref) do nothing
		returning `+paymentCols,
		p.InvoiceID, ver, p.Kind, p.Provider, ns(p.Ref), ns(p.OrderRef), strconv.FormatFloat(p.Amount, 'f', 2, 64), strconv.FormatFloat(p.TDS, 'f', 2, 64),
		p.Currency, ns(p.Method), p.PaidAt, p.RecordedBy, ns(p.Note), rev))
	if errors.Is(err, sql.ErrNoRows) { // already recorded
		out, err = scanPayment(tx.QueryRowContext(ctx, `select `+paymentCols+` from studio.payments where provider = $1 and provider_ref = $2`, p.Provider, p.Ref))
		return out, false, err
	}
	var pe *pq.Error
	if errors.As(err, &pe) && pe.Constraint == "payments_one_reversal" {
		return Payment{}, false, ErrReversed
	}
	return out, err == nil, err
}

func (s *Postgres) AddPayment(ctx context.Context, p Payment) (Payment, bool, error) {
	if err := validPayment(&p); err != nil {
		return Payment{}, false, err
	}
	var out Payment
	var added bool
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := lockInvoice(ctx, tx, p.InvoiceID); err != nil {
			return err
		}
		if p.Kind == KindReversal {
			var inv string
			err := tx.QueryRowContext(ctx, `select invoice_id from studio.payments where id = $1 and kind <> 'reversal'`, p.Reverses).Scan(&inv)
			if errors.Is(err, sql.ErrNoRows) || err == nil && inv != p.InvoiceID {
				return fmt.Errorf("%w: no payment %d on this invoice", ErrNotFound, p.Reverses)
			}
			if err != nil {
				return err
			}
		}
		var err error
		out, added, err = insertPayment(ctx, tx, p)
		return err
	})
	return out, added, err
}

func (s *Postgres) Payments(ctx context.Context, invoiceID string) ([]Payment, error) {
	rows, err := s.DB.QueryContext(ctx, `select `+paymentCols+` from studio.payments where invoice_id = $1 order by id`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Payment
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Postgres) InvoicesWithPayments(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `select distinct invoice_id from studio.payments order by 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ---- webhooks ----

func (s *Postgres) WebhookSeen(ctx context.Context, id, event string, signatureOK bool, payload []byte) (bool, error) {
	if !json.Valid(payload) {
		payload = []byte(`{}`)
	}
	res, err := s.DB.ExecContext(ctx, `insert into studio.webhook_events (event_id, event, signature_ok, payload) values ($1, $2, $3, $4)
		on conflict (event_id) do update set error = studio.webhook_events.error where studio.webhook_events.processed_at is null`,
		id, event, signatureOK, payload)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil // 0: it was processed before
}

func (s *Postgres) WebhookDone(ctx context.Context, id, errMsg string) error {
	var err error
	if errMsg == "" {
		_, err = s.DB.ExecContext(ctx, `update studio.webhook_events set processed_at = now(), error = null where event_id = $1`, id)
	} else {
		_, err = s.DB.ExecContext(ctx, `update studio.webhook_events set error = $2 where event_id = $1`, id, errMsg)
	}
	return err
}
