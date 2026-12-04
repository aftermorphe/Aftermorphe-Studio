/* Studio: the Generate page. Campaign images from OpenAI (GPT Image 2.6
   Flare for drafts, Sunburst for finals, and GPT Image 2), made by the Go
   server, saved to the Drive folder and logged as Generations in Notion.
   Layout: the current round, the history (10 runs a page) and a prompt bar
   docked at the bottom. Loaded after create.js. */
'use strict';
{
const P = window.AMP;
const { esc, hd, api, toast, upsert, clientNames } = P;
const $ = q => document.querySelector(q);
const render = () => P.render();

const GN = {
  usage: null, loading: false, client: '', campaign: '', product: null, protect: '', refs: [],
  direction: 'Luxury editorial', aspect: '4:5', n: 2, model: 'flare', quality: 'medium', brief: '',
  busy: '', msg: '', round: null, sel: 0, pending: null, pop: null, page: 1,
};
const MAXREF = 3, MAXSIDE = 1536;
const usd = v => '$' + (+v || 0).toFixed(2);
const roles = () => (GN.usage && GN.usage.roles) || ['Composition', 'Lighting & style', 'Mood & setting'];

async function loadUsage() {
  if (GN.loading) return; GN.loading = true;
  try { GN.usage = await api('GET', '/api/images/usage'); } catch (e) { GN.usage = { enabled: false, error: e.message }; }
  if (GN.skill === undefined) GN.skill = (GN.usage && GN.usage.defaultSkill) || '';
  GN.loading = false; if (P.page() === 'gen') render();
}

// Downscale a picked image to at most 1536 px (JPEG, white behind any
// transparency): smaller uploads, fewer input tokens, same result.
function readImage(file) {
  return new Promise((resolve, reject) => {
    if (!/^image\/(png|jpeg|webp)$/.test(file.type)) return reject(new Error(file.name + ' isn’t a PNG, JPEG or WebP image.'));
    const url = URL.createObjectURL(file), img = new Image();
    img.onload = () => {
      const k = Math.min(1, MAXSIDE / Math.max(img.naturalWidth, img.naturalHeight));
      const c = document.createElement('canvas'); c.width = Math.round(img.naturalWidth * k); c.height = Math.round(img.naturalHeight * k);
      const g = c.getContext('2d'); g.fillStyle = '#fff'; g.fillRect(0, 0, c.width, c.height); g.drawImage(img, 0, 0, c.width, c.height);
      URL.revokeObjectURL(url);
      const durl = c.toDataURL('image/jpeg', 0.9);
      resolve({ name: file.name, url: durl, data: durl.split(',')[1] });
    };
    img.onerror = () => { URL.revokeObjectURL(url); reject(new Error('Couldn’t read ' + file.name + '.')); };
    img.src = url;
  });
}

const campaignNames = () => [...new Set(P.D().camps.map(c => String(c.name || '')).filter(Boolean))].sort();
const opts = (list, cur, none) => `<option value="">${esc(none)}</option>` + list.map(v => `<option${v === cur ? ' selected' : ''}>${esc(v)}</option>`).join('');

function header() {
  return hd('Generate', 'studio', 'Product photo in, campaign visuals out. Saved to Drive and logged against the campaign.', '');
}

// ---------- models (each with its maker's logo) ----------
// Logos load from /studio/logos/<maker>.svg (add the official file there);
// until then a neutral badge with the maker's initial shows instead.
const MODELS = [
  { id: 'flare', name: 'GPT Image 2.6 Flare', maker: 'openai', desc: 'Fast drafts and quick iterations.' },
  { id: 'sunburst', name: 'GPT Image 2.6 Sunburst', maker: 'openai', desc: 'Finals: detailed compositions and precise edits. Needs your approval.' },
  { id: 'gpt2', name: 'GPT Image 2', maker: 'openai', desc: 'The earlier GPT Image model.' },
];
const MAKERS = { openai: 'OpenAI' };
function modelInfo(idOrApi) {
  const v = String(idOrApi || '');
  const m = GN.usage && GN.usage.models;
  const byTier = MODELS.find(x => x.id === v) || MODELS.find(x => m && m[x.id] === v);
  if (byTier) return byTier;
  if (/^gpt-image/i.test(v)) return { id: v, name: v.replace(/^gpt-image-/i, 'GPT Image ').replace(/-(\w)/g, (_, c) => ' ' + c.toUpperCase()), maker: 'openai' };
  return { id: v, name: v || 'Unknown model', maker: '' };
}
const logo = maker => maker ? `<span class="glogo" title="${esc(MAKERS[maker] || maker)}"><img src="/studio/logos/${esc(maker)}.svg" alt="" onerror="this.remove()"><b aria-hidden="true">${esc((MAKERS[maker] || maker)[0])}</b></span>` : '';

// ---------- small inline icons ----------
const ICON = {
  img: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="4" width="18" height="16" rx="3"/><circle cx="9" cy="10" r="2"/><path d="m21 16-5-5-9 9"/></svg>',
  rect: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="6" width="18" height="12" rx="2"/></svg>',
  tag: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 12V4h8l10 10-8 8L3 12z"/><circle cx="7.5" cy="8.5" r="1.3"/></svg>',
  layers: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m12 3 9 5-9 5-9-5 9-5z"/><path d="m3 13 9 5 9-5"/></svg>',
  wand: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m4 20 11-11"/><path d="m14 4 1 2 2 1-2 1-1 2-1-2-2-1 2-1z"/><path d="m19 11 .7 1.3L21 13l-1.3.7L19 15l-.7-1.3L17 13l1.3-.7z"/></svg>',
  at: '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8"/></svg>',
  sliders: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h10M18 7h2M4 17h4M12 17h8"/><circle cx="16" cy="7" r="2"/><circle cx="10" cy="17" r="2"/></svg>',
  up: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 19V5M5 12l7-7 7 7"/></svg>',
  plus: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg>',
  check: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m5 12 5 5 9-10"/></svg>',
};

// ---------- the prompt bar ----------
const skillName = () => { const k = ((GN.usage && GN.usage.skills) || []).find(x => x.id === GN.skill); return k ? k.name : ''; };
const pill = (p, icon, label, extra) => `<button type="button" class="gpill${GN.pop === p ? ' on' : ''}" data-ga="pop" data-p="${p}" aria-haspopup="true" aria-expanded="${GN.pop === p}"${extra || ''}>${icon}<span>${label}</span></button>`;
const optRow = (k, v, label, cur, sub, lead) => `<button type="button" class="gopt" data-ga="set" data-k="${k}" data-v="${esc(v)}" aria-pressed="${String(cur) === String(v)}">${lead || ''}<span><b>${esc(label)}</b>${sub ? `<small>${esc(sub)}</small>` : ''}</span>${String(cur) === String(v) ? `<i>${ICON.check}</i>` : ''}</button>`;

function popover() {
  const p = GN.pop; if (!p) return '';
  let h = '';
  if (p === 'model') h = `<h4>Model</h4>` + MODELS.map(m => optRow('model', m.id, m.name, GN.model, m.desc, logo(m.maker))).join('');
  if (p === 'aspect') h = `<h4>Aspect ratio</h4>` + ['1:1', '4:5', '9:16', '16:9'].map(a => optRow('aspect', a, a, GN.aspect, { '1:1': 'Square feed post', '4:5': 'Portrait feed post', '9:16': 'Stories and Reels', '16:9': 'Landscape, banners' }[a])).join('');
  if (p === 'quality') h = `<h4>Quality</h4>` + [['low', 'Low', 'Quick and cheap'], ['medium', 'Medium', 'Good for drafts'], ['high', 'High', 'Most detail, costs more']].map(q => optRow('quality', q[0], q[1], GN.quality, q[2])).join('');
  if (p === 'n') h = `<h4>Variations</h4>` + [1, 2, 4].map(n => optRow('n', n, n + (n > 1 ? ' images' : ' image'), GN.n)).join('');
  if (p === 'direction') h = `<h4>Direction</h4>` + ((GN.usage && GN.usage.directions) || []).map(d => optRow('direction', d, d, GN.direction)).join('');
  if (p === 'skill') h = `<h4>Creative director</h4><p class="gpnote">A skill reads your brief and photos, writes the art direction and the final prompt, then GPT Image makes the images. It replaces the Direction presets.</p>` + optRow('skill', '', 'Studio template (no skill)', GN.skill, 'Studio writes the prompt from your settings') + ((GN.usage && GN.usage.skills) || []).map(k => optRow('skill', k.id, k.name, GN.skill)).join('');
  if (p === 'settings') h = `<h4>Client and campaign</h4><div class="dform gpform"><label>Client<select data-ga="field" data-k="client">${opts(clientNames(), GN.client, 'Aftermorphe (own brand)')}</select></label><label>Campaign<select data-ga="field" data-k="campaign">${opts(campaignNames(), GN.campaign, 'No campaign')}</select></label></div><p class="gpnote">The campaign also filters the history below.</p>`;
  if (p === 'product' && GN.product) h = `<h4>Product photo</h4><p class="gpnote">Kept as the subject. ${esc(GN.product.name)}</p><label class="gprot">Don’t change<input data-ga="field" data-k="protect" value="${esc(GN.protect)}" placeholder="e.g. bottle, label, cap" maxlength="200"></label><div class="gprow"><label class="sbtn ghost sm2">Replace<input type="file" accept="image/png,image/jpeg,image/webp" hidden data-ga="up-product"></label><button type="button" class="sbtn ghost sm2" data-ga="prod-rm">Remove</button></div>`;
  if (p.startsWith('ref')) {
    const i = +p.slice(3), r = GN.refs[i];
    if (r) h = `<h4>Reference ${i + 1}</h4><p class="gpnote">What should the image take from it? References guide, they aren’t copied.</p>` + roles().map(x => `<button type="button" class="gopt" data-ga="role-set" data-i="${i}" data-v="${esc(x)}" aria-pressed="${x === r.role}"><span><b>${esc(x)}</b></span>${x === r.role ? `<i>${ICON.check}</i>` : ''}</button>`).join('') + `<div class="gprow"><button type="button" class="sbtn ghost sm2" data-ga="ref-rm" data-i="${i}">Remove</button></div>`;
  }
  return h ? `<div class="gpop gpop-${p.replace(/\d+$/, '')}" role="dialog" aria-label="Options">${h}</div>` : '';
}

function composer() {
  const m = modelInfo(GN.model), u = GN.usage && GN.usage.usage;
  const isSun = GN.model === 'sunburst';
  const prod = GN.product
    ? `<button type="button" class="gref2" data-ga="pop" data-p="product" aria-label="Product photo options"><img src="${GN.product.url}" alt=""><span class="gtag">Product</span></button>`
    : `<label class="gadd2"><input type="file" accept="image/png,image/jpeg,image/webp" hidden data-ga="up-product">${ICON.plus}<span>Product</span></label>`;
  const refs = GN.refs.map((r, i) => `<button type="button" class="gref2" data-ga="pop" data-p="ref${i}" aria-label="Reference ${i + 1} options"><img src="${r.url}" alt=""><span class="gtag">${esc(r.role)}</span></button>`).join('');
  const addRef = GN.refs.length < MAXREF ? `<label class="gadd2"><input type="file" accept="image/png,image/jpeg,image/webp" multiple hidden data-ga="up-ref">${ICON.img}<span>Image refs</span></label>` : '';
  const go = GN.busy ? `<span class="ggo2 busy" id="gpBusy" title="Generating">${progPct()}%</span>`
    : `<button type="button" class="ggo2" id="gpGo" data-ga="generate" aria-label="${isSun ? 'Review and approve Sunburst run' : 'Generate'}" title="${isSun ? 'Sunburst runs ask for approval first' : 'Generate'}">${ICON.up}</button>`;
  return `<div class="gbar" id="gbar">${popover()}
  <div class="gbar-top"><div class="gbar-refs">${prod}${refs}${addRef}</div>
  <div class="gbar-tr">${pill('skill', ICON.at, esc(skillName() || 'Studio template'))}<button type="button" class="gpill gsq${GN.pop === 'settings' ? ' on' : ''}" data-ga="pop" data-p="settings" aria-label="Client and campaign" title="${esc(GN.client || 'Aftermorphe')}${GN.campaign ? ' · ' + esc(GN.campaign) : ''}">${ICON.sliders}</button></div></div>
  <textarea class="gbar-in" data-ga="field" data-k="brief" maxlength="20000" rows="2" aria-label="Creative brief" placeholder="Describe your image: scene, light, background, mood. e.g. Bottle on dark travertine, warm window light from the left…">${esc(GN.brief)}</textarea>
  <div class="gbar-bot">${pill('model', logo(m.maker), esc(m.name))}${pill('aspect', ICON.rect, GN.aspect)}${pill('quality', ICON.tag, GN.quality[0].toUpperCase() + GN.quality.slice(1))}${pill('n', ICON.layers, GN.n)}${GN.skill ? '' : pill('direction', ICON.wand, esc(GN.direction))}
  <span class="gsp"></span>${u ? `<span class="gspend" title="Spend this month · images today: ${u.todayImages}${u.dailyLimit ? ' of ' + u.dailyLimit : ''}">${ICON.img}<span>${usd(u.monthUSD)}${u.capUSD ? ' of ' + usd(u.capUSD) : ''}</span></span>` : ''}${go}</div></div>`;
}

// ---------- live progress (like ChatGPT: blurry previews that sharpen) ----------
// Each variation moves through milestones from the server's stream; between
// them the bar creeps on slowly so it never sits still. OpenAI doesn't report
// a true percentage, so this is an honest estimate tied to real events.
const MILE = { sending: 6, started: 15, done: 90 };
const partialMile = step => 15 + Math.round(step * 60 / (GN.prog.steps + 1));
let progTimer = null;
function progStart(n, aspect) {
  GN.prog = { n, aspect, steps: 2, phase: 'sending', t0: Date.now(), vars: Array.from({ length: n }, () => ({ pct: 0, floor: MILE.sending, next: MILE.started, img: '', step: 0, done: false })) };
  clearInterval(progTimer); progTimer = setInterval(progTick, 200);
}
function progStop() { clearInterval(progTimer); progTimer = null; GN.prog = null; }
function progTick() {
  const G = GN.prog; if (!G) return;
  for (const v of G.vars) {
    if (v.pct < v.floor) v.pct = v.floor;
    const cap = Math.max(v.floor, v.next - 2);
    v.pct += Math.max(0, cap - v.pct) * 0.03; // slow creep toward the next milestone
  }
  paintProgress();
}
function progEvent(ev) {
  const G = GN.prog; if (!G) return;
  const v = G.vars[ev.i];
  if (ev.type === 'begin') { G.steps = ev.steps || 2; }
  if (ev.type === 'directing') { G.phase = 'directing'; G.skill = ev.skill; for (const x of G.vars) { x.floor = 6; x.next = 14; } }
  if (ev.type === 'directed') { G.phase = 'sending'; G.prompt = ev.prompt; for (const x of G.vars) { x.floor = 12; x.next = MILE.started; } }
  if (ev.type === 'started' && v) { G.phase = 'drawing'; v.floor = MILE.started; v.next = partialMile(1); }
  if (ev.type === 'partial' && v) { v.step = ev.step; v.img = ev.data; v.floor = partialMile(ev.step); v.next = ev.step >= G.steps ? MILE.done : partialMile(ev.step + 1); }
  if (ev.type === 'done' && v) { v.done = true; v.floor = MILE.done; v.next = 97; }
  if (ev.type === 'saving') { G.phase = 'saving'; for (const x of G.vars) { x.floor = Math.max(x.floor, 94); x.next = 99; } }
  paintProgress(true);
}
const progPct = () => { const G = GN.prog; return G ? Math.min(99, Math.round(G.vars.reduce((a, v) => a + v.pct, 0) / G.n)) : 0; };
function progPhase() {
  const G = GN.prog, secs = Math.round((Date.now() - G.t0) / 1000);
  if (G.phase === 'directing') return `Your skill “${G.skill}” is writing the art direction… · ${secs}s`;
  if (G.phase === 'sending') return (G.prompt ? 'Art direction ready. Sending it to GPT Image…' : 'Sending your brief to OpenAI…') + ` · ${secs}s`;
  if (G.phase === 'saving') return 'Saving to Drive and logging the run…';
  const any = G.vars.some(v => v.img), all = G.vars.every(v => v.done);
  return (all ? 'Finishing up' : any ? 'Refining details' : 'OpenAI is composing the scene') + ` · ${secs}s`;
}
function progressPanel() {
  const G = GN.prog;
  const tiles = G.vars.map((v, i) => `<div class="gptile" id="gpT${i}" style="aspect-ratio:${G.aspect.replace(':', ' / ')}"><img id="gpI${i}" alt="" ${v.img ? `src="data:image/jpeg;base64,${v.img}"` : 'hidden'} class="gpimg s${v.done ? 9 : v.step}"><div class="gpshim" aria-hidden="true"></div><span class="gtag" id="gpP${i}">V${i + 1} · ${Math.round(v.pct)}%</span></div>`).join('');
  return `<section class="gresults"><div class="spanel" aria-live="polite"><div class="gphd"><div><h2 style="margin:0">Creating ${G.n} image${G.n > 1 ? 's' : ''}</h2><p class="note" id="gpPhase" style="margin:4px 0 0">${esc(progPhase())}</p></div><b class="gppct" id="gpPct">${progPct()}%</b></div>
  <div class="gpbar" role="progressbar" aria-label="Progress" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${progPct()}" id="gpBarW"><i id="gpBar" style="width:${progPct()}%"></i></div>
  <div class="ggrid" style="margin-top:14px">${tiles}</div></div></section>`;
}
function paintProgress(images) {
  const G = GN.prog; if (!G || P.page() !== 'gen') return;
  const pct = progPct(), set = (id, f) => { const el = document.getElementById(id); if (el) f(el); };
  set('gpPct', el => el.textContent = pct + '%');
  set('gpBar', el => el.style.width = pct + '%');
  set('gpBarW', el => el.setAttribute('aria-valuenow', pct));
  set('gpPhase', el => el.textContent = progPhase());
  set('gpBusy', el => el.textContent = pct + '%');
  G.vars.forEach((v, i) => {
    set('gpP' + i, el => el.textContent = `V${i + 1} · ${Math.round(v.pct)}%`);
    if (images) set('gpI' + i, el => { if (v.img && el.dataset.step !== String(v.step) + v.done) { el.src = 'data:image/jpeg;base64,' + v.img; el.hidden = false; el.dataset.step = String(v.step) + v.done; el.className = 'gpimg s' + (v.done ? 9 : v.step); } });
  });
}

function resultsPanel() {
  if (GN.prog) return progressPanel();
  const R = GN.round;
  if (!R) return '';
  const g = R.generation || {};
  const tiles = R.data.map((d, i) => `<button type="button" class="gtile" data-ga="pick" data-i="${i}" aria-pressed="${GN.sel === i}" aria-label="Select variation ${i + 1}" style="aspect-ratio:${R.aspect.replace(':', ' / ')}"><img src="data:image/jpeg;base64,${d}" alt="Variation ${i + 1}"><span class="gtag">V${i + 1}</span>${GN.sel === i ? '<span class="gtag gsel">Selected</span>' : ''}</button>`).join('');
  const f = R.images[GN.sel] || {};
  return `<section class="gresults"><div class="spanel"><div class="shd" style="margin-bottom:12px"><div><h2 style="margin:0">${esc(g.kind || 'Round')}</h2><p>${esc([g.model, g.quality, g.size].filter(Boolean).join(' · '))} · ${usd(R.cost)}</p></div></div>
  ${R.warning ? `<p class="adminnote">${esc(R.warning)}</p>` : ''}
  <div class="ggrid">${tiles}</div>
  ${R.prompt ? `<details class="gprompt"><summary>${R.skill ? 'Prompt written by ' + esc(R.skill) : 'Prompt sent to GPT Image'}</summary><p>${esc(R.prompt)}</p><button type="button" class="sbtn ghost sm2" data-ga="copy-prompt">Copy prompt</button></details>` : ''}
  <div class="gacts"><b>V${GN.sel + 1} selected</b><span class="gsp"></span>
  <a class="sbtn ghost sm2" download="${esc(f.name || 'image.jpg')}" href="data:image/jpeg;base64,${R.data[GN.sel]}">Download</a>
  ${f.link ? `<a class="sbtn ghost sm2" href="${esc(f.link)}" target="_blank" rel="noopener">Open in Drive</a>` : ''}
  <button type="button" class="sbtn ghost sm2" data-ga="edit-open"${GN.busy ? ' disabled' : ''}>Edit with prompt</button>
  <button type="button" class="sbtn ghost sm2" data-ga="more"${GN.busy ? ' disabled' : ''}>More like this</button>
  <button type="button" class="sbtn sm2" data-ga="final"${GN.busy ? ' disabled' : ''}>${GN.busy === 'edit' ? 'Working…' : 'Final in Sunburst'}</button><button type="button" class="sbtn ghost sm2" data-ga="round-close" aria-label="Close this round">✕</button></div></div></section>`;
}

// ---------- history: newest first, 10 runs a page ----------
const PER_PAGE = 10;
const runTime = x => x.at || x._createdAt || (x.created ? x.created + 'T00:00:00' : '');
const dayLabel = ts => { const d = new Date(ts); if (isNaN(d)) return 'Earlier'; const now = new Date(); const same = (a, b) => a.toDateString() === b.toDateString(); if (same(d, now)) return 'Today'; const y = new Date(now); y.setDate(now.getDate() - 1); if (same(d, y)) return 'Yesterday'; return d.toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: d.getFullYear() === now.getFullYear() ? undefined : 'numeric' }); };
const timeLabel = ts => { const d = new Date(ts); return isNaN(d) || !/T\d\d:\d\d/.test(ts) || /T00:00:00$/.test(ts) ? '' : d.toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit', hour12: false }); };
const fileIds = x => String(x.files || '').split('\n').map(l => l.trim()).filter(Boolean).map(l => { const m = l.match(/\/d\/([\w-]+)|[?&]id=([\w-]+)/); return { link: l, id: m ? (m[1] || m[2]) : '' }; });

function historyList() {
  return [...(P.D().gens || [])].filter(x => !GN.campaign || x.campaign === GN.campaign)
    .sort((a, b) => String(runTime(b)).localeCompare(String(runTime(a))) || String(b._id).localeCompare(String(a._id)));
}

function historyEntry(x) {
  const m = modelInfo(x.model), ts = runTime(x), files = fileIds(x);
  const text = String(x.brief || '').trim() || String(x.prompt || '').trim() || x.title || '';
  const imgs = files.length ? files.map((f, j) => `<a class="gthumb" href="${esc(f.link)}" target="_blank" rel="noopener" aria-label="Open V${j + 1} in Drive">${f.id ? `<img loading="lazy" src="/api/images/thumb/${esc(f.id)}" alt="V${j + 1}" onerror="this.replaceWith(Object.assign(document.createElement('span'),{className:'gthumb-x',textContent:'V${j + 1}'}))">` : `<span class="gthumb-x">V${j + 1}</span>`}</a>`).join('') : '<span class="gthumb gthumb-x">No files</span>';
  const chips = [
    `<span class="gchip2">${logo(m.maker)}${esc(m.name)}</span>`,
    x.kind ? `<span class="gchip2">${esc(x.kind)}</span>` : '',
    x.quality && x.quality !== 'not recorded' ? `<span class="gchip2">${esc(x.quality[0].toUpperCase() + x.quality.slice(1))}</span>` : '',
    x.size ? `<span class="gchip2">${esc(x.size)}</span>` : '',
    `<span class="gchip2">${esc(x.images || files.length || 0)} img</span>`,
    x.cost != null && x.cost !== '' ? `<span class="gchip2">${usd(x.cost)}</span>` : '',
    x.skill ? `<span class="gchip2" title="Creative director">${ICON.at}${esc(x.skill)}</span>` : '',
    x.client ? `<span class="gchip2">${esc(x.client)}</span>` : '',
    x.campaign ? `<span class="gchip2">${esc(x.campaign)}</span>` : '',
  ].join('');
  return `<article class="gent"><div class="gent-imgs n${Math.min(files.length, 4)}">${imgs}</div>
  <div class="gent-meta"><p class="gent-txt">${esc(text.length > 260 ? text.slice(0, 257) + '…' : text)}</p><div class="gchips2">${chips}</div>
  <div class="gent-acts">${timeLabel(ts) ? `<span class="note">${timeLabel(ts)}</span>` : ''}${x.prompt ? `<button type="button" class="gtxt" data-ga="copy-hprompt" data-id="${esc(x._id)}">Copy prompt</button>` : ''}</div></div></article>`;
}

function historySection() {
  const L = historyList(), pages = Math.max(1, Math.ceil(L.length / PER_PAGE));
  GN.page = Math.min(Math.max(1, GN.page || 1), pages);
  const from = (GN.page - 1) * PER_PAGE, shown = L.slice(from, from + PER_PAGE);
  let body = '', day = '';
  for (const x of shown) {
    const d = dayLabel(runTime(x));
    if (d !== day) { body += `<h3 class="gday">${esc(d)}</h3>`; day = d; }
    body += historyEntry(x);
  }
  const nums = [];
  for (let i = 1; i <= pages; i++) if (i === 1 || i === pages || Math.abs(i - GN.page) <= 1) nums.push(i); else if (nums[nums.length - 1] !== '…') nums.push('…');
  const pager = pages > 1 ? `<nav class="gpager" aria-label="History pages"><button type="button" class="gpg" data-ga="page" data-v="${GN.page - 1}"${GN.page === 1 ? ' disabled' : ''}>‹ Prev</button>${nums.map(n => n === '…' ? '<span class="gpg-gap">…</span>' : `<button type="button" class="gpg" data-ga="page" data-v="${n}" aria-current="${n === GN.page ? 'page' : 'false'}">${n}</button>`).join('')}<button type="button" class="gpg" data-ga="page" data-v="${GN.page + 1}"${GN.page === pages ? ' disabled' : ''}>Next ›</button></nav>` : '';
  return `<section class="ghist" id="ghist" aria-label="History"><div class="ghist-hd"><h2>${GN.campaign ? esc(GN.campaign) + ' · history' : 'History'}</h2><span class="note">${L.length ? `${from + 1}–${from + shown.length} of ${L.length} runs` : ''}</span></div>
  ${L.length ? body + pager : '<p class="sempty">No images yet. Describe one below and press the arrow.</p>'}</section>`;
}

function pGen() {
  if (!GN.usage) { loadUsage(); return hd('Generate', 'studio', 'Loading…'); }
  if (GN.usage.error) return hd('Generate', 'studio', '') + `<div class="spanel"><p class="sempty">${esc(GN.usage.error)}</p></div>`;
  if (!GN.usage.enabled) return header() + `<div class="spanel"><h2>Turn on image generation</h2><p style="max-width:66ch">Add your OpenAI API key to the server as <code>OPENAI_API_KEY</code> (in Google Cloud: Secret Manager, then reference it in the Cloud Run service), and redeploy. Optional limits: <code>IMAGE_MONTHLY_CAP_USD</code> (default 25) and <code>IMAGE_DAILY_LIMIT</code> (default 50).</p></div>${historySection()}`;
  return header() + (GN.msg ? `<p class="adminnote">${esc(GN.msg)}</p>` : '') + `<div class="gwrap">${resultsPanel()}${historySection()}${composer()}</div>`;
}

// ---------- running ----------
function genBody() {
  return {
    client: GN.client, campaign: GN.campaign, brief: GN.brief, direction: GN.skill ? '' : GN.direction, aspect: GN.aspect, n: GN.n, model: GN.model, quality: GN.quality,
    skill: GN.skill || '', protect: GN.protect, product: GN.product ? { name: GN.product.name, data: GN.product.data } : {}, references: GN.refs.map(r => ({ name: r.name, data: r.data, role: r.role })),
  };
}
function editBody(extra) {
  const R = GN.round;
  return Object.assign({ client: GN.client, campaign: GN.campaign, aspect: R.aspect, protect: GN.protect, source: { name: 'selected.jpg', data: R.data[GN.sel] },
    product: GN.product ? { data: GN.product.data } : {}, parent: (R.generation && R.generation._id) || '', n: 1 }, extra);
}

// streamApi posts and reads the server's progress lines. Errors before the
// stream starts (validation, approval, budget) come back as normal JSON.
async function streamApi(path, body, onEvent) {
  const r = await fetch(path, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-Studio': '1', 'Accept': 'application/x-ndjson' }, body: JSON.stringify(body) });
  if (r.status === 401) { location.href = '/studio/login'; throw new Error('signed out'); }
  if (!r.ok || !(r.headers.get('Content-Type') || '').includes('ndjson')) {
    let data = {}; try { data = await r.json(); } catch (_) { }
    if (!r.ok) { const e = new Error(data.error || 'Request failed (' + r.status + ')'); e.status = r.status; e.data = data; throw e; }
    return data; // a plain JSON answer
  }
  const reader = r.body.getReader(), dec = new TextDecoder(); let buf = '', result = null;
  for (;;) {
    const { value, done } = await reader.read(); if (done) break;
    buf += dec.decode(value, { stream: true });
    let nl; while ((nl = buf.indexOf('\n')) >= 0) {
      const line = buf.slice(0, nl).trim(); buf = buf.slice(nl + 1); if (!line) continue;
      const ev = JSON.parse(line);
      if (ev.type === 'result') result = ev.result;
      else if (ev.type === 'error') throw new Error(ev.error);
      else onEvent(ev);
    }
  }
  if (!result) throw new Error('The connection closed before the images arrived. Check History: they may still have been saved.');
  return result;
}

async function run(path, body, busy) {
  GN.busy = busy; GN.msg = ''; progStart(body.n || 1, body.aspect || '1:1'); render();
  try {
    const out = await streamApi(path, body, progEvent);
    GN.round = { generation: out.generation, images: out.images || [], data: out.data || [], cost: out.costUSD, warning: out.warning || '', aspect: body.aspect || '1:1', prompt: out.prompt || '', skill: out.skill || '' };
    GN.sel = 0;
    if (out.generation && out.generation._id) upsert('gens', out.generation);
    if (out.usage && GN.usage) GN.usage.usage = out.usage;
  } catch (e) {
    if (e.status === 409 && e.data && e.data.needsApproval) { progStop(); GN.busy = ''; render(); return approve(path, body, busy, e.data); }
    GN.msg = e.message;
  }
  progStop(); GN.busy = ''; render();
}

function approve(path, body, busy, d) {
  GN.pending = { path, body, busy };
  const est = d.estimateUSD != null ? `About <b>${usd(d.estimateUSD)}</b>, based on your earlier runs at this setting.` : 'No estimate yet: there are no earlier runs at this setting. The real cost shows when it’s done.';
  $('#sform').innerHTML = `<h3>Approve a final-quality run</h3><p style="grid-column:1/-1;margin:0">${esc(d.model)} · ${esc(d.images)} image${d.images > 1 ? 's' : ''}. ${est}</p><p class="note" style="grid-column:1/-1;margin:0">Sunburst is slower and costs more than Flare. Use it for the image you’ve chosen.</p><div class="row"><button type="button" class="sbtn" data-ga="approve">Approve and run</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
  $('#smodal').hidden = false;
}

function editModal() {
  $('#sform').innerHTML = `<h3>Edit V${GN.sel + 1}</h3><label class="full">What should change?<textarea id="gEdit" placeholder="e.g. Make the background darker and add a soft reflection under the bottle. Keep everything else."></textarea></label><label class="chk full"><input type="checkbox" id="gEditSun"> Use Sunburst (more precise, needs approval)</label><div class="row"><button type="button" class="sbtn" data-ga="edit-go">Make the edit</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
  $('#smodal').hidden = false; setTimeout(() => $('#gEdit').focus(), 30);
}

async function addFiles(files, kind) {
  for (const f of [...files]) {
    try {
      const img = await readImage(f);
      if (kind === 'product') { GN.product = img; break; }
      if (GN.refs.length >= MAXREF) { toast('Up to 3 references.'); break; }
      GN.refs.push(Object.assign(img, { role: roles()[Math.min(GN.refs.length, roles().length - 1)] }));
    } catch (e) { toast(e.message); }
  }
  render();
}

// ---------- events ----------
document.addEventListener('click', e => {
  if (GN.pop && P.page() === 'gen' && !e.target.closest('.gpop') && !e.target.closest('[data-ga="pop"]')) { GN.pop = null; render(); }
  const b = e.target.closest('[data-ga]'); if (!b || b.tagName === 'INPUT' || b.tagName === 'SELECT' || b.tagName === 'TEXTAREA') return;
  const a = b.dataset.ga;
  if (a === 'pop') { GN.pop = GN.pop === b.dataset.p ? null : b.dataset.p; return render(); }
  if (a === 'set') { const k = b.dataset.k, v = b.dataset.v; GN[k] = k === 'n' ? +v : v; if (k === 'model' && v === 'sunburst' && GN.quality === 'low') GN.quality = 'high'; GN.pop = null; return render(); }
  if (a === 'role-set') { const r = GN.refs[+b.dataset.i]; if (r) r.role = b.dataset.v; GN.pop = null; return render(); }
  if (a === 'ref-rm') { GN.refs.splice(+b.dataset.i, 1); GN.pop = null; return render(); }
  if (a === 'prod-rm') { GN.product = null; GN.pop = null; return render(); }
  if (a === 'page') { GN.page = +b.dataset.v; render(); const h = document.getElementById('ghist'); if (h) h.scrollIntoView({ block: 'start' }); return; }
  if (a === 'round-close') { GN.round = null; return render(); }
  if (a === 'copy-hprompt') { const x = (P.D().gens || []).find(g => g._id === b.dataset.id); if (x && x.prompt && navigator.clipboard) navigator.clipboard.writeText(x.prompt).then(() => toast('Prompt copied.')); return; }
  if (a === 'pick') { GN.sel = +b.dataset.i; return render(); }
  if (a === 'generate') {
    if (!GN.product && !GN.brief.trim()) return toast('Add a product photo or a creative brief first.');
    GN.pop = null; GN.page = 1;
    return run('/api/images/generate', genBody(), 'gen');
  }
  if (a === 'approve') { const p = GN.pending; GN.pending = null; $('#smodal').hidden = true; if (p) run(p.path, Object.assign({}, p.body, { approved: true }), p.busy); return; }
  if (a === 'edit-open') return editModal();
  if (a === 'edit-go') {
    const t = ($('#gEdit') || {}).value || ''; if (!t.trim()) return toast('Say what should change.');
    const sun = ($('#gEditSun') || {}).checked; $('#smodal').hidden = true;
    return run('/api/images/edit', editBody({ instruction: t, model: sun ? 'sunburst' : 'flare', quality: sun ? 'high' : GN.quality }), 'edit');
  }
  if (a === 'more') return run('/api/images/edit', editBody({ instruction: 'Make a fresh variation of this image: a different camera angle and arrangement of the scene, same mood, lighting style and colours.', model: 'flare', quality: GN.quality, n: 2 }), 'edit');
  if (a === 'final') return run('/api/images/edit', editBody({ final: true }), 'edit');
  if (a === 'copy-prompt') { const t = GN.round && GN.round.prompt; if (t && navigator.clipboard) navigator.clipboard.writeText(t).then(() => toast('Prompt copied.')); return; }
});
document.addEventListener('change', e => {
  const t = e.target, a = t.dataset && t.dataset.ga; if (!a) return;
  if (a === 'up-product' || a === 'up-ref') { const fl = [...t.files]; t.value = ''; return addFiles(fl, a === 'up-product' ? 'product' : 'ref'); }
  if (a === 'role') { const r = GN.refs[+t.dataset.i]; if (r) r.role = t.value; return; }
  if (a === 'field') { GN[t.dataset.k] = t.value; if (t.dataset.k === 'campaign') { GN.page = 1; render(); } else if (t.dataset.k === 'client') render(); }
});
document.addEventListener('input', e => { const t = e.target; if (t.dataset && t.dataset.ga === 'field') GN[t.dataset.k] = t.value; });
document.addEventListener('keydown', e => {
  if (P.page() !== 'gen') return;
  if (e.key === 'Escape' && GN.pop) { GN.pop = null; render(); }
  if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && e.target.classList && e.target.classList.contains('gbar-in')) { const g = document.getElementById('gpGo'); if (g) g.click(); }
});
// Drop images on the prompt bar: the first becomes the product if there is
// none yet, the rest become references.
['dragover', 'drop'].forEach(ev => document.addEventListener(ev, e => {
  if (P.page() !== 'gen') return; const dz = e.target.closest && e.target.closest('.gbar'); if (!dz) return;
  e.preventDefault(); if (ev === 'drop') addFiles(e.dataTransfer.files, GN.product ? 'ref' : 'product');
}));

window.AMC.pages.gen = pGen;
}
