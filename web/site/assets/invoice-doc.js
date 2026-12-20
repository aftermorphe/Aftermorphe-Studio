/* Aftermorphe invoice document: totals and the printable page. Used by
   Studio's invoice builder (live preview) and the client's link (/i/…).
   The totals follow the same rules as the server (internal/invoice). */
(() => {
const r2 = v => Math.round((+v || 0) * 100) / 100;
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const code = s => { const m = /^(\d{2})/.exec(String(s || '').trim()); return m ? m[1] : ''; };

function compute(d, bizState, cur) {
  d = d || {};
  const t = { subtotal: 0, discount: 0, charges: 0, taxable: 0, cgst: 0, sgst: 0, igst: 0, tax: 0, roundOff: 0, total: 0, received: 0, balance: 0, split: '' };
  const lines = [];
  (d.items || []).forEach(it => { const a = r2((+it.qty || 0) * (+it.rate || 0)); t.subtotal += a; lines.push([a, +it.gst || 0]); });
  t.subtotal = r2(t.subtotal);
  const dv = +(d.discount && d.discount.value) || 0;
  if (dv > 0) t.discount = d.discount.pct ? r2(t.subtotal * Math.min(dv, 100) / 100) : r2(Math.min(dv, t.subtotal));
  if (t.subtotal > 0 && t.discount > 0) { const f = (t.subtotal - t.discount) / t.subtotal; lines.forEach(l => l[0] *= f); }
  (d.charges || []).forEach(c => { t.charges += +c.amount || 0; lines.push([+c.amount || 0, +c.gst || 0]); });
  t.charges = r2(t.charges);
  t.taxable = r2(t.subtotal - t.discount + t.charges);
  const sc = code(d.supply), bc = code(bizState);
  t.split = d.noTax ? 'none' : (d.lut || sc === '96') ? 'lut' : (sc && bc && sc !== bc) ? 'igst' : 'cgst+sgst';
  if (t.split === 'igst' || t.split === 'cgst+sgst') {
    let tax = 0; lines.forEach(([b, rt]) => tax += b * rt / 100); tax = r2(tax);
    if (t.split === 'igst') t.igst = tax; else { t.cgst = r2(tax / 2); t.sgst = r2(tax - t.cgst); }
    t.tax = tax;
  }
  t.total = r2(t.taxable + t.tax);
  if (d.roundOff) { const rd = Math.round(t.total); t.roundOff = r2(rd - t.total); t.total = rd; }
  (d.payments || []).forEach(p => t.received += (+p.amount || 0) + (+p.tds || 0));
  t.received = r2(t.received);
  t.balance = r2(Math.max(0, t.total - t.received));
  t.words = words(t.total, cur);
  return t;
}

const ONES = ['', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten', 'Eleven', 'Twelve', 'Thirteen', 'Fourteen', 'Fifteen', 'Sixteen', 'Seventeen', 'Eighteen', 'Nineteen'];
const TENS = ['', '', 'Twenty', 'Thirty', 'Forty', 'Fifty', 'Sixty', 'Seventy', 'Eighty', 'Ninety'];
function b1000(n) { const p = []; if (n >= 100) { p.push(ONES[Math.floor(n / 100)] + ' Hundred'); n %= 100; } if (n >= 20) p.push(TENS[Math.floor(n / 10)] + (n % 10 ? '-' + ONES[n % 10] : '')); else if (n > 0) p.push(ONES[n]); return p.join(' '); }
function indian(n) { if (!n) return 'Zero'; const p = []; for (const [v, w] of [[1e7, 'Crore'], [1e5, 'Lakh'], [1e3, 'Thousand']]) if (n >= v) { const q = Math.floor(n / v); p.push((q >= 1000 ? indian(q) : b1000(q)) + ' ' + w); n %= v; } if (n > 0) p.push(b1000(n)); return p.join(' '); }
function intl(n) { if (!n) return 'Zero'; const p = []; for (const [v, w] of [[1e9, 'Billion'], [1e6, 'Million'], [1e3, 'Thousand']]) if (n >= v) { p.push(intl(Math.floor(n / v)) + ' ' + w); n %= v; } if (n > 0) p.push(b1000(n)); return p.join(' '); }
function words(v, cur) {
  v = Math.abs(+v || 0); let w = Math.floor(v), f = Math.round((v - w) * 100); if (f === 100) { w++; f = 0; }
  if (cur === 'USD') return 'US Dollars ' + intl(w) + (f ? ' and ' + b1000(f) + ' Cents' : '') + ' Only';
  return 'Rupees ' + indian(w) + (f ? ' and ' + b1000(f) + ' Paise' : '') + ' Only';
}

const money = (v, cur, dp = 2) => (cur === 'USD' ? '$' : '₹') + (+v || 0).toLocaleString(cur === 'USD' ? 'en-US' : 'en-IN', { minimumFractionDigits: dp, maximumFractionDigits: dp });
const fdate = s => { if (!s) return '—'; const d = new Date(s + 'T00:00:00'); return isNaN(d) ? s : d.toLocaleDateString('en-IN', { day: '2-digit', month: 'short', year: 'numeric' }); };
const stateName = s => String(s || '').replace(/^\d{2}\s*/, '');
const lines = a => a.filter(Boolean).map(esc).join('<br>');
const MARK = '<svg viewBox="0 0 64 64" aria-hidden="true"><rect width="64" height="64" rx="16" fill="#141312"/><clipPath id="ivmk"><rect width="64" height="46"/></clipPath><polyline points="11,52 32,18.5 53,52" fill="none" stroke="#F3EFE7" stroke-width="4" stroke-linejoin="miter" stroke-miterlimit="10" clip-path="url(#ivmk)"/></svg>';

// render(x): x = { number, kind, status, cur, issued, due, doc, biz, totals? } → HTML.
function render(x) {
  const d = x.doc || {}, b = x.biz || {}, cur = x.cur || 'INR', to = d.to || {};
  const t = x.totals || compute(d, b.state, cur);
  const kind = x.kind || 'Invoice';
  const title = d.title || (kind === 'Quotation' ? 'Quotation' : kind === 'Proforma' ? 'Proforma Invoice' : d.noTax ? 'Bill of Supply' : 'Tax Invoice');
  const gst = t.split === 'cgst+sgst' || t.split === 'igst';
  const items = d.items || [];
  const party = (lab, p, gstin) => `<div class="iv-party"><h4>${lab}</h4><b>${esc(p.name || '—')}</b><p>${lines([p.address, [p.city, stateName(p.state), p.pin].filter(Boolean).join(', '), p.country && p.country !== 'India' ? p.country : ''])}</p>
    ${gstin ? `<p><span>GSTIN</span> ${esc(gstin)}</p>` : ''}${p.pan ? `<p><span>PAN</span> ${esc(p.pan)}</p>` : ''}${p.email ? `<p><span>Email</span> ${esc(p.email)}</p>` : ''}${p.phone ? `<p><span>Phone</span> ${esc(p.phone)}</p>` : ''}</div>`;
  const taxCols = gst ? (t.split === 'igst' ? 1 : 2) : 0;
  const head = `<tr><th class="iv-n">#</th><th>Item</th><th>HSN/SAC</th><th class="r">Qty</th><th class="r">Rate</th>${gst ? '<th class="r">GST</th>' : ''}<th class="r">Amount</th></tr>`;
  const rows = items.map((it, i) => { const a = (+it.qty || 0) * (+it.rate || 0); return `<tr><td class="iv-n">${i + 1}</td><td><b>${esc(it.name || 'Item')}</b>${it.desc ? `<small>${esc(it.desc)}</small>` : ''}</td><td>${esc(it.hsn || '')}</td><td class="r">${(+it.qty || 0).toLocaleString('en-IN')}${it.unit ? ' ' + esc(it.unit) : ''}</td><td class="r">${money(it.rate, cur)}</td>${gst ? `<td class="r">${+it.gst || 0}%</td>` : ''}<td class="r">${money(a, cur)}</td></tr>`; }).join('') || `<tr><td colspan="${gst ? 7 : 6}" class="iv-empty">Add items to the ${kind.toLowerCase()}.</td></tr>`;
  const sum = [['Subtotal', t.subtotal], t.discount ? [`Discount${d.discount && d.discount.pct ? ' (' + d.discount.value + '%)' : ''}`, -t.discount] : null,
    ...(d.charges || []).filter(c => +c.amount).map(c => [c.label || 'Additional charge', +c.amount]),
    gst || t.charges || t.discount ? ['Taxable value', t.taxable] : null,
    t.split === 'cgst+sgst' ? ['CGST', t.cgst] : null, t.split === 'cgst+sgst' ? ['SGST', t.sgst] : null, t.split === 'igst' ? ['IGST', t.igst] : null,
    t.roundOff ? ['Round off', t.roundOff] : null].filter(Boolean);
  const supply = d.supply ? `<div><span>Place of supply</span><b>${esc(stateName(d.supply))}${code(d.supply) && code(d.supply) !== '96' ? ' (' + code(d.supply) + ')' : ''}</b></div>` : '';
  const pay = [];
  if (b.accNo) pay.push(`<div class="iv-bank"><h4>Bank details</h4><p>${b.accName ? `<span>Account name</span> ${esc(b.accName)}<br>` : ''}<span>Account no.</span> ${esc(b.accNo)}<br>${b.ifsc ? `<span>IFSC</span> ${esc(b.ifsc)}<br>` : ''}${b.bank ? `<span>Bank</span> ${esc(b.bank)}<br>` : ''}${b.swift && cur !== 'INR' ? `<span>SWIFT</span> ${esc(b.swift)}` : ''}</p></div>`);
  if (x.qr && x.qr.image && cur === 'INR') pay.push(`<div class="iv-bank iv-qr"><h4>Scan to pay with any UPI app</h4><img src="${esc(x.qr.image)}" alt="UPI QR code for ${esc(money(x.qr.amount, 'INR'))}" width="168" height="168"><p>For exactly <b>${money(x.qr.amount, 'INR')}</b>. A single-use code made by Razorpay for this invoice${x.qr.until ? `, valid until ${esc(x.qr.until)}` : ''}. Your payment shows here straight away.</p></div>`);
  else if (b.upi && cur === 'INR') { const link = `upi://pay?pa=${encodeURIComponent(b.upi)}&pn=${encodeURIComponent(b.name || 'Aftermorphe')}&am=${(t.balance || t.total).toFixed(2)}&cu=INR&tn=${encodeURIComponent((x.number || '') + ' ' + kind)}`; pay.push(`<div class="iv-bank"><h4>Pay by UPI</h4><p><span>UPI ID</span> ${esc(b.upi)}</p><a class="iv-upi" href="${esc(link)}">Pay ${money(t.balance || t.total, cur)} with a UPI app</a></div>`); }
  const exportNote = t.split === 'lut' ? '<p class="iv-note">Supply meant for export of services under LUT without payment of IGST.</p>' : '';
  return `<article class="ivdoc" style="--iv-accent:${esc(d.accent || '#FFD84D')}">
  <header class="iv-top"><div class="iv-brand">${MARK}<div><b>${esc(b.name || 'Aftermorphe')}</b><span>AI ads · SEO · websites</span></div></div>
    <div class="iv-title"><h1>${esc(title)}</h1>${x.status && /Paid|Partially paid|Overdue|Cancelled|Accepted|Declined/.test(x.status) ? `<em class="iv-stamp iv-${esc(String(x.status).toLowerCase().replace(/\s+/g, '-'))}">${esc(x.status)}</em>` : ''}</div></header>
  <div class="iv-meta"><div><span>${kind === 'Quotation' ? 'Quotation' : kind === 'Proforma' ? 'Proforma' : 'Invoice'} no.</span><b>${esc(x.number || '—')}</b></div><div><span>${kind === 'Quotation' ? 'Date' : 'Invoice date'}</span><b>${fdate(x.issued)}</b></div><div><span>${kind === 'Quotation' ? 'Valid until' : 'Due date'}</span><b>${fdate(x.due)}</b></div>${d.po ? `<div><span>PO number</span><b>${esc(d.po)}</b></div>` : ''}${supply}</div>
  <div class="iv-parties">${party('Billed by', b, b.gstin)}${party('Billed to', to, to.gstin)}</div>
  <table class="iv-items"><thead>${head}</thead><tbody>${rows}</tbody></table>
  <div class="iv-foot"><div class="iv-left">${d.words !== false ? `<p class="iv-words"><span>Total in words</span>${esc(t.words)}</p>` : ''}${pay.join('')}${exportNote}</div>
    <div class="iv-sum">${sum.map(([l, v]) => `<div><span>${esc(l)}</span><b>${v < 0 ? '−' + money(-v, cur) : money(v, cur)}</b></div>`).join('')}
      <div class="iv-total"><span>Total (${cur})</span><b>${money(t.total, cur)}</b></div>
      ${t.received ? `<div><span>Received</span><b>−${money(t.received, cur)}</b></div><div class="iv-due"><span>Balance due</span><b>${money(t.balance, cur)}</b></div>` : ''}</div></div>
  ${d.terms || d.notes ? `<div class="iv-notes">${d.terms ? `<div><h4>Terms & conditions</h4><p>${esc(d.terms).replace(/\n/g, '<br>')}</p></div>` : ''}${d.notes ? `<div><h4>Notes</h4><p>${esc(d.notes).replace(/\n/g, '<br>')}</p></div>` : ''}</div>` : ''}
  ${d.sign ? `<div class="iv-sign"><span class="iv-sigline"></span><b>${esc(b.signatory || b.name || '')}</b><small>Authorised signatory, ${esc(b.name || 'Aftermorphe')}</small></div>` : ''}
  <footer class="iv-bottom">${esc([b.email, b.phone, 'aftermorphe.com'].filter(Boolean).join('  ·  '))}</footer>
</article>`;
}

window.AMInvoice = { compute, words, render, money, fdate };
})();
