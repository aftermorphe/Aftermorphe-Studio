/* Studio: the client project page and the Integrations page.
   A project is everything for one client in one place: their Drive folders
   (brand assets, images, videos, audio, decks, audits), what Studio generated
   for them, and their campaigns, content, tasks and audits.
   Integrations: API keys for generative providers, pasted here and kept in
   Secret Manager by the server. Loaded after audits.js. */
(() => {
const P = window.AMP;
const { esc, hd, api, toast, pill, fdt, fsize } = P;
const $ = s => document.querySelector(s);
const render = () => P.render();

// ---------- client project ----------
const PJ = { id: '', data: null, err: '', filter: 'all', up: 'brand', uploading: false, busy: '' };
const KIND = { brand: 'peach', images: 'pink', videos: 'lav', audio: 'sky', docs: 'butter', audits: 'sage' };
const SHORT = { brand: 'Brand assets', images: 'Images', videos: 'Videos', audio: 'Audio', docs: 'Decks & docs', audits: 'Audits' };
const ICON = {
  video: '<svg viewBox="0 0 24 24" width="34" height="34" fill="none" stroke="currentColor" stroke-width="1.6"><rect x="3" y="5" width="13" height="14" rx="2"/><path d="m16 10 5-3v10l-5-3z"/></svg>',
  audio: '<svg viewBox="0 0 24 24" width="34" height="34" fill="none" stroke="currentColor" stroke-width="1.6"><path d="M9 18V6l11-2v12"/><circle cx="6" cy="18" r="3"/><circle cx="17" cy="16" r="3"/></svg>',
  doc: '<svg viewBox="0 0 24 24" width="34" height="34" fill="none" stroke="currentColor" stroke-width="1.6"><path d="M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z"/><path d="M14 3v6h6"/></svg>',
};

async function loadProject(id) {
  PJ.id = id; PJ.data = null; PJ.err = ''; render();
  try { PJ.data = await api('GET', '/api/clients/' + encodeURIComponent(id) + '/project'); }
  catch (e) { PJ.err = e.message; }
  if (P.page() === 'project') render();
}

const files = d => d.folders.flatMap(f => f.files.map(x => Object.assign({ _folder: f.key }, x)));

function assetCard(f) {
  const t = f.mimeType || '', img = t.startsWith('image/');
  const vis = img ? `<img src="/api/images/thumb/${encodeURIComponent(f.id)}?w=480" alt="" loading="lazy">`
    : `<span class="pjicon">${t.startsWith('video/') ? ICON.video : t.startsWith('audio/') ? ICON.audio : ICON.doc}</span>`;
  return `<a class="pjcard" href="${esc(f.webViewLink)}" target="_blank" rel="noopener"><span class="pjvis">${vis}</span><span class="pjmeta"><b title="${esc(f.name)}">${esc(f.name)}</b><small>${pill(SHORT[f._folder] || '', KIND[f._folder])} ${esc(fdt(f.modifiedTime))}${f.size ? ' · ' + fsize(f.size) : ''}</small></span></a>`;
}

function related(name) {
  const D = P.D(), lc = String(name || '').toLowerCase(), is = v => String(v || '').toLowerCase() === lc;
  const groups = [
    ['Campaigns', 'camps', D.camps.filter(x => is(x.client)), x => x.name, x => x.status],
    ['Content', 'posts', D.posts.filter(x => is(x.brand)), x => x.title, x => [x.format, x.date ? fdt(x.date) : ''].filter(Boolean).join(' · ')],
    ['Tasks', 'tasks', D.tasks.filter(x => is(x.client) && !x.done), x => x.title, x => x.due ? fdt(x.due) : ''],
    ['Audits', 'audits', (D.audits || []).filter(x => is(x.client)), x => x.title || x.client, x => x.status],
  ];
  return `<div class="pjrel">${groups.map(([lab, k, L, ti, sub]) => `<div class="spanel"><h2>${lab} <span style="color:var(--mute);font-size:20px">${L.length}</span></h2>${L.length ? `<div class="slist">${L.slice(0, 6).map(x => `<div class="sitem">${k === 'audits' ? `<button type="button" class="lnk" data-pa="go" data-p="audits">${esc(ti(x) || '(untitled)')}</button>` : `<button type="button" class="lnk" data-pa="edit" data-k="${k}" data-id="${esc(x._id)}">${esc(ti(x) || '(untitled)')}</button>`}<small>${esc(sub(x) || '')}</small></div>`).join('')}</div>` : '<p class="sempty">None yet.</p>'}</div>`).join('')}</div>`;
}

function pProject() {
  const id = P.arg();
  const c = (P.D().clients || []).find(x => x._id === id);
  if (!c) return hd('Client', 'not found', '', `<button type="button" class="sbtn ghost" data-pa="go" data-p="clients">← All clients</button>`);
  if (PJ.id !== id) { loadProject(id); }
  const d = PJ.data && PJ.id === id ? PJ.data : null;
  const back = `<button type="button" class="sbtn ghost" data-pa="go" data-p="clients">← Clients</button>`;
  const gen = `<button type="button" class="sbtn" data-pj="gen">✦ Generate for ${esc(c.name)}</button>`;
  const edit = `<button type="button" class="sbtn ghost" data-pa="edit" data-k="clients" data-id="${esc(c._id)}">Edit details</button>`;
  const call = `<button type="button" class="sbtn ghost" data-pa="meet" data-to="${esc(c.email || '')}" data-name="${esc(c.contact || c.name)}">Schedule a call</button>`;
  const sub = [c.services, c.retainer ? (c.cur === 'USD' ? '$' : '₹') + Math.round(+c.retainer).toLocaleString(c.cur === 'USD' ? 'en-US' : 'en-IN') + '/mo' : '', c.start ? 'since ' + fdt(c.start) : ''].filter(Boolean).map(esc).join(' · ');
  let head = hd('Client', esc(c.name), sub, back + edit + call + (d && d.root ? `<a class="sbtn ghost" href="${esc(d.root)}" target="_blank" rel="noopener">Open in Drive ↗</a>` : '') + gen);
  if (PJ.err) return head + `<div class="spanel"><p>${esc(PJ.err)}</p><button type="button" class="sbtn ghost" data-pj="reload">Try again</button></div>`;
  if (!d) return head + '<p class="sempty">Loading the project from Drive…</p>';

  let body = '';
  if (!d.google) {
    body += `<div class="spanel"><p style="font-size:18px">Client folders live in Google Drive.</p><button type="button" class="sbtn" data-pa="go" data-p="conn">Connect Google</button></div>`;
  } else if (!d.setUp) {
    const has = d.root ? ' Files made for them so far are in <b>Prospects / ' + esc(c.name) + '</b> and move across.' : '';
    body += `<div class="spanel pjsetup"><div><h2>Set up ${esc(c.name)}’s folders</h2><p style="margin:0;max-width:70ch">Creates <b>Aftermorphe Studio / Clients / ${esc(c.name)}</b> with Brand assets, Images, Videos, Audio, Decks & docs and Audits. From then on, everything Studio makes for them is filed there.${has}</p></div><button type="button" class="sbtn${PJ.busy === 'setup' ? ' busy' : ''}" data-pj="setup"${PJ.busy ? ' disabled' : ''}>${PJ.busy === 'setup' ? 'Setting up…' : 'Set up folders'}</button></div>`;
  }
  if (d.warning) body += `<p class="adminnote">${esc(d.warning)}</p>`;

  const all = files(d), count = k => (d.folders.find(f => f.key === k) || { files: [] }).files.length;
  const spend = d.gens.reduce((a, g) => a + (+g.cost || 0), 0);
  body += `<div class="stiles six">${[['images', 'pink'], ['videos', 'lav'], ['audio', 'sky'], ['brand', 'peach']].map(([k, col]) => `<div class="stile" style="background:var(--${col})"><small>${SHORT[k]}</small><b>${count(k)}</b><span>${{ images: 'generated + uploaded', videos: 'reels and ads', audio: 'voice and music', brand: 'logos, fonts, photos' }[k]}</span></div>`).join('')}<div class="stile" style="background:var(--butter)"><small>Generation rounds</small><b>${d.gens.length}</b><span>for this client</span></div><div class="stile" style="background:var(--sage)"><small>Image spend</small><b>$${spend.toFixed(2)}</b><span>all rounds</span></div></div>`;

  if (d.google) {
    const chips = [['all', 'All', all.length]].concat(d.folders.map(f => [f.key, SHORT[f.key], f.files.length]));
    const shown = PJ.filter === 'all' ? all : all.filter(f => f._folder === PJ.filter);
    const cur = d.folders.find(f => f.key === PJ.filter);
    body += `<div class="spanel"><div class="pjbar"><div class="pjchips" role="group" aria-label="Folder">${chips.map(([k, l, n]) => `<button type="button" data-pj="filter" data-k="${k}" aria-pressed="${PJ.filter === k}">${esc(l)} <span>${n}</span></button>`).join('')}</div>
      <div class="pjup"><label class="note" for="pjUp">Upload to</label><select id="pjUp" data-pj-up>${d.folders.map(f => `<option value="${f.key}"${PJ.up === f.key ? ' selected' : ''}>${esc(SHORT[f.key])}</option>`).join('')}</select><label class="sbtn${PJ.uploading ? ' busy' : ''}">${PJ.uploading ? esc(String(PJ.uploading)) : '+ Upload'}<input type="file" multiple hidden data-pj="upload"${PJ.uploading ? ' disabled' : ''}></label>${cur && cur.link ? `<a class="sbtn ghost" href="${esc(cur.link)}" target="_blank" rel="noopener">Folder ↗</a>` : ''}</div></div>
      <div class="drop small" id="pjdrop">Drop files here to upload to ${esc(SHORT[PJ.up])}</div>
      ${shown.length ? `<div class="pjgrid">${shown.slice(0, 120).map(assetCard).join('')}</div>${shown.length > 120 ? `<p class="note">Showing the newest 120. Open the folder in Drive for the rest.</p>` : ''}` : `<p class="sempty">${PJ.filter === 'all' ? 'No files yet. Upload brand assets, or generate images for this client.' : 'Nothing in ' + esc(SHORT[PJ.filter]) + ' yet.'}</p>`}</div>`;
  }

  body += `<div class="spanel"><h2>Generated for ${esc(c.name)}</h2>${d.gens.length ? `<div class="slist">${d.gens.filter(g => !g.hidden).slice(0, 8).map(g => `<div class="sitem">${pill(g.kind || 'Generate', { Generate: 'sky', Edit: 'lav', Final: 'sage' }[g.kind] || 'bg')}<span style="flex:1">${esc(g.title || '')}</span><small>${esc([g.images ? g.images + ' image' + (+g.images === 1 ? '' : 's') : '', g.cost ? '$' + (+g.cost).toFixed(2) : '', g.created ? fdt(g.created) : ''].filter(Boolean).join(' · '))}</small></div>`).join('')}</div>${d.gens.length > 8 ? `<p class="note" style="margin-top:8px">${d.gens.length - 8} more in Generate’s history.</p>` : ''}` : '<p class="sempty">Nothing generated yet.</p>'}</div>`;
  return head + body + related(c.name);
}

async function uploadTo(list) {
  if (!list || !list.length || PJ.uploading) return;
  list = [...list];
  const big = list.find(f => f.size > 2 * 1024 * 1048576); if (big) return toast(big.name + ' is over 2 GB.');
  let done = 0;
  try {
    for (const f of list) {
      const label = pct => `Uploading ${list.length > 1 ? (done + 1) + ' of ' + list.length + ' · ' : ''}${pct}%`;
      PJ.uploading = label(0); render();
      await P.bigUpload(f, { target: 'client', client: PJ.id, key: PJ.up }, pct => { if (PJ.uploading !== label(pct)) { PJ.uploading = label(pct); render(); } });
      done++;
    }
  } catch (e) { toast(e.message); }
  PJ.uploading = false;
  if (done) { toast(`Uploaded ${done} file${done === 1 ? '' : 's'} to ${SHORT[PJ.up]}.`); PJ.filter = PJ.up; return loadProject(PJ.id); }
  render();
}

// ---------- integrations ----------
const KY = { data: null, err: '', busy: '', msg: {} };
async function loadKeys() {
  try { KY.data = await api('GET', '/api/integrations'); KY.err = ''; } catch (e) { KY.err = e.message; }
  if (P.page() === 'keys' || P.page() === 'conn') render();
}
const KICON = {
  openai: ['<circle cx="12" cy="12" r="7.5"/><path d="M12 4.5v15M5.5 8.25l13 7.5M5.5 15.75l13-7.5"/>', 'sky'],
  kling: ['<rect x="3.5" y="6" width="12" height="12" rx="2.5"/><path d="M15.5 10l5-3v10l-5-3z"/>', 'lav'],
  meta: ['<rect x="3.5" y="3.5" width="17" height="17" rx="5"/><circle cx="12" cy="12" r="3.8"/><circle cx="17" cy="7" r=".8"/>', 'pink'],
  google: ['<path d="M12 3l1.9 5.6L19.5 10.5l-5.6 1.9L12 18l-1.9-5.6L4.5 10.5l5.6-1.9z"/>', 'lav'],
  elevenlabs: ['<path d="M9 5v14M15 5v14"/>', 'butter'],
  suno: ['<path d="M9 18V6l10-2v12"/><circle cx="6.5" cy="18" r="2.5"/><circle cx="16.5" cy="16" r="2.5"/>', 'peach'],
  razorpay: ['<rect x="3" y="6" width="18" height="12.5" rx="2.5"/><path d="M3 10h18"/><path d="M7 15h4"/>', 'sky'],
  seedance: ['<rect x="3.5" y="6" width="12" height="12" rx="2.5"/><path d="M15.5 10l5-3v10l-5-3z"/>', 'sage'],
};
const KBRAND = { meta: 'meta', google: 'googlegemini', elevenlabs: 'elevenlabs', razorpay: 'razorpay', suno: 'suno', seedance: 'bytedance' };
function keyIcon(p, i) { const B = window.AMBrand, b = KBRAND[p.id]; if (B && b && B.has(b)) return B.tile(b); const g = KICON[p.id]; return g ? window.AMCat.glyph(g[0], g[1]) : window.AMCat.mono(p.name, i); }
function keySub(p) {
  const f = p.fields.find(x => x.secret) || p.fields[0];
  if (!p.ready) return 'API key · Not set';
  return `API key · ${f && f.source === 'studio' ? 'Saved in Studio' : 'From server setting'}${f && f.shown ? ' · ' + esc(f.shown) : ''}`;
}
function keyDetail(p) {
  const m = KY.msg[p.id];
  const fields = p.fields.map(f => `<label class="kyf"><span>${esc(f.label)} ${f.set ? `<em class="kyset">${f.source === 'studio' ? 'Saved in Studio' : 'From server setting'}${f.shown ? ' · ' + esc(f.shown) : ''}</em>` : '<em>Not set</em>'}</span><input type="${f.secret ? 'password' : 'text'}" autocomplete="off" spellcheck="false" data-ky="${esc(p.id)}" data-f="${esc(f.key)}" placeholder="${esc(f.set ? 'Paste a new value to replace it' : (f.hint || 'Paste here'))}"></label>`).join('');
  const studio = p.fields.some(f => f.source === 'studio');
  return `<p style="margin-top:0">${esc(p.blurb)}</p>
    <h3 class="cph3">What it powers</h3><ul class="ccaps">${p.caps.map(c => `<li class="${c.live ? 'live' : ''}"><span>${c.live ? '✓' : '·'}</span>${esc(c.label)}<em>${esc(c.note || (c.live ? 'in use' : 'coming'))}</em></li>`).join('')}</ul>${p.id === 'google' && p.ready ? `<div style="margin:6px 0 4px"><button type="button" class="sbtn ghost sm2" data-kya="gcheck" data-id="google"${KY.busy ? ' disabled' : ''}>${KY.busy === 'google:gcheck' ? 'Checking…' : 'Check what works on this key'}</button>${KY.gcheck ? `<ul class="ccaps">${Object.entries(KY.gcheck).map(([k, v]) => `<li class="${v.startsWith('✓') ? 'live' : ''}"><span>${v.startsWith('✓') ? '✓' : '✗'}</span>${esc({ writing: 'Writing and image checks', search: 'Google Search answers', voice: 'Voiceovers', embeddings: 'Search by meaning' }[k] || k)}<em>${esc(v.slice(2))}</em></li>`).join('')}</ul>` : ''}</div>` : ''}
    ${p.setup && p.setup.length ? `<h3 class="cph3">Set up</h3><ol class="csetup">${p.setup.map(x => `<li>${esc(x).replace(/\{origin\}(\S*)/g, (m, rest) => `<code>${esc(location.origin)}${rest}</code> <button type="button" class="lnk" data-pa="copy" data-v="${esc(location.origin)}${rest.replace(/[.,;]$/, '')}">Copy</button>`)}</li>`).join('')}</ol>` : ''}
    <h3 class="cph3">Keys</h3>${fields}
    <div class="row" style="display:flex;flex-wrap:wrap;gap:8px;margin-top:14px"><button type="button" class="sbtn${KY.busy === p.id + ':save' ? ' busy' : ''}" data-kya="save" data-id="${esc(p.id)}"${KY.busy ? ' disabled' : ''}>Save</button>${p.testable ? `<button type="button" class="sbtn ghost${KY.busy === p.id + ':test' ? ' busy' : ''}" data-kya="test" data-id="${esc(p.id)}"${KY.busy || !p.ready ? ' disabled' : ''}>Test key</button>` : ''}${studio ? `<button type="button" class="sbtn ghost warn" data-kya="clear" data-id="${esc(p.id)}"${KY.busy ? ' disabled' : ''}>${KY.busy === p.id + ':confirm' ? 'Confirm remove' : 'Remove'}</button>` : ''}<a class="sbtn ghost" href="${esc(p.docs)}" target="_blank" rel="noopener">Get a key ↗</a></div>
    ${m ? `<p class="kymsg ${m.ok ? 'ok' : 'bad'}" role="status">${esc(m.text)}</p>` : ''}
    <p class="note" style="margin-top:16px">${KY.data.persistent ? 'Kept in Google Secret Manager. Studio only shows the last 4 characters, and a new key works straight away.' : 'Keys pasted here last until the server restarts: set INTEGRATIONS_SECRET on Cloud Run to keep them in Secret Manager.'} A key saved here replaces the same key set as a server setting; remove it to go back to the server setting.</p>`;
}
function keyItems() {
  if (!KY.data) return null;
  // API keys get their own ids: the Gemini key is "google", same as the Google account app.
  return KY.data.providers.map((p, i) => ({ id: 'key:' + p.id, name: p.name, on: p.ready, icon: keyIcon(p, i), sub: keySub(p),
    meta: p.caps.map(c => esc(c.label) + (c.live ? '' : ' (' + esc(c.note || 'coming') + ')')).join(' · '), pill: p.ready ? ['Ready', 'sage'] : ['No key', ''], q: p.blurb + ' api key', detail: () => keyDetail(p) }));
}
async function keyAct(a, id) {
  if (a === 'gcheck') { KY.busy = 'google:gcheck'; render(); try { KY.gcheck = await api('POST', '/api/assist/check'); } catch (e) { KY.msg[id] = { ok: false, text: e.message }; } KY.busy = ''; return render(); }
  if (a === 'clear' && KY.busy !== id + ':confirm') { KY.busy = id + ':confirm'; render(); setTimeout(() => { if (KY.busy === id + ':confirm') { KY.busy = ''; render(); } }, 4000); return; }
  const vals = {};
  document.querySelectorAll(`[data-ky="${CSS.escape(id)}"]`).forEach(i => { if (i.value.trim()) vals[i.dataset.f] = i.value.trim(); });
  if (a === 'save' && !Object.keys(vals).length) { KY.msg[id] = { ok: false, text: 'Paste a key first.' }; return render(); }
  KY.busy = id + ':' + a; render();
  try {
    if (a === 'save') { KY.data = await api('PUT', '/api/integrations/' + id, vals); KY.msg[id] = { ok: true, text: 'Saved.' }; }
    if (a === 'clear') { KY.data = await api('DELETE', '/api/integrations/' + id); KY.msg[id] = { ok: true, text: 'Removed.' }; }
    if (a === 'test') { const r = await api('POST', '/api/integrations/' + id + '/test'); KY.msg[id] = r.ok ? { ok: true, text: 'The key works.' } : { ok: false, text: r.error }; }
  } catch (e) { KY.msg[id] = { ok: false, text: e.message }; }
  KY.busy = ''; render();
}

// ---------- events ----------
document.addEventListener('click', e => {
  const k = e.target.closest('[data-kya]'); if (k) return keyAct(k.dataset.kya, k.dataset.id);
  const b = e.target.closest('[data-pj]'); if (!b || b.tagName === 'INPUT' || b.tagName === 'SELECT') return;
  const a = b.dataset.pj;
  if (a === 'filter') { PJ.filter = b.dataset.k; if (b.dataset.k !== 'all') PJ.up = b.dataset.k; return render(); }
  if (a === 'reload') return loadProject(PJ.id);
  if (a === 'gen') { const c = P.D().clients.find(x => x._id === PJ.id); if (window.AMG && c) window.AMG.setClient(c.name); return P.go('gen'); }
  if (a === 'setup') {
    PJ.busy = 'setup'; render();
    return api('POST', '/api/clients/' + encodeURIComponent(PJ.id) + '/setup').then(d => { PJ.data = d; if (d.client) P.upsert('clients', d.client); toast('Folders set up in Drive.'); })
      .catch(err => toast(err.message)).finally(() => { PJ.busy = ''; render(); });
  }
});
document.addEventListener('change', e => {
  const t = e.target;
  if (t.dataset && t.dataset.pj === 'upload') { const l = [...t.files]; t.value = ''; return uploadTo(l); }
  if (t.dataset && t.dataset.pjUp !== undefined) { PJ.up = t.value; render(); }
});
['dragover', 'dragleave', 'drop'].forEach(ev => document.addEventListener(ev, e => {
  const dz = e.target.closest && e.target.closest('#pjdrop'); if (!dz) return;
  e.preventDefault();
  dz.classList.toggle('on', ev === 'dragover');
  if (ev === 'drop') uploadTo(e.dataTransfer.files);
}));

window.AMC.pages.project = pProject;
window.AMC.keyItems = keyItems;
window.AMC.keysData = () => KY.data;
window.AMC.loadKeys = () => { if (!KY.data && !KY.err && !KY.busy) { KY.busy = 'load'; loadKeys().finally(() => { if (KY.busy === 'load') KY.busy = ''; }); } };
})();
