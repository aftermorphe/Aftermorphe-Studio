/* Studio → Invoices: invoices, quotations and proformas (feature set modelled
   on Refrens, in Studio's own look). A list with what's owed and its ageing,
   and a builder with a live preview of the document the client gets. */
(() => {
const P = window.AMP;
const { esc, hd, api, toast, pill, fdt, mny, today, addD, invStatus, invBal, tile, ICOL } = P;
const D = () => P.D();
const render = () => P.render();
const IV = window.AMInvoice;
const KINDS = [['Invoice', 'Invoices'], ['Quotation', 'Quotations'], ['Proforma', 'Proformas']];
const GST_RATES = [0, 5, 12, 18, 28];
const UNITS = ['', 'hrs', 'days', 'month', 'post', 'reel', 'video', 'pcs', 'project'];
const SAC = [['998361', 'Advertising services'], ['998365', 'Sale of ad space or time'], ['998314', 'IT design & development (websites)'], ['998397', 'Online content (photos, videos)'], ['998371', 'Market research'], ['998311', 'Management consulting']];

// list state
const L = { kind: 'Invoice', status: 'all', q: '', sum: null, sumAt: 0 };
// builder state
const B = { id: '', rec: null, doc: null, dirty: false, busy: '', link: '', pay: null, showPay: false };
// Online payment (Razorpay) set up in Connections?
const PAY = { ready: false, live: false, loaded: false, db: null };
// Where clients pay: kept in the payments database, not Notion.
const PAYEE = { p: {}, changes: [], loaded: false, durable: true, problem: '' };
function loadPay() {
  if (PAY.loaded) return; PAY.loaded = true;
  api('GET', '/api/payments/status').then(r => { Object.assign(PAY, r.razorpay || {}); PAY.db = r.database || null; render(); }).catch(() => { });
  loadPayee();
}
function loadPayee() { return api('GET', '/api/payee').then(r => { PAYEE.p = r.payee || {}; PAYEE.changes = r.changes || []; PAYEE.durable = r.durable !== false; PAYEE.problem = r.problem || ''; PAYEE.loaded = true; render(); }).catch(() => { }); }

const kindOf = x => x.kind || 'Invoice';
const PAYEE_KEYS = ['upi', 'upiName', 'bank', 'accName', 'accNo', 'ifsc', 'swift'];
const payeeOf = () => { const o = {}; PAYEE_KEYS.forEach(k => o[k] = PAYEE.p[k] || ''); return o; };
const biz = () => D().biz[0] ? Object.assign({}, D().biz[0], payeeOf()) : null;
const bizState = () => (biz() && biz().state) || '19 West Bengal';
const parseDoc = s => { try { return s ? JSON.parse(s) : null; } catch (_) { return null; } };
const states = () => (L.sum && L.sum.states) || [];

async function loadSum(force) {
  if (!force && L.sum && Date.now() - L.sumAt < 60000) return;
  try { L.sum = await api('GET', '/api/inv/summary'); L.sumAt = Date.now(); if (/^inv/.test(P.page())) render(); } catch (_) { }
}

// ---------------- list ----------------
function pInvList() {
  loadSum(); loadPay();
  const all = D().inv.filter(x => kindOf(x) === L.kind);
  const isInv = L.kind === 'Invoice', m = today().slice(0, 7);
  const pair = list => { const s = { INR: 0, USD: 0 }; list.forEach(([v, c]) => s[c === 'USD' ? 'USD' : 'INR'] += +v || 0); return [s.INR ? mny(s.INR, 'INR') : '', s.USD ? mny(s.USD, 'USD') : ''].filter(Boolean).join(' + ') || mny(0, 'INR'); };
  const open = all.filter(x => x.status === 'Sent' || x.status === 'Partially paid');
  const od = open.filter(x => invStatus(x) === 'Overdue');
  let tiles;
  if (isInv) {
    const issued = all.filter(x => (x.issued || '').startsWith(m) && x.status !== 'Cancelled' && x.status !== 'Draft');
    const recvd = all.filter(x => (x.paidOn || '').startsWith(m) || x.status === 'Partially paid');
    tiles = `<div class="stiles">${tile('Invoiced this month', pair(issued.map(x => [x.amount, x.cur])), issued.length + ' invoice' + (issued.length === 1 ? '' : 's'), 'lav')}${tile('Received this month', pair(recvd.map(x => [x.paid || (x.status === 'Paid' ? x.amount : 0), x.cur])), 'Payments recorded', 'sage')}${tile('Outstanding', pair(open.map(x => [invBal(x), x.cur])), open.length + ' unpaid', 'butter')}${tile('Overdue', pair(od.map(x => [invBal(x), x.cur])), od.length + ' past due date', 'pink')}</div>`;
  } else {
    const c = s => all.filter(x => x.status === s);
    tiles = `<div class="stiles">${tile('Open', c('Sent').length, pair(c('Sent').map(x => [x.amount, x.cur])), 'lav')}${tile(L.kind === 'Quotation' ? 'Accepted' : 'Converted', c('Accepted').length, pair(c('Accepted').map(x => [x.amount, x.cur])), 'sage')}${tile('Declined', c('Declined').length, '', 'peach')}${tile('Drafts', c('Draft').length, 'Not sent yet', 'butter')}</div>`;
  }
  const filters = isInv ? [['all', 'All'], ['Draft', 'Drafts'], ['unpaid', 'Unpaid'], ['Partially paid', 'Part paid'], ['Overdue', 'Overdue'], ['Paid', 'Paid'], ['Cancelled', 'Cancelled']] : [['all', 'All'], ['Draft', 'Drafts'], ['Sent', 'Open'], ['Accepted', 'Accepted'], ['Declined', 'Declined']];
  const q = L.q.trim().toLowerCase();
  const rows = all.filter(x => {
    const s = invStatus(x);
    if (L.status === 'unpaid' ? !(s === 'Sent' || s === 'Partially paid' || s === 'Overdue') : L.status !== 'all' && s !== L.status) return false;
    return !q || [x.number, x.client].join(' ').toLowerCase().includes(q);
  }).sort((a, b) => (b.issued || '').localeCompare(a.issued || '') || String(b.number || '').localeCompare(String(a.number || '')));
  const age = L.sum && L.sum.ageing;
  const ageing = isInv && age && age.some(b => b.count) ? `<div class="spanel"><h2>What clients owe, by days overdue</h2><div class="ivage">${age.map((b, i) => `<div class="ivage-b${i > 2 ? ' late' : ''}"><small>${esc(b.label)}</small><b>${[b.INR ? mny(b.INR, 'INR') : '', b.USD ? mny(b.USD, 'USD') : ''].filter(Boolean).join(' + ') || '—'}</b><span>${b.count} invoice${b.count === 1 ? '' : 's'}</span></div>`).join('')}</div></div>` : '';
  const newBtns = `<button type="button" class="sbtn" data-iv="new" data-kind="${L.kind}">+ New ${L.kind.toLowerCase()}</button><button type="button" class="sbtn ghost" data-iv="biz">Business details</button><button type="button" class="sbtn ghost" data-iv="payee">Payment details</button>`;
  const tabs = `<div class="sseg ivtabs" role="group" aria-label="Document type">${KINDS.map(([k, l]) => `<button type="button" data-iv="kind" data-v="${k}" aria-pressed="${L.kind === k}">${l} <small>${D().inv.filter(x => kindOf(x) === k).length}</small></button>`).join('')}</div>`;
  const bizNote = biz() ? '' : `<div class="spanel pjsetup"><div><h2>Add your business details first</h2><p style="margin:0">Your name, address and GSTIN appear on every invoice. Bank account and UPI ID go in Payment details.</p></div><button type="button" class="sbtn" data-iv="biz">Add business details</button></div>`;
  const payeeNote = PAYEE.problem ? `<div class="spanel pjsetup"><div><h2>Check your payment details</h2><p style="margin:0">${esc(PAYEE.problem)}</p></div><button type="button" class="sbtn" data-iv="payee">Payment details</button></div>` : '';
  const dbNote = PAY.db && (!PAY.db.durable || !PAY.db.ok) ? `<div class="spanel pjsetup"><div><h2>${PAY.db.durable ? 'The payments database isn’t answering' : 'The payments database isn’t connected'}</h2><p style="margin:0">${PAY.db.durable ? 'Payments can’t be recorded and clients can’t pay online until it’s back. Try again in a minute.' : 'Set DATABASE_URL on the server. Until then payments aren’t kept and clients can’t pay online.'}</p></div></div>` : '';
  const table = rows.length ? `<table class="stbl stack ivlist"><thead><tr><th>No.</th><th>Client</th><th>Date</th><th>${isInv ? 'Due' : 'Valid until'}</th><th class="n">Amount</th>${isInv ? '<th class="n">Balance</th>' : ''}<th>Status</th><th></th></tr></thead><tbody>${rows.map(x => { const s = invStatus(x), bal = invBal(x); return `<tr>
      <td data-l="No."><button type="button" class="lnk" data-iv="open" data-id="${esc(x._id)}">${esc(x.number || '(no number)')}</button></td>
      <td data-l="Client">${esc(x.client || '—')}</td><td data-l="Date">${fdt(x.issued)}</td>
      <td data-l="${isInv ? 'Due' : 'Valid until'}">${fdt(x.due)}${s === 'Overdue' ? `<small class="ivlate"> · ${Math.round((Date.now() - new Date(x.due + 'T00:00:00')) / 864e5)} days late</small>` : ''}</td>
      <td class="n" data-l="Amount">${mny(x.amount, x.cur)}</td>${isInv ? `<td class="n" data-l="Balance">${s === 'Paid' || s === 'Cancelled' || s === 'Draft' ? '—' : mny(bal, x.cur)}</td>` : ''}
      <td data-l="Status">${pill(s, ICOL[s])}${x.viewed ? ` <span class="ivseen" title="Opened by the client on ${esc(fdt(x.viewed))}">Seen</span>` : ''}</td>
      <td class="n"><span class="ivacts">${isInv && (s === 'Sent' || s === 'Partially paid' || s === 'Overdue') ? `<button type="button" class="sm" data-iv="pay" data-id="${esc(x._id)}">Record payment</button>` : ''}${!isInv && x.status === 'Accepted' ? `<button type="button" class="sm" data-iv="convert" data-id="${esc(x._id)}">Make invoice</button>` : ''}<button type="button" class="sm" data-iv="open" data-id="${esc(x._id)}">Open</button></span></td></tr>`; }).join('')}</tbody></table>`
    : `<p class="sempty">${all.length ? 'Nothing matches.' : `No ${L.kind.toLowerCase()}s yet. ${isInv ? 'Create one, add items, and send the client a link they can pay from.' : ''}`}</p>`;
  return hd('Your', 'invoices', 'Invoices, quotations and proformas with GST, payments and a link for the client.', newBtns) + tabs + dbNote + payeeNote + bizNote + tiles + ageing +
    `<div class="spanel"><div class="ivfilters"><div class="sseg" role="group" aria-label="Status">${filters.map(([v, l]) => `<button type="button" data-iv="status" data-v="${esc(v)}" aria-pressed="${L.status === v}">${l}</button>`).join('')}</div><input type="search" class="ivsearch" data-ivf="q" placeholder="Search number or client" value="${esc(L.q)}" aria-label="Search invoices"></div>${table}</div>`;
}

// ---------------- builder ----------------
function blankDoc(kind) {
  const b = biz() || {};
  return { title: '', po: '', to: { name: '', country: 'India' }, supply: '', items: [{ name: '', desc: '', hsn: '998361', qty: 1, unit: '', rate: 0, gst: 18 }],
    discount: { pct: true, value: 0 }, charges: [], noTax: false, lut: false, roundOff: true, words: true, bank: true, upi: true,
    notes: b.notes || 'Thank you for working with Aftermorphe.', terms: b.terms || (kind === 'Quotation' ? 'Valid for 15 days from the date above.\n50% advance to start; balance on delivery.' : 'Please pay within the due date.\nAll amounts are in the currency shown.'), sign: true, payments: [], accent: '#FFD84D' };
}

function create(kind, from) {
  const t = today();
  B.id = 'new'; B.dirty = false; B.link = ''; B.busy = ''; B.showPay = false;
  const num = (L.sum && L.sum.next && L.sum.next[kind]) || '';
  B.rec = { kind, number: num, issued: t, due: addD(t, kind === 'Quotation' ? 15 : 15), status: 'Draft', cur: 'INR', client: '' };
  B.doc = blankDoc(kind);
  if (from) { // a quotation or proforma becoming an invoice, or a duplicate
    const fd = parseDoc(from.doc) || blankDoc(kind);
    B.doc = Object.assign(JSON.parse(JSON.stringify(fd)), { payments: [], from: from.kind !== kind ? from.number : '' });
    Object.assign(B.rec, { cur: from.cur || 'INR', client: from.client || '' });
  }
  if (!num) loadSum(true).then(() => { if (B.id === 'new' && !B.rec.number && L.sum) { B.rec.number = L.sum.next[kind]; render(); } });
  P.go('inv-edit', 'new');
}

function openRec(id) {
  const x = D().inv.find(r => r._id === id);
  if (!x) { B.rec = null; return; }
  B.id = id; B.rec = Object.assign({}, x); B.dirty = false; B.link = ''; B.busy = '';
  B.doc = parseDoc(x.doc) || Object.assign(blankDoc(kindOf(x)), { items: [{ name: x.items || 'Services', qty: 1, rate: +x.amount || 0, gst: 0, hsn: '' }], noTax: true, to: { name: x.client || '' } });
  B.doc.to = B.doc.to || { name: x.client || '' };
  // Invoices made outside the builder (by Claude or the API) may leave parts out.
  B.doc.discount = B.doc.discount || { pct: true, value: 0 };
  B.doc.items = Array.isArray(B.doc.items) && B.doc.items.length ? B.doc.items : [{ name: '', qty: 1, rate: 0, gst: 18, hsn: '998361' }];
  B.doc.charges = Array.isArray(B.doc.charges) ? B.doc.charges : [];
  B.doc.payments = Array.isArray(B.doc.payments) ? B.doc.payments : [];
}

function preview() {
  const b = biz() || {};
  return IV.render({ number: B.rec.number, kind: B.rec.kind, status: B.id === 'new' ? 'Draft' : invStatus(Object.assign({}, B.rec, { status: B.rec.status })), cur: B.rec.cur, issued: B.rec.issued, due: B.rec.due, doc: B.doc, biz: Object.assign({}, b, B.doc.bank ? {} : { accNo: '', ifsc: '', bank: '', accName: '', swift: '' }, B.doc.upi ? {} : { upi: '' }) });
}

const fld = (lab, html, cls) => `<label class="ivf${cls ? ' ' + cls : ''}"><span>${lab}</span>${html}</label>`;
const inp = (path, val, attrs) => `<input data-ivb="${path}" value="${esc(val ?? '')}" ${attrs || ''}>`;
const sel = (path, val, opts, attrs) => `<select data-ivb="${path}" ${attrs || ''}>${opts.map(o => { const [v, l] = Array.isArray(o) ? o : [o, o]; return `<option value="${esc(v)}"${String(v) === String(val ?? '') ? ' selected' : ''}>${esc(l)}</option>`; }).join('')}</select>`;
const chk = (path, on, lab) => `<label class="ivchk"><input type="checkbox" data-ivb="${path}"${on ? ' checked' : ''}> ${lab}</label>`;

function pInvEdit() {
  loadPay();
  const arg = P.arg();
  if (arg && arg !== 'new' && B.id !== arg) openRec(arg);
  if (!B.rec) return hd('Invoice', 'not found', '') + `<div class="spanel"><p>This invoice isn’t here any more.</p><button type="button" class="sbtn" data-pa="go" data-p="inv">Back to invoices</button></div>`;
  if (!L.sum) loadSum();
  const r = B.rec, d = B.doc, kind = r.kind || 'Invoice', isInv = kind === 'Invoice', b = biz();
  const t = IV.compute(d, bizState(), r.cur);
  const saved = B.id !== 'new', s = saved ? invStatus(r) : 'Draft';
  const cl = D().clients;
  const supplyOpts = [['', 'Same state as us (CGST + SGST)'], ...states().map(x => [x, x.replace(/^(\d{2}) (.*)$/, '$2 ($1)')])];
  const itemRows = d.items.map((it, i) => `<div class="ivrow" data-i="${i}">
      <div class="ivname">${inp(`items.${i}.name`, it.name, 'placeholder="Item or service" aria-label="Item"')}<textarea data-ivb="items.${i}.desc" rows="1" placeholder="Description (optional)" aria-label="Description">${esc(it.desc || '')}</textarea></div>
      ${inp(`items.${i}.hsn`, it.hsn, 'list="ivsac" placeholder="SAC" aria-label="HSN or SAC" class="ivhsn"')}
      ${inp(`items.${i}.qty`, it.qty, 'type="number" min="0" step="any" aria-label="Quantity" class="ivnum"')}
      ${sel(`items.${i}.unit`, it.unit, UNITS.map(u => [u, u || '—']), 'aria-label="Unit"')}
      ${inp(`items.${i}.rate`, it.rate, 'type="number" min="0" step="any" aria-label="Rate" class="ivnum"')}
      ${sel(`items.${i}.gst`, it.gst, GST_RATES.map(g => [g, g + '%']), `aria-label="GST rate"${d.noTax || d.lut ? ' disabled' : ''}`)}
      <b class="ivamt">${IV.money((+it.qty || 0) * (+it.rate || 0), r.cur)}</b>
      <button type="button" class="ivx" data-iv="del-item" data-i="${i}" aria-label="Remove item"${d.items.length < 2 ? ' disabled' : ''}>×</button></div>`).join('');
  const prices = D().prices.filter(p => !p.hidden && (r.cur === 'USD' ? +p.usd : +p.inr));
  const head = `<div class="ivtop"><button type="button" class="sbtn ghost" data-iv="back">← ${kind === 'Invoice' ? 'Invoices' : kind + 's'}</button>
    <div class="ivtop-t"><h1>${saved ? esc(r.number || kind) : 'New ' + kind.toLowerCase()}</h1>${pill(s, ICOL[s])}${r.viewed ? `<span class="ivseen">Seen ${esc(fdt(r.viewed))}</span>` : ''}${B.dirty ? '<span class="ivdirty">Unsaved changes</span>' : ''}</div>
    <div class="ivtop-a">${saved ? `<button type="button" class="sbtn ghost" data-iv="share">Copy client link</button><button type="button" class="sbtn ghost" data-iv="pdf">Download PDF</button>` : ''}
      <button type="button" class="sbtn ghost${B.busy === 'save' ? ' busy' : ''}" data-iv="save"${B.busy ? ' disabled' : ''}>${saved ? 'Save' : 'Save draft'}</button>
      ${r.status === 'Draft' || !saved ? `<button type="button" class="sbtn${B.busy === 'send' ? ' busy' : ''}" data-iv="send"${B.busy ? ' disabled' : ''}>Save &amp; mark sent</button>` : ''}</div></div>`;
  const form = `
  <section class="spanel ivsec"><h2>${kind} details</h2><div class="ivgrid">
    ${fld('Document', `<div class="sseg" role="group" aria-label="Document">${KINDS.map(([k]) => `<button type="button" data-iv="set-kind" data-v="${k}" aria-pressed="${kind === k}"${saved && k !== kind ? ' disabled' : ''}>${k}</button>`).join('')}</div>`, 'span2')}
    ${fld('Title on the page', inp('title', d.title, `placeholder="${kind === 'Quotation' ? 'Quotation' : kind === 'Proforma' ? 'Proforma Invoice' : d.noTax ? 'Bill of Supply' : 'Tax Invoice'}"`))}
    ${fld(kind + ' no.', `<input data-ivr="number" value="${esc(r.number || '')}" required>`)}
    ${fld(isInv ? 'Invoice date' : 'Date', `<input type="date" data-ivr="issued" value="${esc(r.issued || '')}">`)}
    ${fld(kind === 'Quotation' ? 'Valid until' : 'Due date', `<input type="date" data-ivr="due" value="${esc(r.due || '')}"><span class="ivquick">${[7, 15, 30].map(n => `<button type="button" data-iv="due" data-n="${n}">${n} days</button>`).join('')}</span>`)}
    ${fld('PO number', inp('po', d.po, 'placeholder="Optional"'))}
    ${fld('Currency', `<select data-ivr="cur">${['INR', 'USD'].map(c => `<option${r.cur === c ? ' selected' : ''}>${c}</option>`).join('')}</select>`)}
  </div></section>
  <div class="ivparties">
    <section class="spanel ivsec"><div class="ivsec-h"><h2>Billed by</h2><button type="button" class="lnk" data-iv="biz">${b ? 'Edit' : 'Add'}</button></div>
      ${b ? `<p class="ivbiz"><b>${esc(b.name)}</b><br>${esc([b.address, b.city, (b.state || '').replace(/^\d{2}\s*/, ''), b.pin].filter(Boolean).join(', '))}${b.gstin ? `<br>GSTIN ${esc(b.gstin)}` : '<br><span class="ivwarn">No GSTIN yet — add it in Business details</span>'}</p>` : '<p class="ivwarn">Add your business details: they appear on every invoice.</p>'}</section>
    <section class="spanel ivsec"><div class="ivsec-h"><h2>Billed to</h2>${d.to.name && !cl.some(c => c.name === d.to.name) ? `<button type="button" class="lnk" data-iv="save-client">Save as client</button>` : ''}</div>
      <div class="ivgrid">
      ${fld('Client', `<input data-ivb="to.name" list="ivclients" value="${esc(d.to.name || '')}" placeholder="Pick a client or type a name"><datalist id="ivclients">${cl.map(c => `<option value="${esc(c.name)}">`).join('')}</datalist>`, 'span2')}
      ${fld('GSTIN', inp('to.gstin', d.to.gstin, 'placeholder="Optional" maxlength="15" style="text-transform:uppercase"'))}
      ${fld('Email', inp('to.email', d.to.email, 'type="email"'))}
      ${fld('Address', inp('to.address', d.to.address), 'span2')}
      ${fld('City', inp('to.city', d.to.city))}
      ${fld('PIN / ZIP', inp('to.pin', d.to.pin))}
      ${fld('State', sel('to.state', d.to.state, [['', '—'], ...states().filter(x => !/^9[67]/.test(x))]))}
      ${fld('Country', inp('to.country', d.to.country || 'India'))}
      </div></section>
  </div>
  <section class="spanel ivsec"><h2>Tax</h2><div class="ivgrid">
    ${fld('Place of supply', sel('supply', d.supply, supplyOpts, d.noTax ? 'disabled' : ''), 'span2')}
    <div class="ivf span2 ivtax">${chk('noTax', d.noTax, 'No GST on this (bill of supply)')}${chk('lut', d.lut, 'Export of services under LUT (zero-rated)')}</div>
    <p class="note span2" style="margin:0">${t.split === 'igst' ? 'Client is in another state: IGST.' : t.split === 'cgst+sgst' ? 'Client is in the same state: CGST + SGST, half each.' : t.split === 'lut' ? 'Zero-rated export: no GST is charged, and the invoice carries the LUT line.' : 'No GST is charged.'} Our state: ${esc(bizState().replace(/^\d{2}\s*/, ''))}.</p>
  </div></section>
  <section class="spanel ivsec"><div class="ivsec-h"><h2>Items</h2>${prices.length ? `<select data-iv-add aria-label="Add from your price list"><option value="">+ From price list…</option>${prices.map(p => `<option value="${esc(p._id)}">${esc(p.name)} · ${mny(r.cur === 'USD' ? p.usd : p.inr, r.cur)}</option>`).join('')}</select>` : ''}</div>
    <div class="ivitems"><div class="ivrow ivhead"><span>Item</span><span>HSN/SAC</span><span>Qty</span><span>Unit</span><span>Rate</span><span>GST</span><span class="r">Amount</span><span></span></div>${itemRows}</div>
    <datalist id="ivsac">${SAC.map(([c, l]) => `<option value="${c}">${esc(l)}</option>`).join('')}</datalist>
    <button type="button" class="sbtn ghost" data-iv="add-item">+ Add line</button></section>
  <section class="spanel ivsec ivtotals"><div><h2>Discounts &amp; charges</h2>
      <div class="ivgrid">${fld('Discount', `<span class="ivinline">${inp('discount.value', d.discount.value || '', 'type="number" min="0" step="any" class="ivnum" placeholder="0"')}${sel('discount.pct', d.discount.pct ? '1' : '', [['1', '%'], ['', r.cur]])}</span>`)}</div>
      ${(d.charges || []).map((c, i) => `<div class="ivcharge">${inp(`charges.${i}.label`, c.label, 'placeholder="e.g. Ad spend (pass-through)" aria-label="Charge"')}${inp(`charges.${i}.amount`, c.amount, 'type="number" step="any" class="ivnum" aria-label="Amount"')}${sel(`charges.${i}.gst`, c.gst || 0, GST_RATES.map(g => [g, g + '% GST']), 'aria-label="GST on this charge"')}<button type="button" class="ivx" data-iv="del-charge" data-i="${i}" aria-label="Remove charge">×</button></div>`).join('')}
      <button type="button" class="lnk" data-iv="add-charge">+ Additional charge</button>
      <div class="ivtax" style="margin-top:12px">${chk('roundOff', d.roundOff, 'Round off the total')}${chk('words', d.words !== false, 'Show total in words')}</div></div>
    <div class="ivsum">${[['Subtotal', t.subtotal], t.discount ? ['Discount', -t.discount] : null, t.charges ? ['Charges', t.charges] : null, ['Taxable value', t.taxable], t.cgst ? ['CGST', t.cgst] : null, t.sgst ? ['SGST', t.sgst] : null, t.igst ? ['IGST', t.igst] : null, t.roundOff ? ['Round off', t.roundOff] : null].filter(Boolean).map(([l, v]) => `<div><span>${l}</span><b>${v < 0 ? '−' + IV.money(-v, r.cur) : IV.money(v, r.cur)}</b></div>`).join('')}
      <div class="ivgrand"><span>Total</span><b>${IV.money(t.total, r.cur)}</b></div>${d.words !== false ? `<small>${esc(t.words)}</small>` : ''}
      ${t.received ? `<div><span>Received</span><b>${IV.money(t.received, r.cur)}</b></div><div class="ivbal"><span>Balance</span><b>${IV.money(t.balance, r.cur)}</b></div>` : ''}</div></section>
  ${isInv ? payments(t) : ''}
  <section class="spanel ivsec"><h2>Payment details, notes &amp; terms</h2><div class="ivgrid">
    <div class="ivf span2 ivtax">${chk('bank', d.bank, `Show bank account${b && b.accNo ? ' (' + esc(b.bank || 'account') + ' ••' + esc(String(b.accNo).slice(-4)) + ')' : ' — add it in <a href="#" data-iv="payee">Payment details</a>'}`)}${chk('upi', d.upi, `Show UPI ID${b && b.upi ? ' (' + esc(b.upi) + ')' : ' — add it in <a href="#" data-iv="payee">Payment details</a>'}`)}${chk('sign', d.sign, 'Signature line')}${(B.rec.kind || 'Invoice') === 'Invoice' ? `<label class="ivchk"><input type="checkbox" data-ivonline${d.noOnline ? '' : ' checked'}${PAY.ready ? '' : ' disabled'}> Pay online button${PAY.ready ? ` (Razorpay${PAY.live ? '' : ', test mode'})` : ' — <a href="#conn" data-pa="go" data-p="conn">connect Razorpay</a>'}</label>` : ''}</div>
    ${fld('Terms & conditions', `<textarea data-ivb="terms" rows="4">${esc(d.terms || '')}</textarea>`)}
    ${fld('Notes', `<textarea data-ivb="notes" rows="4">${esc(d.notes || '')}</textarea>`)}
    ${fld('Accent colour', `<span class="ivinline">${['#FFD84D', '#C9CDF3', '#C6DEA8', '#F7C0CE', '#C2E2EF'].map(c => `<button type="button" class="ivsw" data-iv="accent" data-v="${c}" style="background:${c}" aria-label="Accent ${c}" aria-pressed="${(d.accent || '#FFD84D') === c}"></button>`).join('')}</span>`, 'span2')}
  </div></section>
  ${saved ? `<section class="spanel ivsec"><h2>More</h2><div class="ivmore">
    ${P.G.connected && d.to.email ? `<button type="button" class="sbtn ghost" data-iv="email">Email to client</button>` : ''}<button type="button" class="sbtn ghost" data-iv="whatsapp">Copy WhatsApp message</button><button type="button" class="sbtn ghost" data-iv="view">Open client view</button>
    <button type="button" class="sbtn ghost" data-iv="dup">Duplicate</button>${!isInv ? `<button type="button" class="sbtn ghost" data-iv="convert" data-id="${esc(B.id)}">Make invoice from this</button>` : ''}
    ${isInv && r.status !== 'Cancelled' && r.status !== 'Draft' ? `<button type="button" class="sbtn ghost warn" data-iv="cancel">${B.busy === 'cancel?' ? 'Confirm cancel' : 'Cancel invoice'}</button>` : ''}
    <button type="button" class="sbtn ghost warn" data-iv="delete">${B.busy === 'delete?' ? 'Confirm delete' : 'Delete'}</button></div>
    ${B.link ? `<p class="note">Client link: <a href="${esc(B.link)}" target="_blank" rel="noopener">${esc(B.link)}</a></p>` : ''}</section>` : ''}`;
  return head + `<div class="ivlayout"><div class="ivform">${form}</div><aside class="ivprev" aria-label="Preview"><div class="ivprev-h"><span>Preview</span><small>What the client sees</small></div><div id="ivpreview">${preview()}</div></aside></div>`;
}

function payments(t) {
  const d = B.doc, r = B.rec, p = B.pay;
  const list = (d.payments || []).map((x, i) => `<tr><td>${fdt(x.date)}</td><td>${esc(x.method || '—')}${x.locked ? ' <span class="ivonl" title="Paid online and confirmed by Razorpay. It can’t be changed here; refunds are made in Razorpay.">Online</span>' : ''}</td><td>${esc(x.ref || '')}</td><td class="n">${IV.money(x.amount, r.cur)}${+x.tds ? `<small> + TDS ${IV.money(x.tds, r.cur)}</small>` : ''}</td><td class="n">${x.locked ? '' : `<button type="button" class="ivx" data-iv="del-pay" data-i="${i}" aria-label="Remove payment">×</button>`}</td></tr>`).join('');
  return `<section class="spanel ivsec" id="ivpay"><div class="ivsec-h"><h2>Payments received</h2>${t.balance > 0 && !B.showPay ? `<button type="button" class="sbtn sm2" data-iv="show-pay">Record payment</button>` : ''}</div>
    ${list ? `<table class="stbl"><thead><tr><th>Date</th><th>Method</th><th>Reference</th><th class="n">Amount</th><th></th></tr></thead><tbody>${list}</tbody></table>` : '<p class="sempty" style="padding:6px 0">No payments yet.</p>'}
    ${B.showPay ? `<div class="ivpayf">${fld('Date', `<input type="date" data-ivp="date" value="${esc(p.date)}">`)}${fld('Amount', `<input type="number" step="any" min="0" data-ivp="amount" value="${esc(p.amount)}">`)}${fld('TDS deducted', `<input type="number" step="any" min="0" data-ivp="tds" value="${esc(p.tds || '')}" placeholder="0">`)}${fld('Method', `<select data-ivp="method">${['UPI', 'Bank transfer', 'Card', 'Cash', 'Cheque', 'PayPal', 'Other'].map(m => `<option${p.method === m ? ' selected' : ''}>${m}</option>`).join('')}</select>`)}${fld('Reference', `<input data-ivp="ref" value="${esc(p.ref || '')}" placeholder="UTR / transaction ID">`)}
      <div class="ivpaya"><button type="button" class="sbtn" data-iv="add-pay">Save payment</button><button type="button" class="sbtn ghost" data-iv="hide-pay">Cancel</button></div></div><p class="note">TDS the client deducted counts towards the invoice; the balance shown is what’s left to pay.</p>` : ''}${list ? '<p class="note">Every payment is kept in the payments database. Removing one adds a reversal; the original entry stays on record.</p>' : ''}</section>`;
}

// ---------------- saving ----------------
function setPath(obj, path, val) {
  const ks = path.split('.'); let o = obj;
  const bad = k => k === '__proto__' || k === 'constructor' || k === 'prototype'; // no prototype pollution
  for (let i = 0; i < ks.length - 1; i++) {
    const k = /^\d+$/.test(ks[i]) ? +ks[i] : ks[i];
    if (bad(k)) return;
    if (!Object.prototype.hasOwnProperty.call(o, k) || o[k] == null) o[k] = {};
    o = o[k];
  }
  const last = ks[ks.length - 1];
  if (bad(last)) return;
  o[last] = val;
}
function payload(status) {
  const r = B.rec, d = B.doc;
  d.items = d.items.map(it => Object.assign(it, { qty: +it.qty || 0, rate: +it.rate || 0, gst: d.noTax || d.lut ? 0 : +it.gst || 0 }));
  d.charges = (d.charges || []).filter(c => c.label || +c.amount).map(c => Object.assign(c, { amount: +c.amount || 0, gst: +c.gst || 0 }));
  d.discount = { pct: !!d.discount.pct, value: +d.discount.value || 0 };
  const t = IV.compute(d, bizState(), r.cur);
  const out = { number: r.number, client: d.to.name || r.client || '', kind: r.kind || 'Invoice', cur: r.cur || 'INR', issued: r.issued, due: r.due, status: status || r.status || 'Draft',
    amount: t.total, paid: t.received, paidOn: r.paidOn || '', viewed: r.viewed || '', items: d.items.map(i => i.name).filter(Boolean).join(', ').slice(0, 1900), doc: JSON.stringify(d) };
  return out;
}
async function save(status) {
  if (!B.rec.number) { toast('Give it a number first.'); return; }
  if (!(B.doc.to.name || '').trim()) { toast('Add who it’s billed to.'); return; }
  if (!B.doc.items.some(i => (i.name || '').trim())) { toast('Add at least one item.'); return; }
  B.busy = status === 'Sent' ? 'send' : 'save'; render();
  try {
    const body = payload(status);
    const rec = B.id === 'new' ? await api('POST', '/api/c/inv', body) : await api('PUT', '/api/c/inv/' + encodeURIComponent(B.id), body);
    P.upsert('inv', rec);
    B.id = rec._id; B.rec = Object.assign({}, rec); B.doc = parseDoc(rec.doc) || B.doc; B.dirty = false;
    loadSum(true);
    toast(status === 'Sent' ? 'Saved and marked sent. Copy the client link to share it.' : 'Saved.');
    B.busy = ''; P.go('inv-edit', rec._id);
  } catch (e) { B.busy = ''; toast(e.message); render(); }
}
async function link() {
  if (B.link) return B.link;
  const o = await api('GET', '/api/inv/' + encodeURIComponent(B.id) + '/link'); B.link = o.url; return B.link;
}
async function copy(text, done) { try { await navigator.clipboard.writeText(text); toast(done); } catch (_) { prompt('Copy this:', text); } }
function refreshPreview() { const el = document.getElementById('ivpreview'); if (el) el.innerHTML = preview(); }
function refreshTotals() { // keep focus while typing: redraw the preview and the sums only
  refreshPreview();
  const t = IV.compute(B.doc, bizState(), B.rec.cur);
  document.querySelectorAll('.ivrow[data-i]').forEach(row => { const it = B.doc.items[+row.dataset.i]; const a = row.querySelector('.ivamt'); if (it && a) a.textContent = IV.money((+it.qty || 0) * (+it.rate || 0), B.rec.cur); });
  const sum = document.querySelector('.ivsum');
  if (sum) sum.querySelector('.ivgrand b').textContent = IV.money(t.total, B.rec.cur);
  const dirty = document.querySelector('.ivtop-t'); if (dirty && !dirty.querySelector('.ivdirty')) dirty.insertAdjacentHTML('beforeend', '<span class="ivdirty">Unsaved changes</span>');
}

function fillClient(name) {
  const c = D().clients.find(x => x.name === name); if (!c) return false;
  const to = B.doc.to;
  Object.assign(to, { name: c.name, gstin: c.gstin || to.gstin || '', email: c.email || to.email || '', phone: c.phone || to.phone || '', address: c.address || '', city: c.city || '', state: c.state || '', pin: c.pin || '', country: c.country || 'India' });
  if (c.cur && B.id === 'new') B.rec.cur = c.cur;
  B.doc.supply = to.country && !/^india$/i.test(to.country) ? '96 Outside India' : (c.state || '');
  B.doc.lut = B.doc.supply === '96 Outside India';
  return true;
}

// ---------------- payment details ----------------
function payeeForm(msg) {
  const p = payeeOf(), f = (k, label, ph, extra) => `<label for="py-${k}">${label}<input id="py-${k}" data-py="${k}" value="${esc(p[k])}" placeholder="${ph}" autocomplete="off"${extra || ''}></label>`;
  const who = c => esc(c.by) + (c.ip ? ` · ${esc(c.ip)}` : '');
  const diff = c => PAYEE_KEYS.filter(k => (c.before ? c.before[k] || '' : '') !== (c.after[k] || '')).map(k => ({ upi: 'UPI ID', upiName: 'UPI name', bank: 'bank', accName: 'account name', accNo: 'account number', ifsc: 'IFSC', swift: 'SWIFT' })[k]).join(', ');
  const log = PAYEE.changes.length ? `<div class="full pylog"><h4>Recent changes</h4><ul>${PAYEE.changes.map(c => `<li><b>${esc(new Date(c.at).toLocaleString('en-IN', { dateStyle: 'medium', timeStyle: 'short' }))}</b> ${c.before ? 'Changed ' + (esc(diff(c)) || 'details') : 'First saved'} <small>by ${who(c)}</small></li>`).join('')}</ul></div>` : '';
  return `<h3>Payment details</h3><p class="full note" style="margin-top:-4px">Where clients pay. Kept encrypted in the payments database, not Notion. Every change needs your Studio password, is logged, and is emailed to you.</p>
    ${PAYEE.problem ? `<p class="full ivwarn">${esc(PAYEE.problem)}</p>` : ''}${PAYEE.durable ? '' : '<p class="full ivwarn">The payments database isn’t connected, so changes here last until the server restarts.</p>'}
    ${f('upi', 'UPI ID', 'name@bank')}${f('upiName', 'Name on UPI', 'Aftermorphe')}
    ${f('bank', 'Bank name', 'HDFC Bank')}${f('accName', 'Account name', 'Aftermorphe')}
    ${f('accNo', 'Account number', 'Digits only', ' inputmode="numeric"')}${f('ifsc', 'IFSC', 'HDFC0001234')}
    ${f('swift', 'SWIFT (international clients)', 'HDFCINBB')}
    <label for="py-pw" class="full">Studio password<input id="py-pw" type="password" data-py="password" autocomplete="current-password" required></label>
    ${log}<p class="smsg" id="pymsg">${esc(msg || '')}</p>
    <div class="row"><button type="button" class="sbtn" data-iv="payee-save">Save payment details</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
}
function openPayee(msg) { $q('#sform').innerHTML = payeeForm(msg); $q('#smodal').hidden = false; setTimeout(() => { const el = $q('#py-upi'); el && el.focus(); }, 30); }
const $q = s => document.querySelector(s);
async function savePayee() {
  const body = {}; document.querySelectorAll('#sform [data-py]').forEach(el => body[el.dataset.py] = el.value.trim());
  const m = $q('#pymsg'); if (!body.password) { if (m) m.textContent = 'Enter your Studio password to save.'; return; }
  if (m) m.textContent = 'Saving…';
  try {
    const r = await api('PUT', '/api/payee', body);
    await loadPayee(); window.AM.closeModal();
    toast(r.changed ? 'Payment details saved. We’ve emailed you a note of the change.' : 'Nothing changed.');
  } catch (err) { if (m) m.textContent = err.message; }
}

// ---------------- events ----------------
document.addEventListener('click', async e => {
  const b = e.target.closest('[data-iv]'); if (!b) return;
  const a = b.dataset.iv, x = b.dataset.id && D().inv.find(r => r._id === b.dataset.id);
  if (a === 'kind') { L.kind = b.dataset.v; L.status = 'all'; return render(); }
  if (a === 'status') { L.status = b.dataset.v; return render(); }
  if (a === 'new') return create(b.dataset.kind || L.kind);
  if (a === 'open') return P.go('inv-edit', b.dataset.id);
  if (a === 'pay') { P.go('inv-edit', b.dataset.id); B.showPay = true; B.pay = { date: today(), amount: invBal(x), tds: '', method: 'UPI', ref: '' }; render(); setTimeout(() => { const el = document.getElementById('ivpay'); if (el) el.scrollIntoView({ block: 'center' }); }, 50); return; }
  if (a === 'convert') { const src = x || B.rec; L.kind = 'Invoice'; await loadSum(true); return create('Invoice', Object.assign({}, src, { doc: src.doc || JSON.stringify(B.doc) })); }
  if (a === 'biz') { const r = D().biz[0]; return P.openForm('biz', r ? r._id : null); }
  if (a === 'payee') { e.preventDefault(); if (!PAYEE.loaded) await loadPayee(); return openPayee(); }
  if (a === 'payee-save') return savePayee();
  if (a === 'back') { if (B.dirty && !confirm('Leave without saving your changes?')) return; B.id = ''; return P.go('inv'); }
  if (!B.rec) return;
  const d = B.doc;
  if (a === 'set-kind') { B.rec.kind = b.dataset.v; if (L.sum) B.rec.number = L.sum.next[b.dataset.v] || B.rec.number; B.dirty = true; return render(); }
  if (a === 'due') { B.rec.due = addD(B.rec.issued || today(), +b.dataset.n); B.dirty = true; return render(); }
  if (a === 'add-item') { d.items.push({ name: '', desc: '', hsn: d.items.at(-1)?.hsn || '998361', qty: 1, unit: '', rate: 0, gst: d.items.at(-1)?.gst ?? 18 }); B.dirty = true; render(); const n = document.querySelectorAll('.ivrow[data-i] .ivname input'); if (n.length) n[n.length - 1].focus(); return; }
  if (a === 'del-item') { d.items.splice(+b.dataset.i, 1); B.dirty = true; return render(); }
  if (a === 'add-charge') { (d.charges = d.charges || []).push({ label: '', amount: 0, gst: 0 }); B.dirty = true; return render(); }
  if (a === 'del-charge') { d.charges.splice(+b.dataset.i, 1); B.dirty = true; return render(); }
  if (a === 'accent') { d.accent = b.dataset.v; B.dirty = true; return render(); }
  if (a === 'show-pay') { const t = IV.compute(d, bizState(), B.rec.cur); B.pay = { date: today(), amount: t.balance, tds: '', method: 'UPI', ref: '' }; B.showPay = true; return render(); }
  if (a === 'hide-pay') { B.showPay = false; return render(); }
  if (a === 'add-pay') {
    const p = B.pay; if (!(+p.amount > 0 || +p.tds > 0)) return toast('Enter the amount received.');
    (d.payments = d.payments || []).push({ date: p.date || today(), amount: +p.amount || 0, tds: +p.tds || 0, method: p.method, ref: p.ref });
    B.showPay = false; return save(B.rec.status === 'Draft' ? 'Sent' : undefined);
  }
  if (a === 'del-pay') { const p = d.payments[+b.dataset.i]; if (!p || p.locked) return; if (!confirm('Remove this payment? It stays on record as a reversal.')) return; d.payments.splice(+b.dataset.i, 1); return save(); }
  if (a === 'save') return save();
  if (a === 'send') return save('Sent');
  if (a === 'save-client') {
    const to = d.to;
    try { const c = await api('POST', '/api/c/clients', { name: to.name, email: to.email || '', phone: to.phone || '', gstin: to.gstin || '', address: to.address || '', city: to.city || '', state: to.state || '', pin: to.pin || '', country: to.country || 'India', cur: B.rec.cur, status: 'Active', start: today() }); P.upsert('clients', c); toast('Saved to Clients.'); render(); } catch (err) { toast(err.message); }
    return;
  }
  if (a === 'share') { try { await copy(await link(), 'Client link copied.'); render(); } catch (err) { toast(err.message); } return; }
  if (a === 'view') { try { window.open(await link(), '_blank', 'noopener'); } catch (err) { toast(err.message); } return; }
  if (a === 'pdf') { try { window.open((await link()) + '?print=1', '_blank', 'noopener'); } catch (err) { toast(err.message); } return; }
  if (a === 'whatsapp' || a === 'email') {
    try {
      const u = await link(), t = IV.compute(d, bizState(), B.rec.cur), first = (d.to.name || '').split(' ')[0];
      const what = B.rec.kind === 'Quotation' ? `our quotation ${B.rec.number} for ${IV.money(t.total, B.rec.cur)}` : `invoice ${B.rec.number} for ${IV.money(t.balance || t.total, B.rec.cur)}${B.rec.due ? ', due ' + fdt(B.rec.due) : ''}`;
      if (a === 'whatsapp') return copy(`Hi ${first}, here's ${what}: ${u}\n\nYou can view and download it from the link${PAY.ready && !B.doc.noOnline && (B.rec.kind || 'Invoice') === 'Invoice' ? ', and pay online by UPI, card or netbanking' : B.doc.upi && biz() && biz().upi ? ', and pay by UPI from there' : ''}. Thanks! – Aftermorphe`, 'Message copied. Paste it in WhatsApp.');
      return P.openEmail({ to: d.to.email, name: d.to.name, tpl: B.rec.status === 'Draft' || !B.rec.viewed ? 'New invoice' : 'Invoice reminder', ctx: { inv: B.rec.number, amt: IV.money(t.balance || t.total, B.rec.cur), due: fdt(B.rec.due) }, extra: '\n\nView and download it here: ' + u });
    } catch (err) { toast(err.message); }
    return;
  }
  if (a === 'dup') return create(B.rec.kind || 'Invoice', Object.assign({}, B.rec, { doc: JSON.stringify(Object.assign({}, d, { payments: [] })) }));
  if (a === 'cancel') { if (B.busy !== 'cancel?') { B.busy = 'cancel?'; render(); setTimeout(() => { if (B.busy === 'cancel?') { B.busy = ''; render(); } }, 4000); return; } B.busy = ''; return save('Cancelled'); }
  if (a === 'delete') {
    if (B.busy !== 'delete?') { B.busy = 'delete?'; render(); setTimeout(() => { if (B.busy === 'delete?') { B.busy = ''; render(); } }, 4000); return; }
    try { await api('DELETE', '/api/c/inv/' + encodeURIComponent(B.id)); D().inv = D().inv.filter(r => r._id !== B.id); toast('Deleted.'); B.id = ''; B.busy = ''; loadSum(true); P.go('inv'); } catch (err) { B.busy = ''; toast(err.message); render(); }
  }
});

document.addEventListener('input', e => {
  const t = e.target;
  if (t.dataset && t.dataset.ivf === 'q') { L.q = t.value; const pos = t.selectionStart; render(); const n = document.querySelector('[data-ivf="q"]'); if (n) { n.focus(); n.setSelectionRange(pos, pos); } return; }
  if (!B.rec) return;
  if (t.dataset && t.dataset.ivp) { B.pay[t.dataset.ivp] = t.value; return; }
  if (t.dataset && t.dataset.ivr && t.tagName === 'INPUT') { B.rec[t.dataset.ivr] = t.value; B.dirty = true; refreshPreview(); return; }
  if (t.dataset && t.dataset.ivb && t.type !== 'checkbox' && t.tagName !== 'SELECT') {
    setPath(B.doc, t.dataset.ivb, t.type === 'number' ? t.value : t.value);
    B.dirty = true; refreshTotals();
  }
});
document.addEventListener('change', e => {
  const t = e.target;
  if (t.matches && t.matches('[data-iv-add]')) {
    const p = D().prices.find(x => x._id === t.value); t.value = ''; if (!p || !B.doc) return;
    const items = B.doc.items.filter(i => (i.name || '').trim() || +i.rate);
    items.push({ name: p.name, desc: p.desc || '', hsn: '998361', qty: 1, unit: p.unit === '/mo' ? 'month' : '', rate: +(B.rec.cur === 'USD' ? p.usd : p.inr) || 0, gst: B.doc.noTax || B.doc.lut ? 0 : 18 });
    B.doc.items = items; B.dirty = true; return render();
  }
  if (!B.rec || !t.dataset) return;
  if (t.dataset.ivp) { B.pay[t.dataset.ivp] = t.value; return; }
  if (t.dataset.ivr) { B.rec[t.dataset.ivr] = t.value; B.dirty = true; return render(); }
  if (t.dataset.ivonline !== undefined && B.doc) { B.doc.noOnline = !t.checked; if (!B.doc.noOnline) delete B.doc.noOnline; B.dirty = true; return render(); }
  if (!t.dataset.ivb) return;
  const path = t.dataset.ivb;
  if (t.type === 'checkbox') setPath(B.doc, path, t.checked);
  else if (path === 'discount.pct') B.doc.discount.pct = t.value === '1';
  else setPath(B.doc, path, t.value);
  if (path === 'to.name') fillClient(t.value);
  if (path === 'lut' && t.checked) B.doc.noTax = false;
  if (path === 'noTax' && t.checked) B.doc.lut = false;
  if (path === 'to.state' && t.value && !B.doc.lut) B.doc.supply = t.value;
  B.dirty = true; render();
});
window.addEventListener('beforeunload', e => { if (B.dirty && P.page() === 'inv-edit') { e.preventDefault(); e.returnValue = ''; } });

window.AMC.pages.inv = pInvList;
window.AMC.pages['inv-edit'] = pInvEdit;
window.AMI = { create };
})();
