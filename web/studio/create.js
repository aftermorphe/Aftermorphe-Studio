/* Studio phase 3: the Claude connector page, Skills, and Decks & carousels.
   Claude itself runs in the admin's own Claude app (their plan); Studio is a
   connector it uses. Loaded after pages.js and uses its helpers via window.AMP. */
'use strict';
{
const P = window.AMP;
const { esc, hd, api, toast, safeRender, upsert, newBtn, clientNames, pill, fdt, COLS, G } = P;
const $ = q => document.querySelector(q);
const render = () => P.render();

const CN = { info: null, show: false };
const DK = { title: '', type: 'proposal', client: '', theme: 'aftermorphe', sections: [], busy: '', msg: '', links: [], paste: false };
let SK = null;
const DTYPES = [['proposal', 'Proposal & deliverables', 0], ['plan', 'Business plan deck', 0], ['services', 'Services overview deck', 0], ['report', 'Monthly report deck', 0], ['carousel', 'Instagram carousel', 1]];
const THEMES = [['aftermorphe', 'Aftermorphe (warm, yellow accent)'], ['clean', 'Clean (white, blue accent)'], ['midnight', 'Midnight (dark, yellow accent)']];
const copy = (v, what) => navigator.clipboard ? navigator.clipboard.writeText(v).then(() => toast((what || 'Copied') + '.'), () => toast('Couldn’t copy. Select it and copy by hand.')) : toast('Select it and copy by hand.');

async function loadInfo() { try { CN.info = await api('GET', '/api/connector'); } catch (e) { toast(e.message); } if (P.page() === 'ai') safeRender(); }
async function loadSkills() { try { SK = await api('GET', '/api/skills'); } catch (e) { SK = []; toast(e.message); } if (P.page() === 'skills') safeRender(); }
const allSkills = () => [...(SK || []).filter(s => s.src === 'Built in'), ...P.D().skills.map(s => ({ id: s._id, name: String(s.name || 'Untitled'), desc: String(s.desc || ''), instructions: String(s.instructions || ''), src: s.src || 'Custom' }))];

// ---------- Claude (connector) ----------
const PROMPTS = [
  'Using Aftermorphe Studio, what should I focus on today?',
  'Which leads need a follow-up this week? Draft a short WhatsApp message for each.',
  'Add a lead: Priya Sen, Sunrise Bakery, priya@sunrise.in, from Instagram, wants Meta ads. Follow up on Friday.',
  'Which invoices are overdue? Draft polite reminders and show them to me before sending anything.',
  'Using the Carousel writer skill, write a 7-slide carousel on why bakeries should run Meta ads, then build it as a PowerPoint carousel in Drive.',
  'Draft a 3-month proposal for my newest client using the Proposal skill, then create it in Canva on my brand kit.',
  'Plan 8 Instagram posts for next month in the content planner.',
];
function pClaude() {
  if (!CN.info) { loadInfo(); return hd('Use with', 'Claude', 'Loading…'); }
  const i = CN.info, dots = '•'.repeat(24);
  return hd('Use with', 'Claude', 'Your own Claude does the thinking, on your Claude plan, with no API key and no extra bill. Studio is a connector Claude uses to read and update your leads, clients, invoices, tasks and content.') +
    `<div class="sgrid2"><div class="spanel"><h2>1 · Add the connector</h2>
    <ol class="steps"><li>In Claude (web or desktop), open <b>Customize → Connectors</b> and click <b>Add custom connector</b>.</li><li>Name it <b>Aftermorphe Studio</b>.</li><li>Paste this as the server URL, then click Add. If it asks about authentication, choose <b>No sign-in</b>.</li></ol>
    <div class="cfield"><code>${CN.show ? esc(i.urlWithToken) : esc(i.url) + '/' + dots}</code><button type="button" class="sbtn ghost sm2" data-ca="cn-show">${CN.show ? 'Hide' : 'Show'}</button><button type="button" class="sbtn sm2" data-ca="cn-copy" data-v="url">Copy URL</button></div>
    <details class="more"><summary>More private: keep the token out of the URL</summary><p>Use <code>${esc(i.url)}</code> as the server URL, and under <b>Request headers</b> add <code>Authorization</code> with the value <code>Bearer ${CN.show ? esc(i.token) : dots}</code>.</p><button type="button" class="sbtn ghost sm2" data-ca="cn-copy" data-v="token">Copy “Bearer …” value</button></details>
    <p class="note">The token works like a password for these tools, so keep it private. To change it, change the SESSION_SECRET secret in Google Cloud (that also signs you out of Studio).</p></div>
    <div class="spanel"><h2>2 · Ask Claude</h2><p class="note" style="margin-top:0">Works best inside your Claude project “Aftermorphe”. Click one to copy it.</p><div class="slist">${PROMPTS.map(p => `<button type="button" class="sitem pbtn" data-ca="cn-prompt" data-v="${esc(p)}">${esc(p)}</button>`).join('')}</div></div></div>
    <div class="spanel"><h2>What Claude can do in Studio</h2><ul class="conn">${[
      'See a snapshot: pipeline, follow-ups due, overdue invoices, tasks, this week’s content',
      'Read and search leads, clients, campaigns, invoices, tasks, content plan, designs, prices and Drive files',
      'Add leads, move them through stages, log calls and notes',
      'Add and update clients, campaigns, invoices, tasks and posts',
      'Use your skills (house styles for carousels, proposals, reports, ad copy)',
      'Send email from Gmail and book calls with Meet links, after you approve them',
      'Build branded PowerPoint decks and carousels into your Drive folder',
      'Make campaign images with OpenAI (Generate) into your Drive folder, after you approve the brief'].map(t => `<li><span class="ok">✓</span> ${t}</li>`).join('')}</ul>
    <p class="note">Claude asks before using a tool that changes something, unless you’ve told it to always allow that tool. For designs on your Canva brand kit, also turn on the <b>Canva</b> connector in Claude: Claude writes the outline from Studio and builds it in Canva.</p></div>`;
}

// ---------- Skills ----------
function pSkills() {
  if (SK === null) { loadSkills(); return hd('Studio', 'skills', 'Loading…'); }
  const S = allSkills();
  return hd('Studio', 'skills', 'House styles Claude follows. Ask Claude to “use the Carousel writer skill” and it reads it from Studio.',
    `${newBtn('skills', 'New skill', { src: 'Custom' })}<label class="sbtn ghost">Import SKILL.md or .zip<input type="file" accept=".md,.zip,text/markdown,application/zip,application/x-zip-compressed" multiple hidden data-ca="skill-import"></label><label class="sbtn ghost">Import a skills folder<input type="file" webkitdirectory multiple hidden data-ca="skill-import"></label>`) +
    `<div class="ideas">${S.map((s, i) => `<article class="idea" style="background:var(--${COLS[i % COLS.length]});cursor:default"><b>${esc(s.name)}</b><span style="font-size:14px">${esc(s.desc || '')}</span><span class="tagrow"><span class="tag">${esc(s.src)}</span></span><div class="kb"><button type="button" data-ca="skill-view" data-id="${esc(s.id)}">View</button>${s.src === 'Built in' ? '' : `<button type="button" data-pa="edit" data-k="skills" data-id="${esc(s.id)}">Edit</button>`}<button type="button" data-ca="skill-copy" data-n="${esc(s.name)}">Copy prompt</button></div></article>`).join('')}</div>
  <p class="note" style="margin-top:14px">Importing a SKILL.md, a skills folder or a .zip copies each skill’s name, description and instructions into Studio (saved in Notion). Scripts or other files inside a skill don’t run here.</p>`;
}
// b64 turns file bytes into base64 in chunks (a big file would overflow one call).
async function b64(file) {
  const u = new Uint8Array(await file.arrayBuffer()); let s = '';
  for (let i = 0; i < u.length; i += 0x8000) s += String.fromCharCode.apply(null, u.subarray(i, i + 0x8000));
  return btoa(s);
}
async function importSkills(files) {
  const all = [...files];
  const zips = all.filter(f => /\.zip$/i.test(f.name));
  if (zips.some(z => z.size > 8 * 1024 * 1024)) return toast('A zip must be under 8 MB.');
  const arr = all.filter(f => /(^|\/)SKILL\.md$/i.test(f.webkitRelativePath || f.name) || (!f.webkitRelativePath && /\.md$/i.test(f.name)));
  if (!arr.length && !zips.length) return toast('No SKILL.md or .zip found there.');
  const body = { files: await Promise.all(arr.slice(0, 30).map(async f => ({ name: f.webkitRelativePath || f.name, text: (await f.text()).slice(0, 60000) }))),
    zips: await Promise.all(zips.slice(0, 5).map(async f => ({ name: f.name, data: await b64(f) }))) };
  try {
    const r = await api('POST', '/api/skills/import', body);
    (r.saved || []).forEach(x => upsert('skills', x));
    toast(`Imported ${r.saved.length} skill${r.saved.length === 1 ? '' : 's'}.` + (r.skipped && r.skipped.length ? ' Skipped: ' + r.skipped.join('; ') : ''));
    render();
  } catch (e) { toast(e.message); }
}

// ---------- Decks & carousels ----------
const dtype = () => DTYPES.find(d => d[0] === DK.type) || DTYPES[0];
// parseOutline reads an outline pasted from Claude: "# Title", then slide
// titles (headings, "Slide 3: …" or plain lines) each followed by "- points".
function parseOutline(text) {
  let title = '', cur = null; const out = [];
  for (let line of String(text).split(/\r?\n/)) {
    line = line.trim(); if (!line) continue;
    if (/^#\s+/.test(line) && !title && !out.length) { title = line.replace(/^#\s+/, '').replace(/\*\*/g, ''); continue; }
    const pt = /^([-*•–])\s+(.*)$/.exec(line);
    if (pt && cur) { cur.points.push(pt[2].replace(/\*\*/g, '')); continue; }
    const t = line.replace(/^#+\s*/, '').replace(/^slide\s*\d+\s*[:.–-]\s*/i, '').replace(/^\d+[.)]\s+/, '').replace(/\*\*/g, '').trim();
    if (!t) continue;
    cur = { title: t, points: [] }; out.push(cur);
  }
  return { title, sections: out.slice(0, 30) };
}
function pDecks() {
  const dt = dtype(), opts = (list, cur) => list.map(([v, l]) => `<option value="${esc(v)}"${cur === v ? ' selected' : ''}>${esc(l)}</option>`).join('');
  const designs = [...P.D().designs].sort((a, b) => String(b.created || '').localeCompare(String(a.created || '')));
  const S = DK.sections;
  return hd('Decks &', 'carousels', 'Ask Claude to write the outline (or to build the deck itself through the Studio connector), or write and paste it here. Studio turns it into a branded PowerPoint.') +
    `<div class="spanel"><div class="dform">
    <label class="full">Title<input data-dk="title" value="${esc(DK.title)}" maxlength="140" placeholder="e.g. 3-month growth plan for Sunrise Bakery"></label>
    <label>What to make<select data-dk="type">${opts(DTYPES, DK.type)}</select></label>
    <label>Client<select data-dk="client"><option value="">Aftermorphe (our own brand)</option>${clientNames().map(c => `<option${DK.client === c ? ' selected' : ''}>${esc(c)}</option>`).join('')}</select></label>
    <label>Style<select data-dk="theme">${opts(THEMES, DK.theme)}</select></label>
    <label><span>&nbsp;</span><button type="button" class="sbtn ghost" data-ca="d-paste-toggle">${DK.paste ? 'Close paste box' : 'Paste an outline from Claude'}</button></label></div>
    ${DK.paste ? `<div class="dform" style="margin-top:10px"><label class="full">Outline<textarea id="dPaste" placeholder="# Growth plan for Sunrise Bakery&#10;Where you are today&#10;- 2,400 followers&#10;- No reviews plan&#10;Our approach&#10;- Meta ads&#10;- 8 carousels a month"></textarea></label></div><div class="row3"><button type="button" class="sbtn" data-ca="d-paste">Use this outline</button><span class="note">Slide titles on their own lines, points starting with “-”.</span></div>` : ''}
    <h2 style="margin-top:18px">Slides</h2>${S.length ? `<div class="olist">${S.map((s, i) => `<div class="osec"><div class="ohd"><b>${dt[2] ? i + 1 : i + 2}</b><input data-oi="${i}" data-of="title" value="${esc(s.title || '')}" aria-label="Slide ${i + 1} title" maxlength="160"><button type="button" data-ca="o-up" data-i="${i}" aria-label="Move up">↑</button><button type="button" data-ca="o-dn" data-i="${i}" aria-label="Move down">↓</button><button type="button" data-ca="o-rm" data-i="${i}" aria-label="Remove slide">✕</button></div><textarea data-oi="${i}" data-of="points" aria-label="Slide ${i + 1} points, one per line" placeholder="One point per line">${esc((s.points || []).join('\n'))}</textarea></div>`).join('')}</div>` : '<p class="sempty">No slides yet. Add some, or paste an outline.</p>'}
    <p class="note" style="margin:8px 0 0">${dt[2] ? 'Slide 1 is the hook; the last slide is the call to action. 1080×1350 portrait.' : 'Studio adds a cover slide from the title. 16:9.'}</p>
    <div class="row3"><button type="button" class="sbtn ghost" data-ca="o-add">+ Add slide</button><button type="button" class="sbtn" data-ca="d-pptx"${DK.busy || !S.length ? ' disabled' : ''}>Download PowerPoint</button>${G.connected ? `<button type="button" class="sbtn ghost" data-ca="d-drive"${DK.busy || !S.length ? ' disabled' : ''}>Save to Drive</button>` : ''}${S.length ? '<button type="button" class="sbtn ghost" data-ca="d-clear">Clear</button>' : ''}</div>
    <p class="smsg" id="dmsg">${esc(DK.msg)}</p>${DK.links.map(l => `<a class="sbtn ghost sm2" style="margin:4px 6px 0 0" href="${esc(l[1])}" target="_blank" rel="noopener">${esc(l[0])}</a>`).join('')}</div>
    <div class="spanel"><h2>Your designs</h2>${designs.length ? `<div class="slist">${designs.map(x => `<div class="sitem">${pill(x.type || 'Design', 'peach')}<span style="flex:1;min-width:0"><b>${esc(x.title || 'Untitled')}</b> <small style="margin:0">${esc(x.client || 'Aftermorphe')} · ${fdt(x.created)}${x.slides ? ' · ' + esc(x.slides) + ' slides' : ''}</small></span>${x.file ? `<a class="sbtn ghost sm2" href="${esc(x.file)}" target="_blank" rel="noopener">Open in Drive</a>` : ''}</div>`).join('')}</div>` : '<p class="sempty">Decks saved to Drive, from here or by Claude, are listed here.</p>'}</div>`;
}
function deckBody() {
  return { title: DK.title, type: DK.type, client: DK.client, theme: DK.theme, sections: DK.sections.map(s => ({ title: String(s.title || ''), points: (Array.isArray(s.points) ? s.points : String(s.points || '').split('\n')).map(p => p.trim()).filter(Boolean) })).filter(s => s.title || s.points.length) };
}
const dmsg = (t, links) => { DK.msg = t; DK.links = links || []; render(); };
async function deckPPTX() {
  DK.busy = 'pptx'; dmsg('Building the PowerPoint…');
  try {
    const r = await fetch('/api/decks/pptx', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-Studio': '1' }, body: JSON.stringify(deckBody()) });
    if (!r.ok) { const d = await r.json().catch(() => ({})); throw new Error(d.error || 'Couldn’t build the file.'); }
    const blob = await r.blob(), m = /filename\*=UTF-8''([^;]+)/.exec(r.headers.get('Content-Disposition') || '');
    const a = document.createElement('a'); a.href = URL.createObjectURL(blob); a.download = m ? decodeURIComponent(m[1]) : 'Deck.pptx';
    document.body.appendChild(a); a.click(); setTimeout(() => { URL.revokeObjectURL(a.href); a.remove(); }, 1000);
    DK.busy = ''; dmsg('Downloaded. It opens in PowerPoint, Keynote and Google Slides, and you can upload it to Canva.');
  } catch (e) { DK.busy = ''; dmsg(e.message); }
}
async function deckDrive() {
  DK.busy = 'drive'; dmsg('Saving to Drive…');
  try {
    const r = await api('POST', '/api/decks/drive', deckBody());
    if (r.design && r.design._id) upsert('designs', r.design);
    DK.busy = ''; dmsg('Saved to the Aftermorphe Studio folder on Drive.', [['Open in Drive', r.file.webViewLink]]);
  } catch (e) { DK.busy = ''; dmsg(e.message); }
}

// ---------- Connections cards (used by pConn in pages.js) ----------
function connCards() {
  return `<div class="sgrid2"><div class="spanel"><h2>Claude</h2><p style="max-width:62ch">Use Studio from your own Claude app, on your Claude plan. Add Studio as a connector once, then ask Claude about leads, money and content, or have it update Studio for you.</p><button type="button" class="sbtn" data-pa="go" data-p="ai">Set up the Claude connector</button></div>
  <div class="spanel"><h2>Canva</h2><p style="max-width:62ch">Turn on Canva’s own connector in Claude (Customize → Connectors → Canva). Claude can then take an outline from Studio and build it in Canva on your brand kit.</p><p class="note">Studio’s deck builder also makes PowerPoint files you can upload to Canva.</p></div></div>`;
}

// ---------- events ----------
document.addEventListener('click', e => {
  const b = e.target.closest('[data-ca]'); if (!b || b.tagName === 'INPUT') return; const a = b.dataset.ca;
  if (a === 'cn-show') { CN.show = !CN.show; return render(); }
  if (a === 'cn-copy') return copy(b.dataset.v === 'token' ? 'Bearer ' + CN.info.token : CN.info.urlWithToken, b.dataset.v === 'token' ? 'Header value copied' : 'Connector URL copied');
  if (a === 'cn-prompt') return copy(b.dataset.v, 'Prompt copied. Paste it into Claude');
  if (a === 'skill-copy') return copy(`Using Aftermorphe Studio, follow the “${b.dataset.n}” skill to `, 'Prompt copied. Finish it in Claude');
  if (a === 'skill-view') {
    const s = allSkills().find(x => x.id === b.dataset.id); if (!s) return;
    $('#sform').innerHTML = `<h3>${esc(s.name)}</h3><p class="full note" style="margin:0">${esc(s.desc)}</p><p class="full" style="white-space:pre-wrap;background:var(--bg);border-radius:12px;padding:12px;margin:0">${esc(s.instructions)}</p><div class="row"><button type="button" class="sbtn ghost" data-pa="mclose">Close</button></div>`;
    $('#smodal').hidden = false; return;
  }
  if (a === 'd-paste-toggle') { DK.paste = !DK.paste; return render(); }
  if (a === 'd-paste') {
    const o = parseOutline(($('#dPaste') || {}).value || '');
    if (!o.sections.length) return toast('No slides found. Put each slide title on its own line.');
    if (o.title) DK.title = o.title;
    DK.sections = o.sections; DK.paste = false; DK.msg = `${o.sections.length} slides ready. Check them, then build.`; DK.links = []; return render();
  }
  if (a === 'o-add') { DK.sections.push({ title: '', points: [] }); return render(); }
  if (a === 'o-rm') { DK.sections.splice(+b.dataset.i, 1); return render(); }
  if (a === 'o-up' || a === 'o-dn') { const i = +b.dataset.i, j = a === 'o-up' ? i - 1 : i + 1, s = DK.sections; if (j < 0 || j >= s.length) return; [s[i], s[j]] = [s[j], s[i]]; return render(); }
  if (a === 'd-clear') { DK.sections = []; DK.title = ''; DK.msg = ''; DK.links = []; return render(); }
  if (a === 'd-pptx') return deckPPTX();
  if (a === 'd-drive') return deckDrive();
});
document.addEventListener('change', e => {
  const t = e.target, a = t.dataset && t.dataset.ca;
  if (a === 'skill-import') { const fl = [...t.files]; t.value = ''; return importSkills(fl); }
  if (t.dataset && t.dataset.dk) { DK[t.dataset.dk] = t.value; if (t.dataset.dk === 'type') render(); }
});
document.addEventListener('input', e => {
  const t = e.target; if (!t.dataset) return;
  if (t.dataset.dk) { DK[t.dataset.dk] = t.value; return; }
  if (t.dataset.oi !== undefined) { const s = DK.sections[+t.dataset.oi]; if (s) s[t.dataset.of] = t.dataset.of === 'points' ? t.value.split('\n') : t.value; }
});

window.AMC = { pages: { ai: pClaude, skills: pSkills, decks: pDecks }, connCards, parseOutline };
}
