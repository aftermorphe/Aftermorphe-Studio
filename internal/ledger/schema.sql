-- The payments database (Postgres, Supabase project aftermorphe-studio).
-- This file is the whole schema, in the order it was applied; the tests
-- build a fresh database from it. Money rows are permanent: the trigger
-- refuses UPDATE and DELETE, so a mistake is corrected with a new row.

-- 001 payments_ledger
create schema if not exists studio;

create or replace function studio.forbid_change() returns trigger
language plpgsql set search_path = '' as $$
begin
  raise exception '% rows are permanent: add a new row instead', tg_table_name;
end $$;

-- Where clients pay: one row, changed only through Studio.
create table studio.payee (
  id           smallint primary key default 1 check (id = 1),
  upi_id       text,
  upi_name     text,
  bank_name    text,
  account_name text,
  account_no   text,
  ifsc         text,
  swift        text,
  updated_at   timestamptz not null default now(),
  updated_by   text not null default 'setup'
);

-- Every change to the payee, with who made it.
create table studio.payee_changes (
  id         bigint generated always as identity primary key,
  changed_at timestamptz not null default now(),
  changed_by text not null,
  before     jsonb,
  after      jsonb not null,
  ip         text
);

-- The invoice exactly as the client was shown it.
create table studio.invoice_versions (
  id         uuid primary key default gen_random_uuid(),
  invoice_id text not null,
  number     text not null,
  version    integer not null check (version > 0),
  currency   char(3) not null,
  total      numeric not null check (total >= 0),
  doc        jsonb not null,
  sha256     text not null,
  sent_at    timestamptz not null default now(),
  sent_by    text not null,
  unique (invoice_id, version)
);
create index invoice_versions_invoice_id_version_idx on studio.invoice_versions (invoice_id, version desc);

-- Orders and QR codes Studio created at Razorpay: a payment is accepted
-- only against one of these, for its exact amount.
create table studio.razorpay_orders (
  id              text primary key,
  kind            text not null check (kind in ('order', 'qr')),
  invoice_version uuid not null references studio.invoice_versions (id),
  amount_minor    bigint not null check (amount_minor > 0),
  currency        char(3) not null,
  created_at      timestamptz not null default now(),
  expires_at      timestamptz
);

create table studio.payments (
  id              bigint generated always as identity primary key,
  invoice_id      text not null,
  invoice_version uuid references studio.invoice_versions (id),
  kind            text not null default 'payment' check (kind in ('payment', 'refund')),
  provider        text not null check (provider in ('razorpay', 'manual')),
  provider_ref    text,
  order_ref       text references studio.razorpay_orders (id),
  amount          numeric not null check (amount > 0),
  currency        char(3) not null,
  method          text,
  paid_at         timestamptz not null,
  recorded_at     timestamptz not null default now(),
  recorded_by     text not null,
  note            text,
  unique (provider, provider_ref),
  check (provider = 'manual' or provider_ref is not null)
);
create index payments_invoice_id_idx on studio.payments (invoice_id);

create table studio.webhook_events (
  event_id     text primary key,
  event        text not null,
  signature_ok boolean not null,
  payload      jsonb not null,
  received_at  timestamptz not null default now(),
  processed_at timestamptz,
  error        text
);

create table studio.reconciliations (
  id          bigint generated always as identity primary key,
  ran_at      timestamptz not null default now(),
  window_from timestamptz not null,
  window_to   timestamptz not null,
  ok          boolean not null,
  mismatches  jsonb not null default '[]'
);

create trigger payments_permanent before update or delete on studio.payments for each row execute function studio.forbid_change();
create trigger versions_permanent before update or delete on studio.invoice_versions for each row execute function studio.forbid_change();
create trigger payee_changes_permanent before update or delete on studio.payee_changes for each row execute function studio.forbid_change();
create trigger orders_permanent before update or delete on studio.razorpay_orders for each row execute function studio.forbid_change();

-- 002 payments_tds_reversals: TDS counts as received; a payment entered by
-- mistake is cancelled by a reversal row that points at it.
alter table studio.payments drop constraint payments_kind_check;
alter table studio.payments add constraint payments_kind_check check (kind in ('payment', 'refund', 'reversal'));
alter table studio.payments add column tds numeric not null default 0 check (tds >= 0);
alter table studio.payments add column reverses bigint references studio.payments (id);
alter table studio.payments drop constraint payments_amount_check;
alter table studio.payments add constraint payments_amount_check check (amount >= 0 and amount + tds > 0);
alter table studio.payments add constraint payments_reversal_check check ((kind = 'reversal') = (reverses is not null));
create unique index payments_one_reversal on studio.payments (reverses) where reverses is not null;

create view studio.invoice_balances as
select v.invoice_id, v.number, v.version, v.currency, v.total,
       coalesce(sum(case when p.kind = 'payment' then p.amount + p.tds else -(p.amount + p.tds) end), 0) as received,
       v.total - coalesce(sum(case when p.kind = 'payment' then p.amount + p.tds else -(p.amount + p.tds) end), 0) as balance
from (select distinct on (invoice_id) * from studio.invoice_versions order by invoice_id, version desc) v
left join studio.payments p on p.invoice_id = v.invoice_id and p.currency = v.currency
group by v.invoice_id, v.number, v.version, v.currency, v.total;

-- 003 payee_sealed: the payee details are stored encrypted (AES-256-GCM,
-- key held only by the Studio server), never in the clear columns.
alter table studio.payee add column sealed text;
alter table studio.payee add constraint payee_sealed_only check (sealed is null or (upi_id is null and upi_name is null and bank_name is null
  and account_name is null and account_no is null and ifsc is null and swift is null));

-- Nothing here is reachable through Supabase's public API: row-level
-- security is on with no policies, and only the Studio server connects.
alter table studio.payee enable row level security;
alter table studio.payee_changes enable row level security;
alter table studio.invoice_versions enable row level security;
alter table studio.razorpay_orders enable row level security;
alter table studio.payments enable row level security;
alter table studio.webhook_events enable row level security;
alter table studio.reconciliations enable row level security;
