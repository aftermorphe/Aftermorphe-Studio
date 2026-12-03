/* Studio phase 3: Ask Claude, Skills, Decks & carousels (PowerPoint, Drive, Canva).
   Loaded after pages.js and uses its helpers (esc, hd, api, D, G, go, render, openEmail, openMeet, openForm…). */
'use strict';
{
const P = window.AMP;
const { esc, hd, api, toast, go, safeRender, load, openEmail, openMeet, upsert, newBtn, clientNames, pill, fdt, fsize, COLS, G } = P;
const $ = q => document.querySelector(q);
const A = () => window.AM;
const render = () => P.render();
let XM = null; // this file's own modal state

const CL = { msgs: [], files: [], skill: '', busy: false };               // Ask Claude chat
const DK = { client: '', type: 'proposal', brief: '', count: 8, theme: 'aftermorphe', files: [], outline: null, busy: '', msg: '', links: [] }; // deck builder
const CV = { configured: false, connected: false, name: '', disc: false }; // Canva
let META = null, SK = null;
const DTYPES = [['proposal', 'Proposal & deliverables', 0], ['plan', 'Business plan deck', 0], ['services', 'Services overview deck', 0], ['report', 'Monthly report deck', 0], ['carousel', 'Instagram carousel', 1]];
const THEMES = [['aftermorphe', 'Aftermorphe (warm, yellow accent)'], ['clean', 'Clean (white, blue accent)'], ['midnight', 'Midnight (dark, yellow accent)']];
const OK_EXT = /\.(pdf|png|jpe?g|gif|webp|txt|md|markdown|csv|tsv|json|html?|xml|ya?ml)$/i;
const MAXF = 10 * 1048576, MAXT = 20 * 1048576;

async function loadMeta() {
  try { META = await api('GET', '/api/meta'); } catch (_) { META = { ai: false }; }
  try { Object.assign(CV, await api('GET', '/api/canva/status')); } catch (_) { }
  if (['ai', 'skills', 'decks', 'conn'].includes(P.page())) safeRender();
}
async function loadSkills() {
  try { SK = await api('GET', '/api/skills'); } catch (e) { SK = []; toast(e.message); }
  if (['ai', 'skills', 'decks'].includes(P.page())) safeRender();
}
const builtins = () => (SK || []).filter(s => s.src === 'Built in');
const allSkills = () => [...builtins(), ...P.D().skills.map(s => ({ id: s._id, name: String(s.name || 'Untitled'), desc: String(s.desc || ''), instructions: String(s.instructions || ''), src: s.src || 'Custom' }))];
const noKey = what => `<div class="spanel"><p style="font-size:18px;max-width:60ch">${what} needs a Claude API key on the server.</p><p class="note">Create a key in the Anthropic Console, then add it in Google Cloud as the <b>ANTHROPIC_API_KEY</b> secret. Connections shows the steps.</p><button type="button" class="sbtn ghost" data-pa="go" data-p="conn">Open Connections</button></div>`;

// ---------- attachments ----------
const kindOf = a => /^image\//.test(a.type) || /\.(png|jpe?g|gif|webp)$/i.test(a.name) ? 'image' : /pdf$/i.test(a.type) || /\.pdf$/i.test(a.name) ? 'pdf' : 'text';
function readFile(f) {
  return new Promise(res => {
    const a = { name: String(f.webkitRelativePath || f.name).slice(0, 200), type: f.type || '', size: f.size };
    if (!OK_EXT.test(f.name)) { a.error = 'Claude reads PDFs, images and text files'; return res(a); }
    if (f.size > MAXF) { a.error = 'over 10 MB'; return res(a); }
    const r = new FileReader();
    r.onload = () => { a.data = String(r.result).split(',')[1] || ''; a.kind = kindOf(a); res(a); };
    r.onerror = () => { a.error = 'couldn’t be read'; res(a); };
    r.readAsDataURL(f);
  });
}
async function addFiles(list, files) {
  let total = list.reduce((n, a) => n + (a.data ? a.size : 0), 0);
  for (const f of [...files]) {
    if (/(^|\/)\./.test(f.webkitRelativePath || f.name)) continue;
    if (list.length >= 12) { toast('Up to 12 files at a time.'); break; }
    const a = await readFile(f);
    if (!a.error && total + a.size > MAXT) a.error = 'over the 20 MB total', delete a.data;
    if (!a.error) total += a.size;
    list.push(a);
  }
  render();
}
const fileList = list => list.filter(a => !a.error).map(a => a.drive ? { name: a.name, drive: a.drive } : { name: a.name, type: a.type, data: a.data });
const tray = (list, t) => list.length ? `<div class="tray">${list.map((a, i) => `<span class="chipx${a.error ? ' bad' : ''}" title="${esc(a.error || '')}">${a.drive ? 'Drive · ' : ''}${esc(a.name.split('/').pop())}${a.error ? ' — ' + esc(a.error) : a.size ? ' · ' + fsize(a.size) : ''}<button type="button" data-ca="att-rm" data-t="${t}" data-i="${i}" aria-label="Remove ${esc(a.name)}">✕</button></span>`).join('')}</div>` : '';
const attBar = (t, note) => `<div class="attbar"><label class="sbtn ghost">+ Files<input type="file" multiple hidden data-ca="pick" data-t="${t}"></label><button type="button" class="sbtn ghost" data-ca="pick-drive" data-t="${t}">From Drive</button><span class="note">${note || 'or drop files here · PDF, images, text, CSV'}</span></div>`;
const listFor = t => t === 'deck' ? DK.files : CL.files;

async function pickDrive(t) {
  if (!G.connected) { toast('Connect Google to attach Drive files.'); return go('conn'); }
  if (G.files === null) { try { G.files = await api('GET', '/api/google/files'); } catch (e) { return toast(e.message); } }
  const ok = G.files.filter(f => OK_EXT.test(f.name) || /^application\/vnd\.google-apps\.(document|spreadsheet|presentation)$/.test(f.mimeType));
  XM = { mode: 'pick', t };
  $('#sform').innerHTML = `<h3>Attach from Drive</h3><p class="full note" style="margin:0">Files in the “Aftermorphe Studio” folder. Google Docs and Sheets are read as text.</p>
  <div class="full slist" style="max-height:50vh;overflow:auto">${ok.length ? ok.map(f => `<label class="sitem"><input type="checkbox" value="${esc(f.id)}" data-n="${esc(f.name)}" data-m="${esc(f.mimeType)}"> <span style="flex:1;min-width:0;overflow-wrap:anywhere">${esc(f.name)}</span><small>${fsize(f.size)}</small></label>`).join('') : '<p class="sempty">No readable files in the folder yet. Upload PDFs, images or text files on the Files page.</p>'}</div>
  <div class="row"><button type="button" class="sbtn" data-ca="pick-drive-go">Attach</button><button type="button" class="sbtn ghost" data-pa="mclose">Cancel</button></div>`;
  $('#smodal').hidden = false;
}

// ---------- Ask Claude ----------
const CHIPS = ['Which leads should I follow up with this week?', 'Write a follow-up email for my newest lead', 'Draft a 3-month proposal outline for my newest client and send it to the deck builder', 'Give me 5 carousel hooks for this week and save them as ideas', 'Which invoices are overdue? Draft a polite reminder'];
const fmt = t => esc(t).replace(/\*\*([^*\n]+)\*\*/g, '<b>$1</b>');
function actBtns(m, mi) {
  if (!m.actions || !m.actions.length) return '';
  const lab = a => a.type === 'email' ? `Open email draft${a.subject ? ': ' + a.subject : ''}` : a.type === 'meeting' ? `Open meeting: ${a.title || 'call'}` : `Open in deck builder: ${a.title || 'outline'}`;
  return `<span class="bacts">${m.actions.map((a, ai) => `<button type="button" class="sbtn ghost" data-ca="act" data-m="${mi}" data-a="${ai}">${esc(lab(a).slice(0, 80))}</button>`).join('')}</span>`;
}
function pAI() {
  if (!META) return hd('Ask', 'Claude', 'Loading…');
  if (!META.ai) return hd('Ask', 'Claude', '') + noKey('Ask Claude');
  if (SK === null) loadSkills();
  const S = allSkills();
  const head = hd('Ask', 'Claude', 'Reads your Studio data and the files you attach. It can add tasks and ideas; emails, meetings and decks open as drafts for you to check.',
    `<select class="sel" id="aiSkill" aria-label="Skill"><option value="">No skill</option>${S.map(s => `<option value="${esc(s.id)}"${CL.skill === s.id ? ' selected' : ''}>${esc(s.name)}</option>`).join('')}</select>${CL.msgs.length ? '<button type="button" class="sbtn ghost" data-ca="ai-clear">New chat</button>' : ''}`);
  const log = CL.msgs.length ? CL.msgs.map((m, i) => `<div class="bub ${m.role}${m.err ? ' err' : ''}">${fmt(m.text)}${m.files && m.files.length ? `<span class="bfiles">${m.files.map(esc).join(' · ')}</span>` : ''}${m.skipped && m.skipped.length ? `<span class="bfiles">Not read: ${m.skipped.map(esc).join('; ')}</span>` : ''}${actBtns(m, i)}</div>`).join('')
    : `<div class="chips">${CHIPS.map(c => `<button type="button" class="sbtn ghost" data-ca="ai-chip" data-q="${esc(c)}">${esc(c)}</button>`).join('')}</div>`;
  return head + `<div class="chat" id="chatLog" aria-live="polite">${log}${CL.busy ? '<div class="bub assistant think">Thinking<span>.</span><span>.</span><span>.</span></div>' : ''}</div>
  ${CL.files.length ? '<p class="note" style="margin:10px 0 0">Attached to this chat — Claude sees these with every message:</p>' : ''}${tray(CL.files, 'chat')}${attBar('chat')}
  <form class="qadd" id="aiForm" style="margin-top:8px"><textarea id="aiIn" rows="1" placeholder="Ask anything about your leads, clients, money or content…" aria-label="Message Claude"${CL.busy ? ' disabled' : ''}></textarea><button class="sbtn" type="submit"${CL.busy ? ' disabled' : ''}>Send</button></form>`;
}
function scrollChat() { const l = $('#chatLog'); if (l) l.scrollTop = l.scrollHeight; }
async function aiSend(q) {
  q = String(q || '').trim(); if (!q || CL.busy) return;
  const sent = CL.files.filter(a => !a.error).map(a => a.name.split('/').pop());
  CL.msgs.push({ role: 'user', text: q, files: CL.msgs.some(m => m.role === 'user') ? [] : sent });
  CL.busy = true; render(); scrollChat();
  try {
    const r = await api('POST', '/api/ai/chat', { messages: CL.msgs.filter(m => !m.err).map(m => ({ role: m.role, text: m.text })), skill: CL.skill, files: fileList(CL.files) });
    CL.msgs.push({ role: 'assistant', text: r.text || '(no answer)', actions: r.actions || [], skipped: r.skipped || [] });
    if (r.changed && r.changed.length) { load(true); toast('Saved to Studio: ' + r.changed.map(k => k === 'posts' ? 'content plan' : k).join(', ') + '.'); }
  } catch (e) { CL.msgs.push({ role: 'assistant', text: e.message, err: true }); }
  CL.busy = false;
  if (P.page() === 'ai') { render(); scrollChat(); const i = $('#aiIn'); if (i) i.focus(); }
}
function runAction(a) {
  if (a.type === 'email') {
    openEmail({ to: a.to, lead: a.lead || '', tpl: 'Blank' });
    if (!$('#emSub')) return;
    $('#emSub').value = a.subject || ''; $('#emBody').value = a.body || '';
  } else if (a.type === 'meeting') {
    openMeet({ to: a.guests || '', lead: a.lead || '' });
    if (!$('#mtTitle')) return;
    if (a.title) $('#mtTitle').value = a.title;
    if (a.date) $('#mtDate').value = a.date;
    if (a.time) $('#mtTime').value = a.time;
    if (a.minutes) $('#mtMin').value = String(a.minutes);
    if (a.agenda) $('#mtDesc').value = a.agenda;
  } else if (a.type === 'deck') {
    Object.assign(DK, { type: DTYPES.some(d => d[0] === a.deckType) ? a.deckType : 'proposal', client: clientNames().includes(a.client) ? a.client : DK.client, brief: a.brief || DK.brief, outline: { title: a.title || '', sections: (a.sections || []).map(s => ({ title: s.title || '', points: s.points || [] })) }, msg: 'Outline from Ask Claude. Edit anything, then build it.', links: [] });
    DK.count = DK.outline.sections.length || DK.count;
    go('decks');
  }
}

// ---------- Skills ----------
function pSkills() {
  if (SK === null) { loadSkills(); return hd('Studio', 'skills', 'Loading…'); }
  const S = allSkills();
  return hd('Studio', 'skills', 'Instructions Claude follows in Ask Claude and the deck builder.',
    `${newBtn('skills', 'New skill', { src: 'Custom' })}<label class="sbtn ghost">Import SKILL.md<input type="file" accept=".md,text/markdown" multiple hidden data-ca="skill-import"></label><label class="sbtn ghost">Import a skills folder<input type="file" webkitdirectory multiple hidden data-ca="skill-import"></label>`) +
    `<div class="ideas">${S.map((s, i) => `<article class="idea" style="background:var(--${COLS[i % COLS.length]});cursor:default"><b>${esc(s.name)}</b><span style="font-size:14px">${esc(s.desc || '')}</span><span class="tagrow"><span class="tag">${esc(s.src)}</span></span><div class="kb">${s.src === 'Built in' ? `<button type="button" data-ca="skill-view" data-id="${esc(s.id)}">View</button>` : `<button type="button" data-pa="edit" data-k="skills" data-id="${esc(s.id)}">Edit</button>`}<button type="button" data-ca="skill-use" data-id="${esc(s.id)}">Use in Ask Claude</button></div></article>`).join('')}</div>
  <p class="note" style="margin-top:14px">Importing a SKILL.md copies its name, description and instructions into Studio (saved in Notion). Scripts or other files inside a skill don’t run here.</p>`;
}
async function importSkills(files) {
  const arr = [...files].filter(f => /(^|\/)SKILL\.md$/i.test(f.webkitRelativePath || f.name) || (!f.webkitRelativePath && /\.md$/i.test(f.name)));
  if (!arr.length) return toast('No SKILL.md files found there.');
  const body = { files: await Promise.all(arr.slice(0, 30).map(async f => ({ name: f.webkitRelativePath || f.name, text: (await f.text()).slice(0, 60000) }))) };
  try {
    const r = await api('POST', '/api/skills/import', body);
    (r.saved || []).forEach(x => upsert('skills', x));
    toast(`Imported ${r.saved.length} skill${r.saved.length === 1 ? '' : 's'}.` + (r.skipped && r.skipped.length ? ' Skipped: ' + r.skipped.join('; ') : ''));
    render();
  } catch (e) { toast(e.message); }
}

// ---------- Decks & carousels ----------
const dtype = () => DTYPES.find(d => d[0] === DK.type) || DTYPES[0];
function pDecks() {
  const dt = dtype(), ol = DK.outline, ai = META && META.ai;
  const opts = (list, cur) => list.map(([v, l]) => `<option value="${esc(v)}"${cur === v ? ' selected' : ''}>${esc(l)}</option>`).join('');
  const designs = [...P.D().designs].sort((a, b) => String(b.created || '').localeCompare(String(a.created || '')));
  const canvaBtn = !CV.configured ? '' : CV.connected ? `<button type="button" class="sbtn" data-ca="d-canva"${DK.busy ? ' disabled' : ''}>Create in Canva</button>` : `<button type="button" class="sbtn ghost" data-ca="cv-connect">Connect Canva</button>`;
  return hd('Decks &', 'carousels', 'Claude drafts the outline from your brief and files. You edit it. Studio builds a branded PowerPoint you can download, save to Drive or open in Canva.') +
    `<div class="sgrid2"><div class="spanel"><h2>1 · Brief</h2><div class="dform">
    <label>Client<select data-dk="client"><option value="">Aftermorphe (our own brand)</option>${clientNames().map(c => `<option${DK.client === c ? ' selected' : ''}>${esc(c)}</option>`).join('')}</select></label>
    <label>What to make<select data-dk="type">${opts(DTYPES, DK.type)}</select></label>
    <label>${dt[2] ? 'Carousel slides' : 'Slides'}<input type="number" min="3" max="20" data-dk="count" value="${esc(DK.count)}"></label>
    <label>Style<select data-dk="theme">${opts(THEMES, DK.theme)}</select></label>
    <label class="full">Brief: what it’s for, what you provide, what you will provide<textarea data-dk="brief" placeholder="e.g. 3-month growth proposal for a Kolkata bakery: Meta ads + 8 carousels a month + Google Business Profile. Show deliverables per month and investment.">${esc(DK.brief)}</textarea></label></div>
    ${tray(DK.files, 'deck')}${attBar('deck', 'Briefs, reports, brand guides')}
    <div class="row3">${ai ? `<button type="button" class="sbtn" data-ca="d-outline"${DK.busy ? ' disabled' : ''}>${DK.busy === 'outline' ? 'Claude is drafting…' : '✦ Draft outline with Claude'}</button>` : '<span class="note">Add a Claude API key to draft outlines with Claude.</span>'}<button type="button" class="sbtn ghost" data-ca="d-blank">Start blank</button></div></div>
    <div class="spanel"><h2>2 · Outline</h2>${ol ? `<label class="dtitle">Title<input data-o="title" value="${esc(ol.title || '')}" maxlength="140"></label><div class="olist">${ol.sections.map((s, i) => `<div class="osec"><div class="ohd"><b>${dt[2] ? i + 1 : i + 2}</b><input data-oi="${i}" data-of="title" value="${esc(s.title || '')}" aria-label="Slide ${i + 1} title" maxlength="160"><button type="button" data-ca="o-up" data-i="${i}" aria-label="Move up">↑</button><button type="button" data-ca="o-dn" data-i="${i}" aria-label="Move down">↓</button><button type="button" data-ca="o-rm" data-i="${i}" aria-label="Remove slide">✕</button></div><textarea data-oi="${i}" data-of="points" aria-label="Slide ${i + 1} points, one per line" placeholder="One point per line">${esc((s.points || []).join('\n'))}</textarea></div>`).join('')}</div>
    <p class="note" style="margin:8px 0 0">${dt[2] ? 'Slide 1 is the hook; the last slide is the call to action.' : 'Studio adds a cover slide from the title.'}</p>
    <div class="row3"><button type="button" class="sbtn ghost" data-ca="o-add">+ Add slide</button><button type="button" class="sbtn ghost" data-ca="d-pptx"${DK.busy ? ' disabled' : ''}>Download PowerPoint</button>${G.connected ? `<button type="button" class="sbtn ghost" data-ca="d-drive"${DK.busy ? ' disabled' : ''}>Save to Drive</button>` : ''}${canvaBtn}</div>` : '<p class="sempty">Draft an outline with Claude, start blank, or send one here from Ask Claude.</p>'}
    <p class="smsg" id="dmsg">${esc(DK.msg)}</p>${DK.links.map(l => `<a class="sbtn ghost" style="display:inline-flex;align-items:center;margin:4px 6px 0 0" href="${esc(l[1])}" target="_blank" rel="noopener">${esc(l[0])}</a>`).join('')}</div></div>
    <div class="spanel"><h2>Your designs</h2>${designs.length ? `<div class="slist">${designs.map(x => `<div class="sitem">${pill(x.type || 'Design', 'peach')}<span style="flex:1;min-width:0"><b>${esc(x.title || 'Untitled')}</b> <small style="margin:0">${esc(x.client || 'Aftermorphe')} · ${fdt(x.created)}${x.slides ? ' · ' + esc(x.slides) + ' slides' : ''}</small></span>${x.designId ? `<a class="sbtn ghost sm2" href="/api/canva/open/${encodeURIComponent(x.designId)}" target="_blank" rel="noopener">Open in Canva</a><select class="sel" data-xfmt="${esc(x._id)}" aria-label="Export format"><option value="pdf">PDF</option><option value="pptx">PowerPoint</option><option value="png">PNG images</option></select><button type="button" class="sbtn ghost sm2" data-ca="d-export" data-id="${esc(x._id)}">Export</button>` : ''}${x.file ? `<a class="sbtn ghost sm2" href="${esc(x.file)}" target="_blank" rel="noopener">Open in Drive</a>` : ''}</div>`).join('')}</div>` : '<p class="sempty">Decks you save to Drive or create in Canva are listed here.</p>'}</div>`;
}
function outlineBody() {
  const dt = dtype(), ol = DK.outline;
  return { title: ol.title, type: dt[0], client: DK.client, theme: DK.theme, sections: ol.sections.map(s => ({ title: String(s.title || ''), points: (Array.isArray(s.points) ? s.points : String(s.points || '').split('\n')).map(p => p.trim()).filter(Boolean) })).filter(s => s.title || s.points.length) };
}
const dmsg = (t, links) => { DK.msg = t; DK.links = links || []; const m = $('#dmsg'); if (m && !links) m.textContent = t; else render(); };
async function draftOutline() {
  if (DK.busy) return;
  DK.busy = 'outline'; DK.msg = 'Claude is drafting the outline. This takes up to a minute.'; DK.links = []; render();
  try {
    const r = await api('POST', '/api/decks/outline', { type: DK.type, client: DK.client, brief: DK.brief, count: +DK.count || 8, files: fileList(DK.files) });
    DK.outline = { title: r.title, sections: r.sections };
    DK.msg = 'Outline ready. Edit anything, then build it.' + (r.skipped && r.skipped.length ? ' Not read: ' + r.skipped.join('; ') : '');
  } catch (e) { DK.msg = e.message; }
  DK.busy = ''; render();
}
async function deckPPTX() {
  const body = outlineBody(); if (!body.sections.length) return dmsg('Add at least one slide first.');
  DK.busy = 'pptx'; dmsg('Building the PowerPoint…');
  try {
    const r = await fetch('/api/decks/pptx', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-Studio': '1' }, body: JSON.stringify(body) });
    if (!r.ok) { const d = await r.json().catch(() => ({})); throw new Error(d.error || 'Couldn’t build the file.'); }
    const blob = await r.blob(), m = /filename\*=UTF-8''([^;]+)/.exec(r.headers.get('Content-Disposition') || '');
    const a = document.createElement('a'); a.href = URL.createObjectURL(blob); a.download = m ? decodeURIComponent(m[1]) : 'Deck.pptx';
    document.body.appendChild(a); a.click(); setTimeout(() => { URL.revokeObjectURL(a.href); a.remove(); }, 1000);
    DK.busy = ''; dmsg('Downloaded. It opens in PowerPoint, Keynote and Google Slides.');
  } catch (e) { DK.busy = ''; dmsg(e.message); }
  render();
}
async function deckDrive() {
  const body = outlineBody(); if (!body.sections.length) return dmsg('Add at least one slide first.');
  DK.busy = 'drive'; render(); dmsg('Saving to Drive…');
  try {
    const r = await api('POST', '/api/decks/drive', body);
    if (r.design && r.design._id) upsert('designs', r.design);
    DK.busy = ''; dmsg('Saved to the Aftermorphe Studio folder on Drive.', [['Open in Drive', r.file.webViewLink]]);
  } catch (e) { DK.busy = ''; dmsg(e.message); render(); }
}
const sleep = ms => new Promise(r => setTimeout(r, ms));
async function deckCanva() {
  const body = outlineBody(); if (!body.sections.length) return dmsg('Add at least one slide first.');
  DK.busy = 'canva'; render(); dmsg('Sending to Canva. Imports usually take under a minute…');
  try {
    let r = await fetch('/api/decks/canva', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-Studio': '1' }, body: JSON.stringify(body) });
    let d = await r.json().catch(() => ({}));
    for (let i = 0; r.status === 202 && i < 30; i++) {
      dmsg(`Canva is still importing… (${i + 1})`); await sleep(4000);
      r = await fetch('/api/canva/import/' + encodeURIComponent(d.job), { credentials: 'same-origin', headers: { 'X-Studio': '1' } });
      d = await r.json().catch(() => ({}));
    }
    if (!r.ok || r.status === 202) throw new Error(d.error || 'Canva is taking a long time. Check your Canva recent designs.');
    if (d.design && d.design._id) upsert('designs', d.design);
    DK.busy = ''; dmsg('Ready in Canva. Edit it there, then export from “Your designs”.', d.editUrl ? [['Open in Canva', d.editUrl]] : []);
  } catch (e) { DK.busy = ''; dmsg(e.message); render(); }
}
async function exportDesign(id, drive) {
  const x = P.D().designs.find(y => y._id === id); if (!x) return;
  const sel = document.querySelector(`[data-xfmt="${CSS.escape(id)}"]`), fmt2 = sel ? sel.value : (XM && XM.fmt) || 'pdf';
  XM = { mode: 'export', id, fmt: fmt2 };
  $('#sform').innerHTML = `<h3>Exporting “${esc(x.title || 'design')}”</h3><p class="smsg full" id="smsg">${drive ? 'Exporting and saving to Drive…' : `Asking Canva for a ${esc(fmt2.toUpperCase())}…`}</p><div class="row"><button type="button" class="sbtn ghost" data-pa="mclose">Close</button></div>`;
  $('#smodal').hidden = false;
  try {
    const r = await api('POST', '/api/canva/export', { designId: x.designId, format: fmt2, title: x.title || 'Design', drive: !!drive });
    if (!XM || XM.id !== id) return;
    const links = drive ? (r.files || []).map((f, i) => [`Open in Drive${r.files.length > 1 ? ' · ' + (i + 1) : ''}`, f.webViewLink]) : r.urls.map((u, i) => [`Download ${fmt2.toUpperCase()}${r.urls.length > 1 ? ' · page ' + (i + 1) : ''}`, u]);
    $('#sform').innerHTML = `<h3>${drive ? 'Saved to Drive' : 'Export ready'}</h3><p class="full note" style="margin:0">${drive ? 'In the Aftermorphe Studio folder.' : 'Download links work for a limited time.'}</p><div class="full" style="display:flex;flex-wrap:wrap;gap:8px">${links.map(l => `<a class="sbtn ghost" href="${esc(l[1])}" target="_blank" rel="noopener">${esc(l[0])}</a>`).join('')}</div><div class="row">${!drive && G.connected ? '<button type="button" class="sbtn" data-ca="d-export-drive">Save to Drive instead</button>' : ''}<button type="button" class="sbtn ghost" data-pa="mclose">Done</button></div>`;
  } catch (e) { const m = $('#smsg'); if (m) m.textContent = e.message; }
}

// ---------- Connections cards (used by pConn in pages.js) ----------
function connCards() {
  const tick = t => `<li><span class="ok">✓</span> ${t}</li>`;
  const claude = !META ? '<p class="note">Checking…</p>' : META.ai
    ? `<p>On, using <b>${esc(META.aiModel || 'Claude')}</b>.</p><ul class="conn">${tick('Ask Claude: questions, drafts, tasks and ideas')}${tick('Deck builder: outlines from your brief and files')}${tick('Leads: qualify a lead, read a pasted DM')}</ul><p class="note">Usage is billed to your Anthropic account. Set a monthly limit in the Anthropic Console.</p>`
    : `<p style="max-width:62ch">Add your Claude API key to turn on Ask Claude, the deck outline writer and the lead helpers.</p><ol class="steps"><li>Open console.anthropic.com, add credit, and create an API key.</li><li>In Google Cloud → Secret Manager, create a secret named <b>ANTHROPIC_API_KEY</b> with the key as its value.</li><li>Ask Claude to wire it into Cloud Run (or add it under the service’s Variables &amp; Secrets).</li></ol>`;
  const canva = !CV.configured
    ? `<p style="max-width:62ch">Create decks and carousels as editable Canva designs, and export them as PDF, PowerPoint or images.</p><p class="note">Needs a Canva integration on the server (a client ID and secret from canva.com/developers). Until then, the deck builder still downloads PowerPoint files and saves them to Drive.</p>`
    : !CV.connected ? `<p style="max-width:62ch">Sign in once with the agency’s Canva account. Decks you build in Studio then open in Canva as editable designs.</p><button type="button" class="sbtn" data-ca="cv-connect">Connect Canva</button>`
      : `<p>Connected${CV.name ? ' as <b>' + esc(CV.name) + '</b>' : ''}${CV.connectedAt ? ' since ' + esc(new Date(CV.connectedAt).toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: 'numeric' })) : ''}.</p><ul class="conn">${tick('Turn deck outlines into editable Canva designs')}${tick('Export designs as PDF, PowerPoint or PNG')}${tick('Save exports straight to Drive')}</ul><button type="button" class="sbtn ghost warn" data-ca="cv-disc">${CV.disc ? 'Confirm disconnect' : 'Disconnect Canva'}</button>`;
  return `<div class="sgrid2"><div class="spanel"><h2>Claude</h2>${claude}</div><div class="spanel"><h2>Canva</h2>${canva}</div></div>`;
}

// ---------- events ----------
document.addEventListener('click', e => {
  const b = e.target.closest('[data-ca]'); if (!b || b.tagName === 'INPUT') return; const a = b.dataset.ca;
  if (a === 'ai-chip') return aiSend(b.dataset.q);
  if (a === 'ai-clear') { CL.msgs = []; CL.files = []; return render(); }
  if (a === 'act') { const m = CL.msgs[+b.dataset.m]; return m && runAction(m.actions[+b.dataset.a]); }
  if (a === 'att-rm') { listFor(b.dataset.t).splice(+b.dataset.i, 1); return render(); }
  if (a === 'pick-drive') return pickDrive(b.dataset.t);
  if (a === 'pick-drive-go') {
    const list = listFor(XM.t);
    document.querySelectorAll('#sform input[type=checkbox]:checked').forEach(c => { if (list.length < 12 && !list.some(x => x.drive === c.value)) list.push({ name: c.dataset.n, drive: c.value, type: c.dataset.m }); });
    XM = null; A().closeModal(); return render();
  }
  if (a === 'file-ai') { if (!CL.files.some(x => x.drive === b.dataset.id)) CL.files.push({ name: b.dataset.n, drive: b.dataset.id, type: b.dataset.m }); return go('ai'); }
  if (a === 'skill-use') { CL.skill = b.dataset.id; return go('ai'); }
  if (a === 'skill-view') {
    const s = allSkills().find(x => x.id === b.dataset.id); if (!s) return;
    XM = { mode: 'view' };
    $('#sform').innerHTML = `<h3>${esc(s.name)}</h3><p class="full note" style="margin:0">${esc(s.desc)}</p><p class="full" style="white-space:pre-wrap;background:var(--bg);border-radius:12px;padding:12px;margin:0">${esc(s.instructions)}</p><div class="row"><button type="button" class="sbtn" data-ca="skill-use" data-id="${esc(s.id)}">Use in Ask Claude</button><button type="button" class="sbtn ghost" data-pa="mclose">Close</button></div>`;
    $('#smodal').hidden = false; return;
  }
  if (a === 'd-outline') return draftOutline();
  if (a === 'd-blank') { DK.outline = { title: '', sections: Array.from({ length: Math.max(3, Math.min(20, +DK.count || 5)) }, () => ({ title: '', points: [] })) }; DK.msg = ''; DK.links = []; return render(); }
  if (a === 'o-add') { DK.outline.sections.push({ title: '', points: [] }); return render(); }
  if (a === 'o-rm') { DK.outline.sections.splice(+b.dataset.i, 1); return render(); }
  if (a === 'o-up' || a === 'o-dn') { const i = +b.dataset.i, j = a === 'o-up' ? i - 1 : i + 1, s = DK.outline.sections; if (j < 0 || j >= s.length) return; [s[i], s[j]] = [s[j], s[i]]; return render(); }
  if (a === 'd-pptx') return deckPPTX();
  if (a === 'd-drive') return deckDrive();
  if (a === 'd-canva') return deckCanva();
  if (a === 'd-export') return exportDesign(b.dataset.id, false);
  if (a === 'd-export-drive') return exportDesign(XM.id, true);
  if (a === 'cv-connect') { location.href = '/api/canva/start'; return; }
  if (a === 'cv-disc') {
    if (!CV.disc) { CV.disc = true; return render(); }
    CV.disc = false;
    return api('POST', '/api/canva/disconnect').then(() => { Object.assign(CV, { connected: false, name: '' }); toast('Canva disconnected.'); render(); }).catch(err => toast(err.message));
  }
});
document.addEventListener('change', e => {
  const t = e.target, a = t.dataset && t.dataset.ca;
  if (a === 'pick') { const fl = [...t.files]; t.value = ''; return addFiles(listFor(t.dataset.t), fl); }
  if (a === 'skill-import') { const fl = [...t.files]; t.value = ''; return importSkills(fl); }
  if (t.id === 'aiSkill') { CL.skill = t.value; return; }
  if (t.dataset && t.dataset.dk) { DK[t.dataset.dk] = t.value; if (t.dataset.dk === 'type') render(); return; }
});
document.addEventListener('input', e => {
  const t = e.target; if (!t.dataset) return;
  if (t.dataset.dk) { DK[t.dataset.dk] = t.value; return; }
  if (t.dataset.o === 'title' && DK.outline) { DK.outline.title = t.value; return; }
  if (t.dataset.oi !== undefined && DK.outline) { const s = DK.outline.sections[+t.dataset.oi]; if (s) s[t.dataset.of] = t.dataset.of === 'points' ? t.value.split('\n') : t.value; return; }
  if (t.id === 'aiIn') { t.style.height = 'auto'; t.style.height = Math.min(t.scrollHeight, 220) + 'px'; }
});
document.addEventListener('keydown', e => {
  if (e.target.id === 'aiIn' && e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); const v = e.target.value; e.target.value = ''; aiSend(v); }
});
document.addEventListener('submit', e => {
  if (e.target.id !== 'aiForm') return; e.preventDefault();
  const i = $('#aiIn'), v = i.value; i.value = ''; aiSend(v);
});
['dragover', 'drop'].forEach(ev => document.addEventListener(ev, e => {
  if (P.page() !== 'ai' && P.page() !== 'decks') return;
  if (!e.dataTransfer || ![...e.dataTransfer.types].includes('Files')) return;
  e.preventDefault();
  if (ev === 'drop') addFiles(P.page() === 'ai' ? CL.files : DK.files, e.dataTransfer.files);
}));

window.AMC = { pages: { ai: pAI, skills: pSkills, decks: pDecks }, connCards };
{ // result of the Canva sign-in redirect
  const q = new URLSearchParams(location.search).get('canva');
  if (q) { setTimeout(() => toast(q === 'ok' ? 'Canva connected.' : q), 400); try { history.replaceState(null, '', '/studio/' + location.hash); } catch (_) { } }
}
loadMeta();
}
