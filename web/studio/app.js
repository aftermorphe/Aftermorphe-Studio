// Aftermorphe Studio — Leads CRM. Talks only to the Go API (/api/*), which
// keeps leads in memory and syncs them with Notion.
'use strict';
{
const $ = s => document.querySelector(s);
const esc = v => String(v ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const COLS = ['pink', 'lav', 'butter', 'sage', 'peach', 'sky'];
const SCOL = { New: 'sky', Contacted: 'lav', Discovery: 'butter', Proposal: 'peach', Negotiation: 'pink', Won: 'sage', Lost: 'bg' };
const STL = { New: 'New', Contacted: 'Contacted', Discovery: 'Discovery call', Proposal: 'Proposal sent', Negotiation: 'Negotiation', Won: 'Won', Lost: 'Lost' };
const TCOL = { Hot: 'pink', Warm: 'butter', Cold: 'sky' };

try { localStorage.setItem('am-staff', '1') } catch (_) {} // the website's visit counter skips Studio staff
let M = null;            // option lists from /api/meta
let LEADS = [];          // from /api/leads
let syncedAt = null;
const lf = { q: '', src: '', svc: '', temp: '', cur: '', due: false, sort: 'score', view: 'kanban', lost: false };
const L = { id: null, v: {}, tab: 'profile', msg: '', ai: null, busy: false, acts: null, del: false };

// ---------- helpers ----------
const ymd = d => d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
const today = () => ymd(new Date());
const pd = s => { const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(s || ''); return m ? new Date(+m[1], m[2] - 1, +m[3]) : null; };
const fdt = s => { const d = pd(s); return d ? d.toLocaleDateString('en-IN', { day: 'numeric', month: 'short' }) : '—'; };
const ts = s => { const t = Date.parse(s || ''); return isNaN(t) || t < 0 ? 0 : t; };
const mny = (v, c) => (c === 'USD' ? '$' : '₹') + Math.round(+v || 0).toLocaleString(c === 'USD' ? 'en-US' : 'en-IN');
const sumc = (a, f, w) => a.reduce((o, x) => { const c = x.cur === 'USD' ? 'USD' : 'INR'; o[c] += (+x[f] || 0) * (w ? w(x) : 1); return o; }, { INR: 0, USD: 0 });
const pair = o => { const p = ['INR', 'USD'].filter(c => o[c]).map(c => mny(o[c], c)); return p.length ? p.join(' + ') : '₹0'; };
const initials = s => String(s || '?').trim().split(/\s+/).slice(0, 2).map(w => w[0] || '').join('').toUpperCase() || '?';
const colorFor = s => COLS[(String(s || '?').charCodeAt(0) || 0) % COLS.length];
const pill = (t, c) => `<span class="pill" style="background:var(--${c || 'bg'})">${esc(t)}</span>`;
const daysIn = l => Math.max(0, Math.floor((Date.now() - (ts(l.stageAt) || ts(l.createdAt) || Date.now())) / 864e5));
const stOf = l => (M && M.stages.includes(l.status)) ? l.status : 'New';
function toast(t) { let b = $('#toast'); if (!b) { b = document.createElement('p'); b.id = 'toast'; b.className = 'toast'; b.setAttribute('role', 'status'); document.body.appendChild(b); } b.textContent = t; clearTimeout(b._t); b._t = setTimeout(() => b.remove(), 4200); }

async function api(method, path, body) {
  const r = await fetch(path, { method, credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-Studio': '1' }, body: body === undefined ? undefined : JSON.stringify(body) });
  if (r.status === 401) { location.href = '/studio/login'; throw new Error('signed out'); }
  let data = {}; try { data = await r.json(); } catch (_) { }
  if (!r.ok) { const e = new Error(data.error || 'Request failed (' + r.status + ')'); e.status = r.status; e.data = data; throw e; }
  return data;
}

// ---------- data ----------
async function loadLeads(quiet) {
  try {
    const d = await api('GET', '/api/leads');
    LEADS = d.leads || []; syncedAt = d.syncedAt;
    $('#sync').textContent = 'Synced with Notion · ' + new Date(syncedAt).toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit' });
    safeRender();
  } catch (e) {
    if (e.status === 503) { $('#sync').textContent = 'Loading from Notion…'; setTimeout(() => loadLeads(true), 3000); if (!quiet) $('#smain').innerHTML = '<p class="sempty">Loading your leads from Notion…</p>'; }
    else if (!quiet) { $('#smain').innerHTML = `<p class="sempty">${esc(e.message)}</p>`; }
  }
}
function upsert(l) { const i = LEADS.findIndex(x => x.id === l.id); if (i >= 0) LEADS[i] = l; else LEADS.unshift(l); }

// ---------- board ----------
function leadList() {
  const q = lf.q.trim().toLowerCase();
  const a = LEADS.filter(l => {
    if (q && ![l.name, l.company, l.email, l.phone, l.city, l.instagram, (l.tags || []).join(' ')].join(' ').toLowerCase().includes(q)) return false;
    if (lf.src && l.source !== lf.src) return false;
    if (lf.svc && l.service !== lf.svc && !(l.interests || []).includes(lf.svc)) return false;
    if (lf.temp && l.heat !== lf.temp) return false;
    if (lf.cur && (l.cur === 'USD' ? 'USD' : 'INR') !== lf.cur) return false;
    if (lf.due && !(l.next && l.next <= today() && !['Won', 'Lost'].includes(stOf(l)))) return false;
    return true;
  });
  const key = { score: l => -l.score.total, value: l => -(+l.budget || 0) * (l.cur === 'USD' ? 83 : 1), next: l => l.next || '9999', new: l => -ts(l.createdAt), stale: l => -daysIn(l) }[lf.sort] || (() => 0);
  return a.sort((x, y) => { const a1 = key(x), b1 = key(y); return a1 < b1 ? -1 : a1 > b1 ? 1 : 0; });
}
const tile = (lab, val, sub, c) => `<div class="stile" style="background:var(--${c})"><small>${lab}</small><b>${val}</b><span>${sub || ''}</span></div>`;
function card(l) {
  const od = l.next && l.next < today(), dt = l.next === today();
  return `<article class="lcard" draggable="true" data-lid="${esc(l.id)}" tabindex="0" aria-label="${esc(l.name)}, ${esc(STL[stOf(l)])}">
 <div class="lch"><span class="lav" style="background:var(--${colorFor(l.name)})">${esc(initials(l.name))}</span><span class="lnm"><b>${esc(l.name)}</b><small>${esc([l.company, l.city].filter(Boolean).join(' · ') || '—')}</small></span><span class="lsc" title="Lead score">${l.score.total}</span></div>
 <div class="lchips">${l.service ? pill(l.service) : ''}${l.source ? pill(l.source) : ''}${pill(l.heat, TCOL[l.heat])}</div>
 ${+l.budget ? `<div class="lval">${mny(l.budget, l.cur)}<small>/mo</small></div>` : ''}
 <div class="lft"><span class="${od ? 'od' : dt ? 'dt' : ''}">${l.next ? (od ? 'Overdue · ' : dt ? 'Today · ' : '') + fdt(l.next) : 'No follow-up set'}</span><span>${daysIn(l)}d in stage</span></div>
 ${(l.tags || []).length ? `<div class="ltags">${l.tags.slice(0, 4).map(g => `<span>#${esc(g)}</span>`).join('')}</div>` : ''}</article>`;
}
function render() {
  if (window.AMP && AMP.page() !== 'leads') { AMP.refresh(); return; } // another Studio page is showing
  if (!M) return;
  const A = leadList(), open = LEADS.filter(l => !['Won', 'Lost'].includes(stOf(l)));
  const won = LEADS.filter(l => stOf(l) === 'Won'), lost = LEADS.filter(l => stOf(l) === 'Lost');
  const wr = won.length + lost.length ? Math.round(won.length / (won.length + lost.length) * 100) + '%' : '—';
  const wt = won.filter(l => ts(l.wonAt)).map(l => (ts(l.wonAt) - ts(l.createdAt)) / 864e5);
  const avg = wt.length ? Math.round(wt.reduce((a, b) => a + b, 0) / wt.length) + ' days' : '—';
  const fc = sumc(open, 'budget', l => M.probability[stOf(l)]);
  const due = open.filter(l => l.next && l.next <= today()).length;
  const newM = LEADS.filter(l => (l.createdAt || '').slice(0, 7) === today().slice(0, 7)).length;
  const sel = (k, opts, lab) => `<select class="sel" data-lf="${k}" aria-label="${lab}"><option value="">${lab}</option>${opts.map(o => `<option${lf[k] === o ? ' selected' : ''}>${esc(o)}</option>`).join('')}</select>`;
  const stages = M.stages.filter(s => s !== 'Lost' || lf.lost);
  const aiBtn = M.ai ? `<button type="button" class="sbtn ghost" data-a="paste">✦ Paste a DM or email</button>` : '';
  $('#smain').innerHTML = `<div class="shd"><div><h1>Leads <span>pipeline</span></h1><p>${open.length} open · ${newM} new this month</p></div><div class="acts2"><button type="button" class="sbtn ghost" data-a="csv">Import CSV</button>${aiBtn}<button type="button" class="sbtn" data-a="new">+ New lead</button></div></div>
 <div class="stiles six">${tile('Pipeline value', pair(sumc(open, 'budget')), open.length + ' open leads, monthly', 'sky')}${tile('Weighted forecast', pair(fc), 'Value × stage probability', 'lav')}${tile('Win rate', wr, won.length + ' won · ' + lost.length + ' lost', 'sage')}${tile('Avg time to win', avg, 'From first contact', 'butter')}${tile('Follow-ups due', due, 'Today or overdue', 'pink')}${tile('Hot leads', open.filter(l => l.heat === 'Hot').length, 'Score 70+', 'peach')}</div>
 <div class="ltool"><input class="sel" style="min-width:220px;flex:1" data-lf="q" value="${esc(lf.q)}" placeholder="Search name, company, phone, #tag" aria-label="Search leads">${sel('src', M.sources, 'All sources')}${sel('svc', M.services, 'All services')}${sel('temp', M.temps, 'Any temperature')}${sel('cur', ['INR', 'USD'], 'Any currency')}
 <select class="sel" data-lf="sort" aria-label="Sort">${[['score', 'Sort: score'], ['value', 'Sort: value'], ['next', 'Sort: follow-up'], ['new', 'Sort: newest'], ['stale', 'Sort: longest in stage']].map(([v, t]) => `<option value="${v}"${lf.sort === v ? ' selected' : ''}>${t}</option>`).join('')}</select>
 <label class="tg"><input type="checkbox" data-lf="due"${lf.due ? ' checked' : ''}> Due only</label><label class="tg"><input type="checkbox" data-lf="lost"${lf.lost ? ' checked' : ''}> Show lost</label>
 <div class="sseg" role="group" aria-label="View"><button type="button" data-a="view" data-v="kanban" aria-pressed="${lf.view === 'kanban'}">Board</button><button type="button" data-a="view" data-v="table" aria-pressed="${lf.view === 'table'}">Table</button></div></div>` +
    (lf.view === 'table' ? `<div class="spanel">${A.length ? `<table class="stbl stack"><thead><tr><th>Lead</th><th>Company</th><th>Stage</th><th class="n">Score</th><th class="n">Value</th><th>Source</th><th>Follow-up</th><th class="n">In stage</th></tr></thead><tbody>${A.filter(l => lf.lost || stOf(l) !== 'Lost').map(l => `<tr><td data-l="Lead"><button type="button" class="lnk" data-a="open" data-id="${esc(l.id)}">${esc(l.name)}</button> ${pill(l.heat, TCOL[l.heat])}</td><td data-l="Company">${esc(l.company || '—')}</td><td data-l="Stage">${pill(STL[stOf(l)], SCOL[stOf(l)])}</td><td class="n" data-l="Score"><b>${l.score.total}</b></td><td class="n" data-l="Value">${+l.budget ? mny(l.budget, l.cur) : '—'}</td><td data-l="Source">${esc(l.source || '—')}</td><td data-l="Follow-up"${l.next && l.next < today() ? ' style="color:#C0392B"' : ''}>${fdt(l.next)}</td><td class="n" data-l="In stage">${daysIn(l)}d</td></tr>`).join('')}</tbody></table>` : '<p class="sempty">No leads match.</p>'}</div>` :
      `<div class="lboard">${stages.map(s => {
        const C = A.filter(l => stOf(l) === s), w = sumc(C, 'budget', () => M.probability[s]);
        return `<section class="lcol" data-stage="${s}" style="--c:var(--${SCOL[s]})"><header><div><b>${STL[s]}</b><span>${C.length}</span></div><small>${pair(sumc(C, 'budget'))}${s !== 'Won' && s !== 'Lost' ? ' · ' + Math.round(M.probability[s] * 100) + '% → ' + pair(w) : ''}</small></header><div class="lstack">${C.map(card).join('') || '<p class="lempty">Drop leads here</p>'}</div>${s === 'New' ? '<button type="button" class="ladd" data-a="new">+ Add lead</button>' : ''}</section>`;
      }).join('')}</div>`) + insights();
}
function insights() {
  if (!LEADS.length) return `<div class="spanel"><h2>Start your pipeline</h2><p class="sempty">Add leads by hand${M.ai ? ', paste a DM or email for Claude to read,' : ''} or import a CSV from Meta lead ads, Google Ads lead forms, Typeform or a sheet. Leads from the website form arrive here automatically.</p></div>`;
  const idx = l => stOf(l) === 'Lost' ? M.stages.indexOf(l.lostFrom || 'New') : M.stages.indexOf(stOf(l));
  const fun = M.stages.slice(0, 6).map((s, i) => [s, LEADS.filter(l => idx(l) >= i).length]); const mx = Math.max(1, fun[0][1]);
  const src = M.sources.map(s => { const a = LEADS.filter(l => l.source === s); if (!a.length) return null; const w = a.filter(l => stOf(l) === 'Won').length, lo = a.filter(l => stOf(l) === 'Lost').length; return [s, a.length, w, w + lo ? Math.round(w / (w + lo) * 100) + '%' : '—', pair(sumc(a.filter(l => !['Won', 'Lost'].includes(stOf(l))), 'budget'))]; }).filter(Boolean).sort((a, b) => b[1] - a[1]);
  const lr = M.lostReasons.map(r => [r, LEADS.filter(l => stOf(l) === 'Lost' && l.lostReason === r).length]).filter(x => x[1]), lm = Math.max(1, ...lr.map(x => x[1]));
  return `<div class="sgrid2" style="margin-top:14px"><div class="spanel"><h2>Funnel</h2><div class="hbars">${fun.map(([s, n], i) => `<div class="hbar"><span>${STL[s]}</span><i style="width:${Math.round(n / mx * 100)}%;background:var(--${SCOL[s]})"></i><span>${n}${i ? ` <small style="color:var(--mute)">${fun[i - 1][1] ? Math.round(n / fun[i - 1][1] * 100) : 0}%</small>` : ''}</span></div>`).join('')}</div><p class="note" style="margin-top:10px">Leads that reached each stage; % is conversion from the stage before.</p></div>
 <div class="spanel"><h2>Why deals are lost</h2>${lr.length ? `<div class="hbars">${lr.map(([r, n]) => `<div class="hbar"><span>${esc(r)}</span><i style="width:${Math.round(n / lm * 100)}%;background:var(--pink)"></i><span>${n}</span></div>`).join('')}</div>` : '<p class="sempty">No lost deals yet.</p>'}</div></div>
 <div class="spanel"><h2>Source performance</h2><table class="stbl stack"><thead><tr><th>Source</th><th class="n">Leads</th><th class="n">Won</th><th class="n">Win rate</th><th class="n">Open pipeline</th></tr></thead><tbody>${src.map(r => `<tr><td data-l="Source">${esc(r[0])}</td><td class="n" data-l="Leads">${r[1]}</td><td class="n" data-l="Won">${r[2]}</td><td class="n" data-l="Win rate">${r[3]}</td><td class="n" data-l="Open">${r[4]}</td></tr>`).join('')}</tbody></table></div>`;
}
let pending = false;
function safeRender() { const a = document.activeElement; if (a && $('#smain').contains(a) && /INPUT|SELECT|TEXTAREA/.test(a.tagName) && a.dataset.lf !== 'q') { pending = true; return; } render(); }
$('#smain').addEventListener('focusout', () => { if (pending) setTimeout(() => { const a = document.activeElement; if (!(a && $('#smain').contains(a) && /INPUT|SELECT|TEXTAREA/.test(a.tagName))) { pending = false; render(); } }, 0); });

// ---------- drawer ----------
function fld(k, lab, type, opts, full) {
  const v = L.v[k] ?? '', id = 'lf-' + k;
  if (type === 'select') return `<label for="${id}"${full ? ' class="full"' : ''}>${lab}<select id="${id}" data-lv="${k}">${['', ...opts].map(o => `<option value="${esc(o)}"${o === v ? ' selected' : ''}>${esc(o || '—')}</option>`).join('')}</select></label>`;
  if (type === 'textarea') return `<label for="${id}" class="full">${lab}<textarea id="${id}" data-lv="${k}">${esc(v)}</textarea></label>`;
  return `<label for="${id}"${full ? ' class="full"' : ''}>${lab}<input id="${id}" data-lv="${k}" type="${type}" value="${esc(Array.isArray(v) ? v.join(', ') : v)}"${type === 'number' ? ' min="0" inputmode="decimal"' : ''}></label>`;
}
const waLink = p => { let d = String(p || '').replace(/\D/g, ''); if (!d) return ''; if (d.length === 10) d = '91' + d; return 'https://wa.me/' + d; };
function openLead(id, pre) {
  const x = id ? LEADS.find(l => l.id === id) : null; if (id && !x) return;
  L.id = id || null; L.v = x ? JSON.parse(JSON.stringify(x)) : Object.assign({ status: 'New', source: 'Instagram DM', cur: 'INR', interests: [], tags: [] }, pre || {});
  L.tab = 'profile'; L.msg = ''; L.ai = null; L.acts = null; L.del = false;
  $('#ldr').hidden = false; renderLead(); setTimeout(() => { const f = $('#ldr input'); f && f.focus(); }, 40);
}
function closeLead() { $('#ldr').hidden = true; L.id = null; }
async function loadActs() { if (!L.id) return; try { L.acts = (await api('GET', `/api/leads/${encodeURIComponent(L.id)}/activities`)).activities || []; } catch (e) { L.acts = []; toast(e.message); } if (L.tab === 'activity') renderLead(); }
function renderLead() {
  const v = L.v, isNew = !L.id, sc = (L.id && LEADS.find(l => l.id === L.id) || {}).score || { total: 0, parts: [] };
  const heat = v.temp || (L.id && (LEADS.find(l => l.id === L.id) || {}).heat) || '—';
  const wa = waLink(v.phone);
  const tabs = [['profile', 'Profile'], ['activity', 'Activity' + (v.actCount ? ' · ' + v.actCount : '')], ['score', 'Score']];
  $('#ldr').innerHTML = `<div class="ldh"><span class="lav big" style="background:var(--${colorFor(v.name)})">${esc(initials(v.name))}</span><div style="flex:1;min-width:0"><h2>${esc(v.name || 'New lead')}</h2><p>${esc([v.role, v.company, v.city].filter(Boolean).join(' · ') || 'Add details below')}</p></div>${isNew ? '' : `<div class="ring" style="--p:${sc.total}" title="Lead score"><b>${sc.total}</b></div>`}<button type="button" class="sbtn ghost" data-a="close" aria-label="Close">✕</button></div>
 ${isNew ? '' : `<div class="ldmeta"><label class="stg">Stage<select data-stage>${M.stages.map(s => `<option value="${s}"${stOf(v) === s ? ' selected' : ''}>${STL[s]}</option>`).join('')}</select></label>${pill(heat, TCOL[heat])}<span class="note">${daysIn(v)} days in stage · added ${fdt(v.createdAt)}</span>${v.url ? `<a class="note" href="${esc(v.url)}" target="_blank" rel="noopener">Open in Notion ↗</a>` : ''}</div>
 <div class="lacts">${v.email ? (window.AMP && AMP.google() ? `<button type="button" class="sbtn ghost" data-pa="email" data-to="${esc(v.email)}" data-name="${esc(v.name || '')}" data-lead="${esc(L.id || '')}">Email</button>` : `<a class="sbtn ghost" href="mailto:${esc(v.email)}">Email</a>`) : ''}${L.id && window.AMP && AMP.google() ? `<button type="button" class="sbtn ghost" data-pa="meet" data-to="${esc(v.email || '')}" data-name="${esc(v.name || '')}" data-lead="${esc(L.id)}">Schedule a call</button>` : ''}${wa ? `<a class="sbtn ghost" href="${esc(wa)}" target="_blank" rel="noopener">WhatsApp</a>` : ''}${v.phone ? `<a class="sbtn ghost" href="tel:${esc(v.phone)}">Call ${esc(v.phone)}</a>` : ''}${M.ai ? `<button type="button" class="sbtn ghost" data-a="qualify"${L.busy ? ' disabled' : ''}>✦ Qualify with Claude</button>` : ''}${stOf(v) !== 'Won' ? '<button type="button" class="sbtn" data-a="won">Mark won</button>' : ''}${stOf(v) !== 'Lost' ? '<button type="button" class="sbtn warn" data-a="lost">Mark lost</button>' : ''}</div>`}
 ${L.ai ? `<div class="aibox"><b>Claude’s read</b>${L.ai.error ? `<p>${esc(L.ai.error)}</p>` : `<p>${esc(L.ai.summary || '')}</p>${L.ai.fit ? `<p><b>Fit:</b> ${esc(L.ai.fit)}</p>` : ''}${L.ai.next_action ? `<p><b>Next best action:</b> ${esc(L.ai.next_action)}</p>` : ''}${(L.ai.questions || []).length ? `<p><b>Ask on the call:</b></p><ul>${L.ai.questions.slice(0, 6).map(q => `<li>${esc(q)}</li>`).join('')}</ul>` : ''}${(L.ai.services || []).length ? `<p><b>Pitch:</b> ${L.ai.services.slice(0, 5).map(esc).join(', ')}</p>` : ''}`}</div>` : ''}
 <div class="ltabs" role="tablist">${tabs.map(([k, t]) => `<button type="button" role="tab" data-a="tab" data-t="${k}" aria-selected="${L.tab === k}"${isNew && k !== 'profile' ? ' disabled' : ''}>${t}</button>`).join('')}</div>
 <div class="ldb">${L.tab === 'profile' ? `<div class="lform">
  <fieldset><legend>Contact</legend>${fld('name', 'Name *', 'text')}${fld('role', 'Role / title', 'text')}${fld('email', 'Email', 'email')}${fld('phone', 'Phone / WhatsApp', 'tel')}${fld('instagram', 'Instagram', 'text')}${fld('linkedin', 'LinkedIn URL', 'url')}</fieldset>
  <fieldset><legend>Business</legend>${fld('company', 'Company / brand', 'text')}${fld('website', 'Website', 'url')}${fld('industry', 'Industry', 'select', M.industries)}${fld('size', 'Team size', 'select', M.sizes)}${fld('city', 'City', 'text')}${fld('country', 'Country', 'text')}</fieldset>
  <fieldset><legend>Deal</legend>${fld('service', 'Main service', 'select', M.services)}${fld('budget', 'Monthly budget', 'number')}${fld('cur', 'Currency', 'select', ['INR', 'USD'])}${fld('spend', 'Current monthly ad spend', 'number')}${fld('timeline', 'Timeline', 'select', M.timelines)}${fld('decision', 'Decision power', 'select', M.decisions)}
   <div class="full ints"><span>Interested in</span>${M.interests.map(i => `<label class="tg"><input type="checkbox" data-int="${esc(i)}"${(v.interests || []).includes(i) ? ' checked' : ''}> ${esc(i)}</label>`).join('')}</div></fieldset>
  <fieldset><legend>Source</legend>${fld('source', 'Source', 'select', M.sources)}${fld('campaign', 'Campaign / ad / UTM', 'text')}${fld('referrer', 'Referred by', 'text')}${fld('temp', 'Temperature (override)', 'select', M.temps)}<label class="tg full"><input type="checkbox" data-lv="consent"${v.consent ? ' checked' : ''}> OK to contact by WhatsApp and email</label></fieldset>
  <fieldset><legend>Qualification</legend>${fld('goals', 'Goals — what they want', 'textarea')}${fld('pains', 'Problems today', 'textarea')}${fld('competitors', 'Competitors / current agency', 'text', null, 1)}</fieldset>
  <fieldset><legend>Follow-up</legend>${fld('next', 'Next follow-up', 'date')}${fld('nextAction', 'Next step', 'text')}${fld('tags', 'Tags (comma separated)', 'text', null, 1)}${fld('notes', 'Notes', 'textarea')}</fieldset>
 </div>` : L.tab === 'activity' ? `<form class="lnote" id="lnote"><select id="lnType" class="sel">${M.actTypes.map(x => `<option>${x}</option>`).join('')}</select><textarea id="lnText" placeholder="What happened? e.g. Called — wants Meta ads for Diwali, sending proposal Friday"></textarea><button class="sbtn" type="submit">Log</button></form>
  ${L.acts === null ? '<p class="sempty">Loading timeline…</p>' : `<ol class="tline">${L.acts.map(a => `<li class="t-${esc(a.type)}"><span class="tdot"></span><div><b>${esc(a.type === 'Stage' ? 'Stage changed' : a.type === 'Created' ? 'Lead created' : a.type)}</b><small>${esc(new Date(a.at).toLocaleString('en-IN', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }))}</small><p>${esc(a.text)}</p></div></li>`).join('') || '<p class="sempty">No activity yet. Log calls, DMs and meetings — they raise the score.</p>'}</ol>`}` :
      `<div class="hbars">${sc.parts.map(p => `<div class="hbar"><span>${esc(p.name)}</span><i style="width:${Math.round(p.got / p.max * 100)}%;background:var(--lav)"></i><span>${p.got}/${p.max}</span></div>`).join('')}</div><p class="note" style="margin-top:12px">Score = budget fit + timeline + source quality + decision power + contact details + logged activity + profile completeness. 70+ is Hot, 45+ Warm. It's saved to Notion too.</p>`}
 </div>
 ${L.tab === 'profile' ? `<div class="lsave"><p class="smsg" id="lmsg">${esc(L.msg)}</p><div class="row3"><button type="button" class="sbtn" data-a="save">${isNew ? 'Add lead' : 'Save changes'}</button>${M.ai ? '<button type="button" class="sbtn ghost" data-a="fill">✦ Fill from pasted text</button>' : ''}${isNew ? '' : `<button type="button" class="sbtn warn" style="margin-left:auto" data-a="del">${L.del ? 'Confirm delete' : 'Delete'}</button>`}</div></div>` : ''}`;
}
function payload() {
  const v = Object.assign({}, L.v);
  v.tags = (Array.isArray(v.tags) ? v.tags : String(v.tags || '').split(',')).map(s => s.trim()).filter(Boolean);
  for (const k of ['budget', 'spend']) v[k] = v[k] === '' || v[k] == null ? null : +v[k];
  delete v.score; delete v.heat;
  return v;
}
async function save(force) {
  if (!String(L.v.name || '').trim()) { L.msg = 'Add a name first.'; return renderLead(); }
  L.msg = 'Saving to Notion…'; renderLead();
  try {
    const saved = L.id ? await api('PUT', '/api/leads/' + encodeURIComponent(L.id), payload()) : await api('POST', '/api/leads' + (force ? '?force=1' : ''), payload());
    upsert(saved); L.id = saved.id; L.v = JSON.parse(JSON.stringify(saved)); L.msg = 'Saved.';
    render();
  } catch (e) {
    if (e.status === 409 && e.data.duplicate) { L.msg = ''; renderLead(); $('#lmsg').innerHTML = `Looks like <b>${esc(e.data.duplicate.name)}</b> is already in your pipeline. <button type="button" class="sbtn ghost" data-a="open" data-id="${esc(e.data.duplicate.id)}">Open existing</button> <button type="button" class="sbtn ghost" data-a="save-force">Add anyway</button>`; return; }
    L.msg = e.message;
  }
  renderLead();
}
async function moveTo(id, stage, lostReason) {
  const l = LEADS.find(x => x.id === id); if (!l) return; const prev = l.status;
  l.status = stage; render();
  try { const saved = await api('PATCH', `/api/leads/${encodeURIComponent(id)}/stage`, { stage, lostReason: lostReason || '' }); upsert(saved); if (L.id === id) { L.v = JSON.parse(JSON.stringify(saved)); L.acts = null; renderLead(); if (L.tab === 'activity') loadActs(); } render(); }
  catch (e) { l.status = prev; render(); toast('Couldn’t move the lead: ' + e.message); }
}
function modal(html) { $('#sform').innerHTML = html; $('#smodal').hidden = false; }
function closeModal() { $('#smodal').hidden = true; const f = $('#sform'); if (f) f.classList.remove('wide'); }
function lostModal(id) { modal(`<h3>Mark as lost</h3><label class="full">Why was it lost?<select id="lostR">${M.lostReasons.map(r => `<option>${esc(r)}</option>`).join('')}</select></label><label class="full">Note (optional)<textarea id="lostN" placeholder="e.g. Budget was ₹10k, revisit after Diwali"></textarea></label><div class="row"><button type="button" class="sbtn warn" data-a="lost-go" data-id="${esc(id)}">Mark lost</button><button type="button" class="sbtn ghost" data-a="mclose">Cancel</button></div>`); }
async function qualify() {
  L.busy = true; renderLead();
  try { L.ai = await api('POST', '/api/ai/qualify', { id: L.id }); } catch (e) { L.ai = { error: e.message }; }
  L.busy = false; renderLead();
}
function fillModal() { modal(`<h3>Fill from pasted text</h3><p class="full note" style="margin:0">Paste an Instagram DM, WhatsApp chat, email or call notes. Claude fills the empty fields — check them before saving.</p><label class="full">Text<textarea id="fillT" style="min-height:200px"></textarea></label><p class="smsg" id="smsg"></p><div class="row"><button type="button" class="sbtn" data-a="fill-go">✦ Extract details</button><button type="button" class="sbtn ghost" data-a="mclose">Cancel</button></div>`); setTimeout(() => $('#fillT').focus(), 30); }
async function fillGo() {
  const t = $('#fillT').value.trim(); if (!t) return; $('#smsg').textContent = 'Reading…';
  try {
    const r = await api('POST', '/api/ai/extract', { text: t }); const filled = [];
    for (const k in r) {
      const val = r[k]; if (val == null || val === '' || (Array.isArray(val) && !val.length) || ['id', 'score', 'heat', 'status', 'actCount', 'stageAt', 'wonAt', 'createdAt', 'editedAt', 'consent'].includes(k)) continue;
      if (k === 'interests') { L.v.interests = [...new Set([...(L.v.interests || []), ...val])]; filled.push(k); continue; }
      if (k === 'notes') { L.v.notes = L.v.notes ? L.v.notes + '\n' + val : val; filled.push(k); continue; }
      if (L.v[k] === '' || L.v[k] == null) { L.v[k] = val; filled.push(k); }
    }
    closeModal(); L.msg = filled.length ? 'Claude filled: ' + filled.join(', ') + '. Check, then save.' : 'Nothing new found in that text.'; renderLead();
  } catch (e) { $('#smsg').textContent = e.message; }
}

// ---------- CSV import ----------
const MAP = { name: ['name', 'full name', 'fullname', 'contact name', 'contact'], first: ['first name', 'firstname', 'given name'], last: ['last name', 'lastname', 'surname'], email: ['email', 'e mail', 'email address', 'work email'], phone: ['phone', 'phone number', 'mobile', 'mobile number', 'whatsapp', 'contact number', 'phone no'], company: ['company', 'company name', 'business', 'business name', 'brand', 'organisation', 'organization'], city: ['city', 'location', 'town'], country: ['country'], website: ['website', 'url', 'site', 'website url'], instagram: ['instagram', 'ig', 'instagram handle'], budget: ['budget', 'monthly budget', 'ad budget'], notes: ['notes', 'message', 'comments', 'what are you looking for', 'requirements', 'service', 'services', 'interested in'], campaign: ['campaign', 'campaign name', 'ad name', 'form name', 'utm campaign', 'adset name'], role: ['job title', 'title', 'role', 'designation'] };
const normH = h => String(h || '').toLowerCase().replace(/[_\-:?]+/g, ' ').replace(/\s+/g, ' ').trim();
function parseCSV(t) { const rows = []; let r = [], f = '', q = false; const tab = !t.split('\n')[0].includes(',') && t.includes('\t'); for (let i = 0; i < t.length; i++) { const c = t[i]; if (q) { if (c === '"') { if (t[i + 1] === '"') { f += '"'; i++; } else q = false; } else f += c; } else if (c === '"') q = true; else if (c === (tab ? '\t' : ',')) { r.push(f); f = ''; } else if (c === '\n' || c === '\r') { if (c === '\r' && t[i + 1] === '\n') i++; r.push(f); rows.push(r); r = []; f = ''; } else f += c; } if (f || r.length) { r.push(f); rows.push(r); } return rows.filter(x => x.some(y => String(y).trim())); }
const imp = { rows: null, map: [], src: 'Meta lead ad' };
function csvRender() {
  const fields = ['', 'name', 'first', 'last', 'email', 'phone', 'company', 'role', 'city', 'country', 'website', 'instagram', 'budget', 'campaign', 'notes'];
  modal(`<h3>Import leads from CSV</h3>${!imp.rows ? `<p class="full note" style="margin:0">Works with exports from Meta lead ads, Google Ads lead forms, Typeform, Google Forms, Sheets or Excel (saved as CSV). Columns are matched automatically.</p><label class="full">CSV file<input type="file" id="csvF" accept=".csv,text/csv,.tsv,text/plain"></label><label class="full">…or paste CSV<textarea id="csvT" placeholder="name,email,phone,company"></textarea></label><div class="row"><button type="button" class="sbtn" data-a="csv-read">Read</button><button type="button" class="sbtn ghost" data-a="mclose">Cancel</button></div>` :
    `<label>Source for these leads<select id="csvS">${M.sources.map(s => `<option${imp.src === s ? ' selected' : ''}>${esc(s)}</option>`).join('')}</select></label><p class="note" style="align-self:end;margin:0">${imp.rows.length - 1} rows found</p>
 <div class="full scroll"><table class="stbl" style="font-size:13px"><thead><tr>${imp.rows[0].map((h, i) => `<th><select data-map="${i}" class="sel" style="min-height:36px;font-size:12px">${fields.map(f => `<option value="${f}"${imp.map[i] === f ? ' selected' : ''}>${f || '— skip —'}</option>`).join('')}</select><div style="margin-top:4px">${esc(h)}</div></th>`).join('')}</tr></thead><tbody>${imp.rows.slice(1, 6).map(r => `<tr>${imp.rows[0].map((_, i) => `<td>${esc(String(r[i] ?? '').slice(0, 40))}</td>`).join('')}</tr>`).join('')}</tbody></table></div>
 <p class="smsg" id="smsg">Leads with an email or phone already in your pipeline are skipped. Notion takes about a third of a second per lead.</p><div class="row"><button type="button" class="sbtn" data-a="csv-go">Import ${imp.rows.length - 1} leads</button><button type="button" class="sbtn ghost" data-a="csv-back">Back</button><button type="button" class="sbtn ghost sp" data-a="mclose">Close</button></div>`}`);
}
async function csvRead() {
  let t = $('#csvT') ? $('#csvT').value : ''; const f = $('#csvF') && $('#csvF').files[0]; if (f) t = await f.text();
  const rows = parseCSV(t.replace(/^﻿/, '')); if (rows.length < 2) { toast('Need a header row and at least one lead.'); return; }
  imp.rows = rows.slice(0, 1001);
  imp.map = rows[0].map(h => { const n = normH(h); for (const k in MAP) if (MAP[k].includes(n)) return k; for (const k in MAP) if (MAP[k].some(s => n.includes(s))) return k; return ''; });
  csvRender();
}
async function csvGo() {
  imp.src = $('#csvS').value; const m = $('#smsg');
  const leads = imp.rows.slice(1).map(r => {
    const o = {}; imp.map.forEach((k, i) => { if (k && r[i] != null && String(r[i]).trim()) o[k] = o[k] ? o[k] + '; ' + String(r[i]).trim() : String(r[i]).trim(); });
    if (o.first || o.last) o.name = o.name || [o.first, o.last].filter(Boolean).join(' '); delete o.first; delete o.last;
    if (o.budget) { const n = parseFloat(String(o.budget).replace(/[^\d.]/g, '')); o.budget = isNaN(n) ? null : n; }
    const digits = String(o.phone || '').replace(/\D/g, ''); o.cur = (!o.phone || digits.startsWith('91') || digits.length === 10) ? 'INR' : 'USD';
    return o;
  });
  let added = 0, skipped = 0, failed = 0;
  for (let i = 0; i < leads.length; i += 50) {
    if (m) m.textContent = `Importing… ${Math.min(i, leads.length)} of ${leads.length}`;
    try { const r = await api('POST', '/api/leads/import', { source: imp.src, rows: leads.slice(i, i + 50) }); added += r.added; skipped += r.skipped; failed += r.failed; }
    catch (e) { if (m) m.textContent = 'Stopped: ' + e.message; break; }
  }
  if (m) m.textContent = `Imported ${added} lead${added === 1 ? '' : 's'}${skipped ? `, skipped ${skipped} (duplicates or empty rows)` : ''}${failed ? `, ${failed} failed` : ''}.`;
  loadLeads(true);
}

// ---------- events ----------
document.addEventListener('click', e => {
  const c = e.target.closest('.lcard'); if (c && !e.target.closest('button,a')) return openLead(c.dataset.lid);
  const b = e.target.closest('[data-a]'); if (!b) return; const a = b.dataset.a;
  if (a === 'new') return openLead(null);
  if (a === 'open') { closeModal(); return openLead(b.dataset.id); }
  if (a === 'close') return closeLead();
  if (a === 'view') { lf.view = b.dataset.v; return render(); }
  if (a === 'tab') { L.tab = b.dataset.t; renderLead(); if (L.tab === 'activity' && L.acts === null) loadActs(); return; }
  if (a === 'save') return save(false);
  if (a === 'save-force') return save(true);
  if (a === 'paste') { openLead(null); return fillModal(); }
  if (a === 'fill') return fillModal();
  if (a === 'fill-go') return fillGo();
  if (a === 'qualify') return qualify();
  if (a === 'won') return moveTo(L.id, 'Won');
  if (a === 'lost') return lostModal(L.id);
  if (a === 'lost-go') { const id = b.dataset.id, r = $('#lostR').value, n = $('#lostN').value.trim(); closeModal(); moveTo(id, 'Lost', r); if (n) api('POST', `/api/leads/${encodeURIComponent(id)}/activities`, { type: 'Note', text: n }).catch(() => { }); return; }
  if (a === 'del') { if (!L.del) { L.del = true; return renderLead(); } const id = L.id; closeLead(); api('DELETE', '/api/leads/' + encodeURIComponent(id)).then(() => { LEADS = LEADS.filter(l => l.id !== id); render(); toast('Moved to Notion’s trash (recoverable for 30 days).'); }).catch(err => toast(err.message)); return; }
  if (a === 'csv') { imp.rows = null; return csvRender(); }
  if (a === 'csv-read') return csvRead();
  if (a === 'csv-back') { imp.rows = null; return csvRender(); }
  if (a === 'csv-go') return csvGo();
  if (a === 'mclose') return closeModal();
});
document.addEventListener('input', e => {
  const t = e.target;
  if (t.dataset.lf) { lf[t.dataset.lf] = t.type === 'checkbox' ? t.checked : t.value; if (t.dataset.lf === 'q') { clearTimeout(lf._t); lf._t = setTimeout(() => { render(); const s = document.querySelector('[data-lf=q]'); if (s) { s.focus(); s.setSelectionRange(s.value.length, s.value.length); } }, 200); } else render(); return; }
  if (t.dataset.lv && t.closest('#ldr')) { L.v[t.dataset.lv] = t.type === 'checkbox' ? t.checked : t.value; return; }
  if (t.dataset.int && t.closest('#ldr')) { const s = new Set(L.v.interests || []); t.checked ? s.add(t.dataset.int) : s.delete(t.dataset.int); L.v.interests = [...s]; return; }
  if (t.dataset.map != null) imp.map[+t.dataset.map] = t.value;
});
document.addEventListener('change', e => { const t = e.target; if (t.matches('[data-stage]') && L.id) { const s = t.value; if (s === 'Lost') { t.value = stOf(L.v); return lostModal(L.id); } moveTo(L.id, s); } });
document.addEventListener('submit', async e => {
  if (e.target.id === 'lnote') { e.preventDefault(); const tx = $('#lnText').value.trim(); if (!tx || !L.id) return; try { const a = await api('POST', `/api/leads/${encodeURIComponent(L.id)}/activities`, { type: $('#lnType').value, text: tx }); L.acts = [a, ...(L.acts || [])]; L.v.actCount = (L.v.actCount || 0) + 1; renderLead(); await loadLeads(true); if (L.id && !$('#ldr').hidden) renderLead(); } catch (err) { toast(err.message); } }
  if (e.target.id === 'sform') e.preventDefault();
});
let dragId = null;
document.addEventListener('dragstart', e => { const c = e.target.closest && e.target.closest('.lcard'); if (!c) return; dragId = c.dataset.lid; e.dataTransfer.effectAllowed = 'move'; try { e.dataTransfer.setData('text/plain', dragId); } catch (_) { } c.classList.add('dragging'); });
document.addEventListener('dragend', () => document.querySelectorAll('.dragging,.over').forEach(x => x.classList.remove('dragging', 'over')));
document.addEventListener('dragover', e => { const col = e.target.closest && e.target.closest('.lcol'); if (!col || !dragId) return; e.preventDefault(); document.querySelectorAll('.lcol.over').forEach(x => x !== col && x.classList.remove('over')); col.classList.add('over'); });
document.addEventListener('drop', e => { const col = e.target.closest && e.target.closest('.lcol'); if (!col || !dragId) return; e.preventDefault(); const id = dragId, s = col.dataset.stage; dragId = null; col.classList.remove('over'); const l = LEADS.find(x => x.id === id); if (!l || stOf(l) === s) return; if (s === 'Lost') return lostModal(id); moveTo(id, s); });
document.addEventListener('keydown', e => {
  const c = e.target.closest && e.target.closest('.lcard'); if (c && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); openLead(c.dataset.lid); }
  if (e.key === 'Escape') { if (!$('#smodal').hidden) closeModal(); else if (!$('#ldr').hidden) closeLead(); }
});
$('#smodal').addEventListener('click', e => { if (e.target.id === 'smodal') closeModal(); });
function pwModal() {
  modal(`<h3>Change password</h3><label class="full">Current password<input id="pwc" type="password" autocomplete="current-password"></label><label>New password<input id="pwn" type="password" autocomplete="new-password" minlength="12"></label><label>Type it again<input id="pwn2" type="password" autocomplete="new-password" minlength="12"></label><p class="full note" style="margin:0">At least 12 characters. Saved to Google Cloud Secret Manager. Every other signed-in device is signed out.</p><p class="smsg" id="smsg"></p><div class="row"><button type="button" class="sbtn" data-a="pw-go">Save new password</button><button type="button" class="sbtn ghost" data-a="mclose">Cancel</button></div>`);
  setTimeout(() => $('#pwc').focus(), 30);
}
async function pwGo() {
  const c = $('#pwc').value, n = $('#pwn').value, n2 = $('#pwn2').value, msg = $('#smsg');
  if ([...n].length < 12) { msg.textContent = 'Use at least 12 characters.'; return; }
  if (n !== n2) { msg.textContent = 'The two new passwords don’t match.'; return; }
  msg.textContent = 'Saving…';
  try { await api('POST', '/api/password/change', { current: c, new: n }); closeModal(); toast('Password changed. Other devices are signed out.'); }
  catch (e) { msg.textContent = e.message; }
}
$('#chpw').addEventListener('click', pwModal);
document.addEventListener('click', e => { const b = e.target.closest && e.target.closest('[data-a="pw-go"]'); if (b) pwGo(); });
$('#logout').addEventListener('click', async () => { try { await fetch('/api/logout', { method: 'POST' }); } catch (_) { } location.href = '/studio/login'; });

// Shared with pages.js (the other Studio pages).
window.AM = { toast, render, closeLead, closeModal, openLead, leads: () => LEADS };

// ---------- start ----------
(async () => {
  try { M = await api('GET', '/api/meta'); } catch (e) { $('#smain').innerHTML = `<p class="sempty">${esc(e.message)}</p>`; return; }
  await loadLeads();
  setInterval(() => { if (!document.hidden) loadLeads(true); }, 20000); // the server cache is in memory, so this is cheap
  document.addEventListener('visibilitychange', () => { if (!document.hidden) loadLeads(true); });
})();
}
