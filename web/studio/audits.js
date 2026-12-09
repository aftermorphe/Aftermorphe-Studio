/* Studio: the Audits page. An Instagram and Meta Ads audit per client:
   send the client a private link (they share read-only access or upload
   their exports), pull the data, work out the numbers, have AI write the
   analysis with the audit skill, then share the report link and a deck.
   Loaded after gen.js. */
(() => {
const P = window.AMP;
const { esc, hd, api, toast, clientNames, pill } = P;
const $ = s => document.querySelector(s);
const AU = { sel: null, info: null, meta: null, assets: null, busy: '', showNew: false, ig: '', act: '', days: 90, skill: '', nClient: '', nHandle: '', nDays: '90' };
const STEP = { 'Waiting for data': 'sky', 'Access requested': 'pink', 'Access given': 'lav', 'Data in': 'butter', Ready: 'sage', Shared: 'peach' };
const render = () => P.render();
const list = () => (P.D().audits || []).slice().sort((a, b) => String(b.updated || b._edited).localeCompare(String(a.updated || a._edited)));
const link = a => location.origin + '/a/' + a.token;
const fmt = n => n == null || n < 0 ? 'n/a' : n >= 1e5 ? (n / 1e5).toFixed(1) + ' L' : n >= 1000 ? (n / 1000).toFixed(1) + 'k' : String(Math.round(n * 100) / 100);

async function loadMeta(assets) {
  try { AU.meta = await api('GET', '/api/audits/meta' + (assets ? '?assets=1' : '')); if (assets) AU.assets = AU.meta; }
  catch (e) { AU.meta = { error: e.message }; }
  if (P.page() === 'audits') render();
}
async function open(id) {
  AU.sel = id; AU.info = null; AU.assets = null; render();
  try { AU.info = await api('GET', '/api/audits/' + encodeURIComponent(id)); const a = AU.info.audit; AU.ig = a.ig || ''; AU.act = a.adAccount || ''; AU.days = a.days || 90; AU.skill = a.skill || ''; }
  catch (e) { toast(e.message); AU.sel = null; }
  render();
}
async function act(label, fn) {
  if (AU.busy) return; AU.busy = label; render();
  try { await fn(); } catch (e) { toast(e.message); }
  AU.busy = ''; render();
}
function store(a) { P.upsert('audits', a); if (AU.info) AU.info.audit = a; }

const PHASE = a => { const st = a.status || 'Waiting for data'; return st === 'Ready' || st === 'Shared' ? 'done' : st === 'Data in' || st === 'Access given' ? 'you' : 'client'; };
const ago = s => { if (!s) return ''; const d = new Date(String(s).length <= 10 ? s + 'T00:00:00' : s); if (isNaN(d)) return ''; const n = Math.round((Date.now() - d) / 864e5); return n <= 0 ? 'today' : n === 1 ? 'yesterday' : n < 30 ? n + ' days ago' : d.toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: n > 300 ? 'numeric' : undefined }); };
function pList() {
  const L = list();
  const form = AU.showNew ? `<div class="spanel"><h2>New audit</h2><div class="dform" style="grid-template-columns:repeat(auto-fit,minmax(200px,1fr))">
    <label>Client<input id="auClient" data-au-n="nClient" value="${esc(AU.nClient)}" list="auClients" placeholder="e.g. Tallyfield"><datalist id="auClients">${clientNames().map(c => `<option value="${esc(c)}">`).join('')}</datalist></label>
    <label>Instagram handle<input id="auHandle" data-au-n="nHandle" value="${esc(AU.nHandle)}" placeholder="@brand"></label>
    <label>Period<select id="auDays" data-au-n="nDays">${[['30', 'Last 30 days'], ['60', 'Last 60 days'], ['90', 'Last 90 days'], ['180', 'Last 6 months']].map(o => `<option value="${o[0]}"${AU.nDays === o[0] ? ' selected' : ''}>${o[1]}</option>`).join('')}</select></label></div>
    <div class="row" style="margin-top:12px;display:flex;gap:8px"><button type="button" class="sbtn" data-au="create"${AU.busy ? ' disabled' : ''}>${AU.busy === 'create' ? 'Creating…' : 'Create and get the client link'}</button><button type="button" class="sbtn ghost" data-au="cancel-new">Cancel</button></div></div>` : '';
  const C = window.AMCat;
  const n = ph => L.filter(a => PHASE(a) === ph).length;
  const month = L.filter(a => (a.created || '').slice(0, 7) === new Date().toISOString().slice(0, 7)).length;
  const top = form + `<div class="stiles">${P.tile('Waiting on clients', n('client'), 'link sent, no data yet', 'sky')}${P.tile('Needs you', n('you'), 'data in: pull, write or check', 'butter')}${P.tile('Finished', n('done'), 'report ready or shared', 'sage')}${P.tile('This month', month, L.length + ' audits in all', 'lav')}</div>`;
  const items = L.map((a, i) => {
    const who = a.client || (a.handle ? '@' + a.handle : 'Unnamed');
    return { id: a._id, name: who, phase: PHASE(a), attrs: `data-au="open" data-id="${esc(a._id)}"`,
      icon: C.mono(a.client || a.handle || '?', i), q: [a.handle, a.status, a.headline, a.sources].join(' '),
      sub: `${a.handle && a.client ? '@' + esc(a.handle) + ' · ' : ''}${esc(a.sources || 'No data yet')}${a.updated || a.created ? ' · updated ' + esc(ago(a.updated || a.created)) : ''}`,
      meta: a.headline ? esc(a.headline) : '', pill: [a.status || 'Waiting for data', STEP[a.status] || 'sky'] };
  });
  if (!L.length) return hd('Audits', 'instagram + ads', 'Audit a client’s Instagram and Meta ads through a private link, and get a report back.', AU.showNew ? '' : '<button type="button" class="sbtn" data-au="new">+ New audit</button>') + form + '<div class="spanel"><p class="sempty">No audits yet. Create one, send the link to your client, and Studio does the rest.</p></div>' + howItWorks();
  return C.page({ key: 'audits', kicker: 'Audits', title: 'instagram + ads', sub: 'Audit a client’s Instagram and Meta ads through a private link, and get a report back.', items, top,
    actions: AU.showNew ? '' : '<button type="button" class="sbtn" data-au="new">+ New audit</button>',
    tabs: [['all', 'All'], ['you', 'Needs you', i => i.phase === 'you'], ['client', 'Waiting on client', i => i.phase === 'client'], ['done', 'Finished', i => i.phase === 'done']],
    groups: [['Needs you', i => i.phase === 'you'], ['Waiting on client', i => i.phase === 'client'], ['Finished', i => i.phase === 'done']],
    after: `<details class="spanel audetails"><summary>How audits work</summary>${howItWorks().replace(/^<div class="spanel"><h2>How it works<\/h2>/, '').replace(/<\/div>$/, '')}</details>` });
}

function howItWorks() {
  const m = AU.meta || {};
  return `<div class="spanel"><h2>How it works</h2><ol class="austeps"><li><b>Create an audit</b> and send the client their link.</li><li>On that page the client either <b>shares read-only access</b> with Aftermorphe’s Business ID (Page, Instagram and ad account) or <b>uploads two CSV exports</b>.</li><li>Here you <b>pull the data</b> (or use the uploads), then <b>write the analysis</b> with your audit skill.</li><li>The client’s link turns into the <b>finished report</b>; make a <b>deck</b> for Drive if you need one.</li></ol>
  <p class="note">Meta: ${m.configured ? `connected${m.business ? ` · Business ID ${esc(m.business)}` : ' · set META_BUSINESS_ID so clients see it'}` : 'not connected yet, so audits use uploaded exports. To pull data automatically, add META_ACCESS_TOKEN and META_BUSINESS_ID (see README → Audits).'} · Analysis written by: ${esc(m.writer || 'no AI key set')}</p></div>`;
}

function pDetail() {
  const I = AU.info;
  if (!I) return hd('Audits', 'instagram + ads', 'Loading…');
  const a = I.audit, d = I.data || {}, v = I.view, m = AU.meta || {}, as = AU.assets;
  const back = '<button type="button" class="sbtn ghost" data-au="back">← All audits</button>';
  const igOpts = as && as.instagram ? as.instagram.map(x => `<option value="${esc(x.id)}"${x.id === AU.ig ? ' selected' : ''}${x.ready ? '' : ' disabled'}>@${esc(x.username)} · ${esc(x.page)}${x.ready ? '' : ' (shared, not yet assigned to the system user)'}</option>`).join('') : '';
  const adOpts = as && as.adAccounts ? as.adAccounts.map(x => `<option value="${esc(x.id)}"${x.id === AU.act ? ' selected' : ''}${x.ready ? '' : ' disabled'}>${esc(x.name)} · ${esc(x.id)}${x.ready ? '' : ' (not yet assigned)'}</option>`).join('') : '';
  const metaBox = m.configured ? `<h3 class="auh">From Meta</h3>
    ${as ? `${as.error ? `<p class="adminnote">${esc(as.error)}</p>` : ''}<div class="dform"><label>Instagram account<select data-au-f="ig"><option value="">None</option>${igOpts}${AU.ig && !igOpts.includes(AU.ig) ? `<option value="${esc(AU.ig)}" selected>${esc(AU.ig)}</option>` : ''}</select></label>
      <label>Ad account<select data-au-f="act"><option value="">None</option>${adOpts}${AU.act && !adOpts.includes(AU.act) ? `<option value="${esc(AU.act)}" selected>${esc(AU.act)}</option>` : ''}</select></label>
      <label>Period<select data-au-f="days">${[30, 60, 90, 180].map(n => `<option value="${n}"${+AU.days === n ? ' selected' : ''}>Last ${n} days</option>`).join('')}</select></label></div>
      <p style="margin-top:10px"><button type="button" class="sbtn" data-au="pull"${AU.busy || (!AU.ig && !AU.act) ? ' disabled' : ''}>${AU.busy === 'pull' ? 'Pulling from Meta…' : 'Pull data'}</button> <button type="button" class="sbtn ghost" data-au="sync"${AU.busy ? ' disabled' : ''} title="Check what the client has shared, assign it to Studio and pull automatically">${AU.busy === 'sync' ? 'Checking…' : 'Check access'}</button></p>`
    : `<p class="note">See which of the client’s accounts Studio can read.</p><button type="button" class="sbtn ghost" data-au="assets"${AU.busy ? ' disabled' : ''}>${AU.busy === 'assets' ? 'Checking…' : 'Find their accounts'}</button>`}`
    : `<h3 class="auh">From Meta</h3><p class="note">Not connected yet. Add META_ACCESS_TOKEN and META_BUSINESS_ID on the server to pull data automatically (README → Audits). Until then, use the client’s uploads or upload exports here.</p>`;
  const dataLine = d.posts || d.ads ? `<p><b>${d.posts || 0}</b> posts · <b>${d.ads || 0}</b> ads${d.sources && d.sources.length ? ' · from ' + esc(d.sources.join(', ')) : ''}${d.account && d.account.followers > 0 ? ` · ${fmt(d.account.followers)} followers` : ''}</p>${(d.notes || []).length ? `<ul class="note">${d.notes.slice(-4).map(n => `<li>${esc(n)}</li>`).join('')}</ul>` : ''}` : '<p class="note">No data yet.</p>';
  const W = v && v.writeup, R = v && v.report;
  const skills = (m.skills || []).map(s => `<option value="${esc(s.id)}"${s.id === AU.skill ? ' selected' : ''}>${esc(s.name)}</option>`).join('');
  return hd(esc(a.client || '@' + a.handle), a.handle ? '@' + esc(a.handle) : 'audit', '', back) + `
  <div class="spanel aulink"><div><h2 style="margin:0">Client link ${pill(a.status || 'Waiting for data', STEP[a.status] || 'bg')}</h2><p class="note">Send this to the client. It shows the checklist and upload until the report is ready, then the report.</p></div>
    <div class="aulinkrow"><input readonly value="${esc(link(a))}" aria-label="Client link" id="auLink"><button type="button" class="sbtn ghost" data-au="copy">Copy</button><a class="sbtn ghost" href="${esc(link(a))}" target="_blank" rel="noopener">Open</a></div>
    ${a.notes ? `<p class="note" style="white-space:pre-wrap">${esc(a.notes)}</p>` : ''}</div>
  <div class="sgrid2"><div class="spanel"><h2>1 · Data</h2>${dataLine}${metaBox}
    <h3 class="auh" style="margin-top:16px">Upload exports</h3><p class="note">Instagram content CSV from Meta Business Suite and/or the Ads Manager CSV.</p>
    <label class="sbtn ghost" style="display:inline-flex;align-items:center">${AU.busy === 'upload' ? 'Uploading…' : 'Choose CSV files'}<input type="file" accept=".csv,text/csv" multiple hidden data-au="upload"></label></div>
  <div class="spanel"><h2>2 · Analysis</h2>
    <div class="dform"><label>Audit skill<select data-au-f="skill">${skills}</select></label></div>
    <p class="note">Written by ${esc(m.writer || '… (no AI key set)')}, using only the numbers Studio works out.</p>
    <p style="display:flex;gap:8px;flex-wrap:wrap"><button type="button" class="sbtn" data-au="write"${AU.busy || !(d.posts || d.ads) ? ' disabled' : ''}>${AU.busy === 'write' ? 'Writing… (up to a minute)' : W ? 'Rewrite the analysis' : 'Write the analysis'}</button><button type="button" class="sbtn ghost" data-au="numbers"${AU.busy || !(d.posts || d.ads) ? ' disabled' : ''}>${AU.busy === 'numbers' ? 'Working…' : 'Just work out the numbers'}</button></p>
    ${R ? `<div class="aukpis">${[['Posts', R.posts], ['A week', R.perWeek], ['Avg reach', fmt(R.avgReach)], ['Engagement', R.avgER >= 0 ? R.avgER + '%' : 'n/a'], ['Reels', R.reelShare + '%'], ...(R.ads ? [['Ad spend', R.ads.currency + ' ' + fmt(R.ads.spend)], ['ROAS', R.ads.roas ? R.ads.roas + 'x' : 'n/a']] : [])].map(k => `<div><small>${k[0]}</small><b>${esc(String(k[1]))}</b></div>`).join('')}</div>` : ''}
    ${W ? `<h3>${esc(W.headline)}</h3><p>${esc(W.summary)}</p><p class="note">${(W.recommendations || []).length} recommendations · ${esc(W.skill || '')} · ${esc(W.model || '')}</p>` : ''}</div></div>
  <div class="spanel"><h2>3 · Deliver</h2><p style="display:flex;gap:8px;flex-wrap:wrap;align-items:center">
    <a class="sbtn${W ? '' : ' ghost'}" href="${esc(link(a))}" target="_blank" rel="noopener">Open the report</a>
    <button type="button" class="sbtn ghost" data-au="deck"${AU.busy || !W ? ' disabled' : ''}>${AU.busy === 'deck' ? 'Building…' : a.deck ? 'Rebuild the deck' : 'Make a deck in Drive'}</button>
    ${a.deck ? `<a class="lnk" href="${esc(a.deck)}" target="_blank" rel="noopener">Open deck</a>` : ''}
    ${W && a.status !== 'Shared' ? '<button type="button" class="sbtn ghost" data-au="shared">Mark as shared</button>' : ''}</p>
    <p class="note">Tip: in Claude, “run the audit for ${esc(a.client || a.handle)}” uses the same data through the Studio connector, and Claude can write the analysis itself.</p></div>`;
}

function pAudits() {
  if (!AU.meta) loadMeta(false);
  return AU.sel ? pDetail() : pList();
}

document.addEventListener('click', e => {
  if (P.page() !== 'audits') return;
  const b = e.target.closest('[data-au]'); if (!b || b.tagName === 'INPUT') return;
  const k = b.dataset.au;
  if (k === 'new') { AU.showNew = true; render(); const i = $('#auClient'); if (i) i.focus(); return; }
  if (k === 'cancel-new') { AU.showNew = false; return render(); }
  if (k === 'open') return open(b.dataset.id);
  if (k === 'back') { AU.sel = null; AU.info = null; return render(); }
  if (k === 'copy') { const v = ($('#auLink') || {}).value; if (v && navigator.clipboard) navigator.clipboard.writeText(v).then(() => toast('Link copied.')); return; }
  if (k === 'create') return act('create', async () => {
    const body = { client: AU.nClient, handle: AU.nHandle, days: +AU.nDays || 90 };
    const out = await api('POST', '/api/audits/new', body); store(out.audit); AU.showNew = false; AU.nClient = AU.nHandle = ''; await open(out.audit._id);
    if (navigator.clipboard) navigator.clipboard.writeText(link(out.audit)).then(() => toast('Audit created. Client link copied.'), () => toast('Audit created.'));
  });
  if (k === 'assets') return act('assets', () => loadMeta(true));
  if (k === 'sync') return act('sync', async () => { const out = await api('POST', '/api/audits/' + AU.sel + '/sync'); const c = out.connect || {}; const say = { connected: 'connected', shared: 'shared, assigning', requested: 'waiting for approval', waiting: 'not shared yet', none: 'not added' }; toast(`Instagram: ${say[c.instagram] || c.instagram}. Ad account: ${say[c.adAccount] || c.adAccount}.${c.pulling ? ' Pulling now.' : ''}${c.note ? ' ' + c.note : ''}`); await open(AU.sel); });
  if (k === 'pull') return act('pull', async () => { const out = await api('POST', '/api/audits/' + AU.sel + '/pull', { ig: AU.ig, adAccount: AU.act, days: +AU.days }); store(out.audit); toast(`Pulled ${out.posts} posts and ${out.ads} ads.`); await open(AU.sel); });
  if (k === 'write' || k === 'numbers') return act(k, async () => { const out = await api('POST', '/api/audits/' + AU.sel + '/analyze', { write: k === 'write', skill: AU.skill }); store(out.audit); AU.info.view = out.view; toast(k === 'write' ? 'Analysis written. The client’s link now shows the report.' : 'Numbers worked out.'); });
  if (k === 'deck') return act('deck', async () => { const out = await api('POST', '/api/audits/' + AU.sel + '/deck'); store(out.audit); toast('Deck saved to Drive.'); window.open(out.link, '_blank', 'noopener'); });
  if (k === 'shared') return act('shared', async () => {
    const a = AU.info.audit, rec = {}; for (const x in a) if (!x.startsWith('_')) rec[x] = a[x];
    rec.status = 'Shared'; const out = await api('PUT', '/api/c/audits/' + a._id, rec); store(out);
  });
});
document.addEventListener('input', e => { if (P.page() === 'audits' && e.target.dataset && e.target.dataset.auN) AU[e.target.dataset.auN] = e.target.value; });
document.addEventListener('change', e => {
  if (P.page() !== 'audits') return;
  const t = e.target;
  if (t.dataset.auN) { AU[t.dataset.auN] = t.value; return; }
  if (t.dataset.auF) { AU[t.dataset.auF] = t.value; return render(); }
  if (t.dataset.au === 'upload') {
    const files = [...t.files]; t.value = ''; if (!files.length) return;
    act('upload', async () => {
      const enc = await Promise.all(files.map(f => new Promise((res, rej) => { const r = new FileReader(); r.onload = () => res({ name: f.name, data: String(r.result) }); r.onerror = () => rej(new Error('Couldn’t read ' + f.name)); r.readAsDataURL(f); })));
      const out = await api('POST', '/api/audits/' + AU.sel + '/upload', { files: enc }); store(out.audit); toast('Uploaded: ' + out.files.join('; ')); await open(AU.sel);
    });
  }
});

window.AMC.pages.audits = pAudits;
})();
