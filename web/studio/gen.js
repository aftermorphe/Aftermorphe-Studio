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
  <h3>Product <span>kept as the subject</span></h3>
  ${GN.product ? `<div class="gprod"><img src="${GN.product.url}" alt="Product photo"><div><b>${esc(GN.product.name)}</b><label class="gprot">Don’t change<input data-ga="field" data-k="protect" value="${esc(GN.protect)}" placeholder="e.g. bottle, label, cap" maxlength="200"></label></div><label class="sbtn ghost sm2">Replace<input type="file" accept="image/png,image/jpeg,image/webp" hidden data-ga="up-product"></label></div>`
    : `<label class="drop gdrop"><input type="file" accept="image/png,image/jpeg,image/webp" hidden data-ga="up-product"><b>Upload the product photo</b><br>PNG, JPEG or WebP. Optional: without one, the image is made from the brief alone.</label>`}
  <h3>References <span>up to 3 · guide, not copy</span></h3>
  <div class="grefs">${refTiles}${addRef}</div>
  <h3>Direction</h3><div class="gchips">${((GN.usage && GN.usage.directions) || []).map(d => chip('direction', d, d, GN.direction)).join('')}</div>
  <div class="g2"><div><h3>Aspect ratio</h3><div class="gchips">${['1:1', '4:5', '9:16', '16:9'].map(a => chip('aspect', a, a, GN.aspect)).join('')}</div></div>
  <div><h3>Variations</h3><div class="gchips">${[1, 2, 4].map(n => chip('n', n, n, GN.n)).join('')}</div></div></div>
  <h3>Model</h3><div class="g2 gmodels"><button type="button" class="gmodel" data-ga="set" data-k="model" data-v="flare" aria-pressed="${!isSun}"><b>Flare</b><span>Fast drafts · ${esc(m.flare || '')}</span></button><button type="button" class="gmodel" data-ga="set" data-k="model" data-v="sunburst" aria-pressed="${isSun}"><b>Sunburst</b><span>Finals · ${esc(m.sunburst || '')}</span></button></div>
  <h3>Quality</h3><div class="gchips">${['low', 'medium', 'high'].map(q => chip('quality', q, q[0].toUpperCase() + q.slice(1), GN.quality)).join('')}</div>
  <label class="gfull">Creative brief<textarea data-ga="field" data-k="brief" maxlength="20000" placeholder="Scene, lighting, background, composition, mood. e.g. Bottle on dark travertine, warm window light from the left, soft blurred interior. Leave space top-right for the headline.">${esc(GN.brief)}</textarea></label>
  <div class="ggo"><button type="button" class="sbtn" data-ga="generate"${GN.busy ? ' disabled' : ''}>${GN.busy === 'gen' ? 'Generating… (up to a minute or two)' : isSun ? 'Review & approve Sunburst run' : `Generate ${GN.n} draft${GN.n > 1 ? 's' : ''}`}</button>
  <p class="note">${isSun ? 'Sunburst runs need your approval before they start.' : 'Each run costs a little on your OpenAI account. The cost shows on every round.'}</p></div></section>`;
}

function resultsPanel() {
  const R = GN.round;
  if (!R) return `<section class="gresults"><div class="spanel"><h2>Results</h2><p class="sempty">Your images appear here. Start with 2 drafts on Flare, pick one, refine it, then make the final on Sunburst.</p></div>${historyPanel()}</section>`;
  const g = R.generation || {};
  const tiles = R.data.map((d, i) => `<button type="button" class="gtile" data-ga="pick" data-i="${i}" aria-pressed="${GN.sel === i}" aria-label="Select variation ${i + 1}" style="aspect-ratio:${R.aspect.replace(':', ' / ')}"><img src="data:image/jpeg;base64,${d}" alt="Variation ${i + 1}"><span class="gtag">V${i + 1}</span>${GN.sel === i ? '<span class="gtag gsel">Selected</span>' : ''}</button>`).join('');
  const f = R.images[GN.sel] || {};
  return `<section class="gresults"><div class="spanel"><div class="shd" style="margin-bottom:12px"><div><h2 style="margin:0">${esc(g.kind || 'Round')}</h2><p>${esc([g.model, g.quality, g.size].filter(Boolean).join(' · '))} · ${usd(R.cost)}</p></div></div>
  ${R.warning ? `<p class="adminnote">${esc(R.warning)}</p>` : ''}
  <div class="ggrid">${tiles}</div>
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
    client: GN.client, campaign: GN.campaign, brief: GN.brief, direction: GN.direction, aspect: GN.aspect, n: GN.n, model: GN.model, quality: GN.quality,
    protect: GN.protect, product: GN.product ? { name: GN.product.name, data: GN.product.data } : {}, references: GN.refs.map(r => ({ name: r.name, data: r.data, role: r.role })),
  };
}
function editBody(extra) {
  const R = GN.round;
  return Object.assign({ client: GN.client, campaign: GN.campaign, aspect: R.aspect, protect: GN.protect, source: { name: 'selected.jpg', data: R.data[GN.sel] },
    product: GN.product ? { data: GN.product.data } : {}, parent: (R.generation && R.generation._id) || '', n: 1 }, extra);
}

async function run(path, body, busy) {
  GN.busy = busy; GN.msg = ''; render();
  try {
    const out = await api('POST', path, body);
    GN.round = { generation: out.generation, images: out.images || [], data: out.data || [], cost: out.costUSD, warning: out.warning || '', aspect: body.aspect || '1:1' };
    GN.sel = 0;
    if (out.generation && out.generation._id) upsert('gens', out.generation);
    if (out.usage && GN.usage) GN.usage.usage = out.usage;
  } catch (e) {
    if (e.status === 409 && e.data && e.data.needsApproval) { GN.busy = ''; render(); return approve(path, body, busy, e.data); }
    GN.msg = e.message;
  }
  GN.busy = ''; render();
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
});
document.addEventListener('change', e => {
  const t = e.target, a = t.dataset && t.dataset.ga; if (!a) return;
  if (a === 'up-product' || a === 'up-ref') { const fl = [...t.files]; t.value = ''; return addFiles(fl, a === 'up-product' ? 'product' : 'ref'); }
  if (a === 'role') { const r = GN.refs[+t.dataset.i]; if (r) r.role = t.value; return; }
  if (a === 'field') { GN[t.dataset.k] = t.value; if (t.dataset.k === 'campaign') render(); }
});
document.addEventListener('input', e => { const t = e.target; if (t.dataset && t.dataset.ga === 'field') GN[t.dataset.k] = t.value; });
['dragover', 'drop'].forEach(ev => document.addEventListener(ev, e => {
  if (P.page() !== 'gen') return; const dz = e.target.closest && e.target.closest('.gdrop,.gadd'); if (!dz) return;
  e.preventDefault(); if (ev === 'drop') addFiles(e.dataTransfer.files, dz.classList.contains('gdrop') ? 'product' : 'ref');
}));

window.AMC.pages.gen = pGen;
}
