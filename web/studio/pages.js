// Aftermorphe Studio — every page except Leads (which lives in app.js).
// Data comes from /api/c (Notion databases, cached by the Go server).
'use strict';
{
const $ = s => document.querySelector(s);
const A = () => window.AM; // helpers and leads from app.js
const esc = v => String(v ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const ymd = d => d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
const today = () => ymd(new Date());
const addD = (s, n) => { const d = pd(s) || new Date(); d.setDate(d.getDate() + n); return ymd(d); };
const pd = s => { const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(s || ''); return m ? new Date(+m[1], m[2] - 1, +m[3]) : null; };
const fdt = s => { const d = pd(s); return d ? d.toLocaleDateString('en-IN', { day: 'numeric', month: 'short' }) : '—'; };
const mny = (v, c) => (c === 'USD' ? '$' : '₹') + Math.round(+v || 0).toLocaleString(c === 'USD' ? 'en-US' : 'en-IN');
const sumc = (a, f) => a.reduce((o, x) => { const c = x.cur === 'USD' ? 'USD' : 'INR'; o[c] += +x[f] || 0; return o; }, { INR: 0, USD: 0 });
const pair = o => { const p = ['INR', 'USD'].filter(c => o[c]).map(c => mny(o[c], c)); return p.length ? p.join(' + ') : '₹0'; };
const pill = (t, c) => `<span class="pill" style="background:var(--${c || 'bg'})">${esc(t)}</span>`;
const tile = (lab, val, sub, c) => `<div class="stile" style="background:var(--${c})"><small>${lab}</small><b>${val}</b><span>${sub || ''}</span></div>`;
const hd = (a, b, sub, btn) => `<div class="shd"><div><h1>${a} <span>${b}</span></h1>${sub ? `<p>${sub}</p>` : ''}</div><div class="acts2">${btn || ''}</div></div>`;
const toast = t => A() ? A().toast(t) : alert(t);
const COLS = ['pink', 'lav', 'butter', 'sage', 'peach', 'sky'];
const FCOL = { Carousel: 'peach', Reel: 'pink', Story: 'lav', Static: 'butter', UGC: 'sage', Blog: 'sky' };
const ICOL = { Draft: 'sky', Sent: 'lav', 'Partially paid': 'butter', Paid: 'sage', Overdue: 'pink', Accepted: 'sage', Declined: 'peach', Cancelled: 'bg' };
const ONE = { clients: 'client', camps: 'campaign', inv: 'invoice', posts: 'post', tasks: 'task', testimonials: 'testimonial', work: 'project', prices: 'price', skills: 'skill', designs: 'design', expenses: 'expense', biz: 'business details' };
const invStatus = x => { const s = x.status || 'Draft'; return (s === 'Sent' || s === 'Partially paid') && (x.kind || 'Invoice') === 'Invoice' && x.due && x.due < today() ? 'Overdue' : s; };
const invBal = x => Math.max(0, (+x.amount || 0) - (+x.paid || 0));

const NAV = [
  [null, [['Home', 'home', 'home']]],
  ['Insights', [['Analytics', 'analytics', 'chart'], ['Expenses', 'expenses', 'wallet']]],
  ['Plan', [['Calendar', 'cal', 'clock'], ['Content planner', 'plan', 'calendar'], ['Instagram', 'insta', 'camera'], ['Tasks', 'tasks', 'check']]],
  ['Clients', [['Leads', 'leads', 'funnel'], ['Clients', 'clients', 'users'], ['Ads', 'ads', 'target'], ['Campaigns', 'camps', 'megaphone'], ['Audits', 'audits', 'search']]],
  ['Money', [['Numbers', 'numbers', 'trend'], ['Invoices', 'inv', 'receipt']]],
  ['Website', [['Testimonials', 'site-t', 'quote'], ['Work', 'site-w', 'grid'], ['Prices', 'site-p', 'tag']]],
  ['Create', [['Generate', 'gen', 'sparkle'], ['Projects', 'vp', 'film'], ['Decks & carousels', 'decks', 'layers'], ['Files', 'files', 'folder'], ['Skills', 'skills', 'book']]],
  ['Connect', [['Connections', 'conn', 'plug'], ['Claude', 'ai', 'chat']]],
];
// Line icons for the side rail (24px grid, drawn with currentColor).
const ICONS = {
  home: '<path d="M4 11l8-7 8 7"/><path d="M6 10v10h12V10"/><path d="M10 20v-5h4v5"/>',
  chart: '<path d="M4 20V4"/><path d="M4 20h16"/><path d="M8 16v-4"/><path d="M12 16V8"/><path d="M16 16v-6"/>',
  wallet: '<rect x="3" y="6" width="18" height="13" rx="2.5"/><path d="M3 10h18"/><circle cx="16.5" cy="14.5" r="1"/>',
  calendar: '<rect x="3.5" y="5" width="17" height="15" rx="2.5"/><path d="M3.5 10h17"/><path d="M8 3v4"/><path d="M16 3v4"/>',
  camera: '<rect x="3.5" y="3.5" width="17" height="17" rx="5"/><circle cx="12" cy="12" r="3.8"/><circle cx="17" cy="7" r=".8"/>',
  clock: '<rect x="3.5" y="5" width="17" height="15" rx="2.5"/><path d="M8 3v4"/><path d="M16 3v4"/><circle cx="12" cy="13.5" r="3.6"/><path d="M12 12v1.6l1.1.8"/>',
  check: '<rect x="3.5" y="3.5" width="17" height="17" rx="3"/><path d="M8 12.5l2.8 2.8L16.5 9"/>',
  funnel: '<path d="M4 5h16l-6 7.5V19l-4-2v-4.5z"/>',
  users: '<circle cx="9" cy="8.5" r="3.2"/><path d="M3.5 19c.6-3.2 2.8-5 5.5-5s4.9 1.8 5.5 5"/><path d="M15.5 5.6a3.2 3.2 0 0 1 0 6"/><path d="M17.5 14.3c1.6.6 2.7 2.2 3 4.7"/>',
  flow: '<rect x="3" y="4" width="6" height="5" rx="1.5"/><rect x="15" y="4" width="6" height="5" rx="1.5"/><rect x="9" y="15" width="6" height="5" rx="1.5"/><path d="M9 6.5h6M18 9v2.5a2 2 0 0 1-2 2h-1.5M6 9v2.5a2 2 0 0 0 2 2h4v1.5"/>',
  target: '<circle cx="12" cy="12" r="8"/><circle cx="12" cy="12" r="4"/><circle cx="12" cy="12" r="0.6"/>',
  megaphone: '<path d="M4 10v4h3l7 4V6l-7 4z"/><path d="M17.5 9.5a3.5 3.5 0 0 1 0 5"/><path d="M7 14l1 5"/>',
  search: '<circle cx="11" cy="11" r="6"/><path d="M15.5 15.5L20 20"/>',
  trend: '<path d="M4 17l5-5 4 3 7-7"/><path d="M15 8h5v5"/>',
  receipt: '<path d="M6 3h12v18l-3-2-3 2-3-2-3 2z"/><path d="M9 8h6"/><path d="M9 12h6"/><path d="M9 16h3"/>',
  quote: '<path d="M5 18c2-1 3-3 3-6V7H4v5h4"/><path d="M14 18c2-1 3-3 3-6V7h-4v5h4"/>',
  grid: '<rect x="4" y="4" width="7" height="7" rx="1.5"/><rect x="13" y="4" width="7" height="7" rx="1.5"/><rect x="4" y="13" width="7" height="7" rx="1.5"/><rect x="13" y="13" width="7" height="7" rx="1.5"/>',
  tag: '<path d="M3.5 12.5V4h8.5l8.5 8.5-8 8z"/><circle cx="8" cy="8.5" r="1.3"/>',
  sparkle: '<path d="M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8z"/><path d="M18.5 15.5l.7 2 2 .7-2 .7-.7 2-.7-2-2-.7 2-.7z"/>',
  layers: '<path d="M12 4l8.5 4.5L12 13 3.5 8.5z"/><path d="M3.5 12.5L12 17l8.5-4.5"/><path d="M3.5 16.5L12 21l8.5-4.5"/>',
  film: '<rect x="3.5" y="5" width="17" height="14" rx="2.5"/><path d="M7.5 5v14M16.5 5v14M3.5 9.5h4M3.5 14.5h4M16.5 9.5h4M16.5 14.5h4"/>',
  folder: '<path d="M3.5 7.5A2 2 0 0 1 5.5 5.5h4l2 2h7a2 2 0 0 1 2 2V17a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z"/>',
  book: '<path d="M5 4.5h10a3 3 0 0 1 3 3V20H8a3 3 0 0 1-3-3z"/><path d="M5 17a3 3 0 0 1 3-3h10"/>',
  plug: '<path d="M9 3v5"/><path d="M15 3v5"/><path d="M6.5 8h11v3a5.5 5.5 0 0 1-11 0z"/><path d="M12 16.5V21"/>',
  key: '<circle cx="8" cy="15" r="4"/><path d="M11 12l8-8"/><path d="M16.5 6.5l2.5 2.5"/>',
  chat: '<path d="M4.5 5.5h15v10h-8l-4.5 3.5v-3.5h-2.5z"/><path d="M8.5 10.5h.01"/><path d="M12 10.5h.01"/><path d="M15.5 10.5h.01"/>',
  lock: '<rect x="5" y="10.5" width="14" height="9.5" rx="2"/><path d="M8.5 10.5V8a3.5 3.5 0 0 1 7 0v2.5"/>',
  logout: '<path d="M14 4.5H6.5v15H14"/><path d="M10.5 12H20"/><path d="M16.5 8.5L20 12l-3.5 3.5"/>',
  panel: '<rect x="3.5" y="4.5" width="17" height="15" rx="2.5"/><path d="M9.5 4.5v15"/>',
};
const icon = n => `<svg class="ico" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">${ICONS[n] || ''}</svg>`;
const HIDDEN = { project: 'clients', 'inv-edit': 'inv', keys: 'conn', vproj: 'vp' }; // pages reached from another page -> the nav item they belong to
const PAGES = [...NAV.flatMap(g => g[1].map(x => x[1])), ...Object.keys(HIDDEN)];

let SPECS = {};          // key -> spec from /api/specs
let D = { clients: [], camps: [], inv: [], posts: [], tasks: [], testimonials: [], work: [], prices: [], skills: [], designs: [], gens: [], audits: [], expenses: [], biz: [], projects: [], passets: [], clips: [] };
let loaded = false, loadErr = '';
let [page, parg] = location.hash.slice(1).split('/').map(decodeURIComponent);
if (!PAGES.includes(page)) [page, parg] = ['home', ''];
parg = parg || '';
let sview = 'week', sweek = 0, smon = 0, smod = null, busy = false;
let scur = (() => { try { return localStorage.getItem('am-cur') || 'INR'; } catch (_) { return 'INR'; } })();

async function api(method, path, body) {
  const r = await fetch(path, { method, credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-Studio': '1' }, body: body === undefined ? undefined : JSON.stringify(body) });
  if (r.status === 401) { location.href = '/studio/login'; throw new Error('signed out'); }
  let data = {}; try { data = await r.json(); } catch (_) { }
  if (!r.ok) { const e = new Error(data.error || 'Request failed (' + r.status + ')'); e.status = r.status; e.data = data; throw e; }
  return data;
}

// Uploads one file to Drive in pieces through Studio (any size up to 2 GB):
// meta says where it goes ({ target: 'files' | 'client' | 'vp', … }).
// onPct(0–100) reports progress. A dropped piece is sent again (3 tries),
// after asking Studio where to carry on from. Resolves to Studio's answer
// for the finished file ({ file } or { asset }).
const MAX_UPLOAD = 2 * 1024 * 1048576;
async function bigUpload(file, meta, onPct) {
  if (file.size > MAX_UPLOAD) throw new Error(file.name + ' is over 2 GB.');
  const st = await api('POST', '/api/uploads', Object.assign({}, meta, { name: file.name, mime: file.type || '', size: file.size }));
  const hdr = { 'X-Studio': '1', 'X-Upload-Ticket': st.ticket };
  const step = async (method, url, body) => {
    const r = await fetch(url, { method, credentials: 'same-origin', headers: hdr, body });
    if (r.status === 401) { location.href = '/studio/login'; throw new Error('signed out'); }
    const d = await r.json().catch(() => ({}));
    if (!r.ok) { const e = new Error(d.error || 'Upload failed (' + r.status + ')'); e.status = r.status; throw e; }
    return d;
  };
  let off = 0, tries = 0;
  for (;;) {
    if (onPct) onPct(Math.floor(off / file.size * 100));
    let d;
    try {
      d = await step('PUT', '/api/uploads/chunk?offset=' + off, file.slice(off, off + st.chunk));
      tries = 0;
    } catch (e) {
      if (e.message === 'signed out' || ++tries > 3 || (e.status && e.status < 500 && e.status !== 400 && e.status !== 408 && e.status !== 429)) throw e;
      await new Promise(res => setTimeout(res, 1500 * tries));
      try { d = await step('POST', '/api/uploads/status'); } catch (_) { continue; }
    }
    if (d.done) { if (onPct) onPct(100); return d; }
    off = d.next;
  }
}

async function load(quiet) {
  try {
    if (!Object.keys(SPECS).length) (await api('GET', '/api/specs')).forEach(s => SPECS[s.key] = s);
    const all = await api('GET', '/api/c');
    for (const k in D) if (Array.isArray(all[k])) D[k] = all[k];
    loadErr = all._errors ? 'Some sections couldn’t load from Notion: ' + Object.keys(all._errors).join(', ') + '. Retrying…' : '';
    loaded = true;
  } catch (e) { loadErr = e.message; if (!quiet) toast(e.message); }
  if (page !== 'leads') safeRender();
}

// Re-render without stealing focus from a field the user is typing in, and
// without wiping text typed into a form that isn't saved yet (an API key
// pasted, then a switch to another tab to copy the next one).
const typed = () => [...$('#smain').querySelectorAll('input, textarea')].some(i =>
  !/^(checkbox|radio|search|hidden|file)$/.test(i.type) && i.id !== 'qaddIn' && i.dataset.prq === undefined && i.dataset.fbq === undefined &&
  !i.closest('[data-filter]') && i.value !== i.defaultValue);
function safeRender() {
  const a = document.activeElement;
  if (a && $('#smain').contains(a) && /INPUT|TEXTAREA|SELECT/.test(a.tagName) && a.id !== 'qaddIn') return;
  if (typed()) return; // the next refresh after it's saved or closed picks up any changes
  quiet = true;
  try { render(); } finally { quiet = false; }
}
let quiet = false; // a background refresh, not something the user did

function renderNav() {
  $('#snav').innerHTML = NAV.map(([g, items]) => (g ? `<div class="sgrp"><span>${g}</span></div>` : '') + items.map(([l, p, ic]) => `<button type="button" class="nv" data-pa="go" data-p="${p}" data-tip="${esc(l)}" aria-label="${esc(l)}"${p === (HIDDEN[page] || page) ? ' aria-current="page"' : ''}>${icon(ic)}<span class="nvl">${l}</span></button>`).join('')).join('');
}

function go(p, arg) {
  page = PAGES.includes(p) ? p : 'home';
  parg = arg ? String(arg) : '';
  try { history.replaceState(null, '', '#' + page + (parg ? '/' + encodeURIComponent(parg) : '')); } catch (_) { }
  if (A()) A().closeLead();
  renderNav(); render();
  $('#smain').scrollTop = 0; window.scrollTo(0, 0);
}

function render() {
  renderNav();
  if (page === 'leads') { lastMain = ''; if (A()) A().render(); return; }
  if (!loaded) { lastMain = ''; $('#smain').innerHTML = `<p class="sempty">${loadErr ? esc(loadErr) : 'Loading from Notion…'}</p>`; return; }
  const fn = { home: pHome, plan: pPlan, tasks: pTasks, clients: pClients, camps: pCamps, numbers: pNumbers, 'site-t': pSiteT, 'site-w': pSiteW, 'site-p': pSiteP, files: pFiles, conn: pConn, keys: pConn }[page] || (window.AMC && window.AMC.pages[page]) || pHome;
  paint((loadErr ? `<p class="adminnote">${esc(loadErr)}</p>` : '') + fn());
}

// paint puts a page on screen. The background refresh re-renders every
// page, so for those it skips the redraw when nothing changed, and when something did
// it keeps where each panel was scrolled to (an open side panel included).
let lastMain = '';
function paint(html) {
  const m = $('#smain');
  if (quiet && html === lastMain && m.firstElementChild) return;
  const all = [...m.querySelectorAll('*')], kept = [];
  all.forEach((el, i) => { if (el.scrollTop > 0) kept.push([i, el.className, el.scrollTop]); });
  lastMain = html;
  m.innerHTML = html;
  if (!kept.length) return;
  const now = m.querySelectorAll('*');
  kept.forEach(([i, cls, top]) => { const el = now[i]; if (el && el.className === cls) el.scrollTop = top; });
}

const leads = () => (A() ? A().leads() : []);
const newBtn = (k, lab, pre) => `<button type="button" class="sbtn" data-pa="new" data-k="${k}"${pre ? ` data-pre="${esc(JSON.stringify(pre))}"` : ''}>+ ${lab || 'New ' + ONE[k]}</button>`;
const editLink = (k, x, txt) => `<button type="button" class="lnk" data-pa="edit" data-k="${k}" data-id="${esc(x._id)}">${esc(txt || '(untitled)')}</button>`;

// ---------- pages ----------
function taskRows(list) {
  return list.length ? `<div class="slist">${list.map(t => `<div class="sitem${t.done ? ' done' : ''}"><input type="checkbox" data-pa="tick" data-id="${esc(t._id)}" aria-label="Done: ${esc(t.title)}"${t.done ? ' checked' : ''}>${editLink('tasks', t, t.title)}${t.priority === 'High' ? pill('High', 'pink') : ''}<small>${t.due ? fdt(t.due) : ''}${t.client ? ' · ' + esc(t.client) : ''}</small></div>`).join('')}</div>` : '<p class="sempty">Nothing here.</p>';
}

function pHome() {
  const h = new Date().getHours(), g = h < 12 ? 'Good morning' : h < 17 ? 'Good afternoon' : 'Good evening';
  const act = D.clients.filter(c => c.status !== 'Paused' && c.status !== 'Ended');
  const L = leads(), open = L.filter(l => l.status !== 'Won' && l.status !== 'Lost');
  const owed = D.inv.filter(x => (x.kind || 'Invoice') === 'Invoice' && (x.status === 'Sent' || x.status === 'Partially paid')).map(x => Object.assign({}, x, { amount: invBal(x) })), wk = addD(today(), 7);
  const posts = D.posts.filter(p => p.date && p.date >= today() && p.date <= wk).sort((a, b) => a.date < b.date ? -1 : 1);
  const tasks = D.tasks.filter(t => !t.done && (!t.due || t.due <= wk)).sort((a, b) => (a.due || '9') < (b.due || '9') ? -1 : 1).slice(0, 8);
  const fu = open.filter(l => l.next && l.next <= addD(today(), 3)).sort((a, b) => a.next < b.next ? -1 : 1);
  return hd(esc(g) + ',', 'Sagnik.', new Date().toLocaleDateString('en-IN', { weekday: 'long', day: 'numeric', month: 'long' }), newBtn('tasks', 'Add task')) +
    `<div class="stiles">${tile('Monthly retainers', pair(sumc(act, 'retainer')), act.length + ' active client' + (act.length === 1 ? '' : 's'), 'pink')}${tile('Open leads', open.length, 'Pipeline ' + pair(sumc(open, 'budget')), 'lav')}${tile('Waiting to be paid', pair(sumc(owed, 'amount')), owed.filter(x => invStatus(x) === 'Overdue').length + ' overdue', 'butter')}${tile('Posts this week', posts.length, 'Next 7 days', 'sage')}</div>
 <div class="sgrid2"><div class="spanel"><h2>To do this week</h2>${taskRows(tasks)}</div>
 <div class="spanel"><h2>Quick links</h2><div class="quick"><button type="button" style="background:var(--sky)" data-pa="new-lead">+ New lead</button><button type="button" style="background:var(--butter)" data-pa="new" data-k="inv">+ New invoice</button><button type="button" style="background:var(--peach)" data-pa="new" data-k="posts">+ Plan a post</button><button type="button" style="background:var(--sage)" data-pa="new" data-k="clients">+ Add client</button><button type="button" style="background:var(--lav)" data-pa="meet">+ Schedule a call</button></div></div></div>
 <div class="sgrid2"><div class="spanel"><h2>Coming up on the calendar</h2>${posts.length ? `<div class="slist">${posts.map(p => `<div class="sitem">${pill(p.format || 'Post', FCOL[p.format])}${editLink('posts', p, p.title)}<small>${fdt(p.date)} · ${esc(p.platform || '')}</small></div>`).join('')}</div>` : '<p class="sempty">No posts scheduled in the next 7 days.</p>'}</div>
 ${G.connected && G.events ? `<div class="spanel"><h2 style="display:flex;justify-content:space-between;align-items:baseline">Meetings, next 14 days <button type="button" class="lnk" style="flex:none;font-size:14px" data-pa="go" data-p="cal">Open calendar →</button></h2>${G.events.length ? `<div class="slist">${G.events.slice(0, 8).map(ev => `<div class="sitem">${pill(ev.allDay ? 'All day' : new Date(ev.start).toLocaleTimeString('en-IN', { hour: 'numeric', minute: '2-digit' }), 'sky')}<a href="${esc(ev.link)}" target="_blank" rel="noopener">${esc(ev.title || '(no title)')}</a><small>${esc(fdt(ev.start))}${ev.meetLink ? ` · <a href="${esc(ev.meetLink)}" target="_blank" rel="noopener">Meet</a>` : ''}</small></div>`).join('')}</div>` : '<p class="sempty">Nothing on the calendar.</p>'}</div>` : ''}<div class="spanel"><h2>Follow-ups due</h2>${fu.length ? `<div class="slist">${fu.map(l => `<div class="sitem">${pill(l.status || 'New', 'sky')}<button type="button" class="lnk" data-pa="open-lead" data-id="${esc(l.id)}">${esc(l.name + (l.company ? ' · ' + l.company : ''))}</button><small>${fdt(l.next)}</small></div>`).join('')}</div>` : '<p class="sempty">No follow-ups due.</p>'}</div></div>`;
}

function pNumbers() {
  const c = scur, inC = x => (x.cur === 'USD' ? 'USD' : 'INR') === c;
  const now = new Date(), months = [];
  for (let i = 5; i >= 0; i--) { const d = new Date(now.getFullYear(), now.getMonth() - i, 1); months.push([d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0'), d.toLocaleDateString('en-IN', { month: 'short' })]); }
  const paid = D.inv.filter(x => x.status === 'Paid' && inC(x));
  const rev = months.map(([k]) => paid.filter(x => (x.paidOn || x.issued || '').startsWith(k)).reduce((a, x) => a + (+x.amount || 0), 0));
  const max = Math.max(1, ...rev);
  const mrr = D.clients.filter(x => x.status !== 'Paused' && x.status !== 'Ended' && inC(x)).reduce((a, x) => a + (+x.retainer || 0), 0);
  const L = leads(), won = L.filter(l => l.status === 'Won').length, lost = L.filter(l => l.status === 'Lost').length;
  const cm = D.camps.filter(inC), sp = cm.reduce((a, x) => a + (+x.spend || 0), 0), rv = cm.reduce((a, x) => a + (+x.revenue || 0), 0);
  const mk = months[5][0], newL = L.filter(l => (l.createdAt || '').startsWith(mk)).length;
  const srcs = [...new Set(L.map(l => l.source).filter(Boolean))];
  const src = srcs.map(s => [s, L.filter(l => l.source === s).length]).sort((a, b) => b[1] - a[1]), smax = Math.max(1, ...src.map(x => x[1]));
  return hd('Your monthly', 'numbers', 'Totals for one currency at a time: rupee and dollar work is never mixed.', `<div class="sseg" role="group" aria-label="Currency"><button type="button" data-pa="cur" data-c="INR" aria-pressed="${c === 'INR'}">₹ INR</button><button type="button" data-pa="cur" data-c="USD" aria-pressed="${c === 'USD'}">$ USD</button></div>`) +
    `<div class="stiles">${tile('Paid this month', mny(rev[5], c), 'From invoices marked paid', 'pink')}${tile('Monthly retainers', mny(mrr, c), 'Active clients', 'lav')}${tile('Win rate', won + lost ? Math.round(won / (won + lost) * 100) + '%' : '—', won + ' won · ' + lost + ' lost (all currencies)', 'butter')}${tile('Blended ROAS', sp ? (rv / sp).toFixed(1) + 'x' : '—', mny(sp, c) + ' spend → ' + mny(rv, c), 'sage')}</div>
 <div class="sgrid2"><div class="spanel"><h2>Revenue tracker</h2><p class="note" style="margin:-6px 0 12px">Paid invoices, last 6 months</p><div class="vbars">${months.map(([, l], i) => `<div><em>${rev[i] ? mny(rev[i], c) : ''}</em><i style="height:${Math.round(rev[i] / max * 170)}px"></i>${l}</div>`).join('')}</div></div>
 <div class="spanel"><h2>Where leads come from</h2>${src.length ? `<div class="hbars">${src.map(([s, n]) => `<div class="hbar"><span>${esc(s)}</span><i style="width:${Math.round(n / smax * 100)}%"></i><span>${n}</span></div>`).join('')}</div>` : '<p class="sempty">Add leads with a source to see this.</p>'}<p class="note" style="margin-top:14px">${newL} new lead${newL === 1 ? '' : 's'} added this month.</p></div></div>`;
}

function pClients() {
  const C = [...D.clients].sort((a, b) => (a.status === 'Ended') - (b.status === 'Ended') || String(a.name).localeCompare(String(b.name)));
  const won = leads().filter(l => l.status === 'Won' && !D.clients.some(c => String(c.name || '').toLowerCase() === String(l.company || l.name || '').toLowerCase()));
  return hd('Your', 'clients', C.length + ' client' + (C.length === 1 ? '' : 's'), newBtn('clients')) +
    (won.length ? `<div class="spanel"><h2>Won leads not added yet</h2><div class="slist">${won.map(l => `<div class="sitem">${pill('Won', 'sage')}<span>${esc(l.company || l.name)}</span><button type="button" class="sm" data-pa="won-client" data-id="${esc(l.id)}">Add as client</button></div>`).join('')}</div></div>` : '') +
    `<div class="spanel">${C.length ? `<table class="stbl stack"><thead><tr><th>Client</th><th>Services</th><th class="n">Retainer</th><th>Status</th><th>Since</th><th></th></tr></thead><tbody>${C.map(x => `<tr><td><button type="button" class="lnk" data-pa="go" data-p="project" data-arg="${esc(x._id)}"><b>${esc(x.name || '(untitled)')}</b> →</button></td><td>${esc(x.services || '—')}</td><td class="n">${x.retainer ? mny(x.retainer, x.cur) + '/mo' : '—'}</td><td>${pill(x.status || 'Active', { Active: 'sage', Paused: 'butter', Ended: 'pink' }[x.status || 'Active'])}</td><td>${fdt(x.start)}</td><td class="n"><button type="button" class="sm" data-pa="meet" data-to="${esc(x.email || '')}" data-name="${esc(x.name || '')}">Call</button> ${editLink('clients', x, 'Edit')}</td></tr>`).join('')}</tbody></table>` : '<p class="sempty">No clients yet. When a lead is won, add them here.</p>'}</div>`;
}

function pCamps() {
  const C = [...D.camps].sort((a, b) => (a.status !== 'Live') - (b.status !== 'Live'));
  const live = C.filter(x => x.status === 'Live'), spent = C.filter(x => +x.spend);
  return hd('Your', 'campaigns', 'Spend vs return, per campaign.', newBtn('camps')) + `<div class="stiles">${tile('Live now', live.length, C.length + ' in total', 'pink')}${tile('Ad spend tracked', pair(sumc(C, 'spend')), 'All campaigns', 'lav')}${tile('Revenue attributed', pair(sumc(C, 'revenue')), 'All campaigns', 'butter')}${tile('Best ROAS', spent.length ? Math.max(...spent.map(x => (+x.revenue || 0) / x.spend)).toFixed(1) + 'x' : '—', 'Revenue ÷ spend', 'sage')}</div>
 <div class="spanel">${C.length ? `<table class="stbl stack"><thead><tr><th>Campaign</th><th>Client</th><th>Platform</th><th class="n">Spend</th><th class="n">Revenue</th><th class="n">ROAS</th><th>Status</th></tr></thead><tbody>${C.map(x => `<tr><td>${editLink('camps', x, x.name)}</td><td>${esc(x.client || '—')}</td><td>${esc(x.platform || '—')}</td><td class="n">${mny(x.spend, x.cur)}</td><td class="n">${mny(x.revenue, x.cur)}</td><td class="n"><b>${+x.spend ? ((+x.revenue || 0) / x.spend).toFixed(1) + 'x' : '—'}</b></td><td>${pill(x.status || 'Planned', { Live: 'sage', Planned: 'sky', Paused: 'butter', Ended: 'bg' }[x.status || 'Planned'])}</td></tr>`).join('')}</tbody></table>` : '<p class="sempty">No campaigns yet.</p>'}</div>`;
}


function pPlan() {
  const seg = `<div class="sseg" role="group" aria-label="View">${[['week', 'Week'], ['month', 'Calendar'], ['ideas', 'Content ideas']].map(([v, l]) => `<button type="button" data-pa="view" data-v="${v}" aria-pressed="${sview === v}">${l}</button>`).join('')}</div>`;
  const pcard = p => `<button type="button" class="pc" data-pa="edit" data-k="posts" data-id="${esc(p._id)}">${esc(p.title)}<small>${esc([p.format, p.platform, p.status].filter(Boolean).join(' · '))}</small></button>`;
  if (sview === 'ideas') {
    const I = D.posts.filter(p => !p.date);
    return hd('Content', 'ideas', I.length + ' saved · give one a date to schedule it', seg + newBtn('posts', 'New idea', { status: 'Idea' })) + (I.length ? `<div class="ideas">${I.map((p, i) => `<button type="button" class="idea" style="background:var(--${FCOL[p.format] || COLS[i % COLS.length]})" data-pa="edit" data-k="posts" data-id="${esc(p._id)}"><b>${esc(p.title)}</b><span style="font-size:14px;opacity:.8">${esc(p.brand || '')}</span><span class="tagrow">${p.format ? `<span class="tag">${esc(p.format)}</span>` : ''}${p.platform ? `<span class="tag">${esc(p.platform)}</span>` : ''}</span></button>`).join('')}</div>` : '<div class="spanel"><p class="sempty">No ideas yet. Jot hooks and topics here, then schedule them.</p></div>');
  }
  if (sview === 'month') {
    const base = new Date(); base.setDate(1); base.setMonth(base.getMonth() + smon);
    const startDow = (base.getDay() + 6) % 7, start = new Date(base); start.setDate(1 - startDow);
    const cells = []; for (let i = 0; i < 42; i++) { const d = new Date(start); d.setDate(start.getDate() + i); cells.push(d); }
    const nav = `<button type="button" class="sbtn ghost" data-pa="mon" data-d="-1" aria-label="Previous month">←</button><button type="button" class="sbtn ghost" data-pa="mon" data-d="0">Today</button><button type="button" class="sbtn ghost" data-pa="mon" data-d="1" aria-label="Next month">→</button>`;
    return hd(esc(base.toLocaleDateString('en-IN', { month: 'long' })), String(base.getFullYear()), '', seg + nav) + `<div class="mon">${['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'].map(d => `<span class="dh">${d}</span>`).join('')}${cells.map(d => { const k = ymd(d), P = D.posts.filter(p => p.date === k); return `<div class="mcell${d.getMonth() !== base.getMonth() ? ' out' : ''}${k === today() ? ' today' : ''}"><b>${d.getDate()}</b>${P.map(p => `<button type="button" class="pc" style="background:var(--${FCOL[p.format] || 'bg'})" data-pa="edit" data-k="posts" data-id="${esc(p._id)}">${esc(p.title)}</button>`).join('')}</div>`; }).join('')}</div>`;
  }
  const mon = new Date(); mon.setDate(mon.getDate() - ((mon.getDay() + 6) % 7) + sweek * 7);
  const days = [...Array(7)].map((_, i) => { const d = new Date(mon); d.setDate(mon.getDate() + i); return d; });
  const nav = `<button type="button" class="sbtn ghost" data-pa="wk" data-d="-1" aria-label="Previous week">←</button><button type="button" class="sbtn ghost" data-pa="wk" data-d="0">This week</button><button type="button" class="sbtn ghost" data-pa="wk" data-d="1" aria-label="Next week">→</button>`;
  const dc = ['pink', 'peach', 'butter', 'sage', 'lav', 'sky', 'pink'];
  return hd(fdt(ymd(days[0])) + ' –', fdt(ymd(days[6])) + ' ' + days[6].getFullYear(), D.posts.filter(p => p.date >= ymd(days[0]) && p.date <= ymd(days[6])).length + ' posts planned this week', seg + nav) +
    `<div class="wk7">${days.map((d, i) => { const k = ymd(d); return `<section class="wday${k === today() ? ' today' : ''}" style="background:var(--${dc[i]})"><h3>${d.toLocaleDateString('en-IN', { weekday: 'long' })}<small>${fdt(k)}</small></h3>${D.posts.filter(p => p.date === k).map(pcard).join('')}<button type="button" class="add" data-pa="new" data-k="posts" data-pre="${esc(JSON.stringify({ date: k, status: 'Scheduled' }))}" aria-label="Add post on ${fdt(k)}">+ Add</button></section>`; }).join('')}</div>`;
}

function pTasks() {
  const T = D.tasks, t0 = today(), wk = addD(t0, 7), open = T.filter(t => !t.done);
  const by = (a, b) => (a.due || '9') < (b.due || '9') ? -1 : 1;
  const grp = [['Overdue', open.filter(t => t.due && t.due < t0)], ['Today', open.filter(t => t.due === t0)], ['This week', open.filter(t => t.due > t0 && t.due <= wk)], ['Later', open.filter(t => t.due > wk)], ['No date', open.filter(t => !t.due)], ['Done', T.filter(t => t.done).slice(0, 15)]];
  return hd('To do', 'this week', open.length + ' open task' + (open.length === 1 ? '' : 's'), newBtn('tasks')) +
    `<form class="qadd" id="qadd"><input id="qaddIn" placeholder="Quick add a task for today, then press Enter" aria-label="Quick add task" maxlength="200"><button class="sbtn" type="submit">Add</button></form>` +
    grp.filter(g => g[1].length || g[0] === 'Today').map(([g, L]) => `<div class="spanel"><h2>${g} <span style="color:var(--mute);font-size:20px">${L.length}</span></h2>${taskRows(L.sort(by))}</div>`).join('');
}

// ---------- website ----------
const visToggle = (k, x) => `<label class="vis"><input type="checkbox" data-pa="vis" data-k="${k}" data-id="${esc(x._id)}"${x.visible ? ' checked' : ''}> Visible on site</label>`;
const byOrder = (a, b) => (+a.order || 0) - (+b.order || 0);

function pSiteT() {
  const T = [...D.testimonials].sort(byOrder), shown = T.filter(t => t.visible).length;
  return hd('Site', 'testimonials', `${shown} visible on the website. The section stays hidden until at least one is visible.`, `<a class="sbtn ghost" href="/#testimonials" target="_blank" rel="noopener">View site ↗</a>` + newBtn('testimonials', 'New testimonial', { rating: 5, visible: true, colour: 'pink', order: T.length + 1 })) +
    (T.length ? `<div class="sitecards">${T.map((t, i) => `<article class="scard" style="background:var(--${t.colour || COLS[i % COLS.length]})"><div class="stars">${'★'.repeat(Math.max(0, Math.min(5, Math.round(+t.rating || 0))))}</div><blockquote>“${esc(t.quote)}”</blockquote><p><b>${esc(t.name)}</b>${t.role || t.company ? ' · ' + esc([t.role, t.company].filter(Boolean).join(', ')) : ''}</p><div class="row">${visToggle('testimonials', t)}${editLink('testimonials', t, 'Edit')}</div></article>`).join('')}</div>` : '<div class="spanel"><p class="sempty">No testimonials yet. Add your first one; it appears on the site when Visible is ticked.</p></div>');
}

function pSiteW() {
  const W = [...D.work].sort(byOrder), shown = W.filter(w => w.visible).length;
  return hd('Site', 'work', `${shown} project${shown === 1 ? '' : 's'} visible on the website.`, `<a class="sbtn ghost" href="/#work" target="_blank" rel="noopener">View site ↗</a>` + newBtn('work', 'New project', { visible: true, colour: 'lav', order: W.length + 1 })) +
    (W.length ? `<div class="sitecards">${W.map((w, i) => `<article class="scard" style="background:var(--${w.colour || COLS[i % COLS.length]})"><small>${esc(w.category || 'Project')}${w.client ? ' · ' + esc(w.client) : ''}</small><h3>${esc(w.title)}</h3><p>${esc(w.summary || '')}</p>${w.metric ? `<p><b style="font-size:28px">${esc(w.metric)}</b> ${esc(w.metricLabel || '')}</p>` : ''}<div class="row">${visToggle('work', w)}${editLink('work', w, 'Edit')}</div></article>`).join('')}</div>` : '<div class="spanel"><p class="sempty">No projects yet. Add case studies here; they show on the site when Visible is ticked.</p></div>');
}

const CORE_PK = ['launch', 'grow', 'site', 'ad'];
const PR_UI = { add: '', del: '', n: {}, cat: 'All', q: '', menu: '' };
const PCAT = { Content: 'peach', Ads: 'pink', SEO: 'lav', 'Web & brand': 'sage' };
const BILL = [['once', 'Once'], ['/mo', 'Monthly'], ['one-time', 'One-time']];
function pSiteP() {
  const P = D.prices;
  const pk = P.filter(p => p.kind === 'Package'), cards = pk.filter(p => p.id !== 'site' && p.id !== 'ad').sort((a, b) => { const ia = CORE_PK.indexOf(a.id), ib = CORE_PK.indexOf(b.id); return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib) || String(a.name).localeCompare(String(b.name)); });
  const extras = ['site', 'ad'].map(id => pk.find(p => p.id === id)).filter(Boolean);
  const of = P.filter(p => p.kind !== 'Package');
  const cats = (typeof M !== 'undefined' && M && M.prices && M.prices.category) || Object.keys(PCAT);
  const n = PR_UI.n;
  const price = (p, f, big) => `<label class="pp${big ? ' big' : ''}"><span>${f === 'inr' ? '₹' : '$'}</span><input type="number" min="0" step="1" inputmode="numeric" value="${p[f] ?? ''}" data-pa="price" data-id="${esc(p._id)}" data-f="${f}" aria-label="${esc(p.name)} price in ${f === 'inr' ? 'rupees' : 'dollars'}"><em>${f === 'inr' ? 'India' : 'Rest of world'}</em></label>`;
  const toggle = p => `<label class="psw" title="${p.hidden ? 'Hidden on the site' : 'Showing on the site'}"><input type="checkbox" data-pa="price-show" data-id="${esc(p._id)}"${p.hidden ? '' : ' checked'}><i aria-hidden="true"></i><span>${p.hidden ? 'Hidden' : 'On site'}</span></label>`;
  const menu = p => `<div class="pmenu"><button type="button" class="pdots" data-pa="price-menu" data-id="${esc(p._id)}" aria-label="More for ${esc(p.name)}" aria-expanded="${PR_UI.menu === p._id}">···</button>${PR_UI.menu === p._id ? `<div class="pmenu-l" role="menu"><button type="button" role="menuitem" data-pa="edit" data-k="prices" data-id="${esc(p._id)}">Edit name &amp; details</button>${CORE_PK.includes(p.id) ? '<span class="note">The site needs this one</span>' : `<button type="button" role="menuitem" class="warn" data-pa="price-del" data-id="${esc(p._id)}">${PR_UI.del === p._id ? 'Click again to delete' : 'Delete'}</button>`}</div>` : ''}</div>`;
  const incl = p => String(p.desc || '').split(/[;\n]/).map(x => x.trim()).filter(Boolean);
  const pkCard = (p, i) => `<article class="pcard${p.hidden ? ' off' : ''}" style="--pc:var(--${['pink', 'lav', 'butter', 'sky', 'peach', 'sage'][i % 6]})"><div class="pcard-h"><div><small>${p.id === 'grow' ? 'Most picked · ' : ''}Monthly package</small><h3>${esc(p.name)}</h3></div>${menu(p)}</div>
      <div class="pprices">${price(p, 'inr', true)}${price(p, 'usd', true)}</div><span class="pper">per month</span>
      ${incl(p).length ? `<ul class="pincl">${incl(p).map(x => `<li>${esc(x)}</li>`).join('')}</ul>` : `<p class="note">${p.id === 'launch' || p.id === 'grow' ? 'What’s included is written on the website.' : 'Add what’s included from ··· → Edit (separate items with ;).'}</p>`}
      <div class="pcard-f">${toggle(p)}</div></article>`;
  const addCard = kind => PR_UI.add === kind ? `<article class="pcard padd-form">${addForm(kind)}</article>` : `<button type="button" class="pcard padd" data-pa="price-add" data-kind="${kind}"${kind !== 'Package' ? ` data-cat="${esc(kind)}"` : ''}><span>+</span>${kind === 'Package' ? 'Add a package' : 'Add a service'}</button>`;
  const addForm = kind => { const pkgForm = kind === 'Package';
    return `<h3 style="margin:0 0 10px">${pkgForm ? 'New package' : 'New service'}</h3><label class="ivf"><span>Name</span><input id="prName" data-prn="name" value="${esc(n.name || '')}" placeholder="${pkgForm ? 'e.g. Scale lite' : 'e.g. UGC video ad'}" maxlength="60"></label>
      ${pkgForm ? '' : `<label class="ivf"><span>Category</span><select data-prn="category">${cats.map(c => `<option${n.category === c ? ' selected' : ''}>${esc(c)}</option>`).join('')}</select></label>`}
      <div class="pprices"><label class="pp"><span>₹</span><input type="number" min="0" data-prn="inr" value="${esc(n.inr || '')}" aria-label="Price in rupees"></label><label class="pp"><span>$</span><input type="number" min="0" data-prn="usd" value="${esc(n.usd || '')}" aria-label="Price in dollars"></label></div>
      ${pkgForm ? '' : `<div class="pbill" role="group" aria-label="Billing">${BILL.map(([v, l]) => `<button type="button" data-pa="price-nunit" data-v="${v}" aria-pressed="${(n.unit || 'once') === v}">${l}</button>`).join('')}</div>`}
      <label class="ivf"><span>${pkgForm ? 'What’s included (separate with ;)' : 'Short description'}</span><textarea data-prn="desc" rows="2" maxlength="180">${esc(n.desc || '')}</textarea></label>
      <div class="pcard-f"><button type="button" class="sbtn" data-pa="price-save" data-kind="${pkgForm ? 'Package' : 'À la carte'}">Add${pkgForm ? ' package' : ' service'}</button><button type="button" class="sbtn ghost" data-pa="price-add" data-kind="">Cancel</button></div>`; };
  const svc = p => `<article class="pcard svc${p.hidden ? ' off' : ''}" style="--pc:var(--${PCAT[p.category] || 'sky'})"><div class="pcard-h"><div><small><i class="pdot"></i>${esc(p.category || 'Other')}</small><h3>${esc(p.name)}</h3></div>${menu(p)}</div>
      ${p.desc ? `<p class="pdesc">${esc(p.desc)}</p>` : ''}
      <div class="pprices">${price(p, 'inr')}${price(p, 'usd')}</div>
      <div class="pcard-f"><div class="pbill" role="group" aria-label="Billing for ${esc(p.name)}">${BILL.map(([v, l]) => `<button type="button" data-pa="price-unit" data-id="${esc(p._id)}" data-v="${v}" aria-pressed="${(p.unit || 'once') === v}">${l}</button>`).join('')}</div>${toggle(p)}</div></article>`;
  const q = PR_UI.q.trim().toLowerCase();
  const shown = of.filter(p => (PR_UI.cat === 'All' || p.category === PR_UI.cat) && (!q || (p.name + ' ' + (p.desc || '')).toLowerCase().includes(q)));
  const groups = (PR_UI.cat === 'All' ? cats : [PR_UI.cat]).map(c => { const list = shown.filter(p => (p.category || cats[0]) === c).sort((a, b) => String(a.name).localeCompare(String(b.name)));
    return list.length || (!q && PR_UI.cat !== 'All') || (!q && PR_UI.add === c) ? `<section class="pgroup"><h3 class="ch"><i class="pdot" style="background:var(--${PCAT[c] || 'sky'})"></i>${esc(c)} <small>${list.length}</small></h3><div class="pgrid">${list.map(svc).join('')}${q ? '' : PR_UI.add === c ? `<article class="pcard padd-form">${addForm(c)}</article>` : `<button type="button" class="pcard padd" data-pa="price-add" data-kind="${esc(c)}"><span>+</span>Add to ${esc(c)}</button>`}</div></section>` : ''; }).join('');
  const onSite = of.filter(p => !p.hidden).length;
  return hd('Site', 'prices', 'Edit a price and it saves as you type; the website updates within a minute. India sees ₹, everyone else sees $.', `<a class="sbtn ghost" href="/#pricing" target="_blank" rel="noopener">View site ↗</a>`) +
    `<section class="pgroup"><div class="ivsec-h"><h2 class="psec">Packages</h2><span class="note">Monthly retainers on the pricing section</span></div><div class="pgrid pk">${cards.map(pkCard).join('')}${addCard('Package')}</div></section>
    <section class="pgroup"><div class="ivsec-h"><h2 class="psec">Site settings</h2><span class="note">Used in the website banner and the FAQ</span></div><div class="pgrid">${extras.map(p => `<article class="pcard svc" style="--pc:var(--butter)"><div class="pcard-h"><div><small>${p.id === 'site' ? 'One-time, “Just need a website?” banner' : 'Shown in the FAQ'}</small><h3>${esc(p.name)}</h3></div></div><div class="pprices">${price(p, 'inr')}${price(p, 'usd')}</div></article>`).join('')}</div></section>
    <section><div class="ivsec-h"><h2 class="psec">À la carte <small class="note">${onSite} of ${of.length} on the site</small></h2></div>
      <div class="cbar"><label class="csearch"><svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="11" cy="11" r="6.5"/><path d="M16 16l4 4"/></svg><input type="search" data-prq placeholder="Search services" value="${esc(PR_UI.q)}" aria-label="Search services"></label>
      <div class="sseg" role="group" aria-label="Category">${['All', ...cats].map(c => `<button type="button" data-pa="price-cat" data-v="${esc(c)}" aria-pressed="${PR_UI.cat === c}">${esc(c)} <small>${c === 'All' ? of.length : of.filter(p => p.category === c).length}</small></button>`).join('')}</div></div>
      ${groups || '<p class="sempty">No services match.</p>'}</section>`;
}

// ---------- Google (Gmail, Calendar & Meet, Drive, Sheets) ----------
const G = { configured: false, connected: false, email: '', since: '', files: null, events: null, disc: false, delId: '', uploading: false };
async function loadGoogle() {
  try { const s = await api('GET', '/api/google/status'); Object.assign(G, { configured: s.configured, connected: s.connected, email: s.email || '', since: s.connectedAt || '' }); }
  catch (_) { }
  if (G.connected) { try { G.events = await api('GET', '/api/google/events'); } catch (_) { G.events = null; } }
  if (page !== 'leads') safeRender(); else if (A()) A().render();
}
const gNeed = what => `<div class="spanel"><p style="font-size:18px">${what} uses your Google account.</p>${G.configured ? `<button type="button" class="sbtn" data-pa="g-connect">Connect Google</button>` : '<p class="note">Google sign-in isn’t set up on the server yet.</p>'}</div>`;

function pConn() {
  const C = window.AMCat, ky = window.AMC && window.AMC.keysData ? window.AMC.keysData() : null;
  void ky;
  if (!ky && window.AMC && window.AMC.loadKeys) window.AMC.loadKeys();
  const BR = window.AMBrand || { tile: () => '', icon: () => '', has: () => false };
  const tick = (t, b) => `<li><span class="ok">${b && BR.has(b) ? BR.icon(b) : '✓'}</span> ${t}</li>`;
  const since = G.since ? ' since ' + new Date(G.since).toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: 'numeric' }) : '';
  const ex = [['leads', 'Leads'], ['clients', 'Clients'], ['camps', 'Campaigns'], ['inv', 'Invoices'], ['tasks', 'Tasks'], ['posts', 'Content plan']];
  const items = [
    { id: 'google', name: 'Google', on: G.connected, icon: BR.tile('google') || C.glyph('<path d="M20 12.2c0-.6-.1-1.2-.2-1.7H12v3.3h4.5a3.9 3.9 0 0 1-1.7 2.5v2.1h2.7c1.6-1.5 2.5-3.6 2.5-6.2z"/><path d="M12 20.5c2.3 0 4.2-.8 5.5-2.1l-2.7-2.1c-.7.5-1.7.8-2.8.8-2.2 0-4-1.5-4.7-3.4H4.5v2.2A8.5 8.5 0 0 0 12 20.5z"/><path d="M7.3 13.7a5 5 0 0 1 0-3.4V8.1H4.5a8.5 8.5 0 0 0 0 7.8z"/><path d="M12 6.9c1.2 0 2.4.4 3.3 1.3l2.4-2.4A8.5 8.5 0 0 0 4.5 8.1l2.8 2.2C8 8.4 9.8 6.9 12 6.9z"/>', 'sky'),
      sub: G.connected ? `Connected · ${esc(G.email || '')}` : G.configured ? 'Not connected · Gmail, Calendar, Drive and Sheets' : 'Not set up on the server', meta: 'Gmail · Calendar with Meet · Drive · Sheets',
      pill: G.connected ? ['Connected', 'sage'] : ['Connect', ''], q: 'gmail calendar drive meet email',
      detail: () => !G.configured ? '<p class="note">Google sign-in isn’t set up on the server yet.</p>'
        : !G.connected ? `<p>Sign in once with the agency’s Google account. Studio can then send email from Gmail, put calls with Meet links in your Calendar, keep files in a Drive folder and export tables to Sheets. It can only see Drive files it created itself.</p><button type="button" class="sbtn" data-pa="g-connect">Connect Google</button><p class="note" style="margin-top:10px">Google may warn that the app isn’t verified: it’s your own app, so choose <b>Advanced → Go to Aftermorphe Studio</b>.</p>`
        : `<p>Connected as <b>${esc(G.email || 'your Google account')}</b>${esc(since)}.</p><ul class="conn">${tick('Gmail: send emails to leads and clients', 'gmail')}${tick('Calendar: schedule calls with Google Meet links', 'googlecalendar')}${tick('Drive: files in the “Aftermorphe Studio” folder', 'googledrive')}${tick('Sheets: export any table', 'googlesheets')}</ul><button type="button" class="sbtn ghost warn" data-pa="g-disc">${G.disc ? 'Confirm disconnect' : 'Disconnect Google'}</button>` },
    { id: 'sheets', name: 'Google Sheets export', on: G.connected, icon: BR.tile('googlesheets') || C.glyph('<rect x="4.5" y="3.5" width="15" height="17" rx="2"/><path d="M4.5 9h15M4.5 14h15M10 9v11.5"/>', 'sage'),
      sub: G.connected ? 'Ready · a new sheet in the Studio Drive folder each time' : 'Needs Google', meta: ex.map(x => x[1]).join(' · '), pill: G.connected ? ['Ready', 'sage'] : ['Needs Google', ''], q: 'export spreadsheet',
      detail: () => G.connected ? `<p>Export a table to a new Google Sheet in the Aftermorphe Studio folder on Drive.</p><div class="cexp">${ex.map(([k, l], i) => `<button type="button" style="background:var(--${COLS[i % COLS.length]})" data-pa="export" data-k="${k}">${l} → Sheets</button>`).join('')}</div>` : '<p>Connect Google first, then export any table to Sheets.</p><button type="button" class="sbtn" data-cat="open" data-k="conn" data-id="google">Open Google</button>' },
    { id: 'claude', name: 'Claude', on: true, icon: BR.tile('claude') || C.glyph('<path d="M12 3.5l1.9 5.6L19.5 11l-5.6 1.9L12 18.5l-1.9-5.6L4.5 11l5.6-1.9z"/>', 'peach'),
      sub: 'Custom connector · use Studio from your own Claude app', meta: 'Leads, money, content, Instagram drafts, audits, images', pill: ['Available', 'lav'], q: 'mcp connector ai assistant',
      detail: () => `<p>Use Studio from your own Claude app, on your Claude plan. Add Studio as a connector once, then ask Claude about leads, money and content, or have it update Studio for you. Claude can draft Instagram posts but only Studio schedules and publishes them.</p><button type="button" class="sbtn" data-pa="go" data-p="ai">Set up the Claude connector</button>` },
    { id: 'notion', name: 'Notion', on: true, icon: BR.tile('notion') || C.mono('Notion', 3),
      sub: 'Studio’s database · ' + esc(((document.getElementById('sync') || {}).textContent || 'connected').trim()), meta: 'Leads, clients, campaigns, invoices, content, tasks and more', pill: ['Connected', 'sage'], q: 'notion database sync',
      detail: () => `<p>Everything in Studio is kept in Notion databases, one per section, so you can also open and edit the records in Notion. Studio checks for changes every ${Math.round((window.AMP && AMP.syncEvery) || 30)} seconds or so.</p><p class="note">The Notion connection is set on the server (NOTION_TOKEN), not here.</p>` },
  ];
  items.forEach(i => { i.cat = 'app'; });
  const keys = window.AMC && window.AMC.keyItems ? window.AMC.keyItems() : null;
  if (keys) keys.forEach(i => { i.cat = 'key'; items.push(i); });
  else items.push({ id: 'keys-loading', cat: 'key', name: 'API keys', on: false, icon: C.glyph('<circle cx="8" cy="15" r="4"/><path d="M11 12l8-8"/><path d="M16.5 6.5l2.5 2.5"/>', 'butter'), sub: 'Loading…', detail: () => '<p>Loading…</p>' });
  if (page === 'keys' && !C.state.tab.conn) C.state.tab.conn = 'keys';
  return C.page({ key: 'conn', kicker: 'Your', title: 'connections', sub: 'Apps, accounts and API keys Studio works with.', items,
    tabs: [['all', 'All'], ['apps', 'Apps', i => i.cat === 'app'], ['keys', 'API keys', i => i.cat === 'key'], ['setup', 'Needs setup', i => !i.on]],
    groups: [['Apps', i => i.cat === 'app'], ['API keys', i => i.cat === 'key']] });
}

const fsize = b => { b = +b || 0; return b > 1048576 ? (b / 1048576).toFixed(1) + ' MB' : b > 1024 ? Math.round(b / 1024) + ' KB' : b ? b + ' B' : ''; };
// Files: a folder browser for the "Aftermorphe Studio" Drive folder.
const FB = { id: '', data: null, q: '', newDir: false, dirName: '', tidy: null, menu: '', ren: '' };
let fbSeq = 0;
async function loadFiles(id) {
  if (id !== undefined) FB.id = id;
  const seq = ++fbSeq, want = FB.id; // only the latest request may fill the page
  FB.loading = true;
  let data;
  try { data = await api('GET', '/api/google/browse' + (want ? '?folder=' + encodeURIComponent(want) : '')); }
  catch (e) { data = { error: e.message, path: [], items: [] }; }
  if (seq !== fbSeq) return;
  FB.loading = false; FB.data = data; if (data.items && !data.error) G.files = data.items;
  if (page === 'files') render();
}
const FOLDER_ICON = '<span class="ctile fbdir" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"><path d="M3.5 7.5A2 2 0 0 1 5.5 5.5h4l2 2h7a2 2 0 0 1 2 2V17a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z"/></svg></span>';
const kindOf = f => { const m = f.mimeType || '', n = (f.name || '').toLowerCase(); return m.includes('folder') ? 'Folder' : m.startsWith('image/') ? 'Image' : m.startsWith('video/') ? 'Video' : m.startsWith('audio/') ? 'Audio' : m.includes('spreadsheet') ? 'Sheet' : n.endsWith('.pptx') || m.includes('presentation') ? 'Deck' : n.endsWith('.json') ? 'Data' : m.includes('pdf') ? 'PDF' : 'File'; };
const FTINT = { Image: 'pink', Video: 'lav', Audio: 'butter', Sheet: 'sage', Deck: 'peach', Data: 'sky', PDF: 'peach', File: 'sky' };
function pFiles() {
  if (!G.connected) return hd('Studio', 'files', '') + gNeed('Files');
  if (!FB.data) { if (!FB.loading) loadFiles(); return hd('Studio', 'files', 'Loading from Drive…'); }
  const d = FB.data;
  if (d.error) return hd('Studio', 'files', '') + `<div class="spanel"><p>${esc(d.error)}</p><button type="button" class="sbtn" data-pa="fb-go" data-id="">Back to the top</button></div>`;
  const items = d.items || [], dirs = items.filter(f => kindOf(f) === 'Folder'), files = items.filter(f => kindOf(f) !== 'Folder');
  const atTop = d.path.length <= 1;
  const parent = d.path.length > 1 ? d.path[d.path.length - 2] : null;
  const upBtn = parent ? `<button type="button" class="fbup" data-pa="fb-go" data-id="${esc(d.path.length > 2 ? parent.id : '')}" aria-label="Up to ${esc(d.path.length > 2 ? parent.name : 'Studio files')}" title="Up to ${esc(d.path.length > 2 ? parent.name : 'Studio files')}"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 19V5M5 12l7-7 7 7"/></svg></button>` : '';
  const crumbs = `<nav class="fbpath" aria-label="Folder">${upBtn}${d.path.map((c, i) => i === d.path.length - 1 ? `<b aria-current="page">${esc(i ? c.name : 'Studio files')}</b>` : `<button type="button" class="lnk" data-pa="fb-go" data-id="${esc(i ? c.id : '')}">${esc(i ? c.name : 'Studio files')}</button><span aria-hidden="true">›</span>`).join('')}</nav>`;
  const up = `<label class="sbtn${G.uploading ? ' busy' : ''}">${G.uploading ? esc(String(G.uploading)) : '+ Upload'}<input type="file" multiple hidden data-pa="upload"${G.uploading ? ' disabled' : ''}></label>`;
  const acts = `<button type="button" class="sbtn ghost" data-pa="fb-new">+ New folder</button><button type="button" class="sbtn ghost" data-pa="files-refresh">Refresh</button>` + up;
  const q = FB.q.trim().toLowerCase(), hit = f => !q || f.name.toLowerCase().includes(q);
  const locked = d.locked || {};
  const menu = f => { const why = locked[f.id];
    return `<span class="fbmorew"><button type="button" class="fbmore" data-pa="fb-menu" data-id="${esc(f.id)}" aria-haspopup="menu" aria-expanded="${FB.menu === f.id}" aria-label="More for ${esc(f.name)}"><svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="5" cy="12" r="1.8"/><circle cx="12" cy="12" r="1.8"/><circle cx="19" cy="12" r="1.8"/></svg></button>${FB.menu === f.id ? `<span class="fbmenu" role="menu">
      <button type="button" role="menuitem" data-pa="fb-ren" data-id="${esc(f.id)}"${why ? ` disabled title="${esc(why)}"` : ''}>Rename${why ? `<small>${esc(why)}</small>` : ''}</button>
      ${f.webViewLink ? `<a role="menuitem" href="${esc(f.webViewLink)}" target="_blank" rel="noopener">Open in Drive ↗</a>` : ''}</span>` : ''}</span>`; };
  const row = f => { const k = kindOf(f), dir = k === 'Folder';
    if (dir && FB.ren === f.id) return `<div class="fbrow dir fbrenrow">${FOLDER_ICON}<input class="fbrenin" id="fbRen" data-fbren="${esc(f.id)}" value="${esc(f.name)}" maxlength="120" aria-label="New name for ${esc(f.name)}"><span class="fbrenacts"><button type="button" class="sbtn sm2" data-pa="fb-ren-save" data-id="${esc(f.id)}">Save</button><button type="button" class="sbtn ghost sm2" data-pa="fb-ren-cancel">Cancel</button></span></div>`;
    return `<div class="fbrow${dir ? ' dir' : ''}" data-q="${esc(f.name.toLowerCase())}"${hit(f) ? '' : ' hidden'}>${dir ? `<button type="button" class="fbopen" data-pa="fb-go" data-id="${esc(f.id)}">` : `<a class="fbopen" href="${esc(f.webViewLink)}" target="_blank" rel="noopener">`}
      ${dir ? FOLDER_ICON : f.thumbnailLink && k === 'Image' ? `<span class="ctile fbthumb" aria-hidden="true"><img src="${esc(f.thumbnailLink)}" alt="" loading="lazy" referrerpolicy="no-referrer"></span>` : `<span class="ctile" style="background:var(--${FTINT[k]})" aria-hidden="true">${esc(k.slice(0, 2).toUpperCase())}</span>`}
      <span class="cmain"><b>${esc(f.name)}</b><span class="csub">${dir ? 'Folder' : esc(k) + (f.size ? ' · ' + fsize(f.size) : '')} · ${esc(new Date(f.modifiedTime).toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: 'numeric' }))}</span></span>${dir ? '</button>' : '</a>'}
      <span class="fbtail">${atTop && dir ? '' : `<button type="button" class="sm fbdel" data-pa="file-del" data-id="${esc(f.id)}" aria-label="Delete ${esc(f.name)}">${G.delId === f.id ? 'Confirm' : 'Delete'}</button>`}${dir ? menu(f) : ''}</span></div>`; };
  const tidy = atTop && d.loose ? `<div class="spanel pjsetup"><div><h2>${d.loose} loose file${d.loose === 1 ? '' : 's'} at the top</h2><p style="margin:0;max-width:70ch">Move them into their brand’s folders: audits into <b>06 Audits</b>, decks into <b>05 Decks &amp; docs</b>, sheets into <b>07 Exports</b>, images into <b>02 Images</b>.</p></div><button type="button" class="sbtn" data-pa="fb-tidy"${FB.tidy === 'busy' ? ' disabled' : ''}>${FB.tidy === 'busy' ? 'Tidying…' : 'Tidy up'}</button></div>` : '';
  const newDir = FB.newDir ? `<div class="spanel fbnew"><label class="ivf"><span>New folder in ${esc(atTop ? 'Studio files' : d.folder.name)}</span><input id="fbName" data-pa-in="dirName" value="${esc(FB.dirName)}" placeholder="e.g. Reels — January"></label><button type="button" class="sbtn" data-pa="fb-make">Create</button><button type="button" class="sbtn ghost" data-pa="fb-new">Cancel</button></div>` : '';
  const help = atTop ? `<p class="note">Each brand has its own folder: <b>Aftermorphe</b> for our own work, <b>Clients</b> and <b>Prospects</b> for everyone else. Inside, Studio makes 01 Brand assets, 02 Images, 03 Videos, 04 Audio, 05 Decks &amp; docs, 06 Audits and 07 Exports the first time something needs them. Files uploaded here at the top go to Aftermorphe’s folder for their type.</p>` : '';
  return hd('Studio', 'files', atTop ? 'The “Aftermorphe Studio” folder on Drive, one folder per brand. Up to 2 GB a file.' : `${dirs.length} folder${dirs.length === 1 ? '' : 's'}, ${files.length} file${files.length === 1 ? '' : 's'}`, acts) + crumbs + tidy + newDir +
    `<div class="cbar"><label class="csearch"><svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="11" cy="11" r="6.5"/><path d="M16 16l4 4"/></svg><input type="search" data-fbq placeholder="Search this folder" value="${esc(FB.q)}" aria-label="Search this folder"></label></div>` +
    `<div class="drop" id="drop">Drop files here to upload to ${esc(atTop ? 'Aftermorphe’s folders' : d.folder.name)}</div>` +
    (items.length ? `${dirs.length ? `<section class="cgroup"><h2 class="ch">Folders <small>${dirs.length}</small></h2><div class="clist">${dirs.map(row).join('')}</div></section>` : ''}${files.length ? `<section class="cgroup"><h2 class="ch">Files <small>${files.length}</small></h2><div class="clist">${files.map(row).join('')}</div></section>` : ''}` : '<div class="spanel"><p class="sempty">This folder is empty.</p></div>') + help;
}
async function renameFolder(id) {
  const i = $('#fbRen'); const name = ((i && i.value) || '').trim();
  if (!name) return toast('Give the folder a name.');
  const it = ((FB.data && FB.data.items) || []).find(f => f.id === id);
  if (it && it.name === name) { FB.ren = ''; return render(); }
  try {
    const f = await api('POST', '/api/google/folders/' + encodeURIComponent(id) + '/rename', { name });
    if (it) it.name = f.name || name;
    FB.ren = ''; toast('Renamed to ' + (f.name || name) + '.'); render();
  } catch (e) { toast(e.message); }
}
// Enter saves a rename, Escape cancels; clicking elsewhere closes a ⋯ menu.
document.addEventListener('keydown', e => {
  if (e.key === 'Escape' && FB.menu) { FB.menu = ''; return render(); }
  const t = e.target; if (!t || !t.dataset || !t.dataset.fbren) return;
  if (e.key === 'Enter') { e.preventDefault(); renameFolder(t.dataset.fbren); }
  if (e.key === 'Escape') { FB.ren = ''; render(); }
});
document.addEventListener('click', e => {
  if (FB.menu && !e.target.closest('.fbmorew')) { FB.menu = ''; render(); }
}, true);
async function uploadFiles(list) {
  if (!list || !list.length || G.uploading) return;
  list = [...list];
  const big = list.find(f => f.size > MAX_UPLOAD); if (big) return toast(big.name + ' is over 2 GB.');
  const inFolder = FB.data && FB.data.path && FB.data.path.length > 1, folder = inFolder ? FB.data.folder.id : '';
  let done = 0;
  try {
    for (const f of list) {
      G.uploading = `Uploading ${list.length > 1 ? (done + 1) + ' of ' + list.length + ' · ' : ''}0%`; render();
      await bigUpload(f, { target: 'files', folder }, pct => {
        const t = `Uploading ${list.length > 1 ? (done + 1) + ' of ' + list.length + ' · ' : ''}${pct}%`;
        if (G.uploading !== t) { G.uploading = t; render(); }
      });
      done++;
    }
  } catch (e) { toast(e.message); }
  if (done) { toast(`Uploaded ${done} file${done === 1 ? '' : 's'}${inFolder ? ' to ' + FB.data.folder.name : ' to Aftermorphe’s folders'}.`); loadFiles(); }
  G.uploading = false; render();
}

// Email and meeting windows (also used from the lead drawer).
const TPL = {
  'Blank': ['', ''],
  'Follow-up': ['Following up', 'Hi {first},\n\nJust following up on our chat. Would you like to set up a quick call this week to go through the plan?\n\nThanks,\nSagnik\nAftermorphe'],
  'Proposal': ['Your growth plan from Aftermorphe', 'Hi {first},\n\nThanks for your time. Here is a summary of what we discussed and what we recommend.\n\n• \n• \n• \n\nHappy to walk you through it on a call.\n\nThanks,\nSagnik\nAftermorphe'],
  'New invoice': ['Invoice {inv} from Aftermorphe', 'Hi {first},\n\nHere is invoice {inv} for {amt}, due on {due}.\n\nThanks for working with us,\nSagnik\nAftermorphe'],
  'Invoice reminder': ['Invoice {inv} is due', 'Hi {first},\n\nA quick reminder that invoice {inv} for {amt} is due on {due}. Let me know if you need anything from us.\n\nThanks,\nSagnik\nAftermorphe'],
};
function fillTpl(t, ctx) { return t.replace(/\{(\w+)\}/g, (_, k) => ctx[k] || ''); }
function openEmail(o) {
  if (!G.connected) { go('conn'); return toast('Connect Google to send email from Studio.'); }
  const ctx = Object.assign({ first: String(o.name || '').split(' ')[0] || 'there' }, o.ctx || {});
  const t = o.tpl || 'Blank';
  smod = { mode: 'email', lead: o.lead || '', ctx };
  $('#sform').innerHTML = `<h3>New email</h3><p class="full note" style="margin:0">From ${esc(G.email)}</p>
  <label>To<input id="emTo" type="email" multiple value="${esc(o.to || '')}" placeholder="name@company.com"></label><label>Cc<input id="emCc" type="email" multiple placeholder="optional"></label>
  <label class="full">Template<select id="emTpl">${Object.keys(TPL).map(k => `<option${k === t ? ' selected' : ''}>${k}</option>`).join('')}</select></label>
  <label class="full">Subject<input id="emSub" maxlength="200" value="${esc(fillTpl(TPL[t][0], ctx))}"></label>
  <label class="full">Message<textarea id="emBody" style="min-height:220px">${esc(fillTpl(TPL[t][1], ctx) + (o.extra || ''))}</textarea></label>
  <p class="smsg" id="smsg"></p><div class="row"><button type="button" class="sbtn" data-pa="email-send">Send email</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
  $('#smodal').hidden = false; setTimeout(() => $(o.to ? '#emSub' : '#emTo').focus(), 30);
}
async function sendEmail() {
  if (busy) return; const m = $('#smsg');
  const split = v => v.split(/[,;\s]+/).filter(Boolean);
  const body = { to: split($('#emTo').value), cc: split($('#emCc').value), subject: $('#emSub').value.trim(), body: $('#emBody').value };
  if (!body.to.length) return m.textContent = 'Add who it’s to.';
  if (!body.subject || !body.body.trim()) return m.textContent = 'Add a subject and a message.';
  busy = true; m.textContent = 'Sending…';
  try {
    await api('POST', '/api/google/email', body);
    if (smod.lead) api('POST', `/api/leads/${encodeURIComponent(smod.lead)}/activities`, { type: 'Email', text: 'Sent: ' + body.subject }).catch(() => { });
    A().closeModal(); smod = null; toast('Email sent from ' + G.email + '.');
  } catch (e) { m.textContent = e.message; }
  busy = false;
}
let meetBusy = false;
// Everyone Studio knows an email for, so guests can be picked as you type.
function knownEmails() {
  const out = new Map();
  (D.clients || []).forEach(c => { if (c.email) out.set(String(c.email).toLowerCase(), (c.contact ? c.contact + ' · ' : '') + c.name); });
  leads().forEach(l => { if (l.email && !out.has(String(l.email).toLowerCase())) out.set(String(l.email).toLowerCase(), l.name + (l.company ? ' · ' + l.company : '')); });
  return [...out];
}
function openMeet(o) {
  if (window.AMCal) return window.AMCal.book(o);
  if (!G.connected) { go('conn'); return toast('Connect Google in Connections first: calls go into your Google Calendar with a Meet link.'); }
  o = o || {};
  smod = { mode: 'meet', lead: o.lead || '' };
  const d = new Date(); d.setDate(d.getDate() + 1);
  $('#sform').innerHTML = `<h3>Schedule a call</h3>
  <label class="full">Title<input id="mtTitle" maxlength="150" value="${esc(o.name ? 'Aftermorphe × ' + o.name : 'Call with Aftermorphe')}"></label>
  <label>Date<input id="mtDate" type="date" value="${ymd(d)}"></label><label>Time<input id="mtTime" type="time" value="11:00" step="900"></label>
  <label>Length<select id="mtMin">${[15, 30, 45, 60, 90].map(n => `<option value="${n}"${n === 30 ? ' selected' : ''}>${n} minutes</option>`).join('')}</select></label>
  <label>Guests<input id="mtWho" list="mtWhoList" value="${esc(o.to || '')}" placeholder="emails, separated by commas" autocomplete="off"><datalist id="mtWhoList">${knownEmails().map(([e, n]) => `<option value="${esc(e)}">${esc(n)}</option>`).join('')}</datalist></label>
  <label class="full">Agenda<textarea id="mtDesc" placeholder="What you’ll cover">Intro call: goals, current marketing, budget and next steps.</textarea></label>
  <label class="full chk"><input type="checkbox" id="mtMeet" checked> Add a Google Meet link</label>
  <p class="smsg" id="smsg"></p><div class="row"><button type="button" class="sbtn" data-pa="meet-go">Create and invite</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
  $('#smodal').hidden = false; setTimeout(() => $('#mtTitle').focus(), 30);
}
async function createMeet() {
  if (meetBusy) return; const m = $('#smsg'); meetBusy = true; m.textContent = 'Creating the event…';
  let tz = 'Asia/Kolkata'; try { tz = Intl.DateTimeFormat().resolvedOptions().timeZone || tz; } catch (_) { }
  const body = { title: $('#mtTitle').value.trim(), date: $('#mtDate').value, time: $('#mtTime').value, minutes: +$('#mtMin').value, timeZone: tz, attendees: $('#mtWho').value.split(/[,;\s]+/).filter(Boolean), description: $('#mtDesc').value, meet: $('#mtMeet').checked };
  try {
    const ev = await api('POST', '/api/google/meet', body);
    if (smod.lead) api('POST', `/api/leads/${encodeURIComponent(smod.lead)}/activities`, { type: 'Meeting', text: `Booked ${body.title} on ${fdt(body.date)} at ${body.time}${ev.meetLink ? ' · ' + ev.meetLink : ''}` }).catch(() => { });
    $('#sform').innerHTML = `<h3>Call booked</h3><p class="full">${esc(body.title)}<br>${esc(fdt(body.date))} at ${esc(body.time)} · ${body.minutes} minutes${body.attendees.length ? '<br>Invites sent to ' + esc(body.attendees.join(', ')) : ''}</p>${ev.meetLink ? `<p class="full"><a href="${esc(ev.meetLink)}" target="_blank" rel="noopener">${esc(ev.meetLink)}</a></p>` : ''}<div class="row">${ev.meetLink ? `<button type="button" class="sbtn" data-pa="copy" data-v="${esc(ev.meetLink)}">Copy Meet link</button><button type="button" class="sbtn ghost" data-pa="copy" data-v="${esc(`${body.title}\n${fdt(body.date)} at ${body.time} (${body.minutes} min)\nJoin: ${ev.meetLink}`)}">Copy invite for WhatsApp</button>` : ''}${ev.link ? `<a class="sbtn ghost" href="${esc(ev.link)}" target="_blank" rel="noopener">Open in Calendar</a>` : ''}<button type="button" class="sbtn ghost" data-pa="mclose">Done</button></div>`;
    smod = null; loadGoogle();
  } catch (e) { m.textContent = e.message; }
  meetBusy = false;
}

async function exportSheet(k) {
  let rows, title;
  if (k === 'leads') {
    const cols = [['name', 'Name'], ['company', 'Company'], ['email', 'Email'], ['phone', 'Phone'], ['status', 'Stage'], ['source', 'Source'], ['service', 'Interested in'], ['budget', 'Monthly budget'], ['cur', 'Currency'], ['next', 'Follow up'], ['score', 'Score'], ['createdAt', 'Added']];
    rows = [cols.map(c => c[1]), ...leads().map(l => cols.map(([f]) => l[f] ?? ''))]; title = 'Leads';
  } else {
    const F = SPECS[k].fields.filter(f => !f.legacy); rows = [F.map(f => f.label), ...D[k].map(x => F.map(f => f.kind === 'checkbox' ? (x[f.key] ? 'Yes' : 'No') : (x[f.key] ?? '')))]; title = SPECS[k].title;
  }
  if (rows.length < 2) return toast('Nothing to export yet.');
  toast('Exporting to Google Sheets…');
  try { const f = await api('POST', '/api/google/sheet', { title: `${title} · ${new Date().toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: 'numeric' })}`, rows }); window.open(f.webViewLink, '_blank', 'noopener'); }
  catch (e) { toast(e.message); }
}

// ---------- forms ----------
const clientNames = () => [...new Set(D.clients.map(c => String(c.name || '')).filter(Boolean))];
function defaults(k) {
  const t = today(), yr = t.slice(0, 4);
  return {
    biz: { name: 'Aftermorphe', state: '19 West Bengal', city: 'Kolkata', signatory: 'Sagnik Mukherjee' },
    clients: { status: 'Active', cur: scur, start: t }, camps: { status: 'Planned', platform: 'Meta', cur: scur, start: t },
    inv: { number: 'INV-' + yr + '-' + String(D.inv.filter(x => String(x.number || '').startsWith('INV-' + yr)).length + 1).padStart(3, '0'), issued: t, due: addD(t, 15), status: 'Draft', cur: scur },
    posts: { brand: 'Aftermorphe', platform: 'Instagram', format: 'Carousel', status: 'Idea' }, tasks: { due: t, priority: 'Normal' },
    expenses: { date: t, currency: 'INR', category: 'Software', repeat: 'Once' },
  }[k] || {};
}
function openForm(k, id, pre) {
  const x = id ? D[k].find(y => y._id === id) : null; if (id && !x) return;
  smod = { k, id: id || null, v: {}, del: false };
  SPECS[k].fields.filter(f => !f.legacy).forEach(f => smod.v[f.key] = x ? (x[f.key] ?? '') : '');
  if (!x) Object.assign(smod.v, defaults(k), pre || {});
  renderForm(); $('#smodal').hidden = false;
  setTimeout(() => { const f = $('#sform input:not([type=checkbox]),#sform select,#sform textarea'); f && f.focus(); }, 30);
}
const LONG = new Set(['notes', 'items', 'quote', 'summary', 'desc', 'instructions']);
function field(f) {
  const v = smod.v[f.key] ?? '', id = 'pf-' + f.key, req = f.kind === 'title' ? ' *' : '';
  if (f.kind === 'checkbox') return `<label class="full chk" for="${id}"><input id="${id}" type="checkbox" data-pf="${f.key}"${v ? ' checked' : ''}> ${esc(f.label)}</label>`;
  if (f.key === 'client' && smod.k !== 'work') { let o = ['', ...clientNames()]; if (v && !o.includes(v)) o.push(v); return `<label for="${id}">${esc(f.label)}<select id="${id}" data-pf="${f.key}">${o.map(op => `<option value="${esc(op)}"${op === v ? ' selected' : ''}>${esc(op || '— none —')}</option>`).join('')}</select></label>`; }
  if (f.kind === 'select') { const o = ['', ...f.options]; return `<label for="${id}">${esc(f.label)}<select id="${id}" data-pf="${f.key}">${o.map(op => `<option value="${esc(op)}"${op === v ? ' selected' : ''}>${esc(op || '—')}</option>`).join('')}</select></label>`; }
  if (f.kind === 'text' && LONG.has(f.key)) return `<label class="full" for="${id}">${esc(f.label)}<textarea id="${id}" data-pf="${f.key}">${esc(v)}</textarea></label>`;
  const type = { number: 'number', date: 'date', email: 'email', url: 'url' }[f.kind] || 'text';
  return `<label for="${id}">${esc(f.label)}${req}<input id="${id}" data-pf="${f.key}" type="${type}"${type === 'number' ? ' min="0" step="any" inputmode="decimal"' : ''}${f.kind === 'url' ? ' placeholder="https://…"' : ''} value="${esc(v)}"></label>`;
}
function renderForm() {
  const s = SPECS[smod.k];
  $('#sform').innerHTML = `<h3>${smod.id ? 'Edit' : 'New'} ${ONE[smod.k]}</h3>${s.fields.filter(f => !f.legacy && !(smod.k === 'prices' && ['id', 'kind'].includes(f.key))).map(field).join('')}<p class="smsg" id="smsg"></p><div class="row"><button type="button" class="sbtn" data-pa="save">${smod.id ? 'Save changes' : 'Add ' + ONE[smod.k]}</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button>${smod.id && G.connected && ['clients', 'inv'].includes(smod.k) ? `<button type="button" class="sbtn ghost" data-pa="form-email">Email</button>` : ''}${smod.id && G.connected && smod.k === 'clients' ? `<button type="button" class="sbtn ghost" data-pa="form-meet">Schedule a call</button>` : ''}${smod.id && smod.k !== 'prices' ? `<button type="button" class="sbtn warn sp" data-pa="mdel">${smod.del ? 'Confirm delete' : 'Delete'}</button>` : ''}</div>`;
}
function readForm() {
  const v = Object.assign({}, smod.v);
  document.querySelectorAll('#sform [data-pf]').forEach(el => {
    const f = SPECS[smod.k].fields.find(x => x.key === el.dataset.pf); if (!f) return;
    if (f.kind === 'checkbox') v[f.key] = el.checked;
    else if (f.kind === 'number') v[f.key] = el.value === '' ? '' : +el.value;
    else v[f.key] = el.value;
  });
  return v;
}
const strip = x => { const o = {}; for (const k in x) if (k[0] !== '_') o[k] = x[k]; return o; };
function upsert(k, rec) { const i = D[k].findIndex(x => x._id === rec._id); if (i >= 0) D[k][i] = rec; else D[k].unshift(rec); }

async function save() {
  if (busy) return; busy = true; const m = $('#smsg'); if (m) m.textContent = 'Saving to Notion…';
  try {
    const body = readForm(), k = smod.k;
    const rec = smod.id ? await api('PUT', `/api/c/${k}/${encodeURIComponent(smod.id)}`, body) : await api('POST', `/api/c/${k}`, body);
    upsert(k, rec); A().closeModal(); smod = null; render();
  } catch (e) { if (m) m.textContent = e.message; }
  busy = false;
}
async function del() {
  if (!smod.del) { smod.del = true; return renderForm(); }
  if (busy) return; busy = true;
  try { await api('DELETE', `/api/c/${smod.k}/${encodeURIComponent(smod.id)}`); D[smod.k] = D[smod.k].filter(x => x._id !== smod.id); A().closeModal(); smod = null; render(); toast('Deleted. You can restore it from Notion’s trash.'); }
  catch (e) { const m = $('#smsg'); if (m) m.textContent = e.message; }
  busy = false;
}
// patch saves one change to a record, keeping its other fields.
async function patch(k, id, change, quiet) {
  const x = D[k].find(y => y._id === id); if (!x) return;
  const prev = Object.assign({}, x); Object.assign(x, change); if (!quiet) render();
  try { upsert(k, await api('PUT', `/api/c/${k}/${encodeURIComponent(id)}`, strip(x))); if (!quiet) render(); }
  catch (e) { upsert(k, prev); render(); toast('Couldn’t save: ' + e.message); }
}

// ---------- events ----------
const priceTimers = {};
document.addEventListener('click', e => { if (PR_UI.menu && !e.target.closest('.pmenu')) { PR_UI.menu = ''; PR_UI.del = ''; render(); } }, true);
document.addEventListener('click', e => {
  const b = e.target.closest('[data-pa]'); if (!b) return; const a = b.dataset.pa;
  if (a === 'go') return go(b.dataset.p, b.dataset.arg);
  if (a === 'new' && b.dataset.k === 'inv' && window.AMI) return window.AMI.create(b.dataset.kind || 'Invoice');
  if (a === 'edit' && b.dataset.k === 'inv' && window.AMI) return go('inv-edit', b.dataset.id);
  if (a === 'new') return openForm(b.dataset.k, null, b.dataset.pre ? JSON.parse(b.dataset.pre) : null);
  if (a === 'edit') return openForm(b.dataset.k, b.dataset.id);
  if (a === 'save') return save();
  if (a === 'mdel') return del();
  if (a === 'mclose') { smod = null; return A().closeModal(); }
  if (a === 'new-lead') { go('leads'); return A().openLead(null); }
  if (a === 'open-lead') { go('leads'); return A().openLead(b.dataset.id); }
  if (a === 'won-client') { const l = leads().find(x => x.id === b.dataset.id); if (l) openForm('clients', null, { name: l.company || l.name, contact: l.company ? l.name : '', email: l.email || '', phone: l.phone || '', services: l.service || '', retainer: l.budget || '', cur: l.cur || scur, notes: 'From lead: ' + (l.name || '') }); return; }
  if (a === 'paid') return patch('inv', b.dataset.id, { status: 'Paid', paidOn: today() });
  if (a === 'view') { sview = b.dataset.v; return render(); }
  if (a === 'wk') { sweek = +b.dataset.d === 0 ? 0 : sweek + +b.dataset.d; return render(); }
  if (a === 'mon') { smon = +b.dataset.d === 0 ? 0 : smon + +b.dataset.d; return render(); }
  if (a === 'g-connect') { location.href = '/api/google/start'; return; }
  if (a === 'g-disc') { if (!G.disc) { G.disc = true; return render(); } G.disc = false; return api('POST', '/api/google/disconnect').then(() => { Object.assign(G, { connected: false, email: '', files: null, events: null }); toast('Google disconnected.'); render(); }).catch(err => toast(err.message)); }
  if (a === 'export') return exportSheet(b.dataset.k);
  if (a === 'price-add') { PR_UI.add = b.dataset.kind; PR_UI.menu = ''; PR_UI.n = { category: b.dataset.kind && b.dataset.kind !== 'Package' ? b.dataset.kind : 'Content', unit: 'once' }; render(); const f = $('#prName'); if (f) f.focus(); return; }
  if (a === 'price-menu') { PR_UI.menu = PR_UI.menu === b.dataset.id ? '' : b.dataset.id; PR_UI.del = ''; return render(); }
  if (a === 'price-cat') { PR_UI.cat = b.dataset.v; return render(); }
  if (a === 'price-unit') return patch('prices', b.dataset.id, { unit: b.dataset.v });
  if (a === 'price-nunit') { PR_UI.n.unit = b.dataset.v; document.querySelectorAll('[data-pa="price-nunit"]').forEach(x => x.setAttribute('aria-pressed', String(x === b))); return; }
  if (a === 'price-save') {
    const n = PR_UI.n, name = (n.name || '').trim(); if (!name) return toast('Give it a name.');
    const slug = name.toLowerCase().replace(/[^a-z0-9]+/g, '').slice(0, 12) || 'item';
    let id = slug, k = 2; while (D.prices.some(p => p.id === id)) id = slug.slice(0, 10) + k++;
    const kind = b.dataset.kind, rec = { name, id, kind, inr: +n.inr || 0, usd: +n.usd || 0, desc: (n.desc || '').trim(), hidden: false };
    if (kind !== 'Package') Object.assign(rec, { category: n.category || 'Content', unit: n.unit || 'once' });
    return api('POST', '/api/c/prices', rec).then(r => { upsert('prices', r); PR_UI.add = ''; toast(name + ' added. It shows on the site within a minute.'); if (kind !== 'Package') PR_UI.cat = 'All'; render(); }).catch(err => toast(err.message));
  }
  if (a === 'price-del') {
    const id = b.dataset.id; if (PR_UI.del !== id) { PR_UI.del = id; render(); setTimeout(() => { if (PR_UI.del === id) { PR_UI.del = ''; render(); } }, 4000); return; }
    PR_UI.del = ''; PR_UI.menu = ''; return api('DELETE', '/api/c/prices/' + encodeURIComponent(id)).then(() => { D.prices = D.prices.filter(p => p._id !== id); toast('Deleted. It leaves the site within a minute.'); render(); }).catch(err => toast(err.message));
  }
  if (a === 'files-refresh') { FB.data = null; return render(); }
  if (a === 'fb-menu') { FB.menu = FB.menu === b.dataset.id ? '' : b.dataset.id; return render(); }
  if (a === 'fb-ren') { FB.menu = ''; FB.ren = b.dataset.id; render(); const i = $('#fbRen'); if (i) { i.focus(); i.select(); } return; }
  if (a === 'fb-ren-cancel') { FB.ren = ''; return render(); }
  if (a === 'fb-ren-save') return renameFolder(b.dataset.id);
  if (a === 'fb-go') { FB.menu = ''; FB.ren = ''; FB.q = ''; FB.newDir = false; FB.data = null; FB.id = b.dataset.id || ''; const p = loadFiles(FB.id); render(); return p; }
  if (a === 'fb-new') { FB.newDir = !FB.newDir; FB.dirName = ''; render(); const n = $('#fbName'); if (n) n.focus(); return; }
  if (a === 'fb-make') { const name = (($('#fbName') || {}).value || '').trim(); if (!name) return toast('Give the folder a name.'); return api('POST', '/api/google/folders', { parent: FB.data.folder.id, name }).then(() => { FB.newDir = false; toast('Folder created.'); loadFiles(); }).catch(err => toast(err.message)); }
  if (a === 'fb-tidy') { FB.tidy = 'busy'; render(); return api('POST', '/api/google/tidy').then(r => { toast(`Moved ${r.moved.length} file${r.moved.length === 1 ? '' : 's'} into their folders.${r.failed.length ? ' Couldn’t move ' + r.failed.length + '.' : ''}`); }).catch(err => toast(err.message)).finally(() => { FB.tidy = null; loadFiles(); }); }
  if (a === 'file-del') { const id = b.dataset.id; if (G.delId !== id) { G.delId = id; return render(); } G.delId = ''; return api('DELETE', '/api/google/files/' + encodeURIComponent(id)).then(() => { if (FB.data) FB.data.items = FB.data.items.filter(f => f.id !== id); toast('Moved to Drive’s bin (restorable for 30 days).'); render(); }).catch(err => toast(err.message)); }
  if (a === 'email') return openEmail({ to: b.dataset.to, name: b.dataset.name, lead: b.dataset.lead || '', tpl: 'Follow-up' });
  if (a === 'meet') return openMeet({ to: b.dataset.to, name: b.dataset.name, lead: b.dataset.lead });
  if (a === 'email-send') return sendEmail();
  if (a === 'meet-go') return createMeet();
  if (a === 'copy') { navigator.clipboard && navigator.clipboard.writeText(b.dataset.v).then(() => toast('Copied.')); return; }
  if (a === 'form-email' || a === 'form-meet') {
    const x = D[smod.k].find(y => y._id === smod.id) || {}; const k = smod.k;
    const cl = k === 'clients' ? x : D.clients.find(c => String(c.name || '') === String(x.client || '')) || {};
    const to = cl.email || '', name = cl.contact || cl.name || '';
    A().closeModal(); smod = null;
    if (a === 'form-meet') return openMeet({ to, name });
    return openEmail({ to, name, tpl: k === 'inv' ? 'Invoice reminder' : 'Follow-up', ctx: k === 'inv' ? { inv: x.number, amt: mny(x.amount, x.cur), due: fdt(x.due) } : {} });
  }
  if (a === 'cur') { scur = b.dataset.c; try { localStorage.setItem('am-cur', scur); } catch (_) { } return render(); }
});
document.addEventListener('change', e => {
  const t = e.target; if (!t.dataset) return; const a = t.dataset.pa || '';
  if (!a && t.id !== 'emTpl') return;
  if (a === 'tick') return patch('tasks', t.dataset.id, { done: t.checked });
  if (a === 'upload') { const fl = t.files; uploadFiles(fl); return; }
  if (t.id === 'emTpl' && smod && smod.mode === 'email') { const tp = TPL[t.value]; $('#emSub').value = fillTpl(tp[0], smod.ctx); $('#emBody').value = fillTpl(tp[1], smod.ctx); return; }
  if (a === 'vis') return patch(t.dataset.k, t.dataset.id, { visible: t.checked });
  if (a === 'price-show') return patch('prices', t.dataset.id, { hidden: !t.checked }, true);
});
document.addEventListener('input', e => {
  const t = e.target; if (t.dataset.pa !== 'price') return;
  const id = t.dataset.id, f = t.dataset.f, v = t.value === '' ? '' : Math.max(0, Math.round(+t.value));
  clearTimeout(priceTimers[id + f]);
  const card = t.closest('.pcard'); if (card) card.dataset.state = 'saving';
  priceTimers[id + f] = setTimeout(() => patch('prices', id, { [f]: v }, true).then(() => { if (card) { card.dataset.state = 'saved'; setTimeout(() => { if (card.dataset.state === 'saved') delete card.dataset.state; }, 1500); } }), 700); // save after a pause in typing
});
document.addEventListener('submit', async e => {
  if (e.target.id !== 'qadd') return; e.preventDefault();
  const i = $('#qaddIn'), title = i.value.trim(); if (!title) return; i.value = '';
  try { upsert('tasks', await api('POST', '/api/c/tasks', { title, due: today(), priority: 'Normal' })); render(); $('#qaddIn').focus(); }
  catch (err) { toast(err.message); i.value = title; }
});
['dragover', 'drop'].forEach(ev => document.addEventListener(ev, e => {
  if (page !== 'files' || !G.connected) return; const dz = $('#drop'); if (!dz) return;
  e.preventDefault(); dz.classList.toggle('on', ev === 'dragover');
  if (ev === 'drop') uploadFiles(e.dataTransfer.files);
}));
document.addEventListener('dragleave', e => { const dz = $('#drop'); if (dz && e.target === dz) dz.classList.remove('on'); });
document.addEventListener('input', e => { const t = e.target; if (t.dataset && t.dataset.prn) { PR_UI.n[t.dataset.prn] = t.value; return; } if (t.dataset && t.dataset.prq !== undefined) { PR_UI.q = t.value; const pos = t.selectionStart; render(); const n = document.querySelector('[data-prq]'); if (n) { n.focus(); n.setSelectionRange(pos, pos); } return; } if (!t.dataset || t.dataset.fbq === undefined) return; FB.q = t.value; const q = t.value.trim().toLowerCase(); document.querySelectorAll('.fbrow').forEach(r => { r.hidden = !!q && !r.dataset.q.includes(q); }); });
window.addEventListener('hashchange', () => { const p = location.hash.slice(1); if (PAGES.includes(p) && p !== page) go(p); });

// An Instagram post's picture. Instagram's links expire, so a picture that
// fails (or a post with no link) asks Studio for a fresh one, once.
function igImg(p) {
  const fresh = p.id && /^[0-9]+$/.test(p.id) ? `/api/ig/thumb/${p.id}` : '';
  const src = p.thumb || fresh;
  if (!src) return '<span class="igph"></span>';
  const gone = `this.replaceWith(Object.assign(document.createElement('span'),{className:'igph'}))`;
  const retry = fresh && p.thumb ? ` onerror="this.onerror=function(){${gone}};this.src='${fresh}'"` : ` onerror="${gone}"`;
  return `<img src="${esc(src)}" alt="" loading="lazy" referrerpolicy="no-referrer"${retry}>`;
}
window.AMP = {
  bigUpload,
  icon, ready: () => loaded || !!loadErr || page === 'leads',
  page: () => page, arg: () => parg, render, refresh: () => { if (page !== 'leads') safeRender(); }, google: () => G.connected, loadGoogle,
  // helpers for create.js (Ask Claude, Skills, Decks)
  esc, hd, api, toast, go, safeRender, load, openEmail, openMeet, upsert, newBtn, clientNames, pill, fdt, fsize, COLS, D: () => D, G,
  mny, today, addD, openForm, invStatus, invBal, tile, ICOL, igImg,
};
{ // result of the Google sign-in redirect
  const q = new URLSearchParams(location.search).get('google');
  if (q) { setTimeout(() => toast(q === 'ok' ? 'Google connected.' : q), 400); try { history.replaceState(null, '', '/studio/#conn'); } catch (_) { } page = 'conn'; }
}
renderNav();
load();
loadGoogle();
setInterval(() => { if (!document.hidden) load(true); }, 30000);
document.addEventListener('visibilitychange', () => { if (!document.hidden) load(true); });
}

// Side rail: icons only (like ElevenLabs) with labels on hover; the panel
// button shows the full labels, remembered per browser.
(() => {
  const root = document.documentElement, t = document.getElementById('stoggle');
  if (!t) return;
  const sync = () => { const w = root.classList.contains('rail-wide'); t.setAttribute('aria-expanded', String(w)); t.setAttribute('aria-label', w ? 'Hide menu labels' : 'Show menu labels'); t.dataset.tip = w ? 'Collapse' : 'Expand'; };
  t.addEventListener('click', () => { root.classList.toggle('rail-wide'); try { localStorage.setItem('am-rail', root.classList.contains('rail-wide') ? 'wide' : 'rail'); } catch (_) { } sync(); });
  sync();
  // Labels on hover while the rail is collapsed. Placed from the icon's
  // position on screen, so they stay beside it when the rail is scrolled.
  const rail = document.querySelector('.sside');
  const tip = document.createElement('div'); tip.className = 'railtip'; tip.setAttribute('aria-hidden', 'true'); document.body.appendChild(tip);
  const hideTip = () => tip.classList.remove('on');
  const showTip = el => {
    if (root.classList.contains('rail-wide') || window.innerWidth <= 800) return hideTip();
    const text = el.id === 'sync' ? el.textContent.trim() : el.dataset.tip;
    if (!text) return hideTip();
    const r = el.getBoundingClientRect();
    tip.textContent = text; tip.style.top = Math.round(r.top + r.height / 2) + 'px'; tip.style.left = Math.round(rail.getBoundingClientRect().right + 10) + 'px';
    tip.classList.add('on');
  };
  if (rail) {
    rail.addEventListener('mouseover', e => { const el = e.target.closest('[data-tip]'); if (el && rail.contains(el)) showTip(el); });
    rail.addEventListener('mouseleave', hideTip);
    rail.addEventListener('mouseout', e => { const el = e.target.closest('[data-tip]'); if (el && !el.contains(e.relatedTarget)) hideTip(); });
    rail.addEventListener('focusin', e => { const el = e.target.closest('[data-tip]'); if (el) showTip(el); });
    rail.addEventListener('focusout', hideTip);
    rail.addEventListener('scroll', hideTip, { passive: true });
    rail.addEventListener('click', hideTip);
  }
  // Loading screen: shown until Studio has painted its first page.
  const hide = () => { const l = document.getElementById('sload'); if (l && !l.classList.contains('gone')) { l.classList.add('gone'); setTimeout(() => l.remove(), 400); } };
  const wait = setInterval(() => { if (window.AMP && window.AMP.ready()) { clearInterval(wait); hide(); } }, 120);
  setTimeout(hide, 8000);
})();
