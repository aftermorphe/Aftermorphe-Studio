/* Studio: the Generate page. Campaign images from OpenAI (GPT Image 2.6:
   Flare for drafts, Sunburst for finals), made by the Go server, saved to the
   Drive folder and logged as Generations in Notion. Loaded after create.js. */
'use strict';
{
const P = window.AMP;
const { esc, hd, api, toast, upsert, clientNames, fdt, COLS } = P;
const $ = q => document.querySelector(q);
const render = () => P.render();

const GN = {
  usage: null, loading: false, client: '', campaign: '', product: null, protect: '', refs: [],
  direction: 'Luxury editorial', aspect: '4:5', n: 2, model: 'flare', quality: 'medium', brief: '',
  busy: '', msg: '', round: null, sel: 0, pending: null,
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

const chip = (key, val, label, cur) => `<button type="button" class="gchip" data-ga="set" data-k="${key}" data-v="${esc(val)}" aria-pressed="${String(cur) === String(val)}">${esc(label)}</button>`;
const campaignNames = () => [...new Set(P.D().camps.map(c => String(c.name || '')).filter(Boolean))].sort();
const opts = (list, cur, none) => `<option value="">${esc(none)}</option>` + list.map(v => `<option${v === cur ? ' selected' : ''}>${esc(v)}</option>`).join('');

function header() {
  const u = GN.usage && GN.usage.usage;
  const tiles = u ? `<div class="gstats"><div class="stile" style="background:var(--sage)"><small>Spend this month</small><b>${usd(u.monthUSD)}</b><span>${u.capUSD ? 'of ' + usd(u.capUSD) + ' cap' : 'no cap set'}</span></div><div class="stile" style="background:var(--sky)"><small>Today</small><b>${u.todayImages}</b><span>${u.dailyLimit ? 'of ' + u.dailyLimit + ' images' : 'images'}</span></div></div>` : '';
  return hd('Generate', 'studio', 'Product photo in, campaign visuals out. Saved to Drive and logged against the campaign.', tiles);
}

function briefPanel() {
  const m = GN.usage.models || {};
  const refTiles = GN.refs.map((r, i) => `<div class="gref"><img src="${r.url}" alt="Reference ${i + 1}"><select data-ga="role" data-i="${i}" aria-label="What to take from reference ${i + 1}">${roles().map(x => `<option${x === r.role ? ' selected' : ''}>${esc(x)}</option>`).join('')}</select><button type="button" class="gx" data-ga="ref-rm" data-i="${i}" aria-label="Remove reference ${i + 1}">✕</button></div>`).join('');
  const addRef = GN.refs.length < MAXREF ? `<label class="gadd"><input type="file" accept="image/png,image/jpeg,image/webp" multiple hidden data-ga="up-ref"><span aria-hidden="true">+</span>Add</label>` : '';
  const isSun = GN.model === 'sunburst';
  return `<section class="spanel gbrief" aria-label="Brief">
  <div class="dform"><label>Client<select data-ga="field" data-k="client">${opts(clientNames(), GN.client, 'Aftermorphe (own brand)')}</select></label>
  <label>Campaign<select data-ga="field" data-k="campaign">${opts(campaignNames(), GN.campaign, 'No campaign')}</select></label></div>
  <h3>Creative director</h3>
  <select class="gskill" data-ga="field" data-k="skill" aria-label="Creative director"><option value="">Studio template (no skill)</option>${(GN.usage.skills || []).map(k => `<option value="${esc(k.id)}"${k.id === GN.skill ? ' selected' : ''}>${esc(k.name)}</option>`).join('')}</select>
  <p class="note" style="margin:6px 0 0">${GN.skill ? 'Your skill reads the brief and the photos with a ChatGPT model, writes the art direction and the final prompt, then GPT Image makes the images.' : 'Studio builds the prompt from your settings and sends it straight to GPT Image.'}</p>
  <h3>Product <span>kept as the subject</span></h3>
  ${GN.product ? `<div class="gprod"><img src="${GN.product.url}" alt="Product photo"><div><b>${esc(GN.product.name)}</b><label class="gprot">Don’t change<input data-ga="field" data-k="protect" value="${esc(GN.protect)}" placeholder="e.g. bottle, label, cap" maxlength="200"></label></div><label class="sbtn ghost sm2">Replace<input type="file" accept="image/png,image/jpeg,image/webp" hidden data-ga="up-product"></label></div>`
    : `<label class="drop gdrop"><input type="file" accept="image/png,image/jpeg,image/webp" hidden data-ga="up-product"><b>Upload the product photo</b><br>PNG, JPEG or WebP. Optional: without one, the image is made from the brief alone.</label>`}
  <h3>References <span>up to 3 · guide, not copy</span></h3>
  <div class="grefs">${refTiles}${addRef}</div>
  ${GN.skill ? `<h3>Direction</h3><p class="note" style="margin:0">Set by your skill “${esc(((GN.usage.skills || []).find(k => k.id === GN.skill) || {}).name || 'skill')}”. The preset styles are off so they can't override its instructions.</p>` : `<h3>Direction</h3><div class="gchips">${((GN.usage && GN.usage.directions) || []).map(d => chip('direction', d, d, GN.direction)).join('')}</div>`}
  <div class="g2"><div><h3>Aspect ratio</h3><div class="gchips">${['1:1', '4:5', '9:16', '16:9'].map(a => chip('aspect', a, a, GN.aspect)).join('')}</div></div>
  <div><h3>Variations</h3><div class="gchips">${[1, 2, 4].map(n => chip('n', n, n, GN.n)).join('')}</div></div></div>
  <h3>Model</h3><div class="g2 gmodels"><button type="button" class="gmodel" data-ga="set" data-k="model" data-v="flare" aria-pressed="${!isSun}"><b>Flare</b><span>Fast drafts · ${esc(m.flare || '')}</span></button><button type="button" class="gmodel" data-ga="set" data-k="model" data-v="sunburst" aria-pressed="${isSun}"><b>Sunburst</b><span>Finals · ${esc(m.sunburst || '')}</span></button></div>
  <h3>Quality</h3><div class="gchips">${['low', 'medium', 'high'].map(q => chip('quality', q, q[0].toUpperCase() + q.slice(1), GN.quality)).join('')}</div>
  <label class="gfull">Creative brief<textarea data-ga="field" data-k="brief" maxlength="20000" placeholder="Scene, lighting, background, composition, mood. e.g. Bottle on dark travertine, warm window light from the left, soft blurred interior. Leave space top-right for the headline.">${esc(GN.brief)}</textarea></label>
  <div class="ggo"><button type="button" class="sbtn" id="gpGo" data-ga="generate"${GN.busy ? ' disabled' : ''}>${GN.busy ? 'Generating… ' + progPct() + '%' : isSun ? 'Review & approve Sunburst run' : `Generate ${GN.n} draft${GN.n > 1 ? 's' : ''}`}</button>
  <p class="note">${isSun ? 'Sunburst runs need your approval before they start.' : 'Each run costs a little on your OpenAI account. The cost shows on every round.'}</p></div></section>`;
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
  <div class="ggrid" style="margin-top:14px">${tiles}</div></div>${historyPanel()}</section>`;
}
function paintProgress(images) {
  const G = GN.prog; if (!G || P.page() !== 'gen') return;
  const pct = progPct(), set = (id, f) => { const el = document.getElementById(id); if (el) f(el); };
  set('gpPct', el => el.textContent = pct + '%');
  set('gpBar', el => el.style.width = pct + '%');
  set('gpBarW', el => el.setAttribute('aria-valuenow', pct));
  set('gpPhase', el => el.textContent = progPhase());
  set('gpGo', el => el.textContent = 'Generating… ' + pct + '%');
  G.vars.forEach((v, i) => {
    set('gpP' + i, el => el.textContent = `V${i + 1} · ${Math.round(v.pct)}%`);
    if (images) set('gpI' + i, el => { if (v.img && el.dataset.step !== String(v.step) + v.done) { el.src = 'data:image/jpeg;base64,' + v.img; el.hidden = false; el.dataset.step = String(v.step) + v.done; el.className = 'gpimg s' + (v.done ? 9 : v.step); } });
  });
}

function resultsPanel() {
  if (GN.prog) return progressPanel();
  const R = GN.round;
  if (!R) return `<section class="gresults"><div class="spanel"><h2>Results</h2><p class="sempty">Your images appear here. Start with 2 drafts on Flare, pick one, refine it, then make the final on Sunburst.</p></div>${historyPanel()}</section>`;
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
  <button type="button" class="sbtn sm2" data-ga="final"${GN.busy ? ' disabled' : ''}>${GN.busy === 'edit' ? 'Working…' : 'Final in Sunburst'}</button></div></div>${historyPanel()}</section>`;
}

function historyPanel() {
  const L = [...(P.D().gens || [])].filter(x => !GN.campaign || x.campaign === GN.campaign).sort((a, b) => String(b.created || '').localeCompare(String(a.created || '')) || String(b._id).localeCompare(String(a._id))).slice(0, 30);
  return `<div class="spanel"><h2>${GN.campaign ? esc(GN.campaign) + ' history' : 'History'}</h2>${L.length ? `<table class="stbl stack"><thead><tr><th>Round</th><th>Model</th><th class="n">Images</th><th class="n">Cost</th><th>Files</th></tr></thead><tbody>${L.map((x, i) => {
    const links = String(x.files || '').split('\n').filter(Boolean);
    return `<tr><td data-l="Round"><span class="pill" style="background:var(--${COLS[i % COLS.length]})">${esc(x.kind || 'Generate')}</span> ${esc(fdt(x.created))}${x.client ? ' · ' + esc(x.client) : ''}</td><td data-l="Model">${esc(String(x.model || '').replace('gpt-image-', ''))} · ${esc(x.quality || '')}</td><td class="n" data-l="Images">${esc(x.images || 0)}</td><td class="n" data-l="Cost">${usd(x.cost)}</td><td data-l="Files">${links.length ? links.map((l, j) => `<a href="${esc(l)}" target="_blank" rel="noopener">V${j + 1}</a>`).join(' · ') : '—'}</td></tr>`;
  }).join('')}</tbody></table>` : '<p class="sempty">No images yet.</p>'}</div>`;
}

function pGen() {
  if (!GN.usage) { loadUsage(); return hd('Generate', 'studio', 'Loading…'); }
  if (GN.usage.error) return hd('Generate', 'studio', '') + `<div class="spanel"><p class="sempty">${esc(GN.usage.error)}</p></div>`;
  if (!GN.usage.enabled) return header() + `<div class="spanel"><h2>Turn on image generation</h2><p style="max-width:66ch">Add your OpenAI API key to the server as <code>OPENAI_API_KEY</code> (in Google Cloud: Secret Manager, then reference it in the Cloud Run service), and redeploy. Optional limits: <code>IMAGE_MONTHLY_CAP_USD</code> (default 25) and <code>IMAGE_DAILY_LIMIT</code> (default 50).</p><p class="note">Studio uses GPT Image 2.6: Flare for drafts and Sunburst for finals. Images save to the Aftermorphe Studio folder on Drive when Google is connected.</p></div>${historyPanel()}`;
  return header() + (GN.msg ? `<p class="adminnote">${esc(GN.msg)}</p>` : '') + `<div class="glayout">${briefPanel()}${resultsPanel()}</div>`;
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
  const b = e.target.closest('[data-ga]'); if (!b || b.tagName === 'INPUT' || b.tagName === 'SELECT' || b.tagName === 'TEXTAREA') return;
  const a = b.dataset.ga;
  if (a === 'set') { const k = b.dataset.k, v = b.dataset.v; GN[k] = k === 'n' ? +v : v; if (k === 'model' && v === 'sunburst' && GN.quality === 'low') GN.quality = 'high'; return render(); }
  if (a === 'ref-rm') { GN.refs.splice(+b.dataset.i, 1); return render(); }
  if (a === 'pick') { GN.sel = +b.dataset.i; return render(); }
  if (a === 'generate') {
    if (!GN.product && !GN.brief.trim()) return toast('Add a product photo or a creative brief first.');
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
  if (a === 'field') { GN[t.dataset.k] = t.value; if (t.dataset.k === 'campaign' || t.dataset.k === 'skill') render(); }
});
document.addEventListener('input', e => { const t = e.target; if (t.dataset && t.dataset.ga === 'field') GN[t.dataset.k] = t.value; });
['dragover', 'drop'].forEach(ev => document.addEventListener(ev, e => {
  if (P.page() !== 'gen') return; const dz = e.target.closest && e.target.closest('.gdrop,.gadd'); if (!dz) return;
  e.preventDefault(); if (ev === 'drop') addFiles(e.dataTransfer.files, dz.classList.contains('gdrop') ? 'product' : 'ref');
}));

window.AMC.pages.gen = pGen;
}
