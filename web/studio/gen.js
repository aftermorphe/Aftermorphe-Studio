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
  busy: '', msg: '', pending: null, pop: null, page: 1, view: null, local: {}, warn: '',
  mode: 'image', project: '', vproject: '', // Video mode: shots for a project (vproj.js)
};
try { if (localStorage.getItem('am-gen-mode') === 'video') GN.mode = 'video'; } catch (_) { }
const MAXREF = 8, MAXSIDE = 1536;
const TAGN = { Image: 0, Video: 0 }; // paste order: @Image1, @Image2, @Video1…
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
  if (/^video\//.test(file.type)) return readVideo(file);
  return new Promise((resolve, reject) => {
    if (!/^image\/(png|jpeg|webp|gif)$/.test(file.type)) return reject(new Error((file.name || 'That file') + ' isn’t a PNG, JPEG, WebP or GIF image, or a video.'));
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

// A video (or a pasted clip) becomes a still from its first second: the
// image model takes pictures, so the frame stands in for the clip.
function readVideo(file) {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file), v = document.createElement('video');
    v.muted = true; v.playsInline = true; v.preload = 'auto';
    const fail = () => { URL.revokeObjectURL(url); reject(new Error('Couldn’t read a frame from ' + (file.name || 'the video') + '.')); };
    v.onerror = fail;
    v.onloadeddata = () => { v.currentTime = Math.min(1, (v.duration || 2) / 2); };
    v.onseeked = () => {
      const k = Math.min(1, MAXSIDE / Math.max(v.videoWidth, v.videoHeight));
      const c = document.createElement('canvas'); c.width = Math.round(v.videoWidth * k); c.height = Math.round(v.videoHeight * k);
      if (!c.width) return fail();
      c.getContext('2d').drawImage(v, 0, 0, c.width, c.height);
      URL.revokeObjectURL(url);
      const durl = c.toDataURL('image/jpeg', 0.9);
      resolve({ name: file.name || 'video', url: durl, data: durl.split(',')[1], video: true });
    };
    // Only ever a blob: URL made from the chosen file, never page text.
    if (!url.startsWith('blob:')) return fail();
    v.src = url;
  });
}

// tagFor gives the next @Image / @Video name, in paste (or upload) order.
function tagFor(img) { const k = img.video ? 'Video' : 'Image'; TAGN[k]++; return k + TAGN[k]; }
function addRef(img) {
  if (GN.refs.length >= MAXREF) { toast(`Up to ${MAXREF} references. Remove one first.`); return null; }
  img.tag = tagFor(img);
  img.role = roles().includes('Whole look') ? 'Whole look' : roles()[0];
  GN.refs.push(img);
  return img;
}

const campaignNames = () => [...new Set(P.D().camps.map(c => String(c.name || '')).filter(Boolean))].sort();
const opts = (list, cur, none) => `<option value="">${esc(none)}</option>` + list.map(v => `<option${v === cur ? ' selected' : ''}>${esc(v)}</option>`).join('');

function header() {
  const sw = `<div class="sseg" role="group" aria-label="Make"><button type="button" data-ga="mode" data-v="image" aria-pressed="${GN.mode === 'image'}">Image</button><button type="button" data-ga="mode" data-v="video" aria-pressed="${GN.mode === 'video'}">Video</button></div>`;
  return hd('Generate', 'studio', GN.mode === 'video' ? 'Shots with Muse Video 2 or Kling from a project’s @assets: characters, products, places, reference videos and voices.' : 'Product photo in, campaign visuals out. Saved to Drive and logged against the campaign.', sw);
}
const vpList = () => (window.AMV ? window.AMV.projects() : []).filter(p => p.status !== 'Archived');

// ---------- models (each with its maker's logo) ----------
// Logos load from /studio/logos/<maker>.svg (add the official file there);
// until then a neutral badge with the maker's initial shows instead.
const FINAL_MODELS = [['sunburst', 'GPT Image 2.6 Sunburst', 'Most precise. Asks for approval first.'], ['gpt2', 'GPT Image 2', 'The earlier model. A different look, often cheaper.'], ['flare', 'GPT Image 2.6 Flare', 'Fastest and cheapest, for a quick clean-up.']];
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
  mic: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="3" width="6" height="11" rx="3"/><path d="M5 11a7 7 0 0 0 14 0M12 18v3"/></svg>',
  stop: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="7" y="7" width="10" height="10" rx="2"/></svg>',
  plus: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg>',
  check: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m5 12 5 5 9-10"/></svg>',
  dl: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4v11M7 10l5 5 5-5M5 20h14"/></svg>',
  x: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18"/></svg>',
  left: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7"/></svg>',
  right: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m9 5 7 7-7 7"/></svg>',
  edit: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 20h4L19 9l-4-4L4 16v4z"/><path d="m13 7 4 4"/></svg>',
  trash: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16"/><path d="M9 7V4h6v3"/><path d="M6 7l1 13h10l1-13"/><path d="M10 11v6M14 11v6"/></svg>',
  redo: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 12a8 8 0 1 1-2.3-5.6"/><path d="M20 4v5h-5"/></svg>',
  spark: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m12 3 1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8z"/></svg>',
  palette: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3a9 9 0 1 0 0 18c1.1 0 1.6-.8 1.6-1.6 0-1.4-1.1-1.6-1.1-2.7 0-.9.7-1.5 1.6-1.5H16a5 5 0 0 0 5-5C21 6.4 17 3 12 3z"/><circle cx="7.5" cy="11" r="1.2"/><circle cx="10" cy="7" r="1.2"/><circle cx="14.5" cy="7" r="1.2"/></svg>',
  box: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m12 3 8 4.5v9L12 21l-8-4.5v-9z"/><path d="m4 7.5 8 4.5 8-4.5M12 12v9"/></svg>',
  ext: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M14 4h6v6M20 4l-9 9M18 14v5H5V6h5"/></svg>',
  copy: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V5a1 1 0 0 0-1-1H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h3"/></svg>',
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
  if (p === 'settings') {
    if (window.AMV && !window.AMV.projects().length) window.AMV.load();
    const vps = vpList().filter(x => String(x.client || '').toLowerCase() === String(GN.client || '').toLowerCase());
    h = `<h4>Client and campaign</h4><div class="dform gpform"><label>Client<select data-ga="field" data-k="client">${opts(clientNames(), GN.client, 'Aftermorphe (own brand)')}</select></label><label>Campaign<select data-ga="field" data-k="campaign">${opts(campaignNames(), GN.campaign, 'No campaign')}</select></label><label class="full">Also add to project<select data-ga="field" data-k="project"><option value="">No project</option>${vps.map(x => `<option value="${esc(x._id)}"${x._id === GN.project ? ' selected' : ''}>${esc(x.name)}</option>`).join('')}</select></label></div><p class="gpnote">The campaign also filters the history below. With a project chosen, new images become its assets, ready to use as @references in video shots.</p>`;
  }
  if (p === 'product' && GN.product) h = `<h4>Product photo</h4><p class="gpnote">Kept as the subject. ${esc(GN.product.name)}</p><label class="gprot">Don’t change<input data-ga="field" data-k="protect" value="${esc(GN.protect)}" placeholder="e.g. bottle, label, cap" maxlength="200"></label><div class="gprow"><label class="sbtn ghost sm2">Replace<input type="file" accept="image/png,image/jpeg,image/webp" hidden data-ga="up-product"></label><button type="button" class="sbtn ghost sm2" data-ga="prod-rm">Remove</button></div>`;
  if (p.startsWith('ref')) {
    const i = +p.slice(3), r = GN.refs[i];
    if (r) h = `<h4>@${esc(r.tag || 'Reference ' + (i + 1))}${r.video ? ' · video still' : ''}</h4><p class="gpnote">Write @${esc(r.tag || '')} in the brief to point at it. What should the image take from it? References guide, they aren’t copied.</p>` + roles().map(x => `<button type="button" class="gopt" data-ga="role-set" data-i="${i}" data-v="${esc(x)}" aria-pressed="${x === r.role}"><span><b>${esc(x)}</b></span>${x === r.role ? `<i>${ICON.check}</i>` : ''}</button>`).join('') + `<div class="gprow"><button type="button" class="sbtn ghost sm2" data-ga="ref-rm" data-i="${i}">Remove</button></div>`;
  }
  return h ? `<div class="gpop gpop-${p.replace(/\d+$/, '')}" role="dialog" aria-label="Options">${h}</div>` : '';
}

function composer() {
  const m = modelInfo(GN.model), u = GN.usage && GN.usage.usage;
  const isSun = GN.model === 'sunburst';
  const prod = GN.product
    ? `<button type="button" class="gref2" data-ga="pop" data-p="product" aria-label="Product photo options"><img src="${esc(GN.product.url)}" alt=""><span class="gtag">Product</span></button>`
    : `<label class="gadd2"><input type="file" accept="image/png,image/jpeg,image/webp" hidden data-ga="up-product">${ICON.plus}<span>Product</span></label>`;
  const refs = GN.refs.map((r, i) => `<button type="button" class="gref2" data-ga="pop" data-p="ref${i}" aria-label="Reference @${esc(r.tag || '')} options" title="@${esc(r.tag || '')} · ${esc(r.role)}"><img src="${esc(r.url)}" alt=""><span class="gtag">@${esc(r.tag || 'ref')}</span></button>`).join('');
  const addRef = GN.refs.length < MAXREF ? `<label class="gadd2"><input type="file" accept="image/png,image/jpeg,image/webp,image/gif,video/*" multiple hidden data-ga="up-ref">${ICON.img}<span>Refs · or paste</span></label>` : '';
  const go = GN.busy ? `<span class="ggo2 busy" id="gpBusy" title="Generating">${progPct()}%</span>`
    : `<button type="button" class="ggo2" id="gpGo" data-ga="generate" aria-label="${isSun ? 'Review and approve Sunburst run' : 'Generate'}" title="${isSun ? 'Sunburst runs ask for approval first' : 'Generate'}">${ICON.up}</button>`;
  return `<div class="gbar" id="gbar">${popover()}
  <div class="gbar-top"><div class="gbar-refs">${prod}${refs}${addRef}</div>
  <div class="gbar-tr">${pill('skill', ICON.at, esc(skillName() || 'Studio template'))}<button type="button" class="gpill gsq${GN.pop === 'settings' ? ' on' : ''}" data-ga="pop" data-p="settings" aria-label="Client and campaign" title="${esc(GN.client || 'Aftermorphe')}${GN.campaign ? ' · ' + esc(GN.campaign) : ''}">${ICON.sliders}</button></div></div>
  <textarea class="gbar-in" data-ga="field" data-k="brief" maxlength="20000" rows="2" aria-label="Creative brief" placeholder="Describe your image: scene, light, background, mood. e.g. Bottle on dark travertine, warm window light from the left…">${esc(GN.brief)}</textarea>
  <div class="gbar-bot">${pill('model', logo(m.maker), esc(m.name))}${pill('aspect', ICON.rect, GN.aspect)}${pill('quality', ICON.tag, GN.quality[0].toUpperCase() + GN.quality.slice(1))}${pill('n', ICON.layers, GN.n)}${GN.skill ? '' : pill('direction', ICON.wand, esc(GN.direction))}
  <span class="gsp"></span>${micBtn()}${u ? `<span class="gspend" title="Spend this month · images today: ${u.todayImages}${u.dailyLimit ? ' of ' + u.dailyLimit : ''}">${ICON.img}<span>${usd(u.monthUSD)}${u.capUSD ? ' of ' + usd(u.capUSD) : ''}</span></span>` : ''}${go}</div></div>`;
}

// ---------- dictation ----------
// The mic records in the browser, turns it into a small 16 kHz WAV and sends
// it to Gemini (free tier), which writes the brief in clear English, even
// from Hindi, Bengali or a mix. Without a Gemini key it uses the browser's
// own speech recognition where there is one (Chrome, Edge, Safari).
const DT = { st: '', t0: 0, rec: null, stream: null, chunks: [], timer: 0, sr: null, gem: null };
const DMAX = 170; // seconds
const SR = window.SpeechRecognition || window.webkitSpeechRecognition;
function micBtn() {
  if (DT.gem === null) { DT.gem = false; api('GET', '/api/assist/voices').then(r => { DT.gem = !!r.enabled; }).catch(() => { }); }
  if (!navigator.mediaDevices && !SR) return '';
  if (DT.st === 'rec') { const s = Math.floor((Date.now() - DT.t0) / 1000); return `<button type="button" class="gmic rec" data-ga="dictate" aria-label="Stop dictating" title="Stop and write the brief">${ICON.stop}<span id="gmicT">${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}</span></button>`; }
  if (DT.st === 'busy') return `<span class="gmic busy" title="Writing your brief"><span class="spin"></span><span>Writing…</span></span>`;
  return `<button type="button" class="gmic" data-ga="dictate" aria-label="Dictate the brief" title="Dictate: speak your brief (English, Hindi or Bengali)">${ICON.mic}</button>`;
}
function addBrief(text) {
  text = String(text || '').trim(); if (!text) return toast('Didn’t catch anything. Try again a little closer to the mic.');
  GN.brief = (GN.brief.trim() ? GN.brief.trim() + ' ' : '') + text; render();
  const t = document.querySelector('.gbar-in'); if (t) { t.focus(); t.setSelectionRange(t.value.length, t.value.length); }
}
async function dictate() {
  if (DT.st === 'busy') return;
  if (DT.st === 'rec') return stopDictate();
  if (!DT.gem && SR) return browserDictate();
  try { DT.stream = await navigator.mediaDevices.getUserMedia({ audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true } }); }
  catch (e) { return toast('Studio needs the microphone. Allow it in the browser’s site settings.'); }
  DT.chunks = []; DT.rec = new MediaRecorder(DT.stream);
  DT.rec.ondataavailable = e => { if (e.data && e.data.size) DT.chunks.push(e.data); };
  DT.rec.onstop = sendDictate;
  DT.rec.start(); DT.st = 'rec'; DT.t0 = Date.now(); render();
  DT.timer = setInterval(() => { const s = (Date.now() - DT.t0) / 1000; if (s >= DMAX) return stopDictate(); const el = document.getElementById('gmicT'); if (el) { const k = Math.floor(s); el.textContent = Math.floor(k / 60) + ':' + String(k % 60).padStart(2, '0'); } }, 250);
}
function stopDictate() {
  clearInterval(DT.timer);
  if (DT.sr) { try { DT.sr.stop(); } catch (_) { } return; }
  if (DT.rec && DT.rec.state !== 'inactive') DT.rec.stop();
  if (DT.stream) DT.stream.getTracks().forEach(t => t.stop());
  DT.st = 'busy'; render();
}
async function sendDictate() {
  try {
    const blob = new Blob(DT.chunks, { type: DT.rec.mimeType || 'audio/webm' });
    if (Date.now() - DT.t0 < 700 || !blob.size) throw new Error('That was too short. Hold the mic a little longer.');
    const wav = await toWav(blob);
    const r = await fetch('/api/assist/dictate', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'audio/wav', 'X-Studio': '1' }, body: wav });
    const d = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(d.error || 'Dictation failed');
    DT.st = ''; addBrief(d.text); return;
  } catch (e) { toast(e.message); }
  DT.st = ''; render();
}
// toWav decodes the recording and writes it as 16 kHz mono 16-bit PCM.
async function toWav(blob) {
  const AC = window.AudioContext || window.webkitAudioContext;
  const ac = new AC(), buf = await ac.decodeAudioData(await blob.arrayBuffer()); ac.close && ac.close();
  const rate = 16000, len = Math.max(1, Math.ceil(buf.duration * rate));
  const off = new OfflineAudioContext(1, len, rate), src = off.createBufferSource();
  src.buffer = buf; src.connect(off.destination); src.start();
  const pcm = (await off.startRendering()).getChannelData(0);
  const out = new DataView(new ArrayBuffer(44 + pcm.length * 2)), str = (o, s) => { for (let i = 0; i < s.length; i++) out.setUint8(o + i, s.charCodeAt(i)); };
  str(0, 'RIFF'); out.setUint32(4, 36 + pcm.length * 2, true); str(8, 'WAVEfmt '); out.setUint32(16, 16, true); out.setUint16(20, 1, true); out.setUint16(22, 1, true);
  out.setUint32(24, rate, true); out.setUint32(28, rate * 2, true); out.setUint16(32, 2, true); out.setUint16(34, 16, true); str(36, 'data'); out.setUint32(40, pcm.length * 2, true);
  for (let i = 0; i < pcm.length; i++) { const v = Math.max(-1, Math.min(1, pcm[i])); out.setInt16(44 + i * 2, v < 0 ? v * 0x8000 : v * 0x7fff, true); }
  return new Blob([out.buffer], { type: 'audio/wav' });
}
function browserDictate() {
  const r = new SR(); let said = '';
  r.lang = 'en-IN'; r.continuous = true; r.interimResults = false;
  r.onresult = e => { for (let i = e.resultIndex; i < e.results.length; i++) if (e.results[i].isFinal) said += e.results[i][0].transcript + ' '; };
  r.onerror = e => { if (e.error === 'not-allowed') toast('Studio needs the microphone. Allow it in the browser’s site settings.'); };
  r.onend = () => { clearInterval(DT.timer); DT.sr = null; DT.st = ''; said.trim() ? addBrief(said) : render(); };
  DT.sr = r; r.start(); DT.st = 'rec'; DT.t0 = Date.now(); render();
  DT.timer = setInterval(() => { const s = (Date.now() - DT.t0) / 1000; if (s >= DMAX) return stopDictate(); const el = document.getElementById('gmicT'); if (el) { const k = Math.floor(s); el.textContent = Math.floor(k / 60) + ':' + String(k % 60).padStart(2, '0'); } }, 250);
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
function progressEntry() {
  const G = GN.prog;
  const tiles = G.vars.map((v, i) => `<div class="gptile" id="gpT${i}" style="aspect-ratio:${G.aspect.replace(':', ' / ')}"><img id="gpI${i}" alt="" ${v.img ? `src="data:image/jpeg;base64,${v.img}"` : 'hidden'} class="gpimg s${v.done ? 9 : v.step}"><div class="gpshim" aria-hidden="true"></div><span class="gtag" id="gpP${i}">${Math.round(v.pct)}%</span></div>`).join('');
  return `<article class="gent glive" aria-live="polite"><div class="gent-imgs n${Math.min(G.n, 4)}">${tiles}</div>
  <div class="gent-meta"><p class="gent-txt">${esc(G.label || 'Creating your image')}</p><p class="note" id="gpPhase" style="margin:0">${esc(progPhase())}</p>
  <div class="gpbar" role="progressbar" aria-label="Progress" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${progPct()}" id="gpBarW"><i id="gpBar" style="width:${progPct()}%"></i></div><b class="gppct" id="gpPct">${progPct()}%</b></div></article>`;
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
    set('gpP' + i, el => el.textContent = `${Math.round(v.pct)}%`);
    if (images) set('gpI' + i, el => { if (v.img && el.dataset.step !== String(v.step) + v.done) { el.src = 'data:image/jpeg;base64,' + v.img; el.hidden = false; el.dataset.step = String(v.step) + v.done; el.className = 'gpimg s' + (v.done ? 9 : v.step); } });
  });
}

// ---------- history: newest first, 10 runs a page ----------
const PER_PAGE = 10;
const runTime = x => x.at || x._createdAt || (x.created ? x.created + 'T00:00:00' : '');
const dayLabel = ts => { const d = new Date(ts); if (isNaN(d)) return 'Earlier'; const now = new Date(); const same = (a, b) => a.toDateString() === b.toDateString(); if (same(d, now)) return 'Today'; const y = new Date(now); y.setDate(now.getDate() - 1); if (same(d, y)) return 'Yesterday'; return d.toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: d.getFullYear() === now.getFullYear() ? undefined : 'numeric' }); };
const timeLabel = ts => { const d = new Date(ts); return isNaN(d) || !/T\d\d:\d\d/.test(ts) || /T00:00:00$/.test(ts) ? '' : d.toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit', hour12: false }); };
const fileIds = x => String(x.files || '').split('\n').map(l => l.trim()).filter(Boolean).map(l => { const m = l.match(/\/d\/([\w-]+)|[?&]id=([\w-]+)/); return { link: l, id: m ? (m[1] || m[2]) : '' }; });

function historyList() {
  return [...(P.D().gens || [])].filter(x => !x.hidden && (!GN.campaign || x.campaign === GN.campaign))
    .sort((a, b) => String(runTime(b)).localeCompare(String(runTime(a))) || String(b._id).localeCompare(String(a._id)));
}

function historyEntry(x) {
  const m = modelInfo(x.model), ts = runTime(x), files = fileIds(x);
  const text = String(x.brief || '').trim() || String(x.prompt || '').trim() || x.title || '';
  const local = GN.local[x._id] || [];
  const n = Math.max(files.length, local.length);
  const src = j => (files[j] && files[j].id) ? `/api/images/thumb/${esc(files[j].id)}` : local[j] ? `data:image/jpeg;base64,${local[j]}` : '';
  const imgs = n ? Array.from({ length: n }, (_, j) => `<button type="button" class="gthumb" data-ga="view" data-id="${esc(x._id)}" data-i="${j}" aria-label="Open V${j + 1}">${src(j) ? `<img loading="lazy" src="${esc(src(j))}" alt="V${j + 1}" onerror="this.replaceWith(Object.assign(document.createElement('span'),{className:'gthumb-x',textContent:'V${j + 1}'}))">` : `<span class="gthumb-x">V${j + 1}</span>`}</button>`).join('') : '<span class="gthumb gthumb-x">No files</span>';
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
  return `<article class="gent"><div class="gent-imgs n${Math.min(n, 4)}">${imgs}</div>
  <div class="gent-meta"><p class="gent-txt">${esc(text.length > 260 ? text.slice(0, 257) + '…' : text)}</p><div class="gchips2">${chips}</div>
  <div class="gent-acts">${timeLabel(ts) ? `<span class="note">${timeLabel(ts)}</span>` : ''}<button type="button" class="gtxt" data-ga="reuse" data-id="${esc(x._id)}">Reuse prompt</button>${x.prompt ? `<button type="button" class="gtxt" data-ga="copy-hprompt" data-id="${esc(x._id)}">Copy prompt</button>` : ''}<button type="button" class="gtxt gdel" data-ga="del" data-id="${esc(x._id)}">Delete</button></div></div></article>`;
}

function historySection() {
  const L = historyList(), pages = Math.max(1, Math.ceil(L.length / PER_PAGE));
  GN.page = Math.min(Math.max(1, GN.page || 1), pages);
  const from = (GN.page - 1) * PER_PAGE, shown = L.slice(from, from + PER_PAGE);
  let body = GN.prog && GN.page === 1 ? `<h3 class="gday">Now</h3>` + progressEntry() : '', day = GN.prog && GN.page === 1 ? 'Now' : '';
  for (const x of shown) {
    const d = dayLabel(runTime(x));
    if (d !== day) { body += `<h3 class="gday">${esc(d)}</h3>`; day = d; }
    body += historyEntry(x);
  }
  const nums = [];
  for (let i = 1; i <= pages; i++) if (i === 1 || i === pages || Math.abs(i - GN.page) <= 1) nums.push(i); else if (nums[nums.length - 1] !== '…') nums.push('…');
  const pager = pages > 1 ? `<nav class="gpager" aria-label="History pages"><button type="button" class="gpg" data-ga="page" data-v="${GN.page - 1}"${GN.page === 1 ? ' disabled' : ''}>‹ Prev</button>${nums.map(n => n === '…' ? '<span class="gpg-gap">…</span>' : `<button type="button" class="gpg" data-ga="page" data-v="${n}" aria-current="${n === GN.page ? 'page' : 'false'}">${n}</button>`).join('')}<button type="button" class="gpg" data-ga="page" data-v="${GN.page + 1}"${GN.page === pages ? ' disabled' : ''}>Next ›</button></nav>` : '';
  return `<section class="ghist" id="ghist" aria-label="History"><div class="ghist-hd"><h2>${GN.campaign ? esc(GN.campaign) + ' · history' : 'History'}</h2><span class="note">${L.length ? `${from + 1}–${from + shown.length} of ${L.length} runs` : ''}</span></div>
  ${L.length || GN.prog ? body + pager : '<p class="sempty">No images yet. Describe one below and press the arrow.</p>'}</section>`;
}

function pGen() {
  if (GN.mode === 'video') return `<div class="gpage">` + header() + (window.AMV ? window.AMV.genVideo(GN.vproject, id => { GN.vproject = id; render(); }) : '') + `</div>`;
  if (!GN.usage) { loadUsage(); return hd('Generate', 'studio', 'Loading…'); }
  if (GN.usage.error) return hd('Generate', 'studio', '') + `<div class="spanel"><p class="sempty">${esc(GN.usage.error)}</p></div>`;
  if (!GN.usage.enabled) return header() + `<div class="spanel"><h2>Turn on image generation</h2><p style="max-width:66ch">Add your OpenAI API key to the server as <code>OPENAI_API_KEY</code> (in Google Cloud: Secret Manager, then reference it in the Cloud Run service), and redeploy. Optional limits: <code>IMAGE_MONTHLY_CAP_USD</code> (default 25) and <code>IMAGE_DAILY_LIMIT</code> (default 50).</p></div>${historySection()}`;
  return `<div class="gpage">` + header() + (GN.msg ? `<p class="adminnote">${esc(GN.msg)}</p>` : '') + (GN.warn ? `<p class="adminnote">${esc(GN.warn)}</p>` : '') + `<div class="gwrap">${historySection()}${composer()}</div>${viewer()}</div>`;
}

// ---------- running ----------
function genBody() {
  return {
    client: GN.client, campaign: GN.campaign, brief: GN.brief, direction: GN.skill ? '' : GN.direction, aspect: GN.aspect, n: GN.n, model: GN.model, quality: GN.quality,
    skill: GN.skill || '', protect: GN.protect, product: GN.product ? { name: GN.product.name, data: GN.product.data } : {}, references: GN.refs.map(r => ({ name: r.name, data: r.data, role: r.role, tag: r.tag || '', video: !!r.video })),
  };
}
// The image a viewer action works on: its Drive file, or the copy kept in
// the page when Drive isn't connected.
function viewSource(x, i) {
  const f = fileIds(x)[i];
  if (f && f.id) return { fileId: f.id };
  const d = (GN.local[x._id] || [])[i];
  return d ? { name: 'image.jpg', data: d } : null;
}
function editBody(x, i, extra) {
  return Object.assign({ client: x.client || GN.client, campaign: x.campaign || GN.campaign, aspect: aspectOf(x.size), protect: GN.protect, source: viewSource(x, i), parent: x._id || '', n: 1 }, extra);
}
const ASPECTS = { '1:1': 1, '4:5': 0.8, '9:16': 0.5625, '16:9': 1.778 };
function aspectOf(size) {
  const m = String(size || '').match(/(\d+)\s*x\s*(\d+)/); if (!m) return GN.aspect;
  const r = +m[1] / +m[2]; let best = '1:1';
  for (const k in ASPECTS) if (Math.abs(ASPECTS[k] - r) < Math.abs(ASPECTS[best] - r)) best = k;
  return best;
}
const tierOf = api => { const m = modelInfo(api); return MODELS.some(x => x.id === m.id) ? m.id : 'flare'; };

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

async function run(path, body, busy, label) {
  // Clean slate: the prompt bar empties as soon as a new image is under way,
  // and gets its contents back if the run fails.
  const saved = busy === 'gen' ? { brief: GN.brief, product: GN.product, refs: GN.refs, protect: GN.protect } : null;
  if (saved) { GN.brief = ''; GN.product = null; GN.refs = []; GN.protect = ''; TAGN.Image = 0; TAGN.Video = 0; }
  GN.busy = busy; GN.msg = ''; GN.warn = ''; GN.view = null; GN.pop = null; GN.page = 1;
  progStart(body.n || 1, body.aspect || '1:1'); GN.prog.label = label || body.brief || body.instruction || '';
  render();
  try {
    const out = await streamApi(path, body, progEvent);
    const g = out.generation || {};
    if (g._id) {
      if (out.data && out.data.length) GN.local[g._id] = out.data;
      upsert('gens', g);
    }
    if (out.warning) GN.warn = out.warning;
    if (out.usage && GN.usage) GN.usage.usage = out.usage;
    if (GN.project && g._id) {
      const ids = fileIds(g).map(f => f.id).filter(Boolean);
      if (ids.length) api('POST', '/api/vp/' + encodeURIComponent(GN.project) + '/import', { files: ids, kind: 'Image' })
        .then(r => toast(`Added ${r.length} image${r.length === 1 ? '' : 's'} to the project.`)).catch(e => toast('Not added to the project: ' + e.message));
    }
  } catch (e) {
    if (saved && !GN.brief && !GN.product && !GN.refs.length) Object.assign(GN, saved);
    if (e.status === 409 && e.data && e.data.needsApproval) { progStop(); GN.busy = ''; render(); return approve(path, body, busy, e.data, label); }
    GN.msg = e.message;
  }
  progStop(); GN.busy = ''; render();
}

function approve(path, body, busy, d, label) {
  GN.pending = { path, body, busy, label };
  const est = d.estimateUSD != null ? `About <b>${usd(d.estimateUSD)}</b>, based on your earlier runs at this setting.` : 'No estimate yet: there are no earlier runs at this setting. The real cost shows when it’s done.';
  $('#sform').innerHTML = `<h3>Approve a final-quality run</h3><p style="grid-column:1/-1;margin:0">${esc(d.model)} · ${esc(d.images)} image${d.images > 1 ? 's' : ''}. ${est}</p><p class="note" style="grid-column:1/-1;margin:0">Sunburst is slower and costs more than Flare. Use it for the image you’ve chosen.</p><div class="row"><button type="button" class="sbtn" data-ga="approve">Approve and run</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
  $('#smodal').hidden = false;
}

// ---------- the viewer: click an image to see it large and work on it ----------
function viewItems() {
  const out = [];
  for (const x of historyList()) {
    const n = Math.max(fileIds(x).length, (GN.local[x._id] || []).length);
    for (let i = 0; i < n; i++) out.push({ x, i });
  }
  return out;
}
const fullSrc = (x, i) => { const f = fileIds(x)[i]; if (f && f.id) return `/api/images/thumb/${encodeURIComponent(f.id)}?w=2048`; const d = (GN.local[x._id] || [])[i]; return d ? `data:image/jpeg;base64,${d}` : ''; };
const ago = ts => { const s = (Date.now() - new Date(ts)) / 1000; if (!(s >= 0)) return ''; if (s < 60) return 'just now'; if (s < 3600) return Math.round(s / 60) + ' min ago'; if (s < 86400) return Math.round(s / 3600) + ' h ago'; return Math.round(s / 86400) + ' days ago'; };

function viewer() {
  const V = GN.view; if (!V) return '';
  const items = viewItems(), k = items.findIndex(t => t.x._id === V.id && t.i === V.i);
  if (k < 0) { GN.view = null; return ''; }
  const { x, i } = items[k], m = modelInfo(x.model), f = fileIds(x)[i], src = fullSrc(x, i);
  const text = String(x.prompt || x.brief || '').trim();
  const can = !!viewSource(x, i), busy = !!GN.busy;
  const btn = (a, icon, label, primary) => `<button type="button" class="gvbtn${primary ? ' pri' : ''}" data-ga="${a}"${(!can && /^v-(ref|product|more|edit|edit-go|final)$/.test(a)) || (busy && /^v-(edit-go|more|final)$/.test(a)) ? ' disabled' : ''}>${icon}<span>${label}</span></button>`;
  return `<div class="gview" role="dialog" aria-modal="true" aria-label="Image V${i + 1}">
  <aside class="gv-side">
    <div class="gv-top"><span class="note">${esc(ago(runTime(x)))}</span><span class="gsp"></span>
      ${src ? `<a class="gvicon" href="${src}" download="${esc((x.title || 'image').replace(/[^\w\- ]+/g, '').trim() || 'image')} V${i + 1}.jpg" aria-label="Download">${ICON.dl}</a>` : ''}
      ${f ? `<a class="gvicon" href="${esc(f.link)}" target="_blank" rel="noopener" aria-label="Open in Drive">${ICON.ext}</a>` : ''}<button type="button" class="gvicon" data-ga="del" data-id="${esc(x._id)}" aria-label="Delete this run" title="Delete this run">${ICON.trash}</button></div>
    <h4>Prompt${x.skill ? ` <span class="note">by ${esc(x.skill)}</span>` : ''}</h4>
    <div class="gv-prompt">${esc(text || 'No prompt was recorded for this run.')}</div>
    <div class="gchips2">${`<span class="gchip2">${logo(m.maker)}${esc(m.name)}</span>`}${x.quality && x.quality !== 'not recorded' ? `<span class="gchip2">${esc(x.quality)}</span>` : ''}${x.size ? `<span class="gchip2">${esc(x.size)}</span>` : ''}${x.cost != null && x.cost !== '' ? `<span class="gchip2">${usd(x.cost)}</span>` : ''}</div>
    <div class="gv-acts">
      ${text ? btn('v-copy', ICON.copy, 'Copy prompt') : ''}
      ${btn('v-ref', ICON.palette, 'Use as reference')}
      ${btn('v-product', ICON.box, 'Use as product')}
      ${btn('reuse', ICON.redo, 'Reuse prompt')}
      ${btn('v-more', ICON.layers, 'More like this')}
      ${V.edit ? `<div class="gv-edit"><textarea id="gvEdit" rows="3" placeholder="What should change? e.g. Make the background darker and add a soft reflection under the bottle.">${esc(V.text || '')}</textarea>
        <label class="chk"><input type="checkbox" id="gvSun"${V.sun ? ' checked' : ''}> Use Sunburst (more precise, needs approval)</label>
        <div class="gprow" style="padding:0">${btn('v-edit-go', ICON.edit, 'Make the edit', true)}<button type="button" class="gvbtn" data-ga="v-edit">Cancel</button></div></div>`
      : btn('v-edit', ICON.edit, 'Edit image')}
      ${V.final ? `<div class="gv-edit"><h4 style="margin:0">Make the final with</h4>
        <label class="gfsel">${logo('openai')}<select id="gvFm" aria-label="Model for the final">${FINAL_MODELS.map(([id, name]) => `<option value="${id}"${(V.fm || 'sunburst') === id ? ' selected' : ''}>${esc(name)}</option>`).join('')}</select><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m7 10 5 5 5-5"/></svg></label>
        <p class="note gfdesc">${esc((FINAL_MODELS.find(f => f[0] === (V.fm || 'sunburst')) || FINAL_MODELS[0])[2])}</p>
        <div class="gfq" role="group" aria-label="Quality">${['medium', 'high'].map(q => `<button type="button" data-ga="v-fq" data-v="${q}" aria-pressed="${(V.fq || 'high') === q}">${q === 'high' ? 'High' : 'Medium'}</button>`).join('')}</div>
        <div class="gprow" style="padding:0">${btn('v-final-go', ICON.spark, 'Make the final', true)}<button type="button" class="gvbtn" data-ga="v-final">Cancel</button></div></div>`
      : btn('v-final', ICON.spark, 'Make the final…', true)}
    </div>
    ${!can ? '<p class="note">This image isn’t in Drive, so it can only be viewed.</p>' : ''}
  </aside>
  <div class="gv-stage">${src ? `<img src="${esc(src)}" alt="V${i + 1}">` : '<p class="sempty">No image file for this run.</p>'}
    <button type="button" class="gvnav l" data-ga="v-nav" data-v="${k - 1}" aria-label="Previous image"${k === 0 ? ' disabled' : ''}>${ICON.left}</button>
    <button type="button" class="gvnav r" data-ga="v-nav" data-v="${k + 1}" aria-label="Next image"${k === items.length - 1 ? ' disabled' : ''}>${ICON.right}</button>
    <button type="button" class="gvclose" data-ga="v-close" aria-label="Close">${ICON.x}</button></div></div>`;
}
const viewed = () => { const V = GN.view; if (!V) return null; const x = (P.D().gens || []).find(g => g._id === V.id); return x ? { x, i: V.i } : null; };

// Load a viewed image as an input (reference or product) for the next run.
async function viewAsInput(kind) {
  const t = viewed(); if (!t) return;
  try {
    const r = await fetch(fullSrc(t.x, t.i), { credentials: 'same-origin' });
    if (!r.ok) throw new Error('Couldn’t load the image.');
    const blob = await r.blob();
    const img = await readImage(new File([blob], `V${t.i + 1}.jpg`, { type: blob.type || 'image/jpeg' }));
    if (kind === 'product') GN.product = img;
    else if (!addRef(img)) return;
    GN.view = null; render(); toast(kind === 'product' ? 'Added as the product photo.' : 'Added as a reference.');
  } catch (e) { toast(e.message); }
}

function reuse(x) {
  GN.brief = String(x.brief || '').trim() || String(x.prompt || '').trim();
  GN.model = tierOf(x.model);
  if (['low', 'medium', 'high'].includes(x.quality)) GN.quality = x.quality;
  if (x.size) GN.aspect = aspectOf(x.size);
  const sk = ((GN.usage && GN.usage.skills) || []).find(k => k.name === x.skill);
  GN.skill = sk ? sk.id : x.skill ? GN.skill : '';
  if (x.client) GN.client = x.client;
  if (x.campaign) GN.campaign = x.campaign;
  GN.view = null; render();
  const t = document.querySelector('.gbar-in'); if (t) { t.focus(); t.setSelectionRange(t.value.length, t.value.length); }
}

async function addFiles(files, kind) {
  for (const f of [...files]) {
    try {
      const img = await readImage(f);
      if (kind === 'product') { GN.product = img; break; }
      if (!addRef(img)) break;
    } catch (e) { toast(e.message); }
  }
  render();
}

// ---------- events ----------
document.addEventListener('click', e => {
  if (GN.pop && P.page() === 'gen' && !e.target.closest('.gpop') && !e.target.closest('[data-ga="pop"]')) { GN.pop = null; render(); }
  const b = e.target.closest('[data-ga]'); if (!b || b.tagName === 'INPUT' || b.tagName === 'SELECT' || b.tagName === 'TEXTAREA') return;
  const a = b.dataset.ga;
  if (a === 'mode') { GN.mode = b.dataset.v; GN.pop = null; try { localStorage.setItem('am-gen-mode', GN.mode); } catch (_) { } return render(); }
  if (a === 'pop') { GN.pop = GN.pop === b.dataset.p ? null : b.dataset.p; return render(); }
  if (a === 'set') { const k = b.dataset.k, v = b.dataset.v; GN[k] = k === 'n' ? +v : v; if (k === 'model' && v === 'sunburst' && GN.quality === 'low') GN.quality = 'high'; GN.pop = null; return render(); }
  if (a === 'role-set') { const r = GN.refs[+b.dataset.i]; if (r) r.role = b.dataset.v; GN.pop = null; return render(); }
  if (a === 'ref-rm') { GN.refs.splice(+b.dataset.i, 1); if (!GN.refs.length) { TAGN.Image = 0; TAGN.Video = 0; } GN.pop = null; return render(); }
  if (a === 'prod-rm') { GN.product = null; GN.pop = null; return render(); }
  if (a === 'page') { GN.page = +b.dataset.v; render(); const h = document.getElementById('ghist'); if (h) h.scrollIntoView({ block: 'start' }); return; }
  if (a === 'copy-hprompt') { const x = (P.D().gens || []).find(g => g._id === b.dataset.id); if (x && x.prompt && navigator.clipboard) navigator.clipboard.writeText(x.prompt).then(() => toast('Prompt copied.')); return; }
  if (a === 'dictate') return dictate();
  if (a === 'generate') {
    if (!GN.product && !GN.brief.trim()) return toast('Add a product photo or describe the image first.');
    return run('/api/images/generate', genBody(), 'gen');
  }
  if (a === 'approve') { const p = GN.pending; GN.pending = null; $('#smodal').hidden = true; if (p) run(p.path, Object.assign({}, p.body, { approved: true }), p.busy, p.label); return; }
  if (a === 'view') { GN.view = { id: b.dataset.id, i: +b.dataset.i }; GN.pop = null; return render(); }
  if (a === 'v-close') { GN.view = null; return render(); }
  if (a === 'v-nav') { const it = viewItems()[+b.dataset.v]; if (it) GN.view = { id: it.x._id, i: it.i }; return render(); }
  if (a === 'reuse') { const x = b.dataset.id ? (P.D().gens || []).find(g => g._id === b.dataset.id) : (viewed() || {}).x; if (x) reuse(x); return; }
  if (a === 'v-copy') { const t = viewed(); const p = t && (t.x.prompt || t.x.brief); if (p && navigator.clipboard) navigator.clipboard.writeText(p).then(() => toast('Prompt copied.')); return; }
  if (a === 'v-ref') return viewAsInput('ref');
  if (a === 'v-product') return viewAsInput('product');
  if (a === 'v-edit') { GN.view.edit = !GN.view.edit; render(); const t = $('#gvEdit'); if (t) t.focus(); return; }
  if (a === 'v-edit-go') {
    const t = viewed(), txt = ($('#gvEdit') || {}).value || ''; if (!t) return; if (!txt.trim()) return toast('Say what should change.');
    const sun = ($('#gvSun') || {}).checked;
    return run('/api/images/edit', editBody(t.x, t.i, { instruction: txt, model: sun ? 'sunburst' : 'flare', quality: sun ? 'high' : GN.quality }), 'edit', 'Edit: ' + txt);
  }
  if (a === 'v-more') { const t = viewed(); if (!t) return; return run('/api/images/edit', editBody(t.x, t.i, { instruction: 'Make a fresh variation of this image: a different camera angle and arrangement of the scene, same mood, lighting style and colours.', model: 'flare', quality: GN.quality, n: 2 }), 'edit', 'More like V' + (t.i + 1)); }
  if (a === 'v-final') { if (GN.view) GN.view.final = !GN.view.final; return render(); }
  if (a === 'v-fm' || a === 'v-fq') { if (GN.view) GN.view[a === 'v-fm' ? 'fm' : 'fq'] = b.dataset.v; return render(); }
  if (a === 'v-final-go') { const t = viewed(); if (!t) return; const m = GN.view.fm || 'sunburst', q = GN.view.fq || 'high'; GN.view.final = false; return run('/api/images/edit', editBody(t.x, t.i, { final: true, model: m, quality: q }), 'edit', `Final (${(FINAL_MODELS.find(f => f[0] === m) || [, m])[1]}) of V${t.i + 1}`); }
  if (a === 'del') {
    const x = (P.D().gens || []).find(g => g._id === b.dataset.id); if (!x) return;
    const n = fileIds(x).length, txt = String(x.brief || x.prompt || x.title || '');
    $('#sform').innerHTML = `<h3>Delete this run from the history?</h3><p style="grid-column:1/-1;margin:0">${esc(txt.slice(0, 140))}${txt.length > 140 ? '…' : ''}</p>
      ${n ? `<label class="chk" style="grid-column:1/-1"><input type="checkbox" id="gdelTrash"> Also move its ${n === 1 ? 'image' : n + ' images'} to the Drive bin <span class="note">(restorable for 30 days; images used in a post are kept)</span></label>` : ''}
      <p class="note" style="grid-column:1/-1;margin:0">Its cost stays in your spend and the monthly budget.</p>
      <div class="row"><button type="button" class="sbtn warn" data-ga="del-go" data-id="${esc(x._id)}">Delete</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
    $('#smodal').hidden = false; return;
  }
  if (a === 'del-go') {
    const id = b.dataset.id, trash = !!($('#gdelTrash') || {}).checked; b.disabled = true;
    api('POST', `/api/images/history/${encodeURIComponent(id)}/remove`, { trash }).then(r => {
      $('#smodal').hidden = true; if (r.gen) upsert('gens', r.gen);
      if (GN.view && GN.view.id === id) GN.view = null;
      toast('Deleted from the history.' + (trash ? (r.trashed ? ` ${r.trashed} image${r.trashed > 1 ? 's' : ''} moved to the Drive bin.` : '') + (r.keptForPosts ? ` ${r.keptForPosts} kept because a post uses ${r.keptForPosts > 1 ? 'them' : 'it'}.` : '') : ''));
      render();
    }).catch(e => { b.disabled = false; toast(e.message); });
    return;
  }
});
document.addEventListener('change', e => {
  const t = e.target, a = t.dataset && t.dataset.ga; if (!a) return;
  if (a === 'up-product' || a === 'up-ref') { const fl = [...t.files]; t.value = ''; return addFiles(fl, a === 'up-product' ? 'product' : 'ref'); }
  if (a === 'role') { const r = GN.refs[+t.dataset.i]; if (r) r.role = t.value; return; }
  if (a === 'field') { GN[t.dataset.k] = t.value; if (t.dataset.k === 'campaign') { GN.page = 1; render(); } else if (t.dataset.k === 'client') { GN.project = ''; render(); } }
});
document.addEventListener('input', e => { const t = e.target; if (t.dataset && t.dataset.ga === 'field') GN[t.dataset.k] = t.value; if (t.id === 'gvEdit' && GN.view) GN.view.text = t.value; });
document.addEventListener('change', e => { if (e.target.id === 'gvSun' && GN.view) GN.view.sun = e.target.checked; if (e.target.id === 'gvFm' && GN.view) { GN.view.fm = e.target.value; render(); } });
document.addEventListener('keydown', e => {
  if (P.page() !== 'gen') return;
  if (GN.view && !(e.target.tagName === 'TEXTAREA' || e.target.tagName === 'INPUT')) {
    if (e.key === 'Escape') { GN.view = null; return render(); }
    if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') { const b = document.querySelector(`.gvnav.${e.key === 'ArrowLeft' ? 'l' : 'r'}`); if (b && !b.disabled) b.click(); return; }
  }
  if (e.key === 'Escape' && GN.pop) { GN.pop = null; render(); }
  if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && e.target.classList && e.target.classList.contains('gbar-in')) { const g = document.getElementById('gpGo'); if (g) g.click(); }
});
// Drop images on the prompt bar: the first becomes the product if there is
// none yet, the rest become references.
['dragover', 'drop'].forEach(ev => document.addEventListener(ev, e => {
  if (P.page() !== 'gen') return; const dz = e.target.closest && e.target.closest('.gbar'); if (!dz || dz.classList.contains('vpbar')) return;
  e.preventDefault(); if (ev === 'drop') addFiles(e.dataTransfer.files, GN.product ? 'ref' : 'product');
}));

// Paste images, GIFs or videos straight into the brief: each becomes a
// reference tagged @Image1, @Image2, @Video1… in paste order, and the tag
// is typed where the cursor is so the brief can point at it.
document.addEventListener('paste', async e => {
  const t = e.target; if (!t || !t.classList || !t.classList.contains('gbar-in') || t.id === 'vpPrompt') return; // Video mode has its own
  const files = [...(e.clipboardData && e.clipboardData.files || [])].filter(f => /^(image|video)\//.test(f.type));
  if (!files.length) return;
  e.preventDefault();
  let at = t.selectionStart, text = t.value, added = [];
  for (const f of files) {
    try { const img = addRef(await readImage(f)); if (!img) break; added.push('@' + img.tag); } catch (err) { toast(err.message); }
  }
  if (!added.length) return render();
  const ins = (at > 0 && !/\s$/.test(text.slice(0, at)) ? ' ' : '') + added.join(' ') + ' ';
  GN.brief = text.slice(0, at) + ins + text.slice(t.selectionEnd);
  render();
  const n = document.querySelector('.gbar-in'); if (n) { n.focus(); n.setSelectionRange(at + ins.length, at + ins.length); }
  toast(added.length === 1 ? added[0] + ' added as a reference.' : added.join(', ') + ' added as references.');
});

window.AMC.pages.gen = pGen;
window.AMG = { setClient: name => { GN.client = name || ''; GN.campaign = ''; GN.project = ''; GN.page = 1; } };
}
