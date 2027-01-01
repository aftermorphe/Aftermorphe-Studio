/* Studio: video projects. A project belongs to a client (or is internal)
   and holds a folder of reusable assets — characters, products, places,
   style frames, reference videos, voices, voiceovers and music — each with
   an @name. Shots are made with Meta's Muse Video 2 or Kling: the prompt mentions
   assets by @name and Studio sends them as references. Finished shots
   become assets too. The storyboard orders shots, adds captions, voiceover,
   music and an end card, and the server renders the final MP4.
   The shot composer is shared with Generate's Video mode (window.AMV).
   Loaded after gen.js. */
'use strict';
{
const P = window.AMP;
const { esc, hd, api, toast, pill, fdt, clientNames } = P;
const $ = q => document.querySelector(q);
const render = () => P.render();
const usd = v => '$' + (+v || 0).toFixed(2);
const enc = encodeURIComponent;

const VP = {
  list: null, caps: null, err: '', clientFilter: '*', newOpen: false, newF: { name: '', client: '', ratio: '9:16', notes: '' },
  id: '', data: null, loadErr: '', tab: 'assets', filter: 'all', upKind: 'Auto', uploading: '', busy: '', rename: '',
  comp: { prompt: '', seconds: 8, ratio: '', after: '', title: '' }, est: null,
  voices: null, vo: { provider: 'eleven', voice: '', text: '', name: 'voiceover', style: '' },
  board: null, dirty: false, rend: null,
};

// Asset kinds, the folder chips they sit under, and their colours.
const GROUPS = [
  ['characters', 'Characters', ['Character'], 'pink'], ['products', 'Products', ['Product'], 'peach'], ['places', 'Places', ['Place'], 'sage'],
  ['style', 'Images & style', ['Style', 'Image'], 'butter'], ['videos', 'Videos', ['Video'], 'lav'], ['voices', 'Voices', ['Voice'], 'sky'],
  ['audio', 'Audio & music', ['Voiceover', 'Music', 'Audio'], 'sky'], ['shots', 'Shots', ['Clip'], 'lav'], ['renders', 'Renders', ['Render'], 'sage'],
];
const KCOL = Object.fromEntries(GROUPS.flatMap(g => g[2].map(k => [k, g[3]])));
const UPKINDS = [['Auto', 'Detect from the file'], ['Character', 'A person or mascot'], ['Product', 'A product shot or angle'], ['Place', 'A location or set'],
  ['Style', 'A look, palette or mood frame'], ['Image', 'Any other picture'], ['Video', 'A reference clip (camera move, action)'], ['Voice', 'Someone speaking (for voice references and cloning)'],
  ['Music', 'A music track'], ['Audio', 'Any other sound']];
const STATUS = { Planning: 'sky', 'In progress': 'butter', Review: 'lav', Delivered: 'sage', Archived: 'bg' };
const SHOT = { Queued: 'sky', Rendering: 'butter', Done: 'sage', Failed: 'pink' };
const DURS = [4, 5, 6, 8, 10, 12, 15, 20, 25, 30];
const isImg = a => /^image\//.test(a.mime || ''), isVid = a => /^video\//.test(a.mime || ''), isAud = a => /^audio\//.test(a.mime || '');
const media = a => '/api/vp/media/' + enc(a._id);
const plural = (n, w) => n + ' ' + w + (n === 1 ? '' : 's');
const clientLabel = c => c ? c : 'Internal (Aftermorphe)';

// ---------- loading ----------
async function loadList() {
  if (VP.busy === 'list') return; VP.busy = 'list';
  VP.listAt = Date.now();
  try { const d = await api('GET', '/api/vp'); VP.list = d.projects || []; VP.caps = d.caps; VP.err = ''; } catch (e) { VP.err = e.message; }
  VP.busy = ''; if (['vp', 'vproj', 'gen'].includes(P.page())) render();
}
async function loadProj(id, quiet) {
  if (VP.id !== id) { VP.id = id; VP.data = null; VP.board = null; VP.dirty = false; VP.est = null; VP.comp = { prompt: '', seconds: 8, ratio: '', after: '', title: '' }; VP.rend = null; }
  VP.loadErr = '';
  if (!quiet) render();
  try {
    const d = await api('GET', '/api/vp/' + enc(id));
    if (VP.id !== id) return;
    d.assets = d.assets || []; d.shots = d.shots || [];
    VP.data = d; VP.caps = d.caps;
    if (!VP.dirty) VP.board = parseBoard(d.project.board);
    if (!VP.comp.ratio) VP.comp.ratio = d.project.ratio || '9:16';
  } catch (e) { VP.loadErr = e.message; }
  if (['vp', 'vproj', 'gen'].includes(P.page())) render();
}
function parseBoard(s) {
  let b = {}; try { b = JSON.parse(s || '{}') || {}; } catch (_) { }
  return Object.assign({ items: [], captions: true, clipVolume: 1 }, b, { items: b.items || [] });
}
const proj = () => VP.data && VP.data.project;
const KORDER = GROUPS.flatMap(g => g[2]);
const assets = () => (VP.data && VP.data.assets) || [];
const sorted = list => list.slice().sort((a, b) => KORDER.indexOf(a.kind) - KORDER.indexOf(b.kind) || String(a.name).localeCompare(String(b.name)));
const shots = () => ((VP.data && VP.data.shots) || []).filter(x => !x.hidden);
const assetById = id => assets().find(a => a._id === id);

// ---------- the projects list ----------
function pVP() {
  if ((!VP.list && !VP.err) || (VP.list && Date.now() - (VP.listAt || 0) > 20000)) loadList();
  const add = `<button type="button" class="sbtn" data-vp="new">+ New project</button>`;
  let h = hd('Projects', 'video', 'Ads, reels and films per client: assets with @names, shots made with Muse Video or Kling, and a storyboard that renders the final video.', add);
  if (VP.err) return h + `<div class="spanel"><p>${esc(VP.err)}</p><button type="button" class="sbtn ghost" data-vp="reload">Try again</button></div>`;
  if (!VP.list) return h + '<p class="sempty">Loading projects…</p>';
  h += setupNotes();
  if (VP.newOpen) h += newForm();
  const all = VP.list, names = [...new Set(all.map(p => p.client || ''))];
  const shown = VP.clientFilter === '*' ? all : all.filter(p => (p.client || '') === VP.clientFilter);
  h += `<div class="pjbar"><div class="pjchips" role="group" aria-label="Client"><button type="button" data-vp="cf" data-c="*" aria-pressed="${VP.clientFilter === '*'}">All <span>${all.length}</span></button>${names.map(c => `<button type="button" data-vp="cf" data-c="${esc(c)}" aria-pressed="${VP.clientFilter === c}">${esc(clientLabel(c))} <span>${all.filter(p => (p.client || '') === c).length}</span></button>`).join('')}</div></div>`;
  if (!shown.length) return h + `<div class="spanel"><p class="sempty">${all.length ? 'No projects for this client.' : 'No projects yet. Start one for a client, or an internal one for Aftermorphe.'}</p></div>`;
  const D = P.D(), pa = D.passets || [], cl = D.clips || [];
  return h + `<div class="vpgrid">${shown.map(p => {
    const as = pa.filter(a => a.project === p._id), cover = as.find(a => ['Character', 'Product', 'Place', 'Style', 'Image'].includes(a.kind) && a.file);
    const n = cl.filter(c => c.project === p._id).length, spent = cl.filter(c => c.project === p._id && c.status !== 'Failed').reduce((s, c) => s + (+c.cost || 0), 0);
    return `<button type="button" class="vpcard" data-vp="open" data-id="${esc(p._id)}"><span class="vpcover">${cover ? `<img src="/api/images/thumb/${esc(cover.file)}?w=480" alt="" loading="lazy" onerror="this.remove()">` : `<span class="vpratio">${esc(p.ratio || '9:16')}</span>`}</span>
      <span class="vpmeta"><b>${esc(p.name)}</b><small>${esc(clientLabel(p.client))}</small><span class="vprow">${pill(p.status || 'Planning', STATUS[p.status] || 'sky')}<small>${as.length} asset${as.length === 1 ? '' : 's'} · ${n} shot${n === 1 ? '' : 's'}${spent ? ' · ' + usd(spent) : ''}</small></span></span></button>`;
  }).join('')}</div>`;
}

function setupNotes() {
  const c = VP.caps; if (!c) return '';
  const miss = [];
  if (!c.google) miss.push('connect Google (assets live in Drive)');
  if (!c.muse && !c.kling) miss.push('add your Meta Muse or Kling key in Connections to make shots');
  if (!c.render) miss.push('this server has no ffmpeg yet, so final renders are off until the next deploy');
  return miss.length ? `<p class="adminnote">To use everything: ${esc(miss.join('; '))}.</p>` : '';
}

function newForm() {
  const f = VP.newF, ratios = (VP.caps && VP.caps.ratios) || ['9:16', '16:9', '1:1'];
  return `<div class="spanel"><h2>New project</h2><div class="dform">
    <label>Name<input data-vpf="name" value="${esc(f.name)}" maxlength="120" placeholder="e.g. Diwali launch reel"></label>
    <label>Client<select data-vpf="client"><option value="">Internal (Aftermorphe)</option>${clientNames().map(n => `<option${n === f.client ? ' selected' : ''}>${esc(n)}</option>`).join('')}</select></label>
    <label>Aspect ratio<select data-vpf="ratio">${ratios.map(r => `<option${r === f.ratio ? ' selected' : ''}>${esc(r)}</option>`).join('')}</select></label>
    <label class="full">Brief<textarea data-vpf="notes" maxlength="8000" placeholder="What it's for, the story, tone, must-haves">${esc(f.notes)}</textarea></label></div>
    <div class="vpacts"><button type="button" class="sbtn${VP.busy === 'create' ? ' busy' : ''}" data-vp="create"${VP.busy ? ' disabled' : ''}>${VP.busy === 'create' ? 'Creating…' : 'Create project'}</button><button type="button" class="sbtn ghost" data-vp="new">Cancel</button>
    <span class="note">Creates its folder in Drive: ${esc(clientLabel(f.client))} / 08 Video projects / ${esc(f.name || 'name')}</span></div></div>`;
}

// ---------- one project ----------
function pVProj() {
  const id = P.arg();
  if (VP.id !== id || (!VP.data && !VP.loadErr && VP.busy !== 'load')) { VP.busy = 'load'; loadProj(id).finally(() => { if (VP.busy === 'load') VP.busy = ''; }); }
  const back = `<button type="button" class="sbtn ghost" data-pa="go" data-p="vp">← Projects</button>`;
  if (VP.loadErr) return hd('Project', '', '', back) + `<div class="spanel"><p>${esc(VP.loadErr)}</p><button type="button" class="sbtn ghost" data-vp="reloadp">Try again</button></div>`;
  const p = proj();
  if (!p || VP.id !== id) return hd('Project', '', '', back) + '<p class="sempty">Loading the project…</p>';
  const st = `<select class="vpsel" data-vp-status aria-label="Status">${['Planning', 'In progress', 'Review', 'Delivered', 'Archived'].map(s => `<option${s === (p.status || 'Planning') ? ' selected' : ''}>${s}</option>`).join('')}</select>`;
  const drive = VP.data.folderLink ? `<a class="sbtn ghost" href="${esc(VP.data.folderLink)}" target="_blank" rel="noopener">Drive folder ↗</a>` : '';
  const spent = shots().filter(s => s.status !== 'Failed').reduce((a, s) => a + (+s.cost || 0), 0);
  let h = hd(esc(clientLabel(p.client)), esc(p.name), `${esc(p.ratio || '9:16')} · ${plural(assets().length, 'asset')} · ${plural(shots().length, 'shot')}${spent ? ' · ' + usd(spent) + ' on video' : ''}`, back + st + drive);
  h += setupNotes();
  if (p.notes) h += `<details class="spanel vpbrief"><summary>Brief</summary><p>${esc(p.notes).replace(/\n/g, '<br>')}</p></details>`;
  const tabs = [['assets', 'Assets', assets().length], ['shots', 'Shots', shots().length], ['voices', 'Voices'], ['board', 'Storyboard & render']];
  h += `<div class="sseg vptabs" role="group" aria-label="Project sections">${tabs.map(([k, l, n]) => `<button type="button" data-vp="tab" data-t="${k}" aria-pressed="${VP.tab === k}">${l}${n != null ? ` <span class="vpn">${n}</span>` : ''}</button>`).join('')}</div>`;
  if (VP.tab === 'assets') h += assetsTab();
  if (VP.tab === 'shots') h += shotsView(false);
  if (VP.tab === 'voices') h += voicesTab();
  if (VP.tab === 'board') h += boardTab();
  return h;
}

// ---------- assets ----------
function thumb(a, size) {
  if (isImg(a) && a.file) return `<img src="/api/images/thumb/${esc(a.file)}?w=${size || 480}" alt="" loading="lazy" onerror="this.src='${media(a)}'">`;
  if (isVid(a)) return `<video src="${media(a)}" poster="/api/vp/poster/${esc(a._id)}" preload="none" muted playsinline controls></video>`;
  if (isAud(a)) return `<span class="vpaud"><span class="vpwave" aria-hidden="true"></span><audio src="${media(a)}" preload="none" controls></audio></span>`;
  return '';
}

function assetsTab() {
  const list = assets();
  const chips = [['all', 'All', list.length]].concat(GROUPS.map(g => [g[0], g[1], list.filter(a => g[2].includes(a.kind)).length]).filter(x => x[2] || ['characters', 'products', 'places'].includes(x[0])));
  const g = GROUPS.find(x => x[0] === VP.filter), shown = g ? list.filter(a => g[2].includes(a.kind)) : list;
  const up = `<div class="pjup"><label class="note" for="vpKind">Upload as</label><select id="vpKind" data-vp-kind>${UPKINDS.map(([k, d]) => `<option value="${k}"${VP.upKind === k ? ' selected' : ''} title="${esc(d)}">${k === 'Auto' ? 'Detect' : k}</option>`).join('')}</select>
    <label class="sbtn${VP.uploading ? ' busy' : ''}">${VP.uploading ? esc(VP.uploading) : '+ Upload'}<input type="file" multiple hidden data-vp-up accept="image/png,image/jpeg,image/webp,image/gif,video/mp4,video/quicktime,audio/mpeg,audio/wav,audio/x-wav,audio/mp4"${VP.uploading ? ' disabled' : ''}></label>
    <button type="button" class="sbtn ghost" data-vp="fromgen">From Generate</button></div>`;
  let h = `<div class="spanel"><div class="pjbar"><div class="pjchips" role="group" aria-label="Folder">${chips.map(([k, l, n]) => `<button type="button" data-vp="filter" data-k="${k}" aria-pressed="${VP.filter === k}">${esc(l)} <span>${n}</span></button>`).join('')}</div>${up}</div>
    <div class="drop small" id="vpdrop">Drop pictures, videos or audio here. Each gets an @name you can use in shot prompts.</div>`;
  if (!shown.length) return h + `<p class="sempty">${list.length ? 'Nothing here yet.' : 'Start with the cast and products: upload a few clear pictures of each character (front, side) and each product angle. Then add places, a reference video for camera moves, and a 10–12 second voice sample.'}</p></div>`;
  return h + `<div class="vpassets">${sorted(shown).map(assetCard).join('')}</div></div>`;
}

function assetCard(a) {
  const ren = VP.rename === a._id;
  const name = ren ? `<span class="vpren"><span>@</span><input data-vp-rename="${esc(a._id)}" value="${esc(a.name)}" maxlength="40" aria-label="New name" autofocus><button type="button" class="sbtn sm2" data-vp="rename-save" data-id="${esc(a._id)}">Save</button></span>`
    : `<button type="button" class="vpname" data-vp="rename" data-id="${esc(a._id)}" title="Rename">@${esc(a.name)}</button>`;
  const secs = a.seconds ? ` · ${(+a.seconds).toFixed(+a.seconds < 10 ? 1 : 0)} s` : '';
  const extra = a.kind === 'Voice' ? (a.voice ? `<small class="vpok">Cloned in ElevenLabs</small>` : '') : '';
  return `<div class="vpasset"><span class="vpvis">${thumb(a)}</span><span class="vpameta">${name}<span class="vprow">${pill(a.kind, KCOL[a.kind])}<small>${esc((a.source || '') + secs)}</small></span>${a.note ? `<small class="vpnote" title="${esc(a.note)}">${esc(a.note)}</small>` : ''}${extra}
    <span class="vprow vpbtns"><button type="button" class="lnk" data-vp="use" data-n="${esc(a.name)}">Use in a shot</button>${a.kind !== 'Render' && a.kind !== 'Clip' ? `<button type="button" class="lnk" data-vp="note" data-id="${esc(a._id)}">Describe</button>` : ''}<button type="button" class="lnk warn" data-vp="rm" data-id="${esc(a._id)}">${VP.busy === 'rm:' + a._id ? 'Sure?' : 'Remove'}</button></span></span></div>`;
}

async function uploadFiles(list, kind) {
  list = [...(list || [])]; if (!list.length || VP.uploading) return [];
  const made = [];
  const big = list.find(f => f.size > 2 * 1024 * 1048576); if (big) return toast(big.name + ' is over 2 GB.');
  let done = 0;
  for (const f of list) {
    const label = pct => `Uploading ${list.length > 1 ? (done + 1) + ' of ' + list.length + ' · ' : ''}${pct}%`;
    VP.uploading = label(0); render();
    try {
      // from the prompt bar: named @Image1, @Image2…
      const out = await P.bigUpload(f, { target: 'vp', project: VP.id, kind: kind || VP.upKind, numbered: !!kind },
        pct => { if (VP.uploading !== label(pct)) { VP.uploading = label(pct); render(); } });
      if (out.asset) { if (!VP.data.assets.some(a => a._id === out.asset._id)) VP.data.assets.push(out.asset); made.push(out.asset); }
      done++;
    } catch (e) { toast(e.message); break; }
  }
  VP.uploading = '';
  if (done && !kind) { toast(`Added ${done} asset${done === 1 ? '' : 's'}. Rename them to something you'll type, like @maya or @bottle.`); loadProj(VP.id, true); }
  render();
  return made;
}

// Paste or drop pictures, videos or audio into the shot prompt: each is
// uploaded to the project as an asset and its @name typed where the cursor
// was, like references in Image mode.
const MEDIA = /^(image\/(png|jpeg|webp|gif)|video\/(mp4|quicktime)|audio\/(mpeg|mp3|wav|x-wav|wave|mp4|x-m4a))$/;
async function addToPrompt(files) {
  files = [...(files || [])].filter(f => MEDIA.test(f.type));
  if (!files.length || !VP.id) return false;
  const t = $('#vpPrompt'), at = t ? t.selectionStart : VP.comp.prompt.length, end = t ? t.selectionEnd : at;
  if (t) VP.comp.prompt = t.value;
  const before = VP.comp.prompt.slice(0, at), after = VP.comp.prompt.slice(end);
  const made = await uploadFiles(files, 'Auto');
  if (!made.length) return true;
  const ins = (before && !/\s$/.test(before) ? ' ' : '') + made.map(a => '@' + a.name).join(' ') + ' ';
  VP.comp.prompt = before + ins + after;
  render();
  const n = $('#vpPrompt'); if (n) { n.focus(); n.setSelectionRange(before.length + ins.length, before.length + ins.length); }
  estimateSoon();
  toast(made.length === 1 ? `Added @${made[0].name} to the project. Click its name on the Assets tab to rename it.` : `Added ${made.map(a => '@' + a.name).join(', ')} to the project.`);
  return true;
}
document.addEventListener('paste', e => {
  const t = e.target; if (!t || t.id !== 'vpPrompt') return;
  const files = [...(e.clipboardData && e.clipboardData.files || [])].filter(f => MEDIA.test(f.type));
  if (!files.length) return;
  e.preventDefault(); addToPrompt(files);
});
['dragover', 'drop'].forEach(ev => document.addEventListener(ev, e => {
  const bar = e.target.closest && e.target.closest('.vpbar'); if (!bar) return;
  e.preventDefault(); if (ev === 'drop') addToPrompt(e.dataTransfer.files);
}));

function fromGenModal() {
  const p = proj(), D = P.D(), mine = String(p.client || '').toLowerCase();
  const gens = (D.gens || []).filter(g => !g.hidden && String(g.client || '').toLowerCase() === mine).slice(0, 12);
  const have = new Set(assets().map(a => a.file));
  const ids = g => String(g.files || '').split('\n').map(l => (l.match(/\/d\/([\w-]+)|[?&]id=([\w-]+)/) || [])).map(m => m[1] || m[2]).filter(Boolean);
  const items = gens.flatMap(g => ids(g).map(id => ({ id, g }))).filter(x => !have.has(x.id)).slice(0, 36);
  $('#sform').innerHTML = `<h3>Add from Generate</h3><p class="note" style="grid-column:1/-1;margin:0">Images generated for ${esc(clientLabel(p.client))}. They're added as assets; the files stay where they are in Drive.</p>
    ${items.length ? `<div class="vppick">${items.map(x => `<label><input type="checkbox" value="${esc(x.id)}" data-vp-pick><img src="/api/images/thumb/${esc(x.id)}?w=240" alt="" loading="lazy"><small>${esc(x.g.title || '')}</small></label>`).join('')}</div>
    <label>Add as<select id="vpPickKind">${['Product', 'Character', 'Place', 'Style', 'Image'].map(k => `<option>${k}</option>`).join('')}</select></label>` : '<p class="sempty" style="grid-column:1/-1">Nothing new to add. Generate images for this client first.</p>'}
    <div class="row">${items.length ? '<button type="button" class="sbtn" data-vp="import">Add selected</button>' : ''}<button type="button" class="sbtn ghost" data-pa="mclose">Close</button></div>`;
  $('#smodal').hidden = false;
}

// ---------- shots (Muse Video 2 and Kling) ----------
// Same layout as Generate's Image mode: the history of shots, and the prompt
// bar docked at the bottom with the referenced assets as tiles and pills for
// the settings.
const IC = {
  rect: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="6" width="18" height="12" rx="2"/></svg>',
  clock: '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="8"/><path d="M12 8v4l3 2"/></svg>',
  chain: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1"/><path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/></svg>',
  sliders: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h10M18 7h2M4 17h4M12 17h8"/><circle cx="16" cy="7" r="2"/><circle cx="10" cy="17" r="2"/></svg>',
  at: '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8"/></svg>',
  plus: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg>',
  up: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 19V5M5 12l7-7 7 7"/></svg>',
  film: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3.5" y="5" width="17" height="14" rx="2.5"/><path d="M7.5 5v14M16.5 5v14"/></svg>',
  check: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m5 12 5 5 9-10"/></svg>',
  upload: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 16V4M7 9l5-5 5 5"/><path d="M4 16v3a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-3"/></svg>',
};
const museLogo = '<span class="glogo" title="Meta"><img src="/studio/logos/meta.svg" alt="" onerror="this.remove()"><b aria-hidden="true">M</b></span>';
const klingLogo = '<span class="glogo" title="Kling"><b aria-hidden="true">K</b></span>';
// The video models, as the server lists them. Shots from before there was a
// choice have no model: they're Muse's.
const isMuse = id => !id || id === 'muse';
const perSec = n => '$' + (+n || 0).toFixed(3).replace(/0$/, '');
function vmodel(id) {
  const c = VP.caps || {};
  if (isMuse(id)) return { id: 'muse', name: 'Muse Video 2', by: 'Meta', logo: museLogo, ready: !!c.muse, min: c.minSeconds || 4, max: c.maxSeconds || 30, pps: c.pricePerSecond || .08, sub: '720p · up to 20 images, 5 videos and 5 audio clips as references' };
  const m = (c.klingModels || []).find(x => x.id === id) || { id, name: 'Kling', resolution: '', minSeconds: 3, maxSeconds: 30, pricePerSecond: 0 };
  return { id, name: m.name, by: 'Kling', logo: klingLogo, ready: !!c.kling, min: m.minSeconds, max: m.maxSeconds, pps: m.pricePerSecond, frames: m.imageUse === 'frames', draft: m.draft,
    sub: m.resolution + ' · ' + (m.imageUse === 'frames' ? 'pictures: opening and closing frame' : `up to ${m.maxImages} reference pictures`) + (m.draft ? ' · finish in 1080p later' : '') };
}
const allModels = () => ['muse', ...((VP.caps || {}).klingModels || []).map(m => m.id)].map(vmodel);
// The chosen model, or the first one with a key.
const curModel = () => vmodel(VP.comp.model || (allModels().find(m => m.ready) || {}).id);
function setModel(id) {
  VP.comp.model = id; const m = vmodel(id);
  VP.comp.seconds = Math.min(m.max, Math.max(m.min, +VP.comp.seconds || 8));
  if (!isMuse(id)) VP.comp.after = '';
}
const vpill = (p, icon, label) => `<button type="button" class="gpill${VP.pop === p ? ' on' : ''}" data-vp="pop" data-p="${p}" aria-haspopup="true" aria-expanded="${VP.pop === p}">${icon}<span>${label}</span></button>`;
const vopt = (k, v, label, cur, sub, lead) => `<button type="button" class="gopt" data-vp="set" data-k="${k}" data-v="${esc(v)}" aria-pressed="${String(cur) === String(v)}">${lead || ''}<span><b>${esc(label)}</b>${sub ? `<small>${esc(sub)}</small>` : ''}</span>${String(cur) === String(v) ? `<i>${IC.check}</i>` : ''}</button>`;
const RDESC = { '9:16': 'Reels, Stories, Shorts', '16:9': 'YouTube, landscape', '1:1': 'Square feed', '4:3': 'Classic', '3:4': 'Portrait', '21:9': 'Cinematic' };

// A reference tile above the prompt, with × to take it out of the prompt
// (the asset stays in the project).
const refTile = a => `<span class="vpref"><button type="button" class="gref2" data-vp="pop" data-p="assets" title="@${esc(a.name)} · ${esc(a.kind)}">${isImg(a) && a.file ? `<img src="/api/images/thumb/${esc(a.file)}?w=160" alt="">` : isVid(a) ? `<img src="/api/vp/poster/${esc(a._id)}" alt="" onerror="this.replaceWith(Object.assign(document.createElement('span'),{className:'vpreficon',textContent:'▶'}))">` : `<span class="vpreficon">♪</span>`}<span class="gtag">@${esc(a.name)}</span></button><button type="button" class="vprefx" data-vp="unref" data-n="${esc(a.name)}" aria-label="Remove @${esc(a.name)} from the prompt" title="Remove from the prompt">×</button></span>`;

// removeName takes every mention of @name out of the prompt.
function removeName(n) {
  const t = $('#vpPrompt'); if (t) VP.comp.prompt = t.value;
  const safe = n.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  VP.comp.prompt = VP.comp.prompt.replace(new RegExp('(^|[^A-Za-z0-9_.@])@' + safe + '(?![A-Za-z0-9_-])[ \\t]?', 'gi'), '$1').replace(/[ \t]{2,}/g, ' ').replace(/^ +/, '');
  render(); estimateSoon();
  const n2 = $('#vpPrompt'); if (n2) n2.focus();
}

// The assets the prompt mentions, in order.
function mentioned() {
  const names = [], re = /(^|[^A-Za-z0-9_.@])@([A-Za-z][A-Za-z0-9_-]{0,39})\b/g; let m;
  while ((m = re.exec(VP.comp.prompt))) { const n = m[2].toLowerCase(); if (!names.includes(n)) names.push(n); }
  return names.map(n => assets().find(a => String(a.name).toLowerCase() === n)).filter(Boolean);
}

function vpopover(inGen) {
  const p = VP.pop; if (!p) return '';
  const c = VP.comp, caps = VP.caps || {}, pr = proj(), M = curModel();
  let h = '';
  if (p === 'model') h = `<h4>Model</h4>` + allModels().map(m => vopt('model', m.id, m.name, M.id, `${m.by} · ${m.min}–${m.max} s · ${perSec(m.pps)} a second · ${m.sub}${m.ready ? '' : ' · add its key in Connections'}`, m.logo)).join('') + '<p class="gpnote">All of them make sound.</p>';
  if (p === 'ratio') h = `<h4>Aspect ratio</h4>` + (M.frames ? '<p class="gpnote">With an opening-frame picture, the video takes that picture’s shape instead.</p>' : '') + (caps.ratios || ['9:16']).map(r => vopt('ratio', r, r, c.ratio || pr.ratio, RDESC[r])).join('');
  if (p === 'seconds') {
    const mn = M.min, mx = M.max, pps = M.pps;
    h = `<h4>Length</h4><div class="vplen"><b id="vpLenV">${+c.seconds} seconds · ${usd(+c.seconds * pps)}</b>
      <input type="range" min="${mn}" max="${mx}" step="1" value="${+c.seconds}" data-vp-len aria-label="Shot length in seconds">
      <span class="vplenax"><small>${mn} s</small><small>${mx} s</small></span></div>
      <p class="gpnote">${esc(M.name)} makes ${mn} to ${mx} seconds a shot. Around 10 seconds keeps characters most consistent${isMuse(M.id) ? '; for longer films, chain shots with “Continue from”' : ''}. ${M.by} charges ${perSec(pps)} a second.</p>`;
  }
  if (p === 'after') {
    const done = shots().filter(s => s.status === 'Done');
    h = `<h4>Continue from</h4><p class="gpnote">Starts from the last frame of a finished shot. Write “Continue seamlessly…” or “Hard cut to…” in the prompt.</p>` + vopt('after', '', 'A new shot', c.after) + done.map(s => vopt('after', s._id, s.title, c.after, `${+s.seconds || 0} s · ${String(s.prompt || '').slice(0, 70)}`)).join('');
  }
  if (p === 'assets') {
    const list = sorted(assets().filter(a => a.kind !== 'Render'));
    h = `<h4>Project assets</h4><p class="gpnote">Click to put its @name in the prompt.</p>` + (list.length ? list.map(a => `<button type="button" class="gopt" data-vp="ins" data-n="${esc(a.name)}">${isImg(a) && a.file ? `<img class="vpoimg" src="/api/images/thumb/${esc(a.file)}?w=96" alt="">` : `<span class="vpoimg vpoic">${isVid(a) ? '▶' : '♪'}</span>`}<span><b>@${esc(a.name)}</b><small>${esc(a.kind + (a.note ? ' · ' + a.note : ''))}</small></span></button>`).join('') : '<p class="gpnote">No assets yet. Upload pictures, videos or a voice sample.</p>')
      + `<div class="gprow"><label class="sbtn ghost sm2">Upload<input type="file" multiple hidden data-vp-up accept="image/png,image/jpeg,image/webp,image/gif,video/mp4,audio/mpeg,audio/wav,audio/x-wav"></label>${inGen ? `<button type="button" class="sbtn ghost sm2" data-vp="open" data-id="${esc(VP.id)}">Open project</button>` : ''}</div>`;
  }
  if (p === 'project') {
    const list = (VP.list || []).filter(x => x.status !== 'Archived');
    h = `<h4>Project</h4><p class="gpnote">Shots and their assets are kept per project, in the client's Drive folder.</p>` + list.map(x => vopt('project', x._id, x.name, VP.id, clientLabel(x.client))).join('') + `<div class="gprow"><button type="button" class="sbtn ghost sm2" data-pa="go" data-p="vp">All projects</button><button type="button" class="sbtn ghost sm2" data-vp="newgo">+ New project</button></div>`;
  }
  return h ? `<div class="gpop gpop-${p === 'project' ? 'settings' : p}" role="dialog" aria-label="Options">${h}</div>` : '';
}

function composer(inGen) {
  const p = proj(), c = VP.comp, M = curModel();
  const refs = mentioned().map(refTile).join('');
  const add = `<button type="button" class="gadd2" data-vp="pop" data-p="assets">${IC.at}<span>Assets</span></button><label class="gadd2">${IC.upload}<span>${VP.uploading ? 'Uploading…' : 'Upload'}</span><input type="file" multiple hidden data-vp-up accept="image/png,image/jpeg,image/webp,image/gif,video/mp4,audio/mpeg,audio/wav,audio/x-wav"${VP.uploading ? ' disabled' : ''}></label>`;
  const after = c.after && shots().find(s => s._id === c.after);
  const est = VP.est, cost = est && est.ok ? usd(est.cost) : usd(+c.seconds * M.pps);
  const err = c.prompt.trim() && est && !est.ok ? `<p class="vpbarerr" id="vpEst">${esc(est.error)}</p>` : `<p class="vpbarerr" id="vpEst" hidden></p>`;
  const go = VP.busy === 'shoot' ? `<span class="ggo2 busy">…</span>`
    : `<button type="button" class="ggo2" data-vp="shoot" aria-label="Make shot" title="${M.ready ? 'Make shot (asks first, shows the cost)' : `Add your ${isMuse(M.id) ? 'Meta Muse' : 'Kling'} key in Connections`}"${M.ready ? '' : ' disabled'}>${IC.up}</button>`;
  return `<div class="gbar vpbar" id="gbar">${vpopover(inGen)}
  <div class="gbar-top"><div class="gbar-refs">${refs}${add}</div>
  <div class="gbar-tr">${inGen ? `<button type="button" class="gpill${VP.pop === 'project' ? ' on' : ''}" data-vp="pop" data-p="project" title="Project">${IC.film}<span>${esc(p.name)}</span></button>` : ''}<button type="button" class="gpill gsq${VP.pop === 'assets' ? ' on' : ''}" data-vp="pop" data-p="assets" aria-label="Project assets">${IC.sliders}</button></div></div>
  <div class="vpta"><textarea class="gbar-in" id="vpPrompt" data-vp-prompt maxlength="20000" rows="2" aria-label="Shot prompt" placeholder="Describe the shot. Type @ for assets, or paste images, videos and voice clips: Maya from @maya picks up @bottle on a foggy balcony…">${esc(c.prompt)}</textarea><div class="vpac" id="vpAc" hidden></div></div>
  ${err}
  <div class="gbar-bot">${vpill('model', M.logo, esc(M.name))}${vpill('ratio', IC.rect, esc(c.ratio || p.ratio || '9:16'))}${vpill('seconds', IC.clock, +c.seconds + 's')}${isMuse(M.id) ? vpill('after', IC.chain, after ? 'After ' + esc(after.title) : 'New shot') : ''}
  <span class="gsp"></span><span class="gspend" title="Estimated cost of this shot">${IC.film}<span id="vpCost">${cost}</span></span>${go}</div></div>`;
}

function shotEntry(s) {
  const a = s.asset && assetById(s.asset), pend = s.status === 'Queued' || s.status === 'Rendering';
  const vis = a ? `<span class="gthumb vpgthumb r${esc(String(s.ratio || '9:16').replace(':', 'x'))}"><video src="${media(a)}" poster="/api/vp/poster/${esc(a._id)}" preload="none" controls playsinline></video></span>`
    : `<span class="gthumb gthumb-x vpgthumb r${esc(String(s.ratio || '9:16').replace(':', 'x'))}">${s.status === 'Failed' ? 'Failed' : `<b data-shot-prog="${esc(s._id)}">${shotPct(s)}%</b>`}</span>`;
  const M = vmodel(s.model), until = s.draft ? Date.parse(s.draftUntil || '') : 0;
  const final = s.draft && shots().find(x => x.from === s._id && x.status !== 'Failed');
  const canFinish = s.status === 'Done' && s.draft && !final && !(until < Date.now());
  let refs = {}; try { refs = JSON.parse(s.refs || '{}'); } catch (_) { }
  const names = [].concat(refs.images || [], refs.videos || [], refs.audios || []);
  const chips = [
    `<span class="gchip2">${M.logo}${esc(M.name)}</span>`,
    `<span class="gchip2">${esc(s.status)}</span>`,
    `<span class="gchip2">${+s.seconds || 0}s</span>`, `<span class="gchip2">${esc(s.ratio || '')}</span>`,
    s.status !== 'Failed' ? `<span class="gchip2">${usd(s.cost)}</span>` : '',
    canFinish && until ? `<span class="gchip2">finish by ${esc(fdt(new Date(until).toISOString().slice(0, 10)))}</span>` : '',
    s.after ? `<span class="gchip2">${IC.chain}after ${esc((shots().find(x => x._id === s.after) || {}).title || 'a shot')}</span>` : '',
    ...names.map(n => `<span class="gchip2">${IC.at}${esc((assets().find(a => String(a.name).toLowerCase() === String(n).toLowerCase()) || { name: n }).name)}</span>`),
  ].join('');
  const t = s.at ? new Date(s.at) : null, time = t && !isNaN(t) ? t.toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit', hour12: false }) : '';
  const live = pend ? `<p class="note" style="margin:0" data-shot-phase="${esc(s._id)}">${esc(shotPhase(s))}</p><div class="gpbar" role="progressbar" aria-label="Progress" aria-valuemin="0" aria-valuemax="100"><i data-shot-bar="${esc(s._id)}" style="width:${shotPct(s)}%"></i></div>` : '';
  return `<article class="gent${pend ? ' glive' : ''}"><div class="gent-imgs n1">${vis}</div><div class="gent-meta"><p class="gent-txt"><b>${esc(s.title || 'Shot')}</b> · ${esc(s.prompt || '')}</p>${live}${s.error || s._warning ? `<p class="vperr" style="margin:0">${esc(s.error || ('Checking with ' + M.by + ': ' + s._warning))}</p>` : ''}<div class="gchips2">${chips}</div>
  <div class="gent-acts">${time ? `<span class="note">${time}</span>` : ''}<button type="button" class="gtxt" data-vp="again" data-id="${esc(s._id)}">Reuse prompt</button>${canFinish ? `<button type="button" class="gtxt" data-vp="final" data-id="${esc(s._id)}">Finish in 1080p</button>` : ''}${s.status === 'Done' ? `<button type="button" class="gtxt" data-vp="cont" data-id="${esc(s._id)}">Continue from it</button><button type="button" class="gtxt" data-vp="toboard" data-id="${esc(s.asset)}">Add to storyboard</button>${s.file ? `<a class="gtxt" href="https://drive.google.com/file/d/${esc(s.file)}/view" target="_blank" rel="noopener">Drive ↗</a>` : ''}` : ''}${pend ? `<button type="button" class="gtxt" data-vp="check">Check now</button>` : ''}<button type="button" class="gtxt gdel" data-vp="sdel" data-id="${esc(s._id)}">Delete</button></div></div></article>`;
}

// Progress while a shot renders. Meta reports a percentage only now and then
// (often 0 until near the end) and Kling never does, so between reports the bar follows the time
// a shot of this length usually takes: about a minute plus 6 s per second.
const since = s => { const t = Date.parse(s.at || ''); return isNaN(t) ? 0 : Math.max(0, (Date.now() - t) / 1000); };
function shotPct(s) {
  const typical = 60 + 6 * (+s.seconds || 10), el = since(s);
  const est = 95 * (1 - Math.exp(-1.6 * el / typical));
  return Math.min(99, Math.round(Math.max(+s.progress || 0, est)));
}
function shotPhase(s) {
  const el = Math.round(since(s)), m = Math.floor(el / 60), t = m + ':' + String(el % 60).padStart(2, '0');
  const typical = Math.round((60 + 6 * (+s.seconds || 10)) / 60);
  return (s.status === 'Queued' ? `Waiting in ${vmodel(s.model).by}’s queue` : `${vmodel(s.model).name} is rendering`) + ` · ${t} · usually about ${typical} min for ${+s.seconds || 10} s`;
}
setInterval(() => {
  if (!VP.data || !['vproj', 'gen'].includes(P.page())) return;
  for (const s of shots()) {
    if (s.status !== 'Queued' && s.status !== 'Rendering') continue;
    const id = CSS.escape(s._id), pct = shotPct(s) + '%';
    const a = document.querySelector(`[data-shot-prog="${id}"]`); if (a) a.textContent = pct;
    const b = document.querySelector(`[data-shot-bar="${id}"]`); if (b) b.style.width = pct;
    const c = document.querySelector(`[data-shot-phase="${id}"]`); if (c) c.textContent = shotPhase(s);
  }
}, 1000);

function shotHistory() {
  const L = shots(); let body = '', day = '';
  for (const s of L) {
    const d = s.created ? fdt(s.created) : '';
    if (d !== day) { body += `<h3 class="gday">${esc(d)}</h3>`; day = d; }
    body += shotEntry(s);
  }
  return `<section class="ghist" aria-label="Shots"><div class="ghist-hd"><h2>Shots</h2><span class="note">${L.length ? plural(L.length, 'shot') + ' · ' + usd(L.filter(s => s.status !== 'Failed').reduce((a, s) => a + (+s.cost || 0), 0)) : ''}</span></div>
  ${L.length ? body : '<p class="sempty">No shots yet. Describe one below, mention your assets with @, and press the arrow. Most take a few minutes.</p>'}</section>`;
}
const shotsView = inGen => `<div class="gwrap">${shotHistory()}${composer(inGen)}</div>`;
const shotList = shotHistory;

// @name suggestions under the prompt, without re-rendering the page.
function suggest(t) {
  const box = $('#vpAc'); if (!box) return;
  const m = /(^|[^A-Za-z0-9_.@])@([a-z0-9_-]*)$/i.exec(t.value.slice(0, t.selectionStart));
  if (!m) { box.hidden = true; return; }
  const q = m[2].toLowerCase(), list = assets().filter(a => a.kind !== 'Render' && String(a.name).toLowerCase().startsWith(q)).slice(0, 8);
  if (!list.length) { box.hidden = true; return; }
  box.innerHTML = list.map((a, i) => `<button type="button" data-vp="ac" data-n="${esc(a.name)}"${i === 0 ? ' class="on"' : ''}>@${esc(a.name)} <small>${esc(a.kind)}</small></button>`).join('');
  box.hidden = false;
}
function insertName(n, replaceToken) {
  const t = $('#vpPrompt'); let v = VP.comp.prompt, at = v.length, end = v.length;
  if (t) { v = t.value; at = t.selectionStart; end = t.selectionEnd; }
  if (replaceToken) { const m = /@[a-z0-9_-]*$/i.exec(v.slice(0, at)); if (m) at -= m[0].length; }
  const pre = v.slice(0, at), ins = (pre && !/\s$/.test(pre) && !replaceToken ? ' ' : '') + '@' + n + ' ';
  VP.comp.prompt = pre + ins + v.slice(end);
  if (t) { t.value = VP.comp.prompt; t.focus(); t.setSelectionRange(at + ins.length, at + ins.length); const b = $('#vpAc'); if (b) b.hidden = true; }
  estimateSoon();
}

let estTimer = 0, estSeq = 0;
function estimateSoon() {
  clearTimeout(estTimer); VP.est = null;
  estTimer = setTimeout(estimate, 600);
}
async function estimate() {
  const c = VP.comp; if (!c.prompt.trim() || !VP.id) return;
  const seq = ++estSeq;
  try { const r = await api('POST', '/api/vp/' + enc(VP.id) + '/estimate', shotBody()); if (seq === estSeq) VP.est = r; }
  catch (e) { if (seq === estSeq) VP.est = { ok: false, error: e.message }; }
  const el = $('#vpEst'), est = VP.est, cost = $('#vpCost');
  if (el && est) { el.hidden = est.ok; el.textContent = est.ok ? '' : est.error; }
  if (cost && est && est.ok) cost.textContent = usd(est.cost);
  // the reference tiles follow the @names in the prompt
  const refs = document.querySelector('.vpbar .gbar-refs');
  if (refs) { const keep = refs.querySelectorAll('.gadd2'); refs.innerHTML = mentioned().map(refTile).join(''); keep.forEach(k => refs.appendChild(k)); }
}
const shotBody = () => ({ model: curModel().id, prompt: VP.comp.prompt, seconds: +VP.comp.seconds, ratio: VP.comp.ratio || proj().ratio, after: VP.comp.after, title: VP.comp.title });

async function shoot() {
  if (!VP.comp.prompt.trim()) return toast('Describe the shot first.');
  let est; try { est = await api('POST', '/api/vp/' + enc(VP.id) + '/estimate', shotBody()); } catch (e) { return toast(e.message); }
  if (!est.ok) { VP.est = est; return render(); }
  const M = curModel();
  const refs = [['images', 'picture'], ['videos', 'video'], ['audios', 'audio clip']].map(([k, w]) => (est[k] || []).length ? `${est[k].length} ${w}${est[k].length > 1 ? 's' : ''} (${est[k].map(n => '@' + esc(n)).join(', ')})` : '').filter(Boolean).join(', ');
  $('#sform').innerHTML = `<h3>Make this shot?</h3><p style="grid-column:1/-1;margin:0">${esc(M.name)} · ${+VP.comp.seconds} seconds · ${esc(VP.comp.ratio || proj().ratio)}${refs ? ' · with ' + refs : ''}.</p>
    <p style="grid-column:1/-1;margin:0">About <b>${usd(est.cost)}</b>, billed by ${M.by} (${perSec(M.pps)} a second of video out${est.inputVideoSeconds ? ', plus ' + est.inputVideoSeconds + ' s of video in' : ''}).</p>
    <p class="note" style="grid-column:1/-1;margin:0">Sent to ${M.by} as: <q>${esc(est.prompt)}</q></p>
    <p class="note" style="grid-column:1/-1;margin:0">It usually takes a few minutes. The finished shot is saved to the project's Shots folder in Drive.</p>
    <div class="row"><button type="button" class="sbtn" data-vp="shoot-ok">Make it · ${usd(est.cost)}</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
  $('#smodal').hidden = false;
}
async function shootOK() {
  $('#smodal').hidden = true; VP.busy = 'shoot'; render();
  try {
    const s = await api('POST', '/api/vp/' + enc(VP.id) + '/shots', Object.assign(shotBody(), { approved: true }));
    VP.data.shots.unshift(s); P.D().clips && P.D().clips.unshift(s);
    VP.comp.prompt = ''; VP.comp.after = ''; VP.comp.title = ''; VP.est = null;
    toast('Shot started. It usually takes a few minutes; you can keep working.');
    if (VP.tab !== 'shots' && P.page() === 'vproj') VP.tab = 'shots';
  } catch (e) { toast(e.message); }
  VP.busy = ''; render();
}

// A Kling 4.5 draft's 1080p final: same shot, made again at full quality.
function finalAsk(id) {
  const s = shots().find(x => x._id === id); if (!s) return;
  const cost = (+s.seconds || 0) * vmodel('kling-4.5-preview').pps;
  $('#sform').innerHTML = `<h3>Finish ${esc(s.title || 'this draft')} in 1080p?</h3><p style="grid-column:1/-1;margin:0">Kling makes the final from this draft, keeping its prompt, pictures, shape and length (${+s.seconds || 0} s).</p>
    <p style="grid-column:1/-1;margin:0">About <b>${usd(cost)}</b>, billed by Kling on top of the draft.</p>
    <div class="row"><button type="button" class="sbtn" data-vp="final-ok" data-id="${esc(id)}">Make the final · ${usd(cost)}</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
  $('#smodal').hidden = false;
}
async function finalOK(id) {
  $('#smodal').hidden = true;
  try {
    const s = await api('POST', '/api/vp/shots/' + enc(id) + '/final', { approved: true });
    VP.data.shots.unshift(s); P.D().clips && P.D().clips.unshift(s);
    toast('The 1080p final is on its way. You can keep working.');
  } catch (e) { toast(e.message); }
  render();
}

// Check unfinished shots every 15 seconds while a project is open.
async function poll(force) {
  if (!VP.data || document.hidden || !['vproj', 'gen'].includes(P.page())) return;
  const pend = shots().filter(s => s.status === 'Queued' || s.status === 'Rendering');
  let changed = false;
  for (const s of pend) {
    try {
      const n = await api('GET', '/api/vp/shots/' + enc(s._id));
      if (n.status !== s.status || n.asset !== s.asset || (n._warning || '') !== (s._warning || '')) changed = true;
      if (!n._warning) delete s._warning;
      Object.assign(s, n);
      if (n.status === 'Done') toast(`${n.title} is ready.`);
      if (n.status === 'Failed') toast(`${n.title} failed: ${n.error || 'the model couldn’t make it'}`);
    } catch (_) { }
  }
  if (changed || force) loadProj(VP.id, true);
}
setInterval(() => poll(false), 5000);

// ---------- voices ----------
async function loadVoices() {
  if (VP.voices || VP.busy === 'voices') return; VP.busy = 'voices';
  try { VP.voices = await api('GET', '/api/vp/voices'); } catch (e) { VP.voices = { error: e.message }; }
  VP.busy = ''; render();
}
function voicesTab() {
  loadVoices();
  const V = VP.voices, vo = VP.vo, mine = assets().filter(a => a.kind === 'Voice');
  let h = `<div class="spanel"><h2>Voice in the shot</h2><p style="max-width:72ch;margin:0">Upload a clean 10–12 second recording as a <b>Voice</b> asset, then write <i>Maya from @maya speaks with the voice of @voice and says “…”</i> in a shot. Muse makes the lip-synced speech itself.</p></div>`;
  h += `<div class="spanel"><h2>Project voices</h2>${mine.length ? `<div class="vpvoices">${mine.map(a => `<div class="vpvoice"><b>@${esc(a.name)}</b><audio src="${media(a)}" preload="none" controls></audio>${a.voice ? '<small class="vpok">Cloned in ElevenLabs: pick it below for voiceovers.</small>' : `<label class="vpconsent"><input type="checkbox" data-vp-consent="${esc(a._id)}"> I have this speaker's permission to clone their voice</label><button type="button" class="sbtn ghost sm2" data-vp="clone" data-id="${esc(a._id)}"${V && V.eleven ? '' : ' disabled'}>${VP.busy === 'clone:' + a._id ? 'Cloning…' : 'Clone in ElevenLabs'}</button>`}</div>`).join('')}</div>` : '<p class="sempty">No Voice assets yet. Upload a recording on the Assets tab with “Upload as: Voice”.</p>'}
    ${V && !V.eleven ? '<p class="note">Add an ElevenLabs key in Connections to clone voices (Instant Voice Cloning needs a paid ElevenLabs plan).</p>' : ''}</div>`;
  if (!V) return h + '<p class="sempty">Loading voices…</p>';
  const cloned = assets().filter(a => a.voice).map(a => ({ id: a.voice, name: '@' + a.name + ' (cloned)' }));
  const el = (V.elevenVoices || []).map(v => ({ id: v.id, name: v.name + (v.category && v.category !== 'premade' ? ' · ' + v.category : ''), preview: v.preview }));
  const ev = cloned.concat(el.filter(v => !cloned.some(c => c.id === v.id)));
  const gv = (V.geminiVoices || []).map(v => ({ id: v.name, name: v.name + ' · ' + v.style }));
  const list = vo.provider === 'eleven' ? ev : gv;
  if (!list.some(v => v.id === vo.voice)) vo.voice = list[0] ? list[0].id : '';
  const pv = vo.provider === 'eleven' && (el.find(v => v.id === vo.voice) || {}).preview;
  h += `<div class="spanel"><h2>Voiceover</h2><div class="dform">
    <label>Made by<select data-vp-vo="provider"><option value="eleven"${vo.provider === 'eleven' ? ' selected' : ''}${V.eleven ? '' : ' disabled'}>ElevenLabs${V.eleven ? '' : ' (add a key)'}</option><option value="gemini"${vo.provider === 'gemini' ? ' selected' : ''}${V.gemini ? '' : ' disabled'}>Gemini${V.gemini ? ' (free tier)' : ' (add a key)'}</option></select></label>
    <label>Voice<select data-vp-vo="voice">${list.map(v => `<option value="${esc(v.id)}"${v.id === vo.voice ? ' selected' : ''}>${esc(v.name)}</option>`).join('')}</select></label>
    ${pv ? `<div class="full"><audio src="${esc(pv)}" preload="none" controls></audio></div>` : ''}
    ${vo.provider === 'gemini' ? `<label class="full">Delivery<input data-vp-vo="style" value="${esc(vo.style)}" maxlength="200" placeholder="e.g. warm and upbeat, Indian English"></label>` : ''}
    <label class="full">Script<textarea data-vp-vo="text" maxlength="5000" placeholder="What the voice says. Around 2.5 words a second: a 15-second reel is about 35 words.">${esc(vo.text)}</textarea></label>
    <label>Save as @<input data-vp-vo="name" value="${esc(vo.name)}" maxlength="40"></label></div>
    <div class="vpacts"><button type="button" class="sbtn" data-vp="vo"${VP.busy ? ' disabled' : ''}>${VP.busy === 'vo' ? 'Recording…' : 'Make voiceover'}</button><span class="note">${vo.provider === 'gemini' ? esc(V.geminiNote || '') : 'Uses your ElevenLabs characters.'} Saved to 07 Audio & music; use it on the storyboard or as an @audio reference.</span></div>
    ${V.elevenError ? `<p class="vperr">${esc(V.elevenError)}</p>` : ''}</div>`;
  return h;
}

// ---------- storyboard and render ----------
function boardTab() {
  const b = VP.board || parseBoard(''), A = assets(), caps = VP.caps || {};
  const shotsOpts = A.filter(a => isVid(a) || isImg(a)), auds = A.filter(isAud), imgs = A.filter(isImg);
  const opt = (list, cur, none) => (none ? `<option value="">${esc(none)}</option>` : '') + list.map(a => `<option value="${esc(a._id)}"${a._id === cur ? ' selected' : ''}>@${esc(a.name)} · ${esc(a.kind)}${a.seconds ? ' · ' + (+a.seconds).toFixed(1) + ' s' : ''}</option>`).join('');
  let total = 0;
  const rows = b.items.map((it, i) => {
    const a = assetById(it.asset), still = a && isImg(a);
    const len = still ? (+it.seconds || 3) : Math.max(0, (+it.out || (a && +a.seconds) || 0) - (+it.in || 0));
    total += len;
    return `<div class="vpbrow"><span class="vpbn">${i + 1}</span><span class="vpbvis">${a ? thumb(a, 240) : '<span class="vperr">Removed</span>'}</span>
      <div class="vpbf"><b>${a ? '@' + esc(a.name) : 'Missing asset'}</b>
      ${still ? `<label>Show for<input type="number" min="0.5" max="30" step="0.5" data-vp-b="seconds" data-i="${i}" value="${esc(it.seconds || 3)}"> s</label>`
        : `<label>From<input type="number" min="0" step="0.1" data-vp-b="in" data-i="${i}" value="${esc(it.in || 0)}"> s</label><label>To<input type="number" min="0" step="0.1" data-vp-b="out" data-i="${i}" value="${esc(it.out || '')}" placeholder="end"> s</label><label class="vpck"><input type="checkbox" data-vp-b="mute" data-i="${i}"${it.mute ? ' checked' : ''}> Mute</label>`}
      <input class="vpcap" data-vp-b="caption" data-i="${i}" value="${esc(it.caption || '')}" maxlength="200" placeholder="Caption (optional)"></div>
      <span class="vpbmv"><button type="button" class="sm" data-vp="bmv" data-i="${i}" data-d="-1" aria-label="Move up"${i ? '' : ' disabled'}>↑</button><button type="button" class="sm" data-vp="bmv" data-i="${i}" data-d="1" aria-label="Move down"${i < b.items.length - 1 ? '' : ' disabled'}>↓</button><button type="button" class="sm" data-vp="brm" data-i="${i}" aria-label="Remove">✕</button></span></div>`;
  }).join('');
  if (b.end && b.end.asset) total += +b.end.seconds || 2.5;
  const renders = A.filter(a => a.kind === 'Render').slice().reverse();
  let h = `<div class="spanel"><div class="pjbar"><h2 style="margin:0">Storyboard <span class="note">${b.items.length} shot${b.items.length === 1 ? '' : 's'} · about ${total.toFixed(1)} s</span></h2>
    <div class="pjup"><select id="vpAddShot" aria-label="Add to the storyboard">${opt(shotsOpts, '', 'Add a shot or still…')}</select><button type="button" class="sbtn ghost" data-vp="badd">Add</button></div></div>
    ${rows ? `<div class="vpboard">${rows}</div>` : '<p class="sempty">Add finished shots (or stills) in the order they should play.</p>'}</div>`;
  h += `<div class="spanel"><h2>Sound, captions and end card</h2><div class="dform vpbset">
    <label>Voiceover<select data-vp-t="voice">${opt(auds, b.voice && b.voice.asset, 'None')}</select></label>
    <label>Voiceover volume<input type="number" min="0" max="4" step="0.1" data-vp-tv="voice:volume" value="${esc(b.voice ? b.voice.volume : 1)}"></label>
    <label>Voiceover starts at (s)<input type="number" min="0" step="0.1" data-vp-tv="voice:start" value="${esc(b.voice ? b.voice.start || 0 : 0)}"></label>
    <label>Music<select data-vp-t="music">${opt(auds, b.music && b.music.asset, 'None')}</select></label>
    <label>Music volume<input type="number" min="0" max="4" step="0.05" data-vp-tv="music:volume" value="${esc(b.music ? b.music.volume : .25)}"></label>
    <label>Shots' own sound<input type="number" min="0" max="4" step="0.1" data-vp-tv="clipVolume" value="${esc(b.clipVolume != null ? b.clipVolume : 1)}"></label>
    <label>End card<select data-vp-t="end">${opt(imgs, b.end && b.end.asset, 'None')}</select></label>
    <label>End card seconds<input type="number" min="0.5" max="10" step="0.5" data-vp-tv="end:seconds" value="${esc(b.end ? b.end.seconds || 2.5 : 2.5)}"></label>
    <label>Video ratio<select data-vp-tv="ratio">${['', ...(caps.ratios || []), '4:5'].map(r => `<option value="${r}"${(b.ratio || '') === r ? ' selected' : ''}>${r || 'Project (' + esc(proj().ratio || '9:16') + ')'}</option>`).join('')}</select></label>
    <label class="vpck full"><input type="checkbox" data-vp-tv="captions"${b.captions ? ' checked' : ''}> Burn captions into the video</label></div>
    <div class="vpacts"><button type="button" class="sbtn ghost" data-vp="bsave"${VP.dirty && VP.busy !== 'bsave' ? '' : ' disabled'}>${VP.busy === 'bsave' ? 'Saving…' : VP.dirty ? 'Save storyboard' : 'Saved'}</button>
    <button type="button" class="sbtn" data-vp="render"${b.items.length && caps.render && !VP.rend ? '' : ' disabled'}>${VP.rend ? 'Rendering…' : 'Render video'}</button>
    <span class="note" id="vpRend">${VP.rend ? esc(VP.rend) : caps.render ? 'Renders a 720p MP4 (24 fps) into 09 Renders. A minute of video takes a few minutes.' : 'Rendering needs ffmpeg on the server (included from the next deploy).'}</span></div></div>`;
  h += `<div class="spanel"><h2>Renders</h2>${renders.length ? `<div class="vpshots">${renders.map(a => `<div class="vpshot"><span class="vpvis r${esc(String(b.ratio || proj().ratio || '9:16').replace(':', 'x'))}"><video src="${media(a)}" poster="/api/vp/poster/${esc(a._id)}" preload="none" controls playsinline></video></span><span class="vpameta"><b>@${esc(a.name)}</b><small>${esc(fdt(a.created))}${a.seconds ? ' · ' + (+a.seconds).toFixed(1) + ' s' : ''}</small><span class="vprow vpbtns"><a class="lnk" href="${media(a)}" download="${esc(proj().name)}.mp4">Download</a><a class="lnk" href="https://drive.google.com/file/d/${esc(a.file)}/view" target="_blank" rel="noopener">Open in Drive ↗</a></span></span></div>`).join('')}</div>` : '<p class="sempty">No renders yet.</p>'}</div>`;
  return h;
}

async function saveBoard() {
  VP.busy = 'bsave'; render();
  try { const p = await api('PUT', '/api/vp/' + enc(VP.id), { board: VP.board }); VP.data.project = p; VP.board = parseBoard(p.board); VP.dirty = false; toast('Storyboard saved.'); }
  catch (e) { toast(e.message); }
  VP.busy = ''; render();
}

async function renderVideo() {
  VP.rend = 'Starting…'; render();
  const say = t => { VP.rend = t; const el = $('#vpRend'); if (el) el.textContent = t; };
  try {
    const r = await fetch('/api/vp/' + enc(VP.id) + '/render', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-Studio': '1', Accept: 'application/x-ndjson' }, body: JSON.stringify({ board: VP.board }) });
    if (!r.ok) { const d = await r.json().catch(() => ({})); throw new Error(d.error || 'Render failed (' + r.status + ')'); }
    VP.dirty = false;
    const rd = r.body.getReader(), dec = new TextDecoder(); let buf = '', result = null;
    for (;;) {
      const { value, done } = await rd.read(); if (done) break;
      buf += dec.decode(value, { stream: true }); let nl;
      while ((nl = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, nl).trim(); buf = buf.slice(nl + 1); if (!line) continue;
        const ev = JSON.parse(line);
        if (ev.type === 'step') say(ev.text + '…');
        if (ev.type === 'progress') say(`Rendering… ${Math.round(ev.p * 100)}%`);
        if (ev.type === 'error') throw new Error(ev.error);
        if (ev.type === 'result') result = ev;
      }
    }
    if (!result) throw new Error('The connection closed before the render finished. Check the Renders folder in Drive.');
    toast('Rendered and saved to Drive.');
    VP.rend = null; await loadProj(VP.id, true); return;
  } catch (e) { toast(e.message); }
  VP.rend = null; render();
}

// ---------- Generate's Video mode ----------
// The same page as Image mode: shot history and the docked prompt bar. The
// project is chosen from the bar's top-right pill.
function genVideo(pid, onPick) {
  if (!VP.list && !VP.err) loadList();
  VP.onPick = onPick;
  const list = (VP.list || []).filter(p => p.status !== 'Archived');
  if (!pid) {
    if (list.length && onPick) { setTimeout(() => onPick(list[0]._id), 0); return '<p class="sempty">Loading…</p>'; }
    if (!VP.list) return '<p class="sempty">Loading projects…</p>';
    return `<div class="gwrap"><section class="ghist"><h2>Start a project</h2><p style="max-width:66ch">Video shots belong to a project: pick the client (or Internal), upload the characters, products, places and voice samples, and give each an @name. Then make shots here.</p><button type="button" class="sbtn" data-vp="newgo">+ New project</button></section></div>`;
  }
  if (VP.id !== pid || (!VP.data && !VP.loadErr && VP.busy !== 'load')) { VP.busy = 'load'; loadProj(pid, true).finally(() => { if (VP.busy === 'load') VP.busy = ''; }); }
  if (VP.loadErr && VP.id === pid) return `<p class="adminnote">${esc(VP.loadErr)}</p>`;
  if (!VP.data || VP.id !== pid) return '<p class="sempty">Loading the project…</p>';
  return setupNotes() + shotsView(true);
}

// ---------- events ----------
document.addEventListener('click', e => {
  if (VP.pop && !e.target.closest('.gpop') && !e.target.closest('[data-vp="pop"]')) { VP.pop = null; render(); }
  const b = e.target.closest('[data-vp]'); if (!b || b.tagName === 'INPUT') return;
  const a = b.dataset.vp, id = b.dataset.id;
  if (a === 'unref') { VP.pop = null; return removeName(b.dataset.n); }
  if (a === 'pop') { VP.pop = VP.pop === b.dataset.p ? null : b.dataset.p; return render(); }
  if (a === 'set') {
    const k = b.dataset.k, v = b.dataset.v; VP.pop = null;
    if (k === 'project') { if (VP.onPick) VP.onPick(v); return; }
    if (k === 'model') setModel(v); else VP.comp[k] = k === 'seconds' ? +v : v;
    estimateSoon();
    return render();
  }
  if (a === 'newgo') { VP.pop = null; VP.newOpen = true; return P.go('vp'); }
  if (a === 'new') { VP.newOpen = !VP.newOpen; return render(); }
  if (a === 'reload') { VP.err = ''; return loadList(); }
  if (a === 'reloadp') return loadProj(VP.id);
  if (a === 'cf') { VP.clientFilter = b.dataset.c; return render(); }
  if (a === 'open') { VP.tab = 'assets'; VP.filter = 'all'; return P.go('vproj', id); }
  if (a === 'create') {
    const f = VP.newF; if (!f.name.trim()) return toast('Give the project a name.');
    VP.busy = 'create'; render();
    return api('POST', '/api/vp', f).then(p => { VP.list = [p].concat(VP.list || []); VP.newOpen = false; VP.newF = { name: '', client: '', ratio: '9:16', notes: '' }; P.go('vproj', p._id); })
      .catch(err => toast(err.message)).finally(() => { VP.busy = ''; render(); });
  }
  if (a === 'tab') { VP.tab = b.dataset.t; return render(); }
  if (a === 'filter') { VP.filter = b.dataset.k; const g = GROUPS.find(x => x[0] === b.dataset.k); if (g && UPKINDS.some(k => k[0] === g[2][0]) && !['shots', 'renders'].includes(g[0])) VP.upKind = g[2][0]; return render(); }
  if (a === 'fromgen') return fromGenModal();
  if (a === 'import') {
    const files = [...document.querySelectorAll('[data-vp-pick]:checked')].map(i => i.value); if (!files.length) return toast('Choose some images.');
    $('#smodal').hidden = true;
    return api('POST', '/api/vp/' + enc(VP.id) + '/import', { files, kind: ($('#vpPickKind') || {}).value || 'Image' }).then(out => { toast(`Added ${out.length} asset${out.length === 1 ? '' : 's'}.`); loadProj(VP.id, true); }).catch(err => toast(err.message));
  }
  if (a === 'rename') { VP.rename = id; render(); const i = document.querySelector(`[data-vp-rename="${CSS.escape(id)}"]`); if (i) { i.focus(); i.select(); } return; }
  if (a === 'rename-save') return renameSave(id);
  if (a === 'note') {
    const as = assetById(id); if (!as) return;
    $('#sform').innerHTML = `<h3>Describe @${esc(as.name)}</h3><label class="full">What it is (for you and your team)<textarea id="vpNote" maxlength="2000">${esc(as.note || '')}</textarea></label><div class="row"><button type="button" class="sbtn" data-vp="note-save" data-id="${esc(id)}">Save</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
    return ($('#smodal').hidden = false);
  }
  if (a === 'note-save') { const v = ($('#vpNote') || {}).value || ''; $('#smodal').hidden = true; return api('PUT', '/api/vp/assets/' + enc(id), { note: v }).then(r => { Object.assign(assetById(id), r); render(); }).catch(err => toast(err.message)); }
  if (a === 'rm') {
    if (VP.busy !== 'rm:' + id) { VP.busy = 'rm:' + id; render(); setTimeout(() => { if (VP.busy === 'rm:' + id) { VP.busy = ''; render(); } }, 4000); return; }
    VP.busy = '';
    return api('DELETE', '/api/vp/assets/' + enc(id)).then(() => { VP.data.assets = assets().filter(x => x._id !== id); toast('Removed from the project. The file stays in Drive.'); render(); }).catch(err => toast(err.message));
  }
  if (a === 'use') { VP.tab = 'shots'; if (P.page() !== 'vproj') P.go('vproj', VP.id); else render(); return setTimeout(() => insertName(b.dataset.n), 30); }
  if (a === 'open' && VP.pop) VP.pop = null;
  if (a === 'ins' || a === 'ac') { if (VP.pop) { VP.pop = null; render(); } return insertName(b.dataset.n, a === 'ac'); }
  if (a === 'shoot') return shoot();
  if (a === 'shoot-ok') return shootOK();
  if (a === 'final') return finalAsk(id);
  if (a === 'final-ok') return finalOK(id);
  if (a === 'again') { const s = shots().find(x => x._id === id); if (s) { VP.comp.prompt = s.prompt || ''; VP.comp.seconds = +s.seconds || 8; setModel(vmodel(s.model).id); VP.comp.ratio = s.ratio || VP.comp.ratio; estimateSoon(); render(); window.scrollTo(0, 0); } return; }
  if (a === 'cont') { setModel('muse'); VP.comp.after = id; // only Muse continues a shot
    VP.comp.prompt = VP.comp.prompt || 'Continue seamlessly from the previous video: '; estimateSoon(); render(); const t = $('#vpPrompt'); if (t) t.focus(); return; }
  if (a === 'check') return poll(true);
  if (a === 'sdel') {
    const x = shots().find(z => z._id === id); if (!x) return;
    const pend = x.status === 'Queued' || x.status === 'Rendering', txt = String(x.prompt || '');
    const used = x.asset && JSON.stringify(VP.board || {}).includes('"' + x.asset + '"');
    $('#sform').innerHTML = `<h3>Delete ${esc(x.title || 'this shot')} from the history?</h3><p style="grid-column:1/-1;margin:0">${esc(txt.slice(0, 140))}${txt.length > 140 ? '…' : ''}</p>
      ${x.file ? `<label class="chk" style="grid-column:1/-1"><input type="checkbox" id="vpdelTrash"${used ? ' disabled' : ''}> Also move its video to the Drive bin and remove it from the project's assets <span class="note">(${used ? 'it’s on the storyboard, so it’s kept' : 'restorable for 30 days'})</span></label>` : ''}
      ${pend ? '<p class="note" style="grid-column:1/-1;margin:0">It’s still rendering at ${vmodel(x.model).by} and can’t be stopped there; Studio won’t save it.</p>' : ''}
      <p class="note" style="grid-column:1/-1;margin:0">Its cost (${usd(x.cost)}) stays in Expenses.</p>
      <div class="row"><button type="button" class="sbtn warn" data-vp="sdel-go" data-id="${esc(x._id)}">Delete</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
    $('#smodal').hidden = false; return;
  }
  if (a === 'sdel-go') {
    const trash = !!($('#vpdelTrash') || {}).checked; b.disabled = true;
    return api('POST', '/api/vp/shots/' + enc(id) + '/remove', { trash }).then(r => {
      $('#smodal').hidden = true;
      const x = (VP.data.shots || []).find(z => z._id === id); if (x) x.hidden = true;
      if (VP.comp.after === id) VP.comp.after = '';
      toast('Deleted from the history.' + (r.trashed ? ' Video moved to the Drive bin.' : '') + (r.keptForBoard ? ' The video is kept because the storyboard uses it.' : ''));
      loadProj(VP.id, true);
    }).catch(err => { b.disabled = false; toast(err.message); });
  }
  if (a === 'toboard') { if (!VP.board) VP.board = parseBoard(''); VP.board.items.push({ asset: id }); VP.dirty = true; toast('Added to the storyboard.'); return render(); }
  if (a === 'clone') {
    const ok = document.querySelector(`[data-vp-consent="${CSS.escape(id)}"]`);
    if (!ok || !ok.checked) return toast('Tick the permission box first.');
    VP.busy = 'clone:' + id; render();
    return api('POST', '/api/vp/assets/' + enc(id) + '/clone', { consent: true }).then(r => { Object.assign(assetById(id), r); VP.voices = null; toast('Voice cloned. Pick it under Voiceover.'); })
      .catch(err => toast(err.message)).finally(() => { VP.busy = ''; render(); });
  }
  if (a === 'vo') {
    if (!VP.vo.text.trim()) return toast('Write the script first.');
    VP.busy = 'vo'; render();
    return api('POST', '/api/vp/' + enc(VP.id) + '/voiceover', VP.vo).then(r => { VP.data.assets.push(r); toast(`Saved as @${r.name}.`); VP.vo.text = ''; })
      .catch(err => toast(err.message)).finally(() => { VP.busy = ''; render(); });
  }
  if (a === 'badd') { const s = $('#vpAddShot'); if (!s || !s.value) return toast('Choose a shot first.'); VP.board.items.push({ asset: s.value }); VP.dirty = true; return render(); }
  if (a === 'bmv') { const i = +b.dataset.i, j = i + +b.dataset.d, L = VP.board.items; if (j < 0 || j >= L.length) return; [L[i], L[j]] = [L[j], L[i]]; VP.dirty = true; return render(); }
  if (a === 'brm') { VP.board.items.splice(+b.dataset.i, 1); VP.dirty = true; return render(); }
  if (a === 'bsave') return saveBoard();
  if (a === 'render') return renderVideo();
});

async function renameSave(id) {
  const i = document.querySelector(`[data-vp-rename="${CSS.escape(id)}"]`); if (!i) return;
  const v = i.value.trim().replace(/^@/, '');
  try { const r = await api('PUT', '/api/vp/assets/' + enc(id), { name: v }); Object.assign(assetById(id), r); VP.rename = ''; render(); }
  catch (e) { toast(e.message); }
}

document.addEventListener('input', e => {
  const t = e.target, d = t.dataset || {};
  if (d.vpLen !== undefined) {
    VP.comp.seconds = +t.value; const pps = curModel().pps;
    const v = $('#vpLenV'); if (v) v.textContent = `${t.value} seconds · ${usd(t.value * pps)}`;
    const pill = document.querySelector('[data-vp="pop"][data-p="seconds"] span'); if (pill) pill.textContent = t.value + 's';
    const cost = $('#vpCost'); if (cost) cost.textContent = usd(t.value * pps);
    return estimateSoon();
  }
  if (d.vpf) VP.newF[d.vpf] = t.value;
  if (d.vpPrompt !== undefined) { VP.comp.prompt = t.value; suggest(t); estimateSoon(); }
  if (d.vpC === 'title') VP.comp.title = t.value;
  if (d.vpVo) VP.vo[d.vpVo] = t.value;
  if (d.vpB === 'caption') { VP.board.items[+d.i].caption = t.value; VP.dirty = true; markDirty(); }
});
document.addEventListener('change', e => {
  const t = e.target, d = t.dataset || {};
  if (d.vpf) { VP.newF[d.vpf] = t.value; if (d.vpf === 'client') render(); }
  if (d.vpKind !== undefined) VP.upKind = t.value;
  if (d.vpUp !== undefined) { const l = [...t.files]; t.value = ''; return t.closest('.vpbar') ? addToPrompt(l) : uploadFiles(l); }
  if (d.vpStatus !== undefined) return api('PUT', '/api/vp/' + enc(VP.id), { status: t.value }).then(p => { VP.data.project = p; const i = (VP.list || []).findIndex(x => x._id === p._id); if (i >= 0) VP.list[i] = p; toast('Status: ' + p.status); }).catch(err => toast(err.message));
  if (d.vpC && d.vpC !== 'title') { VP.comp[d.vpC] = t.value; estimateSoon(); if (d.vpC === 'after') render(); }
  if (d.vpVo) { VP.vo[d.vpVo] = t.value; if (d.vpVo === 'provider' || d.vpVo === 'voice') render(); }
  if (d.vpGen !== undefined && VP.onPick) VP.onPick(t.value);
  if (d.vpB) {
    const it = VP.board.items[+d.i]; if (!it) return;
    if (d.vpB === 'mute') it.mute = t.checked; else if (d.vpB === 'caption') it.caption = t.value; else it[d.vpB] = t.value === '' ? 0 : +t.value;
    VP.dirty = true; return render();
  }
  if (d.vpT) {
    const k = d.vpT, b = VP.board;
    if (!t.value) delete b[k]; else b[k] = Object.assign({ volume: k === 'music' ? .25 : 1 }, b[k] || {}, { asset: t.value }, k === 'end' ? { seconds: (b.end && b.end.seconds) || 2.5 } : {});
    VP.dirty = true; return render();
  }
  if (d.vpTv) {
    const [k, f] = d.vpTv.split(':'), b = VP.board, v = t.type === 'checkbox' ? t.checked : t.type === 'number' ? +t.value : t.value;
    if (f) { if (!b[k]) return toast('Choose the ' + (k === 'end' ? 'end card' : k) + ' first.'); b[k][f] = v; } else b[k] = v;
    VP.dirty = true; return render();
  }
});
function markDirty() { const s = document.querySelector('[data-vp="bsave"]'); if (s) { s.disabled = false; s.textContent = 'Save storyboard'; } }
document.addEventListener('keydown', e => {
  const t = e.target;
  if (t.dataset && t.dataset.vpRename) { if (e.key === 'Enter') { e.preventDefault(); renameSave(t.dataset.vpRename); } if (e.key === 'Escape') { VP.rename = ''; render(); } return; }
  if (t.id === 'vpPrompt') {
    const box = $('#vpAc');
    if (box && !box.hidden && (e.key === 'Tab' || e.key === 'Enter')) { const f = box.querySelector('button'); if (f) { e.preventDefault(); insertName(f.dataset.n, true); } }
    if (box && e.key === 'Escape') box.hidden = true;
    if (e.key === 'Escape' && VP.pop) { VP.pop = null; render(); }
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); shoot(); }
  }
});
['dragover', 'dragleave', 'drop'].forEach(ev => document.addEventListener(ev, e => {
  const dz = e.target.closest && e.target.closest('#vpdrop'); if (!dz) return;
  e.preventDefault(); dz.classList.toggle('on', ev === 'dragover');
  if (ev === 'drop') uploadFiles(e.dataTransfer.files);
}));

window.AMC.pages.vp = pVP;
window.AMC.pages.vproj = pVProj;
window.AMV = { genVideo, projects: () => VP.list || [], load: loadList };
}
