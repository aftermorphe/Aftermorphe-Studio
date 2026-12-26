/* Studio: the Instagram page. Plan, write, schedule and publish posts to the
   connected Instagram account, and see how recent posts did. Posts are the
   content plan's records (Notion), so Studio, Claude (through the Studio
   connector) and this page all work on the same list. Loaded after projects.js. */
(() => {
const P = window.AMP;
const { esc, hd, api, toast, pill, fdt, clientNames } = P;
const $ = s => document.querySelector(s);
const render = () => P.render();
const IG = { info: null, err: '', loading: false, confirm: '', busy: '', del: '', deleting: '' };
const CP = { open: false, id: '', v: {}, lib: null, libFor: null, libErr: '', sel: [], busy: '', src: 'brand', coverPick: false, coverMode: '', coverUp: '' };
// "All Studio files": browse any folder of the Studio Drive folder for media.
const FBM = { id: '', data: null, err: '', busy: false, names: {} };
async function loadFB(id) {
  FBM.id = id || ''; FBM.busy = true; FBM.err = ''; if (CP.open) renderComposer();
  try {
    FBM.data = await api('GET', '/api/media/browse' + (FBM.id ? '?folder=' + encodeURIComponent(FBM.id) : ''));
    for (const f of FBM.data.files) FBM.names[f.id] = f;
  } catch (e) { FBM.err = e.message; FBM.data = null; }
  FBM.busy = false; if (CP.open) renderComposer();
}
function tile(f) {
  const k = CP.sel.indexOf(f.id), vid = (f.mimeType || '').startsWith('video/');
  return `<button type="button" class="igpk${k >= 0 ? ' on' : ''}" data-ig="pick" data-id="${esc(f.id)}" title="${esc(f.name)}">${vid ? '<span class="igvid">▶ video</span>' : thumb(f.id)}${k >= 0 ? `<em>${k + 1}</em>` : ''}</button>`;
}
function filesPicker() {
  if (FBM.busy && !FBM.data) return '<p class="note">Loading Studio files…</p>';
  if (FBM.err) return `<p class="note">${esc(FBM.err)}</p>`;
  const d = FBM.data; if (!d) return '';
  const crumbs = d.path.map((c, i) => i === d.path.length - 1 ? `<b>${esc(i ? c.name : 'Studio files')}</b>` : `<button type="button" class="lnk" data-ig="fbgo" data-id="${esc(c.id)}">${esc(i ? c.name : 'Studio files')}</button>`).join(' <span aria-hidden="true">›</span> ');
  const folders = d.folders.map(f => `<button type="button" class="igfold" data-ig="fbgo" data-id="${esc(f.id)}"><span aria-hidden="true">📁</span>${esc(f.name)}</button>`).join('');
  return `<p class="igcrumbs">${crumbs}${FBM.busy ? ' <span class="note">Loading…</span>' : ''}</p>
    ${folders ? `<div class="igfolds">${folders}</div>` : ''}
    ${d.files.length ? `<div class="igpick">${d.files.slice(0, 120).map(tile).join('')}</div>` : `<p class="note">${d.folders.length ? 'Open a folder to see its images and videos.' : 'No images or videos in this folder.'}</p>`}`;
}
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
  const m = ids(p.media), st = p.status || 'Idea', cv = ids(p.cover)[0];
  const conf = IG.confirm === p._id, busy = IG.busy === p._id;
  return `<div class="igrow">${m.length ? `<span class="igthumb">${thumb(cv || m[0])}${m.length > 1 ? `<em>${m.length}</em>` : ''}</span>` : '<span class="igthumb empty">No media</span>'}
    <div class="igmain"><b>${esc(p.title || '(untitled)')}</b><small>${esc([p.format, when(p)].filter(Boolean).join(' · '))}</small>${p.notes ? `<p>${esc(p.notes.slice(0, 160))}${p.notes.length > 160 ? '…' : ''}</p>` : ''}${st === 'Failed' && p.error ? `<p class="igerr">${esc(p.error)}</p>` : ''}</div>
    <div class="igacts">${pill(st, ST[st])}${p.link ? `<a class="sbtn ghost" href="${esc(p.link)}" target="_blank" rel="noopener">View ↗</a>` : ''}${st !== 'Posted' ? `<button type="button" class="sbtn ghost" data-ig="edit" data-id="${esc(p._id)}">Edit</button>${m.length && p.notes ? `<button type="button" class="sbtn${conf ? ' warn' : ''}${busy ? ' busy' : ''}" data-ig="publish" data-id="${esc(p._id)}"${IG.busy ? ' disabled' : ''}>${busy ? 'Publishing…' : conf ? 'Confirm: post publicly' : 'Publish now'}</button>` : ''}` : ''}${st !== 'Publishing' ? `<button type="button" class="sbtn ${IG.del === p._id ? 'warn' : 'ghost igdel'}" data-ig="delete" data-id="${esc(p._id)}"${IG.deleting === p._id || IG.busy === p._id ? ' disabled' : ''} title="Delete this post">${IG.deleting === p._id ? 'Deleting…' : IG.del === p._id ? 'Confirm delete' : 'Delete'}</button>` : ''}</div></div>`;
}

async function delPost(id) {
  IG.deleting = id; render();
  try {
    await api('DELETE', '/api/c/posts/' + encodeURIComponent(id));
    P.D().posts = P.D().posts.filter(p => p._id !== id);
    toast('Post deleted.');
  } catch (e) { toast(e.message); }
  IG.deleting = ''; IG.del = ''; render();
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
  h += `<div class="spanel"><h2>Recent posts</h2>${rec.length ? `<div class="iggrid">${rec.map(p => `<a class="igpost" href="${esc(p.permalink)}" target="_blank" rel="noopener">${P.igImg(p)}<span class="igstats"><b>${esc((p.type || '').toLowerCase())} · ${esc(fdt(String(p.time).slice(0, 10)))}</b><small>♥ ${n0(p.likes)} · 💬 ${n0(p.comments)}${p.reach ? ' · reach ' + n0(p.reach) : ''}${p.saves ? ' · saves ' + n0(p.saves) : ''}</small></span></a>`).join('')}</div>` : `<p class="sempty">${i.account ? 'No posts in the last 60 days.' : 'Connect the account to see results.'}</p>`}</div>`;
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
// ---------- post assistant (Gemini) ----------
const AS = { voices: null, enabled: null, voice: 'Kore' };
try { AS.voice = localStorage.getItem('am-as-voice') || 'Kore'; } catch (_) { }
async function loadVoices() {
  AS.voices = [];
  try { const r = await api('GET', '/api/assist/voices'); AS.voices = r.voices || []; AS.enabled = r.enabled; } catch (_) { AS.enabled = false; }
  if (CP.open) renderComposer();
}
function assistBody() { return { media: CP.sel.slice(), brand: CP.v.brand || OWN, format: CP.v.format || 'Static', title: CP.v.title || '', caption: CP.v.notes || '', angle: CP.as.angle, search: CP.as.search, seconds: +CP.as.sec || 15 }; }
async function assistRun(what) {
  const A = CP.as; if (A.busy) return;
  if (what !== 'voiceover' && what !== 'search' && !CP.sel.length && what !== 'script') { A.err = 'Pick the post’s images first.'; return renderComposer(); }
  A.busy = what; A.err = ''; renderComposer();
  try {
    if (what === 'review') { const r = await api('POST', '/api/assist/review', assistBody()); A.review = r.review; A.notes = r.notes || []; }
    if (what === 'caption') { const r = await api('POST', '/api/assist/caption', assistBody()); A.opts = r.options || []; A.sources = r.sources || []; A.notes = r.notes || []; }
    if (what === 'script') { const r = await api('POST', '/api/assist/script', assistBody()); A.script = r.script; if (r.style && !A.style) A.style = r.style; }
    if (what === 'voiceover') {
      if (!A.script.trim()) throw new Error('Write or generate a script first.');
      A.audio = null;
      const r = await api('POST', '/api/assist/voiceover', { text: A.script, voice: A.voice, style: A.style, brand: CP.v.brand || OWN, title: CP.v.title || '' });
      A.audio = r; if (r.warning) A.err = r.warning;
    }
    if (what === 'search') {
      if (!A.q.trim()) { A.hits = null; } else { const r = await api('POST', '/api/assist/search', { kind: 'media', q: A.q, brand: CP.v.brand || OWN }); A.hits = (r.hits || []).map(h => h.id); }
    }
  } catch (e) { A.err = e.message; }
  A.busy = ''; if (CP.open) renderComposer();
}
function assistPanel() {
  if (AS.voices === null) loadVoices();
  const A = CP.as, busy = k => A.busy === k, dis = A.busy ? ' disabled' : '';
  if (AS.enabled === false) return `<details class="full asst"><summary>Post assistant</summary><p class="note">Add a Gemini API key in Connections → API keys → Google AI to check images, write captions and record voiceovers here.</p></details>`;
  const sev = { must: 'Must fix', should: 'Should fix', nice: 'Nice to have' };
  const rv = A.review ? `<div class="asres"><p><b>${A.review.verdict === 'ready' ? '✓ Ready to post' : 'Needs a fix'}</b> · ${esc(A.review.summary || '')}</p>${(A.review.issues || []).length ? `<ul class="asissues">${A.review.issues.map(i => `<li class="sev-${esc(i.severity)}"><span>${esc(sev[i.severity] || i.severity)}${i.slide ? ' · slide ' + esc(i.slide) : ''}</span>${esc(i.note)}</li>`).join('')}</ul>` : ''}${(A.review.strengths || []).length ? `<p class="note">Working: ${esc(A.review.strengths.join(' · '))}</p>` : ''}</div>` : '';
  const caps = A.opts ? `<div class="ascaps">${A.opts.map((o, i) => `<article class="ascap"><small>${esc(o.angle || 'Option ' + (i + 1))}</small><p>${esc(o.caption).replace(/\n/g, '<br>')}</p>${o.hashtags && o.hashtags.length ? `<p class="astags">${o.hashtags.map(t => '#' + esc(t)).join(' ')}</p>` : ''}<div class="row3"><button type="button" class="sbtn sm2" data-as="use" data-i="${i}">Use this</button>${o.hashtags && o.hashtags.length ? `<button type="button" class="sbtn ghost sm2" data-as="tags" data-i="${i}">Add hashtags only</button>` : ''}</div></article>`).join('')}</div>${A.sources.length ? `<p class="note">From Google Search: ${A.sources.map(x => `<a href="${esc(x.url)}" target="_blank" rel="noopener">${esc(x.title || 'source')}</a>`).join(' · ')}</p>` : ''}` : '';
  const vo = `<div class="asvo"><label class="full">Voiceover script <span class="note">${A.script ? [...A.script.trim().split(/\s+/)].length + ' words ≈ ' + Math.round(A.script.trim().split(/\s+/).length / 2.5) + 's' : ''}</span><textarea data-as-f="script" placeholder="What the voice says. Write it, or let Gemini draft it from the post.">${esc(A.script)}</textarea></label>
    <div class="asrow"><label>Length<select data-as-f="sec">${[10, 15, 20, 30, 45, 60].map(n => `<option value="${n}"${+A.sec === n ? ' selected' : ''}>${n} s</option>`).join('')}</select></label>
    <label>Voice<select data-as-f="voice">${(AS.voices || []).map(v => `<option value="${esc(v.name)}"${A.voice === v.name ? ' selected' : ''}>${esc(v.name)} · ${esc(v.style)}</option>`).join('')}</select></label>
    <label class="grow">How to say it<input data-as-f="style" value="${esc(A.style)}" placeholder="e.g. warm and confident, like a launch ad" maxlength="200"></label></div>
    <div class="row3"><button type="button" class="sbtn ghost sm2" data-as="script"${dis}>${busy('script') ? 'Writing…' : 'Draft script from the post'}</button><button type="button" class="sbtn sm2" data-as="voiceover"${dis}>${busy('voiceover') ? 'Recording…' : 'Record voiceover'}</button></div>
    ${A.audio ? `<div class="asaudio"><audio controls src="${esc(A.audio.data)}"></audio><span class="note">${esc(A.audio.voice)} · ${esc(A.audio.seconds)}s</span>${A.audio.file ? `<a class="sbtn ghost sm2" href="${esc(A.audio.file.link)}" target="_blank" rel="noopener">Open in Drive</a>` : ''}<a class="sbtn ghost sm2" href="${esc(A.audio.data)}" download="voiceover.wav">Download</a></div>` : ''}</div>`;
  return `<details class="full asst"${A.review || A.opts || A.script || A.busy ? ' open' : ''}><summary>Post assistant <span class="note">· Gemini</span></summary>
    <div class="asgrid">
      <section><h4>Check the images</h4><p class="note">Looks for warped logos, garbled text, odd hands and faces, crop problems, and whether the caption matches.</p><button type="button" class="sbtn ghost sm2" data-as="review"${dis}>${busy('review') ? 'Checking…' : 'Check images'}</button>${rv}</section>
      <section><h4>Write the caption</h4><label class="full">What should it get across? <span class="note">optional</span><input data-as-f="angle" value="${esc(A.angle)}" placeholder="e.g. launch of the new tote, made in Kolkata" maxlength="500"></label>
        <label class="chk"><input type="checkbox" data-as-f="search"${A.search ? ' checked' : ''}> Use Google Search for current hashtags and trends</label>
        <button type="button" class="sbtn ghost sm2" data-as="caption"${dis}>${busy('caption') ? 'Writing…' : A.opts ? 'Write 3 more' : 'Write 3 options'}</button>${caps}</section>
      <section><h4>Voiceover</h4>${vo}</section>
    </div>
    ${A.err ? `<p class="smsg">${esc(A.err)}</p>` : ''}${A.notes && A.notes.length ? `<p class="note">${esc(A.notes.join(' '))}</p>` : ''}
    <p class="note asprivacy">Runs on Gemini’s free tier: Google may use what’s sent to improve its products, so keep confidential client material out. Nothing is posted or saved to the caption until you choose.</p></details>`;
}

// ---------- reel cover ----------
const driveLink = id => 'https://drive.google.com/file/d/' + id + '/view';
const fileOf = id => (CP.lib || []).find(x => x.id === id) || FBM.names[id] || {};
const isVid = id => (fileOf(id).mimeType || '').startsWith('video/');
// A post goes out as a reel when it's one video (and not a story).
const isReel = v => v.format !== 'Story' && CP.sel.length === 1 && (v.format === 'Reel' || isVid(CP.sel[0]));
function coverPanel(v) {
  if (!isReel(v)) return '';
  const cov = ids(v.cover)[0], at = +v.coverAt || 0, vid = CP.sel[0];
  const mode = CP.coverMode || (cov ? 'image' : 'frame');
  const seg = `<div class="sseg" role="group" aria-label="Cover from"><button type="button" data-ig="cv-mode" data-v="frame" aria-pressed="${mode === 'frame'}">Frame from the video</button><button type="button" data-ig="cv-mode" data-v="image" aria-pressed="${mode === 'image'}">Image</button></div>`;
  let body;
  if (mode === 'frame') {
    body = `<div class="igcvframe"><video src="/api/media/video/${encodeURIComponent(vid)}#t=${at || 0.1}" preload="metadata" muted playsinline data-cv="vid"></video>
      <div class="igcvctl"><input type="range" min="0" max="${Math.max(at, 1)}" step="0.1" value="${at}" data-cv="at" aria-label="Cover frame, seconds into the video">
      <span class="note" data-cv="lbl">${at > 0 ? 'Cover at ' + at.toFixed(1) + ' s' : 'Instagram’s default (first frame)'}</span>
      ${at > 0 ? '<button type="button" class="sbtn ghost sm2" data-ig="cv-clear">Use the first frame</button>' : ''}</div></div>`;
  } else {
    body = `<div class="igcvimg">${cov ? `<span class="igcvthumb">${thumb(cov)}</span>` : '<span class="igcvthumb empty">No cover image</span>'}
      <div class="igcvctl"><button type="button" class="sbtn ghost sm2${CP.coverPick ? ' on' : ''}" data-ig="cv-pick" aria-pressed="${CP.coverPick}">${CP.coverPick ? 'Tap an image below…' : 'Choose from media'}</button>
      <label class="sbtn ghost sm2${CP.coverUp ? ' busy' : ''}">${CP.coverUp ? esc(CP.coverUp) : 'Upload image'}<input type="file" hidden accept="image/jpeg,image/png" data-cv="up"${CP.coverUp ? ' disabled' : ''}></label>
      ${cov ? '<button type="button" class="sbtn ghost sm2" data-ig="cv-clear">Remove</button>' : ''}
      <span class="note">JPEG or PNG, 9:16 (1080×1920) is best.</span></div></div>`;
  }
  return `<div class="full igcover"><b style="font-size:13px">Reel cover</b> <span class="note">Shown on your profile grid and the Reels tab</span>${seg}${body}</div>`;
}
async function uploadCover(file) {
  if (!/^image\/(jpeg|png)$/.test(file.type)) return cpmsg('Use a JPEG or PNG image for the cover.');
  const brand = CP.v.brand || OWN, cl = brand === OWN ? null : P.D().clients.find(c => c.name === brand);
  const meta = cl ? { target: 'client', client: cl._id, key: '' } : { target: 'files', folder: '' };
  CP.coverUp = 'Uploading…'; renderComposer();
  try {
    const out = await P.bigUpload(file, meta, pct => { const t = 'Uploading ' + pct + '%'; if (CP.coverUp !== t) { CP.coverUp = t; const l = document.querySelector('[data-cv="up"]'); if (l && l.parentNode.firstChild) l.parentNode.firstChild.nodeValue = t; } });
    if (out.file) { FBM.names[out.file.id] = out.file; CP.v.cover = driveLink(out.file.id); CP.v.coverAt = ''; CP.coverMode = 'image'; }
  } catch (e) { cpmsg(e.message); }
  CP.coverUp = ''; renderComposer();
}

function openComposer(id) {
  const p = id ? P.D().posts.find(x => x._id === id) : null;
  CP.open = true; CP.id = id || ''; CP.busy = '';
  CP.as = { busy: '', err: '', review: null, opts: null, sources: [], notes: [], angle: '', search: false, script: '', style: '', voice: AS.voice, sec: 15, audio: null, q: '', hits: null };
  CP.v = p ? Object.assign({}, p) : { title: '', brand: OWN, platform: 'Instagram', format: 'Static', status: 'Drafting', notes: '', date: '', time: '', ai: false, endCard: true };
  CP.sel = ids(CP.v.media); CP.coverPick = false; CP.coverMode = ''; CP.coverUp = '';
  try { CP.src = localStorage.getItem('am-ig-src') === 'files' ? 'files' : 'brand'; } catch (_) { }
  if (CP.src === 'files' && !FBM.data && !FBM.busy) loadFB(FBM.id);
  const brand = CP.v.brand || OWN;
  if (CP.libFor !== brand) loadLib(brand);
  if (EC.by[brand] === undefined) loadEC(brand);
  renderComposer();
}
function closeComposer() { CP.open = false; $('#smodal').hidden = true; }
function libOrder() {
  const L = CP.lib || [], h = (CP.as && CP.as.hits) || null;
  if (!h) return L;
  const rank = id => { const i = h.indexOf(id); return i < 0 ? 1e6 : i; };
  return L.slice().sort((a, b) => rank(a.id) - rank(b.id));
}
function renderComposer() {
  if (!CP.open) return;
  const v = CP.v, cap = v.notes || '', len = [...cap].length, tags = (cap.match(/#/g) || []).length;
  const brands = [OWN, ...clientNames().filter(n => n !== OWN)];
  const lib = CP.lib === null ? '<p class="note">Loading media from Drive…</p>' : CP.libErr ? `<p class="note">${esc(CP.libErr)}</p>` : !CP.lib.length ? `<p class="note">No images or videos in ${esc(CP.libFor)}’s folders yet. Generate some, or upload them on the client’s project page.</p>` :
    `<div class="igpick">${libOrder().slice(0, 60).map(f => { const k = CP.sel.indexOf(f.id); const vid = (f.mimeType || '').startsWith('video/'); return `<button type="button" class="igpk${k >= 0 ? ' on' : ''}${CP.as && CP.as.hits && CP.as.hits.includes(f.id) ? ' hit' : ''}" data-ig="pick" data-id="${esc(f.id)}" title="${esc(f.name)}">${vid ? '<span class="igvid">▶ video</span>' : thumb(f.id)}${k >= 0 ? `<em>${k + 1}</em>` : ''}</button>`; }).join('')}</div>`;
  const extra = CP.sel.filter(id => !(CP.lib || []).some(f => f.id === id) && !FBM.names[id]);
  const srcSw = `<div class="sseg igsrc" role="group" aria-label="Pick media from"><button type="button" data-ig="src" data-v="brand" aria-pressed="${CP.src === 'brand'}">${esc(v.brand || OWN)}’s folders</button><button type="button" data-ig="src" data-v="files" aria-pressed="${CP.src === 'files'}">All Studio files</button></div>`;
  const chosen = CP.sel.length ? `<div class="igchosen" aria-label="Selected media, in order">${CP.sel.map((id, i) => { const f = (CP.lib || []).find(x => x.id === id) || FBM.names[id] || {}; const vid = (f.mimeType || '').startsWith('video/'); return `<button type="button" class="igpk on sm" data-ig="pick" data-id="${esc(id)}" title="Remove ${esc(f.name || '')}">${vid ? '<span class="igvid">▶</span>' : thumb(id)}<em>${i + 1}</em></button>`; }).join('')}</div>` : '';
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
      <div class="full"><b style="font-size:13px">Media</b> <span class="note">${CP.sel.length ? CP.sel.length + ' selected · tap to add or remove, in order' : 'Pick up to 10 images (carousel) or one video (reel)'}</span>${AS.enabled ? `<div class="asfind"><input type="search" data-as-f="q" value="${esc(CP.as.q)}" placeholder="Find an image by what’s in it, e.g. sprinter on a blue track" aria-label="Find images by description"><button type="button" class="sbtn ghost sm2" data-as="search"${CP.as.busy ? ' disabled' : ''}>${CP.as.busy === 'search' ? 'Finding…' : 'Find'}</button>${CP.as.hits ? `<button type="button" class="sbtn ghost sm2" data-as="clear">Clear</button><span class="note">${CP.as.hits.length ? CP.as.hits.length + ' match' + (CP.as.hits.length === 1 ? '' : 'es') + ', shown first' : 'No matches among images made in Generate'}</span>` : ''}</div>` : ''}${chosen}${srcSw}${CP.src === 'files' ? filesPicker() : lib}${extra.length ? `<p class="note">Also attached: ${extra.length} file${extra.length === 1 ? '' : 's'} from elsewhere in Drive.</p>` : ''}</div>
      ${coverPanel(v)}
      ${assistPanel()}
    </div>
    <p class="smsg" id="cpmsg"></p>
    <div class="row"><button type="button" class="sbtn ghost" data-ig="save" data-s="Drafting"${CP.busy ? ' disabled' : ''}>Save draft</button><button type="button" class="sbtn ghost" data-ig="save" data-s="Ready"${CP.busy ? ' disabled' : ''}>Mark ready</button><button type="button" class="sbtn" data-ig="save" data-s="Scheduled"${CP.busy ? ' disabled' : ''}>Schedule</button><button type="button" class="sbtn${CP.busy === 'confirm' ? ' warn' : ''}" data-ig="save-pub"${CP.busy && CP.busy !== 'confirm' ? ' disabled' : ''}>${CP.busy === 'publishing' ? 'Publishing…' : CP.busy === 'confirm' ? 'Confirm: post publicly now' : 'Publish now'}</button><button type="button" class="sbtn ghost" data-ig="close">Cancel</button></div>`;
  $('#smodal').hidden = false;
}
function cpmsg(t) { const m = $('#cpmsg'); if (m) m.textContent = t; }
async function savePost(status) {
  const v = Object.assign({}, CP.v, { platform: 'Instagram', status, media: CP.sel.map(id => 'https://drive.google.com/file/d/' + id + '/view').join('\n') });
  if (CP.sel.length > 1) v.format = 'Carousel';
  if (!isReel(v)) { v.cover = ''; v.coverAt = ''; } else if (ids(v.cover).length) v.coverAt = ''; else v.coverAt = +v.coverAt > 0 ? +v.coverAt : '';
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
  if (a === 'delete') {
    if (IG.del !== b.dataset.id) { IG.del = b.dataset.id; render(); setTimeout(() => { if (IG.del === b.dataset.id && !IG.deleting) { IG.del = ''; render(); } }, 5000); return; }
    return delPost(b.dataset.id);
  }
  if (a === 'ec-import') {
    EC.busy = true; EC.msg = ''; render();
    return api('POST', '/api/instagram/endcard', { media: EC.media, slide: +EC.slide || 2, client: '' })
      .then(r => { EC.by[OWN] = r; toast('End card saved to Drive.'); })
      .catch(err => { EC.msg = err.message; }).finally(() => { EC.busy = false; render(); });
  }
  if (a === 'src') { CP.src = b.dataset.v; try { localStorage.setItem('am-ig-src', CP.src); } catch (_) { } if (CP.src === 'files' && !FBM.data && !FBM.busy) loadFB(FBM.id); return renderComposer(); }
  if (a === 'fbgo') return loadFB(b.dataset.id);
  if (a === 'cv-mode') { CP.coverMode = b.dataset.v; CP.coverPick = false; return renderComposer(); }
  if (a === 'cv-pick') { CP.coverPick = !CP.coverPick; if (CP.coverPick) cpmsg('Tap an image in the media list below to make it the cover.'); return renderComposer(); }
  if (a === 'cv-clear') { CP.v.cover = ''; CP.v.coverAt = ''; CP.coverPick = false; return renderComposer(); }
  if (a === 'pick' && CP.coverPick) {
    const id = b.dataset.id;
    if (isVid(id)) return cpmsg('The cover has to be an image.');
    CP.v.cover = driveLink(id); CP.v.coverAt = ''; CP.coverPick = false; CP.coverMode = 'image'; cpmsg('');
    return renderComposer();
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
document.addEventListener('click', e => {
  const b = e.target.closest('[data-as]'); if (!b || !CP.open) return;
  const a = b.dataset.as, A = CP.as;
  if (a === 'use' || a === 'tags') {
    const o = (A.opts || [])[+b.dataset.i]; if (!o) return;
    const tags = (o.hashtags || []).map(t => '#' + t).join(' ');
    if (a === 'use') CP.v.notes = o.caption.trim() + (tags ? '\n\n' + tags : '');
    else CP.v.notes = (CP.v.notes || '').replace(/\s+$/, '') + (CP.v.notes ? '\n\n' : '') + tags;
    toast(a === 'use' ? 'Caption added. Save the post to keep it.' : 'Hashtags added.');
    return renderComposer();
  }
  if (a === 'clear') { A.hits = null; A.q = ''; return renderComposer(); }
  return assistRun(a);
});
document.addEventListener('keydown', e => {
  const t = e.target; if (t.dataset && t.dataset.asF === 'q' && e.key === 'Enter') { e.preventDefault(); CP.as.q = t.value; assistRun('search'); }
});
document.addEventListener('input', e => {
  const t = e.target; if (!t.dataset || !t.dataset.asF || !CP.open) return;
  const k = t.dataset.asF; CP.as[k] = t.type === 'checkbox' ? t.checked : t.value;
  if (k === 'voice') { AS.voice = t.value; try { localStorage.setItem('am-as-voice', t.value); } catch (_) { } }
});
document.addEventListener('input', e => {
  const t = e.target; if (!t.dataset || t.dataset.cv !== 'at' || !CP.open) return;
  const at = Math.round(+t.value * 10) / 10, v = document.querySelector('[data-cv="vid"]'), l = document.querySelector('[data-cv="lbl"]');
  CP.v.coverAt = at > 0 ? at : ''; CP.v.cover = '';
  if (v) try { v.currentTime = Math.max(at, 0.05); } catch (_) { }
  if (l) l.textContent = at > 0 ? 'Cover at ' + at.toFixed(1) + ' s' : 'Instagram’s default (first frame)';
});
document.addEventListener('change', e => {
  const t = e.target; if (t.dataset && t.dataset.cv === 'up' && t.files && t.files[0]) uploadCover(t.files[0]);
});
document.addEventListener('loadedmetadata', e => {
  const v = e.target; if (!v.dataset || v.dataset.cv !== 'vid') return;
  const r = document.querySelector('[data-cv="at"]'); if (r && isFinite(v.duration)) r.max = Math.max(0.1, Math.floor(v.duration * 10) / 10);
}, true);
document.addEventListener('error', e => {
  const v = e.target; if (!v.dataset || v.dataset.cv !== 'vid') return;
  const l = document.querySelector('[data-cv="lbl"]'); if (l) l.textContent = 'Couldn’t load the video preview; the slider still sets the second.';
}, true);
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
