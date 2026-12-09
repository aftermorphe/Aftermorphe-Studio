/* Studio: the Instagram page. Plan, write, schedule and publish posts to the
   connected Instagram account, and see how recent posts did. Posts are the
   content plan's records (Notion), so Studio, Claude (through the Studio
   connector) and this page all work on the same list. Loaded after projects.js. */
(() => {
const P = window.AMP;
const { esc, hd, api, toast, pill, fdt, clientNames } = P;
const $ = s => document.querySelector(s);
const render = () => P.render();
const IG = { info: null, err: '', loading: false, confirm: '', busy: '' };
const CP = { open: false, id: '', v: {}, lib: null, libFor: null, libErr: '', sel: [], busy: '' };
const EC = { by: {}, media: '', slide: 2, busy: false, msg: '' }; // end card per brand
const ST = { Idea: 'bg', Drafting: 'sky', Ready: 'lav', Scheduled: 'butter', Publishing: 'peach', Posted: 'sage', Failed: 'pink' };
const FMT = ['Static', 'Carousel', 'Reel', 'Story'];
const OWN = 'Aftermorphe';
const n0 = v => (+v || 0).toLocaleString('en-IN');
const ids = m => String(m || '').split('\n').map(l => { l = l.trim(); const x = /\/d\/([A-Za-z0-9_-]{20,})|[?&]id=([A-Za-z0-9_-]{20,})|^([A-Za-z0-9_-]{20,})$/.exec(l); return x ? (x[1] || x[2] || x[3]) : ''; }).filter(Boolean);
const isIG = p => !p.platform || p.platform === 'Instagram';
const when = p => p.date ? fdt(p.date) + (p.time ? ' · ' + p.time : '') : 'No date';

async function loadEC(brand) {
  brand = brand || OWN;
  try { EC.by[brand] = await api('GET', '/api/instagram/endcard?client=' + encodeURIComponent(brand === OWN ? '' : brand)); }
  catch (e) { EC.by[brand] = { set: false, error: e.message }; }
  if (CP.open) renderComposer(); else if (P.page() === 'insta') render();
}
function endCardPanel(rec) {
  const ec = EC.by[OWN];
  if (ec === undefined) loadEC(OWN);
  const car = rec.filter(p => p.type === 'CAROUSEL' || p.type === 'IMAGE');
  if (!EC.media && car.length) EC.media = car[0].id;
  return `<div class="spanel"><h2>End card</h2><div class="igec">${ec && ec.set ? `<a href="${esc(ec.link)}" target="_blank" rel="noopener" class="igecimg">${thumb(ec.id)}</a>` : '<span class="igecimg empty">None yet</span>'}
    <div><p style="margin:0 0 10px;max-width:62ch">${ec && ec.set ? `New posts end with this slide (“${esc(ec.name)}”, in Aftermorphe’s <b>01 Brand assets</b>). Untick <b>Add end card</b> on a post to leave it off; reels and stories never get it.` : 'Pick a slide from a live post to close every carousel with it. You can also put an image named “End card…” in Aftermorphe’s <b>01 Brand assets</b> folder on Drive.'}</p>
    ${car.length ? `<div class="igecform"><label>Post<select data-ec="media">${car.map(p => `<option value="${esc(p.id)}"${p.id === EC.media ? ' selected' : ''}>${esc(fdt(String(p.time).slice(0, 10)))} · ${esc((p.caption || '').split('\n')[0].slice(0, 50))}</option>`).join('')}</select></label><label>Slide<input type="number" min="1" max="10" value="${EC.slide}" data-ec="slide"></label><button type="button" class="sbtn ghost" data-ig="ec-import"${EC.busy ? ' disabled' : ''}>${EC.busy ? 'Saving…' : ec && ec.set ? 'Replace end card' : 'Use as end card'}</button></div>` : ''}
    ${EC.msg ? `<p class="note">${esc(EC.msg)}</p>` : ''}</div></div></div>`;
}

async function loadIG(fresh) {
  if (IG.loading) return; IG.loading = true;
  try { IG.info = await api('GET', '/api/instagram' + (fresh ? '?fresh=1' : '')); IG.err = ''; } catch (e) { IG.err = e.message; }
  IG.loading = false; if (P.page() === 'insta') render();
}

function thumb(id, cls) { return `<img class="${cls || ''}" src="/api/images/thumb/${encodeURIComponent(id)}?w=320" alt="" loading="lazy">`; }

function queueRow(p) {
  const m = ids(p.media), st = p.status || 'Idea';
  const conf = IG.confirm === p._id, busy = IG.busy === p._id;
  return `<div class="igrow">${m.length ? `<span class="igthumb">${thumb(m[0])}${m.length > 1 ? `<em>${m.length}</em>` : ''}</span>` : '<span class="igthumb empty">No media</span>'}
    <div class="igmain"><b>${esc(p.title || '(untitled)')}</b><small>${esc([p.format, when(p)].filter(Boolean).join(' · '))}</small>${p.notes ? `<p>${esc(p.notes.slice(0, 160))}${p.notes.length > 160 ? '…' : ''}</p>` : ''}${st === 'Failed' && p.error ? `<p class="igerr">${esc(p.error)}</p>` : ''}</div>
    <div class="igacts">${pill(st, ST[st])}${p.link ? `<a class="sbtn ghost" href="${esc(p.link)}" target="_blank" rel="noopener">View ↗</a>` : ''}${st !== 'Posted' ? `<button type="button" class="sbtn ghost" data-ig="edit" data-id="${esc(p._id)}">Edit</button>${m.length && p.notes ? `<button type="button" class="sbtn${conf ? ' warn' : ''}${busy ? ' busy' : ''}" data-ig="publish" data-id="${esc(p._id)}"${IG.busy ? ' disabled' : ''}>${busy ? 'Publishing…' : conf ? 'Confirm: post publicly' : 'Publish now'}</button>` : ''}` : ''}</div></div>`;
}

function pInsta() {
  if (!IG.info && !IG.err) loadIG();
  const i = IG.info || {}, prof = i.profile;
  const btns = `<button type="button" class="sbtn ghost" data-ig="refresh">Refresh</button><button type="button" class="sbtn" data-ig="new">+ New post</button>`;
  let h = hd('Instagram', prof ? '@' + esc(prof.username) : 'publishing', prof ? 'Claude drafts posts through the Studio connector; you schedule and publish them here.' : '', btns);
  if (IG.err) return h + `<div class="spanel"><p>${esc(IG.err)}</p></div>`;
  if (!IG.info) return h + '<p class="sempty">Loading…</p>';
  if (!i.configured || !i.account) {
    h += `<div class="spanel pjsetup"><div><h2>${!i.configured ? 'Connect Meta' : 'Choose the account to post to'}</h2><p style="margin:0;max-width:70ch">${!i.configured ? 'Paste Aftermorphe’s system user token (with Instagram publishing permission) in Connections → API keys → Meta.' : 'Add the Instagram account ID (17841…) in Connections → API keys → Meta. You can still plan posts now.'}</p></div><button type="button" class="sbtn" data-cat-go="keys:meta">Open Meta settings</button></div>`;
  }
  if (i.errors && i.errors.length) h += `<p class="adminnote">Meta: ${esc(i.errors.join(' · '))}</p>`;
  const posts = P.D().posts.filter(isIG);
  const q = posts.filter(p => ['Ready', 'Scheduled', 'Publishing', 'Failed', 'Drafting'].includes(p.status)).sort((a, b) => ((a.date || '9') + (a.time || '')) < ((b.date || '9') + (b.time || '')) ? -1 : 1);
  const sched = posts.filter(p => p.status === 'Scheduled').length, failed = posts.filter(p => p.status === 'Failed').length;
  h += `<div class="stiles six">${[['Followers', prof ? n0(prof.followers) : '—', 'pink'], ['Posts', prof ? n0(prof.posts) : '—', 'lav'], ['Published today', i.limit ? `${i.limit.used}/${i.limit.total}` : '—', 'sky', 'API limit, 24 h'], ['Scheduled', sched, 'butter', 'goes out on time'], ['Failed', failed, failed ? 'pink' : 'sage', failed ? 'see why below' : 'all good'], ['Ready to post', posts.filter(p => p.status === 'Ready').length, 'peach', 'approved drafts']].map(([l, v, c, s]) => `<div class="stile" style="background:var(--${c})"><small>${l}</small><b>${v}</b><span>${s || ''}</span></div>`).join('')}</div>`;
  h += `<div class="spanel"><h2>Queue</h2>${q.length ? `<div class="iglist">${q.map(queueRow).join('')}</div>` : '<p class="sempty">Nothing queued. Write a post, or ask Claude to plan the week.</p>'}</div>`;
  const rec = i.recent || [];
  if (i.configured) h += endCardPanel(rec);
  h += `<div class="spanel"><h2>Recent posts</h2>${rec.length ? `<div class="iggrid">${rec.map(p => `<a class="igpost" href="${esc(p.permalink)}" target="_blank" rel="noopener">${p.thumb ? `<img src="${esc(p.thumb)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : '<span class="igph"></span>'}<span class="igstats"><b>${esc((p.type || '').toLowerCase())} · ${esc(fdt(String(p.time).slice(0, 10)))}</b><small>♥ ${n0(p.likes)} · 💬 ${n0(p.comments)}${p.reach ? ' · reach ' + n0(p.reach) : ''}${p.saves ? ' · saves ' + n0(p.saves) : ''}</small></span></a>`).join('')}</div>` : `<p class="sempty">${i.account ? 'No posts in the last 60 days.' : 'Connect the account to see results.'}</p>`}</div>`;
  h += `<details class="spanel igcron"><summary><b>Scheduling on time</b> · how scheduled posts go out</summary><p style="max-width:75ch">Studio publishes scheduled posts at their date and time (India time; ${esc(i.defaultTime || '10:00')} when no time is set). So nothing waits for Studio to be open, add a Cloud Scheduler job that calls this link every 5 minutes (keep it private):</p><p class="igcode"><code>${esc(i.cronURL || '')}</code> <button type="button" class="sm" data-ig="copy-cron">Copy</button></p></details>`;
  return h;
}

// ---------- composer ----------
async function loadLib(client) {
  CP.libFor = client; CP.lib = null; CP.libErr = ''; render();
  try { CP.lib = (await api('GET', '/api/media?client=' + encodeURIComponent(client === OWN ? '' : client))).files; }
  catch (e) { CP.libErr = e.message; CP.lib = []; }
  if (CP.open && !$('#smodal').hidden) renderComposer();
}
function openComposer(id) {
  const p = id ? P.D().posts.find(x => x._id === id) : null;
  CP.open = true; CP.id = id || ''; CP.busy = '';
  CP.v = p ? Object.assign({}, p) : { title: '', brand: OWN, platform: 'Instagram', format: 'Static', status: 'Drafting', notes: '', date: '', time: '', ai: false, endCard: true };
  CP.sel = ids(CP.v.media);
  const brand = CP.v.brand || OWN;
  if (CP.libFor !== brand) loadLib(brand);
  if (EC.by[brand] === undefined) loadEC(brand);
  renderComposer();
}
function closeComposer() { CP.open = false; $('#smodal').hidden = true; }
function renderComposer() {
  if (!CP.open) return;
  const v = CP.v, cap = v.notes || '', len = [...cap].length, tags = (cap.match(/#/g) || []).length;
  const brands = [OWN, ...clientNames().filter(n => n !== OWN)];
  const lib = CP.lib === null ? '<p class="note">Loading media from Drive…</p>' : CP.libErr ? `<p class="note">${esc(CP.libErr)}</p>` : !CP.lib.length ? `<p class="note">No images or videos in ${esc(CP.libFor)}’s folders yet. Generate some, or upload them on the client’s project page.</p>` :
    `<div class="igpick">${CP.lib.slice(0, 60).map(f => { const k = CP.sel.indexOf(f.id); const vid = (f.mimeType || '').startsWith('video/'); return `<button type="button" class="igpk${k >= 0 ? ' on' : ''}" data-ig="pick" data-id="${esc(f.id)}" title="${esc(f.name)}">${vid ? '<span class="igvid">▶ video</span>' : thumb(f.id)}${k >= 0 ? `<em>${k + 1}</em>` : ''}</button>`; }).join('')}</div>`;
  const extra = CP.sel.filter(id => !(CP.lib || []).some(f => f.id === id));
  const fmtHint = CP.sel.length > 1 ? 'Carousel' : '';
  $('#sform').innerHTML = `<h3>${CP.id ? 'Edit post' : 'New Instagram post'}</h3>
    <div class="dform">
      <label>Title (for the plan)<input data-cp="title" value="${esc(v.title || '')}" maxlength="120" placeholder="e.g. Diwali offer carousel"></label>
      <label>Brand<select data-cp="brand">${brands.map(b => `<option${b === (v.brand || OWN) ? ' selected' : ''}>${esc(b)}</option>`).join('')}</select></label>
      <label class="full">Caption <span class="note">${len}/2200 · ${tags}/30 hashtags</span><textarea data-cp="notes" maxlength="2200" style="min-height:140px" placeholder="Hook in the first line…">${esc(cap)}</textarea></label>
      <label>Format<select data-cp="format">${FMT.map(f => `<option${f === (fmtHint || v.format || 'Static') ? ' selected' : ''}>${f}</option>`).join('')}</select></label>
      <label>AI label<span style="display:flex;align-items:center;gap:8px;min-height:44px;font-weight:500"><input type="checkbox" data-cp="ai"${v.ai ? ' checked' : ''} style="width:20px;height:20px"> Mark as AI-generated</span></label>
      ${(() => { const ec = EC.by[v.brand || OWN]; const off = v.format === 'Reel' || v.format === 'Story'; return `<label class="full">End card<span class="igeccp">${ec && ec.set ? thumb(ec.id, 'igecmini') : ''}<input type="checkbox" data-cp="endCard"${v.endCard ? ' checked' : ''}${ec && ec.set && !off ? '' : ' disabled'} style="width:20px;height:20px"> ${ec === undefined ? 'Checking…' : !ec.set ? 'This brand has no end card yet (set one on the Instagram page)' : off ? 'Not added to reels or stories' : 'Add the end card as the last slide when it’s published'}</span></label>`; })()}
      <label>Date<input type="date" data-cp="date" value="${esc(v.date || '')}"></label>
      <label>Time (India)<input type="time" data-cp="time" value="${esc(v.time || '')}"></label>
      <div class="full"><b style="font-size:13px">Media</b> <span class="note">${CP.sel.length ? CP.sel.length + ' selected · tap to add or remove, in order' : 'Pick up to 10 images (carousel) or one video (reel)'}</span>${lib}${extra.length ? `<p class="note">Also attached: ${extra.length} file${extra.length === 1 ? '' : 's'} from elsewhere in Drive.</p>` : ''}</div>
    </div>
    <p class="smsg" id="cpmsg"></p>
    <div class="row"><button type="button" class="sbtn ghost" data-ig="save" data-s="Drafting"${CP.busy ? ' disabled' : ''}>Save draft</button><button type="button" class="sbtn ghost" data-ig="save" data-s="Ready"${CP.busy ? ' disabled' : ''}>Mark ready</button><button type="button" class="sbtn" data-ig="save" data-s="Scheduled"${CP.busy ? ' disabled' : ''}>Schedule</button><button type="button" class="sbtn${CP.busy === 'confirm' ? ' warn' : ''}" data-ig="save-pub"${CP.busy && CP.busy !== 'confirm' ? ' disabled' : ''}>${CP.busy === 'publishing' ? 'Publishing…' : CP.busy === 'confirm' ? 'Confirm: post publicly now' : 'Publish now'}</button><button type="button" class="sbtn ghost" data-ig="close">Cancel</button></div>`;
  $('#smodal').hidden = false;
}
function cpmsg(t) { const m = $('#cpmsg'); if (m) m.textContent = t; }
async function savePost(status) {
  const v = Object.assign({}, CP.v, { platform: 'Instagram', status, media: CP.sel.map(id => 'https://drive.google.com/file/d/' + id + '/view').join('\n') });
  if (CP.sel.length > 1) v.format = 'Carousel';
  if (!v.title) v.title = (v.notes || '').split('\n')[0].slice(0, 60) || 'Instagram post';
  if (status === 'Scheduled' && (!v.date || !CP.sel.length || !v.notes)) { cpmsg('To schedule, add a caption, media and a date (and a time, or it goes at 10:00).'); return null; }
  if (CP.sel.length > 10) { cpmsg('A carousel holds at most 10 images or videos.'); return null; }
  if (v.endCard && CP.sel.length === 10) { cpmsg('With the end card a carousel can have 9 other slides; untick End card or remove one.'); return null; }
  if (v.endCard && CP.sel.length === 1 && v.format === 'Static') v.format = 'Carousel';
  const body = {}; Object.keys(v).forEach(k => { if (!k.startsWith('_') && v[k] !== '' && v[k] != null) body[k] = v[k]; });
  const rec = CP.id ? await api('PUT', '/api/c/posts/' + CP.id, body) : await api('POST', '/api/c/posts', body);
  P.upsert('posts', rec); CP.id = rec._id; CP.v = Object.assign({}, rec);
  return rec;
}
async function publish(id) {
  IG.busy = id; render();
  try {
    const r = await fetch('/api/posts/' + encodeURIComponent(id) + '/publish', { method: 'POST', credentials: 'same-origin', headers: { 'X-Studio': '1' } });
    const d = await r.json().catch(() => ({}));
    if (d.post) P.upsert('posts', d.post);
    if (!r.ok) throw new Error(d.error || 'Publishing failed');
    toast('Posted to Instagram.'); loadIG(true);
  } catch (e) { toast(e.message); }
  IG.busy = ''; IG.confirm = ''; render();
}

// ---------- events ----------
document.addEventListener('click', e => {
  const b = e.target.closest('[data-ig]'); if (!b || b.tagName === 'SELECT') return;
  const a = b.dataset.ig;
  if (a === 'refresh') { IG.info = null; return loadIG(true); }
  if (a === 'new') return openComposer('');
  if (a === 'edit') return openComposer(b.dataset.id);
  if (a === 'close') return closeComposer();
  if (a === 'copy-cron') { navigator.clipboard.writeText((IG.info || {}).cronURL || '').then(() => toast('Link copied. Keep it private.')); return; }
  if (a === 'publish') {
    if (IG.confirm !== b.dataset.id) { IG.confirm = b.dataset.id; render(); setTimeout(() => { if (IG.confirm === b.dataset.id && !IG.busy) { IG.confirm = ''; render(); } }, 5000); return; }
    return publish(b.dataset.id);
  }
  if (a === 'ec-import') {
    EC.busy = true; EC.msg = ''; render();
    return api('POST', '/api/instagram/endcard', { media: EC.media, slide: +EC.slide || 2, client: '' })
      .then(r => { EC.by[OWN] = r; toast('End card saved to Drive.'); })
      .catch(err => { EC.msg = err.message; }).finally(() => { EC.busy = false; render(); });
  }
  if (a === 'pick') {
    const id = b.dataset.id, k = CP.sel.indexOf(id);
    if (k >= 0) CP.sel.splice(k, 1); else if (CP.sel.length < 10) CP.sel.push(id); else return cpmsg('At most 10.');
    return renderComposer();
  }
  if (a === 'save') {
    CP.busy = 'save';
    return savePost(b.dataset.s).then(r => { if (r) { toast(b.dataset.s === 'Scheduled' ? 'Scheduled for ' + when(r) + '.' : 'Saved.'); closeComposer(); render(); } })
      .catch(err => cpmsg(err.message)).finally(() => { CP.busy = ''; if (CP.open) renderComposer(); });
  }
  if (a === 'save-pub') {
    if (!CP.sel.length || !CP.v.notes) return cpmsg('Add a caption and media first.');
    if (CP.busy !== 'confirm') { CP.busy = 'confirm'; return renderComposer(); }
    CP.busy = 'publishing'; renderComposer();
    return savePost('Ready').then(r => r && fetch('/api/posts/' + encodeURIComponent(r._id) + '/publish', { method: 'POST', credentials: 'same-origin', headers: { 'X-Studio': '1' } }).then(async res => {
      const d = await res.json().catch(() => ({})); if (d.post) P.upsert('posts', d.post);
      if (!res.ok) throw new Error(d.error || 'Publishing failed');
      toast('Posted to Instagram.'); closeComposer(); loadIG(true); render();
    })).catch(err => { CP.busy = ''; renderComposer(); cpmsg(err.message); render(); });
  }
});
document.addEventListener('input', e => {
  const t = e.target; if (!t.dataset || !t.dataset.cp) return;
  CP.v[t.dataset.cp] = t.type === 'checkbox' ? t.checked : t.value;
  if (t.dataset.cp === 'notes') { const c = t.closest('label').querySelector('.note'); const v = t.value; if (c) c.textContent = `${[...v].length}/2200 · ${(v.match(/#/g) || []).length}/30 hashtags`; }
});
document.addEventListener('change', e => {
  const t = e.target;
  if (t.dataset && t.dataset.ec) { EC[t.dataset.ec] = t.value; return; }
  if (!t.dataset || !t.dataset.cp) return;
  CP.v[t.dataset.cp] = t.type === 'checkbox' ? t.checked : t.value;
  if (t.dataset.cp === 'brand') { CP.sel = []; loadLib(t.value); if (EC.by[t.value] === undefined) loadEC(t.value); }
  if (t.dataset.cp === 'format') renderComposer();
});

window.AMC.pages.insta = pInsta;
window.AMI = { compose: openComposer };
})();
