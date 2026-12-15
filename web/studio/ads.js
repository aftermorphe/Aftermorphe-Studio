/* Studio: the Ads page. Three tabs:
   - Manage: Aftermorphe's ad accounts — campaigns, ad sets and ads with their
     numbers; pause, resume and change daily budgets (each change needs a
     second tap to confirm).
   - Prospects: look up a brand's public Instagram profile, save it, open its
     live ads in Meta's Ad Library, and move it into the lead pipeline.
   - Inspiration: a board of ads worth learning from.
   Loaded after analytics.js. */
(() => {
const P = window.AMP;
const { esc, hd, api, toast, pill, fdt } = P;
const render = () => P.render();
const AD = {
  tab: 'manage', act: '', period: '7', accts: null, tree: null, err: '', loading: false,
  open: {}, conf: '', confT: 0, busy: '', bud: '', budV: '',
  pq: '', pres: null, perr: '', pbusy: false, pros: null, pdel: '',
  sw: null, swq: '', form: null, sbusy: false, sdel: '',
};
try { AD.tab = localStorage.getItem('am-ads-tab') || 'manage'; AD.act = localStorage.getItem('am-ads-act') || ''; AD.period = localStorage.getItem('am-ads-period') || '7'; } catch (_) { }
const save = (k, v) => { try { localStorage.setItem(k, v); } catch (_) { } };
const n0 = v => Math.round(+v || 0).toLocaleString('en-IN');
const pct = v => (+v || 0).toFixed(2) + '%';
const money = (v, cur) => {
  cur = cur || 'INR';
  try { return new Intl.NumberFormat(cur === 'INR' ? 'en-IN' : 'en-US', { style: 'currency', currency: cur, maximumFractionDigits: (+v || 0) < 100 ? 2 : 0 }).format(+v || 0); }
  catch (_) { return cur + ' ' + n0(v); }
};
const seg = (attr, cur, opts, label) => `<div class="sseg" role="group" aria-label="${esc(label)}">${opts.map(([v, l]) => `<button type="button" data-ad="${attr}" data-v="${esc(v)}" aria-pressed="${String(cur) === String(v)}">${esc(l)}</button>`).join('')}</div>`;
const tile = (lab, val, sub, c) => `<div class="stile" style="background:var(--${c})"><small>${esc(lab)}</small><b>${val}</b><span>${sub || ''}</span></div>`;
const DELIV = { ACTIVE: ['Active', 'sage'], PAUSED: ['Paused', 'bg'], CAMPAIGN_PAUSED: ['Campaign off', 'bg'], ADSET_PAUSED: ['Ad set off', 'bg'], IN_PROCESS: ['Processing', 'sky'], WITH_ISSUES: ['Issues', 'pink'], DISAPPROVED: ['Rejected', 'pink'], PENDING_REVIEW: ['In review', 'butter'], PREAPPROVED: ['Approved', 'sky'], PENDING_BILLING_INFO: ['Billing needed', 'pink'] };
const deliv = s => { const d = DELIV[s] || [String(s || '—').toLowerCase().replace(/_/g, ' '), 'bg']; return pill(d[0], d[1]); };
const PST = { New: 'sky', Researching: 'butter', 'Good fit': 'sage', 'Not a fit': 'bg', 'In pipeline': 'lav' };

// ---------------- Manage ----------------
async function loadAccts() {
  try {
    const r = await api('GET', '/api/analytics/adaccounts');
    AD.accts = r.accounts || [];
    if (!AD.act || !AD.accts.some(a => a.id === AD.act)) AD.act = r.default || (AD.accts[0] && AD.accts[0].id) || '';
  } catch (e) { AD.accts = []; AD.err = e.message; }
  if (AD.tab === 'manage') loadTree();
}
async function loadTree(fresh) {
  if (!AD.act) { AD.tree = null; render(); return; }
  AD.loading = true; AD.err = ''; render();
  try { AD.tree = await api('GET', `/api/ads/manage?act=${encodeURIComponent(AD.act)}&period=${AD.period}${fresh ? '&fresh=1' : ''}`); }
  catch (e) { AD.err = e.message; AD.tree = null; }
  AD.loading = false; if (P.page() === 'ads') render();
}
function costEach(x, cur) { return x.results ? money(x.spend / x.results, cur) : '—'; }
function statusBtn(x) {
  const on = x.status === 'ACTIVE', k = 'st:' + x.id, conf = AD.conf === k, busy = AD.busy === k;
  return `<button type="button" class="sbtn sm2 ${conf ? 'warn' : 'ghost'}" data-ad="status" data-id="${esc(x.id)}" data-to="${on ? 'PAUSED' : 'ACTIVE'}"${AD.busy ? ' disabled' : ''}>${busy ? 'Saving…' : conf ? (on ? 'Confirm pause' : 'Confirm turn on') : on ? 'Pause' : 'Turn on'}</button>`;
}
function budgetCell(x, cur) {
  if (AD.bud === x.id) {
    const k = 'bd:' + x.id, conf = AD.conf === k;
    return `<span class="adbud"><input type="number" min="1" step="1" inputmode="decimal" value="${esc(AD.budV)}" data-ad-bud aria-label="New daily budget"><button type="button" class="sbtn sm2 ${conf ? 'warn' : ''}" data-ad="bud-save" data-id="${esc(x.id)}"${AD.busy ? ' disabled' : ''}>${AD.busy === k ? 'Saving…' : conf ? `Confirm ${money(AD.budV, cur)}/day` : 'Save'}</button><button type="button" class="sbtn sm2 ghost" data-ad="bud-cancel">Cancel</button></span>`;
  }
  if (x.daily) return `${money(x.daily, cur)}<small>/day</small> <button type="button" class="linkbtn" data-ad="bud" data-id="${esc(x.id)}" data-v="${x.daily}">Change</button>`;
  if (x.lifetime) return `${money(x.lifetime, cur)}<small> total</small>`;
  return x.level === 'ad' ? '' : x.level === 'adset' ? '<small>campaign budget</small>' : '<small>set on ad sets</small>';
}
function row(x, cur, depth) {
  const kids = x.level === 'campaign' ? AD.tree.adsets.filter(a => a.campaignId === x.id) : x.level === 'adset' ? AD.tree.ads.filter(a => a.adsetId === x.id) : [];
  const open = !!AD.open[x.id];
  const name = kids.length
    ? `<button type="button" class="adname" data-ad="toggle" data-id="${esc(x.id)}" aria-expanded="${open}"><span class="adcaret">${open ? '▾' : '▸'}</span>${esc(x.name)}<small>${kids.length} ${x.level === 'campaign' ? 'ad set' : 'ad'}${kids.length === 1 ? '' : 's'}</small></button>`
    : `<span class="adname">${x.thumb ? `<img src="${esc(x.thumb)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : ''}${esc(x.name)}</span>`;
  let h = `<tr class="adlv${depth}"><td data-l="${x.level === 'campaign' ? 'Campaign' : x.level === 'adset' ? 'Ad set' : 'Ad'}">${name}</td><td data-l="Delivery">${deliv(x.delivery)}</td><td class="n" data-l="Budget">${budgetCell(x, cur)}</td><td class="n" data-l="Spend">${money(x.spend, cur)}</td><td class="n" data-l="Results">${n0(x.results)}${x.resultType ? `<small> ${esc(x.resultType)}</small>` : ''}</td><td class="n" data-l="Cost each">${costEach(x, cur)}</td><td class="n" data-l="CTR">${x.impressions ? pct(x.ctr) : '—'}</td><td class="n">${statusBtn(x)}</td></tr>`;
  if (open) h += kids.map(k => row(k, cur, depth + 1)).join('');
  return h;
}
function manage() {
  if (AD.accts === null) { loadAccts(); return '<p class="sempty">Loading ad accounts…</p>'; }
  let h = `<div class="adbar">${AD.accts.length ? `<label class="adsel">Ad account<select data-ad-act>${AD.accts.map(a => `<option value="${esc(a.id)}"${a.id === AD.act ? ' selected' : ''}>${esc(a.name || a.id)} · ${esc(a.currency || '')}</option>`).join('')}</select></label>` : ''}${seg('period', AD.period, [['today', 'Today'], ['7', '7 days'], ['14', '14 days'], ['30', '30 days'], ['90', '90 days']], 'Period')}<button type="button" class="sbtn ghost" data-ad="refresh">Refresh</button>${AD.act ? `<a class="sbtn ghost" href="https://adsmanager.facebook.com/adsmanager/manage/campaigns?act=${esc(AD.act.replace('act_', ''))}" target="_blank" rel="noopener">Ads Manager ↗</a>` : ''}</div>`;
  if (!AD.accts.length) return h + `<div class="spanel pjsetup"><div><h2>Connect an ad account</h2><p style="margin:0;max-width:70ch">Studio's Meta token can't see any ad accounts yet. Assign your ad account to Studio's system user in Meta Business Settings (with <b>Manage</b> access to change ads), then press Refresh.</p></div><button type="button" class="sbtn" data-cat-go="keys:meta">Open Meta settings</button></div>`;
  if (AD.err) return h + `<p class="adminnote">${esc(AD.err)}</p>`;
  if (AD.loading && !AD.tree) return h + '<p class="sempty">Loading campaigns…</p>';
  const t = AD.tree; if (!t) return h;
  const cur = t.currency, C = t.campaigns || [];
  const sum = k => C.reduce((a, x) => a + (+x[k] || 0), 0);
  const spend = sum('spend'), imp = sum('impressions'), clk = sum('clicks');
  const live = C.filter(x => x.delivery === 'ACTIVE').length;
  // Results of different kinds can't be added up: count the kind with the
  // most spend behind it, and its cost from those campaigns' spend only.
  const byType = {}; C.filter(x => x.results).forEach(x => { const t = byType[x.resultType] || (byType[x.resultType] = { n: 0, spend: 0 }); t.n += +x.results; t.spend += +x.spend; });
  const main = Object.entries(byType).sort((a, b) => b[1].spend - a[1].spend)[0];
  const others = Object.keys(byType).length > 1;
  h += `<div class="stiles six">${tile('Spend', money(spend, cur), AD.period === 'today' ? 'today' : `last ${AD.period} days`, 'peach')}${tile(main ? esc(main[0]) : 'Results', main ? n0(main[1].n) : '0', others ? 'other types not counted' : '', 'sage')}${tile('Cost each', main && main[1].n ? money(main[1].spend / main[1].n, cur) : '—', main ? 'per ' + esc(main[0].toLowerCase().replace(/s$/, '')) : '', 'butter')}${tile('Impressions', n0(imp), '', 'lav')}${tile('Link clicks', n0(clk), imp ? 'CTR ' + pct(clk / imp * 100) : '', 'sky')}${tile('Campaigns on', `${live}/${C.length}`, 'delivering now', 'pink')}</div>`;
  h += `<div class="spanel"><h2>Campaigns</h2>${C.length ? `<table class="stbl stack adtbl"><thead><tr><th>Name</th><th>Delivery</th><th class="n">Budget</th><th class="n">Spend</th><th class="n">Results</th><th class="n">Cost each</th><th class="n">CTR</th><th></th></tr></thead><tbody>${C.slice().sort((a, b) => (b.delivery === 'ACTIVE') - (a.delivery === 'ACTIVE') || b.spend - a.spend).map(x => row(x, cur, 0)).join('')}</tbody></table>` : '<p class="sempty">No campaigns in this ad account yet.</p>'}<p class="note">Pausing, turning on and budget changes go straight to Meta, and each needs a second tap to confirm. One change can raise a daily budget at most 5×. Lifetime budgets are changed in Ads Manager.</p></div>`;
  return h;
}
async function change(body, k, ok) {
  AD.busy = k; render();
  try { await api('POST', '/api/ads/change', Object.assign({ act: AD.act }, body)); toast(ok); AD.bud = ''; await loadTree(true); }
  catch (e) { toast(e.message); }
  AD.busy = ''; AD.conf = ''; render();
}
function confirmOr(k, fn) {
  if (AD.conf !== k) { AD.conf = k; clearTimeout(AD.confT); AD.confT = setTimeout(() => { if (AD.conf === k && !AD.busy) { AD.conf = ''; render(); } }, 5000); render(); return; }
  clearTimeout(AD.confT); fn();
}

// ---------------- Prospects ----------------
async function loadPros() {
  try { AD.pros = await api('GET', '/api/c/prospects'); } catch (e) { AD.pros = []; AD.perr = e.message; }
  if (P.page() === 'ads') render();
}
async function lookup() {
  const q = AD.pq.trim(); if (!q) return toast('Type an Instagram username, like @brandname.');
  AD.pbusy = true; AD.perr = ''; AD.pres = null; render();
  try { AD.pres = await api('GET', '/api/ads/prospect?u=' + encodeURIComponent(q)); }
  catch (e) { AD.perr = e.message; }
  AD.pbusy = false; render();
}
const prosRec = r => ({ name: r.name || r.handle, handle: '@' + r.handle, website: r.website || '', followers: Math.round(r.followers || 0), engagement: r.engagement || 0, perWeek: r.perWeek || 0, lastPost: r.lastPost || '', checked: new Date().toISOString().slice(0, 10) });
const savedFor = h => (AD.pros || []).find(p => String(p.handle || '').toLowerCase() === '@' + String(h || '').toLowerCase());
async function savePros(r) {
  const ex = savedFor(r.handle);
  try {
    if (ex) { const up = await api('PUT', '/api/c/prospects/' + ex._id, Object.assign({}, ex, prosRec(r))); AD.pros = AD.pros.map(p => p._id === ex._id ? up : p); toast('Numbers updated.'); }
    else { const rec = await api('POST', '/api/c/prospects', Object.assign(prosRec(r), { status: 'New', runsAds: 'Not checked' })); AD.pros = [rec].concat(AD.pros || []); toast('Prospect saved.'); }
  } catch (e) { toast(e.message); }
  render();
}
async function toPipeline(p) {
  try {
    const lead = await api('POST', '/api/leads?force=1', { name: p.name, company: p.name, instagram: p.handle, website: p.website || '', source: 'Prospecting', notes: [p.notes, `Instagram: ${n0(p.followers)} followers, ${(+p.engagement || 0).toFixed(2)}% engagement, ${p.perWeek} posts a week.`, p.runsAds === 'Yes' ? 'Runs ads on Meta.' : ''].filter(Boolean).join('\n') });
    const up = await api('PUT', '/api/c/prospects/' + p._id, Object.assign({}, p, { status: 'In pipeline', lead: lead.id || '' }));
    AD.pros = AD.pros.map(x => x._id === p._id ? up : x);
    toast('Added to Leads.');
  } catch (e) { toast(e.message); }
  render();
}
const adLib = q => 'https://www.facebook.com/ads/library/?' + new URLSearchParams({ active_status: 'active', ad_type: 'all', country: 'IN', media_type: 'all', search_type: 'keyword_unordered', q }).toString();
function prospects() {
  if (AD.pros === null) loadPros();
  let h = `<div class="spanel"><h2>Look up a brand</h2><p class="note" style="margin-top:0">Any public Instagram business or creator account. Studio reads its followers, engagement and how often it posts.</p><form class="adsearch" data-ad-form="lookup"><input type="text" placeholder="@brandname or instagram.com/brandname" value="${esc(AD.pq)}" data-ad-q autocomplete="off" aria-label="Instagram username"><button type="submit" class="sbtn"${AD.pbusy ? ' disabled' : ''}>${AD.pbusy ? 'Looking up…' : 'Look up'}</button></form>${AD.perr ? `<p class="adminnote">${esc(AD.perr)}</p>` : ''}`;
  const r = AD.pres;
  if (r) {
    const ex = savedFor(r.handle);
    h += `<div class="adpro"><div class="adprohd">${r.picture ? `<img src="${esc(r.picture)}" alt="" referrerpolicy="no-referrer">` : ''}<div><b>${esc(r.name)}</b><small>@${esc(r.handle)}${r.website ? ` · <a href="${esc(r.website)}" target="_blank" rel="noopener nofollow">${esc(r.website.replace(/^https?:\/\//, '').replace(/\/$/, ''))}</a>` : ' · no website'}</small>${r.bio ? `<p>${esc(r.bio)}</p>` : ''}</div></div>
      <div class="stiles">${tile('Followers', n0(r.followers), n0(r.posts) + ' posts', 'lav')}${tile('Engagement', (+r.engagement).toFixed(2) + '%', 'likes + comments, last 12 posts', 'sage')}${tile('Posts a week', r.perWeek, 'last 30 days', 'butter')}${tile('Last post', r.lastPost ? fdt(r.lastPost) : '—', '', 'sky')}</div>
      ${(r.recent || []).length ? `<div class="adrecent">${r.recent.map(p => `<a href="${esc(p.link)}" target="_blank" rel="noopener">${p.thumb ? `<img src="${esc(p.thumb)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : ''}<small>♥ ${n0(Math.max(0, p.likes))} · 💬 ${n0(Math.max(0, p.comments))}</small></a>`).join('')}</div>` : ''}
      <div class="row"><a class="sbtn ghost" href="${esc(r.adLibrary)}" target="_blank" rel="noopener">See their live ads ↗</a><a class="sbtn ghost" href="https://www.instagram.com/${esc(r.handle)}/" target="_blank" rel="noopener">Instagram ↗</a><button type="button" class="sbtn" data-ad="p-save">${ex ? 'Update saved numbers' : 'Save prospect'}</button></div></div>`;
  }
  h += '</div>';
  const L = AD.pros || [];
  h += `<div class="spanel"><h2>Saved prospects</h2>${L.length ? `<table class="stbl stack adtbl"><thead><tr><th>Brand</th><th class="n">Followers</th><th class="n">Engagement</th><th class="n">Posts/week</th><th>Runs ads</th><th>Status</th><th></th></tr></thead><tbody>${L.map(p => `<tr><td data-l="Brand"><b>${esc(p.name)}</b><small> ${esc(p.handle || '')}</small>${p.website ? '' : ' ' + pill('no website', 'peach')}</td><td class="n" data-l="Followers">${n0(p.followers)}</td><td class="n" data-l="Engagement">${(+p.engagement || 0).toFixed(2)}%</td><td class="n" data-l="Posts/week">${p.perWeek || 0}</td><td data-l="Runs ads"><select data-ad-pf="runsAds" data-id="${esc(p._id)}" aria-label="Runs ads">${['Not checked', 'Yes', 'No'].map(o => `<option${(p.runsAds || 'Not checked') === o ? ' selected' : ''}>${o}</option>`).join('')}</select></td><td data-l="Status"><select data-ad-pf="status" data-id="${esc(p._id)}" aria-label="Status">${Object.keys(PST).map(o => `<option${(p.status || 'New') === o ? ' selected' : ''}>${o}</option>`).join('')}</select></td><td class="n adacts"><a class="sbtn sm2 ghost" href="${esc(adLib(p.name))}" target="_blank" rel="noopener" title="Their live ads in Meta's Ad Library">Ads ↗</a><button type="button" class="sbtn sm2 ghost" data-ad="p-redo" data-h="${esc(String(p.handle || '').replace('@', ''))}">Refresh</button>${p.status === 'In pipeline' ? '' : `<button type="button" class="sbtn sm2" data-ad="p-lead" data-id="${esc(p._id)}">Add to Leads</button>`}<button type="button" class="sbtn sm2 ${AD.pdel === p._id ? 'warn' : 'ghost igdel'}" data-ad="p-del" data-id="${esc(p._id)}">${AD.pdel === p._id ? 'Confirm delete' : 'Delete'}</button></td></tr>`).join('')}</tbody></table>` : '<p class="sempty">No prospects yet. Look up a brand above and save it.</p>'}<p class="note">Meta's Ad Library API doesn't include ordinary ads shown only in India, so “Ads ↗” opens the public Ad Library search. Mark “Runs ads” after a look.</p></div>`;
  return h;
}

// ---------------- Inspiration ----------------
async function loadSw() {
  try { AD.sw = await api('GET', '/api/c/swipes'); } catch (e) { AD.sw = []; toast(e.message); }
  if (P.page() === 'ads') render();
}
function swForm() {
  const v = AD.form;
  const sel = (k, opts) => `<select data-ad-sf="${k}">${opts.map(o => `<option${v[k] === o ? ' selected' : ''}>${o}</option>`).join('')}</select>`;
  return `<div class="spanel adswform"><h2>Save an ad</h2><div class="adswgrid">
    <label>Brand<input type="text" data-ad-sf="brand" value="${esc(v.brand || '')}" maxlength="160" required></label>
    <label>Link to the ad<input type="url" data-ad-sf="link" value="${esc(v.link || '')}" placeholder="https://…"></label>
    <label>Format${sel('format', ['Image', 'Carousel', 'Video', 'Reel', 'Story', 'Other'])}</label>
    <label>Platform${sel('platform', ['Instagram', 'Facebook', 'YouTube', 'Google', 'TikTok', 'Other'])}</label>
    <label>Tags<input type="text" data-ad-sf="tags" value="${esc(v.tags || '')}" placeholder="hook, UGC, offer" maxlength="300"></label>
    <label>Screenshot<input type="file" accept="image/*" data-ad-file>${v.img ? '<small>Picture uploaded ✓</small>' : ''}</label>
    <label class="full">Why it works<textarea data-ad-sf="notes" rows="3" maxlength="4000">${esc(v.notes || '')}</textarea></label></div>
    <div class="row"><button type="button" class="sbtn" data-ad="s-save"${AD.sbusy ? ' disabled' : ''}>${AD.sbusy ? 'Saving…' : 'Save to board'}</button><button type="button" class="sbtn ghost" data-ad="s-cancel">Cancel</button></div></div>`;
}
function inspiration() {
  if (AD.sw === null) loadSw();
  let h = `<div class="adbar"><input type="search" placeholder="Search brand, tag or note" value="${esc(AD.swq)}" data-ad-swq aria-label="Search the board"><button type="button" class="sbtn" data-ad="s-new">+ Save an ad</button></div>`;
  if (AD.form) h += swForm();
  const q = AD.swq.trim().toLowerCase();
  const L = (AD.sw || []).filter(s => !q || [s.brand, s.tags, s.notes, s.format, s.platform].join(' ').toLowerCase().includes(q));
  if (AD.sw === null) return h + '<p class="sempty">Loading…</p>';
  if (!L.length) return h + `<div class="spanel"><p class="sempty">${q ? 'Nothing matches.' : 'No ads saved yet. Save ads you want to learn from, with a screenshot and why they work.'}</p></div>`;
  return h + `<div class="adboard">${L.map(s => `<article class="adcard">${s.img ? `<img src="/api/images/thumb/${encodeURIComponent(s.img)}?w=600" alt="${esc(s.brand)} ad" loading="lazy">` : '<div class="adnoimg">No picture</div>'}<div class="adcardb"><b>${esc(s.brand)}</b><span class="tagrow">${s.format ? `<span class="tag">${esc(s.format)}</span>` : ''}${s.platform ? `<span class="tag">${esc(s.platform)}</span>` : ''}${String(s.tags || '').split(',').map(t => t.trim()).filter(Boolean).map(t => `<span class="tag">${esc(t)}</span>`).join('')}</span>${s.notes ? `<p>${esc(s.notes)}</p>` : ''}<div class="row">${s.link ? `<a class="sbtn sm2 ghost" href="${esc(s.link)}" target="_blank" rel="noopener">Open ↗</a>` : ''}<button type="button" class="sbtn sm2 ${AD.sdel === s._id ? 'warn' : 'ghost igdel'}" data-ad="s-del" data-id="${esc(s._id)}">${AD.sdel === s._id ? 'Confirm delete' : 'Delete'}</button></div></div></article>`).join('')}</div>`;
}
async function uploadShot(file) {
  const fd = new FormData(); fd.append('file', file, file.name || 'ad.png');
  const r = await fetch('/api/google/files', { method: 'POST', body: fd, credentials: 'same-origin', headers: { 'X-Studio': '1' } });
  const d = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(d.error || 'Upload failed');
  const f = Array.isArray(d) ? d[0] : d; return f && f.id;
}
async function saveSwipe() {
  const v = AD.form; if (!String(v.brand || '').trim()) return toast('Add the brand.');
  AD.sbusy = true; render();
  try {
    const rec = await api('POST', '/api/c/swipes', { brand: v.brand.trim(), link: v.link || '', img: v.img || '', format: v.format || 'Image', platform: v.platform || 'Instagram', tags: v.tags || '', notes: v.notes || '', added: new Date().toISOString().slice(0, 10) });
    AD.sw = [rec].concat(AD.sw || []); AD.form = null; toast('Saved to the board.');
  } catch (e) { toast(e.message); }
  AD.sbusy = false; render();
}
async function delRec(key, id, list) {
  try { await api('DELETE', `/api/c/${key}/${encodeURIComponent(id)}`); AD[list] = AD[list].filter(x => x._id !== id); toast('Deleted.'); }
  catch (e) { toast(e.message); }
  render();
}

// ---------------- page ----------------
function pAds() {
  const tabs = `<div class="antabs">${seg('tab', AD.tab, [['manage', 'Manage ads'], ['prospects', 'Prospects'], ['inspiration', 'Inspiration']], 'Section')}</div>`;
  const sub = { manage: 'Your campaigns, ad sets and ads. Pause, turn on and change budgets here.', prospects: 'Research brands to pitch, then move them into Leads.', inspiration: 'Ads worth learning from, with why they work.' }[AD.tab] || '';
  const body = AD.tab === 'prospects' ? prospects() : AD.tab === 'inspiration' ? inspiration() : manage();
  return hd('Ads', AD.tab === 'manage' && AD.tree ? esc(AD.tree.name || '') : AD.tab === 'prospects' ? 'prospects' : AD.tab === 'inspiration' ? 'inspiration' : '', sub, '') + tabs + body;
}

document.addEventListener('click', e => {
  const b = e.target.closest('[data-ad]'); if (!b || P.page() !== 'ads') return;
  const a = b.dataset.ad, id = b.dataset.id;
  if (a === 'tab') { AD.tab = b.dataset.v; save('am-ads-tab', AD.tab); AD.conf = ''; if (AD.tab === 'manage' && AD.accts && !AD.tree) loadTree(); return render(); }
  if (a === 'period') { AD.period = b.dataset.v; save('am-ads-period', AD.period); return loadTree(); }
  if (a === 'refresh') { AD.accts = null; AD.tree = null; return loadAccts(); }
  if (a === 'toggle') { AD.open[id] = !AD.open[id]; return render(); }
  if (a === 'status') return confirmOr('st:' + id, () => change({ id, status: b.dataset.to }, 'st:' + id, b.dataset.to === 'PAUSED' ? 'Paused.' : 'Turned on.'));
  if (a === 'bud') { AD.bud = id; AD.budV = String(Math.round(+b.dataset.v || 0)); AD.conf = ''; return render(); }
  if (a === 'bud-cancel') { AD.bud = ''; AD.conf = ''; return render(); }
  if (a === 'bud-save') { const v = +AD.budV; if (!(v > 0)) return toast('Enter a daily budget above 0.'); return confirmOr('bd:' + id, () => change({ id, daily: v }, 'bd:' + id, 'Daily budget changed.')); }
  if (a === 'p-save' && AD.pres) return savePros(AD.pres);
  if (a === 'p-redo') { AD.pq = '@' + b.dataset.h; window.scrollTo({ top: 0, behavior: 'smooth' }); return lookup(); }
  if (a === 'p-lead') { const p = (AD.pros || []).find(x => x._id === id); if (p) toPipeline(p); return; }
  if (a === 'p-del') { if (AD.pdel !== id) { AD.pdel = id; render(); setTimeout(() => { if (AD.pdel === id) { AD.pdel = ''; render(); } }, 5000); return; } AD.pdel = ''; return delRec('prospects', id, 'pros'); }
  if (a === 's-new') { AD.form = { format: 'Image', platform: 'Instagram' }; return render(); }
  if (a === 's-cancel') { AD.form = null; return render(); }
  if (a === 's-save') return saveSwipe();
  if (a === 's-del') { if (AD.sdel !== id) { AD.sdel = id; render(); setTimeout(() => { if (AD.sdel === id) { AD.sdel = ''; render(); } }, 5000); return; } AD.sdel = ''; return delRec('swipes', id, 'sw'); }
});
document.addEventListener('submit', e => {
  const f = e.target.closest('[data-ad-form]'); if (!f) return;
  e.preventDefault(); if (f.dataset.adForm === 'lookup') lookup();
});
document.addEventListener('input', e => {
  const t = e.target; if (!t.dataset) return;
  if ('adQ' in t.dataset) AD.pq = t.value;
  else if ('adBud' in t.dataset) { AD.budV = t.value; AD.conf = ''; }
  else if (t.dataset.adSf && AD.form) AD.form[t.dataset.adSf] = t.value;
  else if ('adSwq' in t.dataset) { AD.swq = t.value; clearTimeout(AD.swT); AD.swT = setTimeout(() => { render(); const i = document.querySelector('[data-ad-swq]'); if (i) { i.focus(); i.setSelectionRange(i.value.length, i.value.length); } }, 250); }
});
document.addEventListener('change', async e => {
  const t = e.target; if (!t.dataset) return;
  if ('adAct' in t.dataset) { AD.act = t.value; save('am-ads-act', AD.act); AD.tree = null; AD.open = {}; return loadTree(); }
  if (t.dataset.adSf && AD.form) { AD.form[t.dataset.adSf] = t.value; return; }
  if (t.dataset.adPf) {
    const p = (AD.pros || []).find(x => x._id === t.dataset.id); if (!p) return;
    try { const up = await api('PUT', '/api/c/prospects/' + p._id, Object.assign({}, p, { [t.dataset.adPf]: t.value })); AD.pros = AD.pros.map(x => x._id === p._id ? up : x); }
    catch (err) { toast(err.message); }
    return render();
  }
  if ('adFile' in t.dataset && t.files && t.files[0] && AD.form) {
    AD.sbusy = true; render();
    try { AD.form.img = await uploadShot(t.files[0]); toast('Picture uploaded.'); } catch (err) { toast(err.message); }
    AD.sbusy = false; render();
  }
});

window.AMC.pages.ads = pAds;
})();
