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
const DK = { title: '', type: 'proposal', client: '', theme: 'aftermorphe', sections: [], busy: '', msg: '', links: [], paste: false, tpl: '', edited: false, blank: false, pv: null, pvBusy: false, pvStale: false, pvOpen: -1 };
let SK = null;
const DTYPES = [['proposal', 'Proposal & deliverables', 0], ['plan', 'Business plan deck', 0], ['services', 'Services overview deck', 0], ['report', 'Monthly report deck', 0], ['carousel', 'Instagram carousel', 1]];
const THEMES = [['aftermorphe', 'Aftermorphe Signature (cream and yellow)'], ['midnight', 'Aftermorphe Midnight (dark)'], ['clean', 'Clean (plain white, blue accent)']];

// Default Aftermorphe templates, one per kind of deck. The Signature design
// reads the outline as written: a slide with no points is a section divider;
// "2,400 — followers" points become big numbers; "Month 1 — …" a timeline;
// "Heading — text" points (3 or 4) become cards; "Name — ₹price — what's in it"
// under an Investment title become price cards; one point is a statement.
function inr(v) { return '₹' + Number(v || 0).toLocaleString('en-IN'); }
function pkgLines() {
  const pk = (P.D().prices || []).filter(p => p.kind === 'Package' && !p.hidden && +p.inr > 0 && !['site', 'ad'].includes(p.id));
  const order = ['launch', 'grow', 'scale'];
  pk.sort((a, b) => ((order.indexOf(a.id) + 1) || 9) - ((order.indexOf(b.id) + 1) || 9));
  const desc = p => String(p.desc || '').split(/[;\n]/).map(x => x.trim()).filter(Boolean).slice(0, 3).join(', ');
  const list = pk.slice(0, 3).map(p => `${p.name} — ${inr(p.inr)}/mo — ${desc(p) || ({ launch: 'Content and a monthly calendar', grow: 'Content, Meta ads and a monthly report', scale: 'Everything in Grow plus UGC ads and SEO' })[p.id] || 'What’s included, on request'}${p.id === 'grow' ? ' (recommended)' : ''}`);
  return list.length >= 2 ? list : ['Launch — ₹25,000/mo — Content and a monthly calendar', 'Grow — ₹45,000/mo — Content, Meta ads and a monthly report (recommended)', 'Scale — ₹80,000/mo — Everything in Grow plus UGC ads and SEO'];
}
function template(type, client) {
  const c = client || 'your business';
  const T = {
    proposal: { title: `Growth proposal for ${c}`, s: [
      ['Where you are today', ['2,400 — Instagram followers, posting twice a month', '1.2% — average engagement rate', '₹0 — spent on ads in the last 90 days']],
      ['What we heard from you', ['Weekdays are quiet even though weekends sell out', 'Most new customers come through friends, not online', 'You want more enquiries without more admin', 'There’s no time in the team to post regularly']],
      ['Our approach', []],
      ['The big idea', [`Make ${c} the first name people think of, not just the one they stumble on.`]],
      ['What we’ll do', ['Content — 8 carousels and 4 reels a month, made around your best sellers', 'Ads — Meta campaigns aimed at people near you who are ready to buy', 'Reviews and SEO — more Google reviews and pages that show up in search']],
      ['Timeline', ['Month 1 — Audit, brand kit and the first month of content', 'Month 2 — Ads go live; we test three offers', 'Month 3 — Scale what works and cut what doesn’t']],
      ['Investment', pkgLines()],
      ['Next steps', ['Kick-off call this week', 'Share access to Instagram and Meta Ads', 'Approve the first content calendar', 'First posts go live within 10 days']],
    ] },
    plan: { title: `Growth plan for ${c}`, s: [
      ['Where you are today', ['2,400 — followers on Instagram', '18 — enquiries a month', '₹0 — monthly ad spend']],
      ['Goals for the next six months', ['Awareness — be known in your area and your niche', 'Enquiries — a steady flow of qualified leads every week', 'Sales — turn enquiries into repeat customers']],
      ['The plan', []],
      ['Channels', ['Instagram — content that shows the product and the people', 'Meta ads — local campaigns with clear offers', 'Google — reviews, Business Profile and SEO pages', 'WhatsApp — fast replies and follow-ups']],
      ['90-day roadmap', ['Month 1 — Foundations: brand kit, tracking and content system', 'Month 2 — Launch: ads live and weekly content', 'Month 3 — Scale: double down on what converts']],
      ['What success looks like', ['3x — enquiries a month', '₹4 — back for every ₹1 spent on ads', '10k — engaged followers']],
      ['Next steps', ['Agree goals and budget', 'Share account access', 'Kick-off within a week']],
    ] },
    services: { title: 'What Aftermorphe does', s: [
      ['Who we are', ['A growth studio in Kolkata making AI ads, content, SEO and websites that bring in customers.']],
      ['What we do', ['AI ads — Campaign images and videos made fast, tested weekly', 'Content — Carousels and reels in your brand’s voice', 'SEO — Pages and articles that rank and convert', 'Websites — Fast sites built to turn visits into enquiries']],
      ['How we work', ['Step 1 — Audit: where you are and what’s holding you back', 'Step 2 — Plan: goals, channels and a 90-day roadmap', 'Step 3 — Create: content and ads, every week', 'Step 4 — Grow: monthly reports and sharper tests']],
      ['Results for clients', ['3.4x — more enquiries in 90 days', '42% — lower cost per lead', '120+ — campaigns shipped']],
      ['Packages', pkgLines()],
      ['Let’s talk', ['Book a free 20-minute call', 'Get a ₹999 Instagram and ads audit', 'Or just reply with your goals']],
    ] },
    report: { title: `${c}: monthly report`, s: [
      ['This month at a glance', ['48k — accounts reached', '3.1% — engagement rate', '64 — new enquiries']],
      ['What worked', ['Reels with a face in the first second', 'The weekday breakfast offer ad', 'Posting at 7 pm on weekdays']],
      ['What didn’t', ['Text-heavy carousels', 'Weekend ads with a broad audience']],
      ['Ads', ['₹18,000 — spent', '₹281 — cost per lead', '3.6x — return on ad spend']],
      ['Top posts', ['Behind the counter — 9.2k reach, 410 saves', 'Customer story — 7.8k reach, 96 shares', 'New menu — 6.1k reach, 38 enquiries']],
      ['Next month’s plan', ['Week 1 — Shoot four new reels', 'Week 2 — Launch the office catering ad', 'Week 3 — Test two new hooks', 'Week 4 — Review and report']],
    ] },
    carousel: { title: 'Why your ads stopped working', s: [
      ['Why your ads stopped working', ['Swipe →']],
      ['Your hook is too slow', ['People decide in under two seconds', 'Lead with the result, not your logo']],
      ['You’re talking to everyone', ['Pick one customer and one problem', 'Write the ad to them']],
      ['Your offer is vague', ['“Quality service” isn’t an offer', 'Make it specific, timed and easy to say yes to']],
      ['You stop testing too soon', ['Run three versions for a week', 'Keep the winner, kill the rest']],
      ['Want us to check yours?', ['Comment MORPHE', 'or DM us for a ₹999 ads audit']],
    ] },
  };
  const t = T[type] || T.proposal;
  return { title: t.title, sections: t.s.map(([title, points]) => ({ title, points: points.slice() })) };
}
function loadTemplate(force) {
  if (!force && (DK.sections.length || DK.blank)) return;
  const t = template(DK.type, DK.client);
  DK.title = t.title; DK.sections = t.sections; DK.tpl = DK.type; DK.edited = false; DK.links = [];
}
const copy = (v, what) => navigator.clipboard ? navigator.clipboard.writeText(v).then(() => toast((what || 'Copied') + '.'), () => toast('Couldn’t copy. Select it and copy by hand.')) : toast('Select it and copy by hand.');

async function loadInfo() { try { CN.info = await api('GET', '/api/connector'); } catch (e) { toast(e.message); } if (P.page() === 'ai') safeRender(); }
async function loadSkills() { try { SK = await api('GET', '/api/skills'); } catch (e) { SK = []; toast(e.message); } if (P.page() === 'skills') safeRender(); }
const TAGLIST = ['Image', 'Video', 'Copy', 'Carousel', 'Deck', 'Proposal', 'Report', 'Audit', 'Ads', 'Instagram', 'SEO', 'Website', 'Email', 'Brand', 'Strategy'];
const parseTags = v => { const out = []; String(v || '').split(/[,;#\n]/).map(t => t.trim()).filter(t => t && t.length <= 30).forEach(t => { const k = TAGLIST.find(x => x.toLowerCase() === t.toLowerCase()) || t; if (!out.some(o => o.toLowerCase() === k.toLowerCase())) out.push(k); }); return out.slice(0, 8); };
const SKF = { q: '', tag: '', hits: null, busy: false, msg: '' };
let skMissing = '';
const allSkills = () => [...(SK || []).filter(s => s.src === 'Built in'), ...P.D().skills.map(s => {
  const typed = parseTags(s.tags), api = (SK || []).find(x => x.id === s._id);
  return { id: s._id, name: String(s.name || 'Untitled'), desc: String(s.desc || ''), instructions: String(s.instructions || ''), src: s.src || 'Custom', tags: typed.length ? typed : (api && !api.tagsSet ? api.tags || [] : []), auto: !typed.length };
})];

// ---------- Claude (connector) ----------
const PROMPTS = [
  'Using Aftermorphe Studio, what should I focus on today?',
  'Which leads need a follow-up this week? Draft a short WhatsApp message for each.',
  'Add a lead: Priya Sen, Sunrise Bakery, priya@sunrise.in, from Instagram, wants Meta ads. Follow up on Friday.',
  'Which invoices are overdue? Draft polite reminders and show them to me before sending anything.',
  'Using the Carousel writer skill, write a 7-slide carousel on why bakeries should run Meta ads, then build it as a PowerPoint carousel in Drive.',
  'Draft a 3-month proposal for my newest client using the Proposal skill, then build it as a deck in Drive.',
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
    <p class="note">Claude asks before using a tool that changes something, unless you’ve told it to always allow that tool.</p></div>`;
}

// ---------- Skills ----------
function skillMatch(sk) {
  const q = SKF.q.trim().toLowerCase();
  if (SKF.tag && !(sk.tags || []).some(t => t.toLowerCase() === SKF.tag.toLowerCase())) return false;
  if (SKF.hits) return SKF.hits.includes(sk.id);
  return !q || (sk.name + ' ' + sk.desc + ' ' + (sk.tags || []).join(' ') + ' ' + sk.instructions.slice(0, 2000)).toLowerCase().includes(q);
}
function filterSkills() { // filter in place, so the search box keeps focus while typing
  const S = allSkills(); let n = 0;
  document.querySelectorAll('.skcard').forEach(el => { const sk = S.find(x => x.id === el.dataset.id); const ok = sk ? skillMatch(sk) : true; el.hidden = !ok; if (ok) n++; });
  const c = $('#skcount'); if (c) c.textContent = n === S.length ? `${S.length} skills` : `${n} of ${S.length} skills`;
  const e = $('#skempty'); if (e) e.hidden = n > 0;
}
function pSkills() {
  if (SK === null) { loadSkills(); return hd('Studio', 'skills', 'Loading…'); }
  const S = allSkills();
  const ids = P.D().skills.map(x => x._id).filter(id => !SK.some(y => y.id === id)).join(',');
  if (ids && ids !== skMissing) { skMissing = ids; loadSkills(); } // tags for skills added since the list loaded
  const used = TAGLIST.filter(t => S.some(sk => (sk.tags || []).includes(t))).concat([...new Set(S.flatMap(sk => sk.tags || []))].filter(t => !TAGLIST.includes(t)).sort());
  const shown = S.filter(skillMatch).length;
  return hd('Studio', 'skills', 'House styles Claude follows. Ask Claude to “use the Carousel writer skill” and it reads it from Studio.',
    `${newBtn('skills', 'New skill', { src: 'Custom' })}<label class="sbtn ghost">Import SKILL.md or .zip<input type="file" accept=".md,.zip,text/markdown,application/zip,application/x-zip-compressed" multiple hidden data-ca="skill-import"></label><label class="sbtn ghost">Import a skills folder<input type="file" webkitdirectory multiple hidden data-ca="skill-import"></label>`) +
    `<div class="skbar"><label class="sksearch"><span class="sr">Search skills</span><input type="search" data-ca="skill-q" value="${esc(SKF.q)}" placeholder="Search skills: name, use, tag…" autocomplete="off"></label><button type="button" class="sbtn ghost sm2" data-ca="skill-mean"${SKF.busy ? ' disabled' : ''} title="Uses Gemini to find skills that match what you mean, not just the words">${SKF.busy ? 'Searching…' : SKF.hits ? 'Clear meaning search' : 'Search by meaning'}</button><span class="note" id="skcount">${shown === S.length ? S.length + ' skills' : shown + ' of ' + S.length + ' skills'}</span></div>
    <div class="sktags" role="group" aria-label="Filter by tag"><button type="button" data-ca="skill-tag" data-v="" aria-pressed="${!SKF.tag}">All</button>${used.map(t => `<button type="button" data-ca="skill-tag" data-v="${esc(t)}" aria-pressed="${SKF.tag === t}">${esc(t)}</button>`).join('')}</div>
    ${SKF.msg ? `<p class="note">${esc(SKF.msg)}</p>` : ''}
    <p class="sempty" id="skempty"${shown ? ' hidden' : ''}>No skills match. Clear the search or pick another tag.</p>
    <div class="ideas">${S.map((s, i) => `<article class="idea skcard" data-id="${esc(s.id)}"${skillMatch(s) ? '' : ' hidden'} style="background:var(--${COLS[i % COLS.length]});cursor:default"><b>${esc(s.name)}</b><span style="font-size:14px">${esc(s.desc || '')}</span><span class="tagrow"><span class="tag">${esc(s.src)}</span>${(s.tags || []).map(t => `<button type="button" class="tag sktag" data-ca="skill-tag" data-v="${esc(t)}" title="${s.auto ? 'Suggested from the skill’s text. Edit the skill to set its own tags.' : 'Show skills tagged ' + esc(t)}">#${esc(t)}</button>`).join('')}</span><div class="kb"><button type="button" data-ca="skill-view" data-id="${esc(s.id)}">View</button>${s.src === 'Built in' ? '' : `<button type="button" data-pa="edit" data-k="skills" data-id="${esc(s.id)}">Edit</button>`}<button type="button" data-ca="skill-copy" data-n="${esc(s.name)}">Copy prompt</button></div></article>`).join('')}</div>
  <p class="note" style="margin-top:14px">Tags say what a skill is for. Built-in skills come tagged; for your own, add them in <b>Edit → Tags</b> (e.g. “Image, Ads”), or Studio suggests some from the skill’s text. Claude can ask for skills by tag too.</p>
  <p class="note" style="margin-top:6px">Importing a SKILL.md, a skills folder or a .zip copies each skill’s name, description and instructions into Studio (saved in Notion). Scripts or other files inside a skill don’t run here.</p>`;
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
  loadTemplate(false);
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
    <div class="dtpl"><img src="/studio/deck-preview.jpg" alt="Aftermorphe Signature deck: dark cover, contents, big-number cards, section divider, price cards and closing slide" loading="lazy"><div><b>${DK.tpl && !DK.edited ? 'Aftermorphe template loaded' : 'Aftermorphe Signature design'}</b><p class="note">${dt[2] ? 'Edit the slides below: slide 1 is the hook, the last is the call to action.' : 'Edit the words below and the design follows: a slide with no points becomes a yellow section divider; “2,400 — followers” points become big numbers; “Month 1 — …” a timeline; “Heading — text” (3 or 4) cards; “Name — ₹price — what’s in it” under an Investment title, price cards; one point, a statement. Studio adds the cover, contents and a thank-you slide with your contact details.'}</p><div class="row3" style="margin:6px 0 0"><button type="button" class="sbtn ghost sm2" data-ca="d-tpl">${DK.sections.length ? 'Reset to the template' : 'Load the template'}</button>${DK.sections.length ? '<button type="button" class="sbtn ghost sm2" data-ca="d-clear">Start blank</button>' : ''}</div></div></div>
    <h2 style="margin-top:18px">Slides</h2>${S.length ? `<div class="olist">${S.map((s, i) => `<div class="osec"><div class="ohd"><b>${dt[2] ? i + 1 : i + 2}</b><input data-oi="${i}" data-of="title" value="${esc(s.title || '')}" aria-label="Slide ${i + 1} title" maxlength="160"><button type="button" data-ca="o-up" data-i="${i}" aria-label="Move up">↑</button><button type="button" data-ca="o-dn" data-i="${i}" aria-label="Move down">↓</button><button type="button" data-ca="o-rm" data-i="${i}" aria-label="Remove slide">✕</button></div><textarea data-oi="${i}" data-of="points" aria-label="Slide ${i + 1} points, one per line" placeholder="One point per line">${esc((s.points || []).join('\n'))}</textarea></div>`).join('')}</div>` : '<p class="sempty">No slides yet. Add some, or paste an outline.</p>'}
    <p class="note" style="margin:8px 0 0">${dt[2] ? '1080×1350 portrait slides.' : '16:9 slides. Opens in PowerPoint, Keynote and Google Slides.'}</p>
    <div class="row3"><button type="button" class="sbtn ghost" data-ca="o-add">+ Add slide</button><button type="button" class="sbtn ghost" data-ca="d-preview"${DK.pvBusy || !S.length ? ' disabled' : ''}>${DK.pvBusy ? 'Laying out…' : DK.pv ? 'Refresh preview' : 'Preview slides'}</button><button type="button" class="sbtn" data-ca="d-pptx"${DK.busy || !S.length ? ' disabled' : ''}>Download PowerPoint</button>${G.connected ? `<button type="button" class="sbtn ghost" data-ca="d-drive"${DK.busy || !S.length ? ' disabled' : ''}>Save to Drive</button>` : ''}</div>
    ${previewPanel()}
    <p class="smsg" id="dmsg">${esc(DK.msg)}</p>${DK.links.map(l => `<a class="sbtn ghost sm2" style="margin:4px 6px 0 0" href="${esc(l[1])}" target="_blank" rel="noopener">${esc(l[0])}</a>`).join('')}</div>
    <div class="spanel"><h2>Your designs</h2>${designs.length ? `<div class="slist">${designs.map(x => `<div class="sitem">${pill(x.type || 'Design', 'peach')}<span style="flex:1;min-width:0"><b>${esc(x.title || 'Untitled')}</b> <small style="margin:0">${esc(x.client || 'Aftermorphe')} · ${fdt(x.created)}${x.slides ? ' · ' + esc(x.slides) + ' slides' : ''}</small></span>${x.file ? `<a class="sbtn ghost sm2" href="${esc(x.file)}" target="_blank" rel="noopener">Open in Drive</a>` : ''}</div>`).join('')}</div>` : '<p class="sempty">Decks saved to Drive, from here or by Claude, are listed here.</p>'}</div>`;
}
// ---------- slide preview: the same layout the PowerPoint uses ----------
function slideHTML(pv, pg, big) {
  const W = pv.widthPt, H = pv.heightPt, u = v => (v / W * 100).toFixed(3) + 'cqw';
  const fam = f => `'${String(f).replace(/'/g, '')}', ${/Barlow/.test(f) ? "'Barlow Condensed', 'Arial Narrow'" : "Inter"}, system-ui, sans-serif`;
  const boxes = (pg.boxes || []).map(b => {
    const [x, y, w, h] = b.r, rad = b.geom === 'ellipse' ? 'border-radius:50%;' : b.geom === 'roundRect' ? `border-radius:${u(Math.min(w * W, h * H) * 0.16667)};` : '';
    const jc = b.anchor === 'ctr' ? 'center' : b.anchor === 'b' ? 'flex-end' : 'flex-start';
    const paras = (b.paras || []).map(p => {
      const pt = (p.runs && p.runs[0] && p.runs[0].pt) || 18, al = p.align === 'ctr' ? 'center' : p.align === 'r' ? 'right' : 'left';
      const runs = (p.runs || []).map(r => `<span style="font-family:${esc(fam(r.f))};font-size:${u(r.pt)};font-weight:${r.b ? 700 : 400};color:#${esc(r.c)};${r.spc ? `letter-spacing:${u(r.spc)};` : ''}">${esc(r.t)}</span>`).join('');
      return `<p style="margin:0 0 ${u(p.after || 0)};text-align:${al};line-height:${p.bullet ? 1.05 : 0.95};${p.bullet ? `padding-left:${u(pt * 1.15)};text-indent:-${u(pt * 1.15)};` : ''}">${p.bullet ? `<span style="color:#${esc(p.bullet)};display:inline-block;width:${u(pt * 1.15)};text-indent:0;font-size:${u(pt)}">•</span>` : ''}${runs}</p>`;
    }).join('');
    return `<div style="position:absolute;left:${x * 100}%;top:${y * 100}%;width:${w * 100}%;height:${h * 100}%;${b.fill ? `background:#${esc(b.fill)};` : ''}${rad}padding:${u(b.inset || 0)};box-sizing:border-box;display:flex;flex-direction:column;justify-content:${jc};overflow:${b.paras && b.paras.length ? "visible" : "hidden"}">${paras}</div>`;
  }).join('');
  return `<div class="dslide${big ? ' big' : ''}" style="aspect-ratio:${W}/${H};background:#${esc(pg.bg || 'FFFFFF')}">${boxes}</div>`;
}
function previewPanel() {
  if (!DK.pv) return '';
  const pv = DK.pv;
  return `<div class="dprev"><div class="dprevh"><h2 style="margin:0">Preview · ${pv.pages.length} slides</h2>${DK.pvStale ? '<span class="note">Slides changed since this preview. <button type="button" class="linkbtn" data-ca="d-preview">Refresh</button></span>' : '<span class="note">Exactly what the PowerPoint will hold. Click a slide to enlarge.</span>'}<button type="button" class="sbtn ghost sm2" data-ca="d-pvclose">Hide preview</button></div>
    <div class="dgrid${pv.heightPt > pv.widthPt ? ' tall' : ''}">${pv.pages.map((pg, i) => `<button type="button" class="dthumb" data-ca="d-pvopen" data-i="${i}" aria-label="Slide ${i + 1}">${slideHTML(pv, pg)}<small>${i + 1}</small></button>`).join('')}</div></div>`;
}
function openSlide(want) {
  const pv = DK.pv; if (!pv || !pv.pages.length) return;
  // The index comes from the page (data-i); match it against our own slide
  // numbers so nothing read from the page goes into the HTML below.
  const n = Math.max(0, Math.min(pv.pages.length - 1, Math.trunc(Number(want)) || 0));
  let i = 0;
  for (let k = 0; k < pv.pages.length; k++) if (k === n) i = k;
  DK.pvOpen = i;
  $('#sform').innerHTML = `<h3>Slide ${i + 1} of ${pv.pages.length}</h3><div class="full">${slideHTML(pv, pv.pages[i], true)}</div><div class="row"><button type="button" class="sbtn ghost" data-ca="d-pvnav" data-d="-1"${i ? '' : ' disabled'}>← Previous</button><button type="button" class="sbtn ghost" data-ca="d-pvnav" data-d="1"${i < pv.pages.length - 1 ? '' : ' disabled'}>Next →</button><button type="button" class="sbtn" data-pa="mclose">Close</button></div>`;
  $('#smodal').hidden = false; const f = $('#sform'); if (f) f.classList.add('wide');
}
async function deckPreview() {
  if (DK.pvBusy) return; DK.pvBusy = true; render();
  try { DK.pv = await api('POST', '/api/decks/preview', deckBody()); DK.pvStale = false; DK.msg = ''; }
  catch (e) { DK.msg = e.message; }
  DK.pvBusy = false; render();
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
    DK.busy = ''; dmsg('Downloaded. It opens in PowerPoint, Keynote and Google Slides.');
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
  return `<div class="spanel"><h2>Claude</h2><p style="max-width:62ch">Use Studio from your own Claude app, on your Claude plan. Add Studio as a connector once, then ask Claude about leads, money and content, or have it update Studio for you.</p><button type="button" class="sbtn" data-pa="go" data-p="ai">Set up the Claude connector</button></div>`;
}

// ---------- events ----------
document.addEventListener('click', e => {
  const b = e.target.closest('[data-ca]'); if (!b || b.tagName === 'INPUT') return; const a = b.dataset.ca;
  if (a === 'cn-show') { CN.show = !CN.show; return render(); }
  if (a === 'cn-copy') return copy(b.dataset.v === 'token' ? 'Bearer ' + CN.info.token : CN.info.urlWithToken, b.dataset.v === 'token' ? 'Header value copied' : 'Connector URL copied');
  if (a === 'cn-prompt') return copy(b.dataset.v, 'Prompt copied. Paste it into Claude');
  if (a === 'skill-tag') { SKF.tag = SKF.tag === b.dataset.v && b.classList.contains('sktag') ? '' : b.dataset.v; document.querySelectorAll('.sktags [data-ca="skill-tag"]').forEach(x => x.setAttribute('aria-pressed', String(x.dataset.v === SKF.tag))); return filterSkills(); }
  if (a === 'skill-mean') {
    if (SKF.hits) { SKF.hits = null; SKF.msg = ''; return render(); }
    if (!SKF.q.trim()) { SKF.msg = 'Type what you need first, e.g. “something for reel scripts”.'; return render(); }
    SKF.busy = true; SKF.msg = ''; render();
    return api('POST', '/api/assist/search', { kind: 'skills', q: SKF.q }).then(r => { SKF.hits = (r.hits || []).map(h => h.id); SKF.msg = SKF.hits.length ? `Skills that match “${SKF.q}” by meaning (Gemini).` : 'No skill matches that closely.'; })
      .catch(e => { SKF.msg = e.message; }).finally(() => { SKF.busy = false; render(); });
  }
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
    DK.sections = o.sections; DK.paste = false; DK.edited = true; DK.tpl = ''; DK.msg = `${o.sections.length} slides ready. Check them, then build.`; DK.links = []; return render();
  }
  if (DK.pv && ['o-add', 'o-rm', 'o-up', 'o-dn', 'd-clear', 'd-tpl', 'd-paste'].includes(a)) DK.pvStale = true;
  if (a === 'o-add') { DK.edited = true; DK.sections.push({ title: '', points: [] }); return render(); }
  if (a === 'o-rm') { DK.sections.splice(+b.dataset.i, 1); return render(); }
  if (a === 'o-up' || a === 'o-dn') { const i = +b.dataset.i, j = a === 'o-up' ? i - 1 : i + 1, s = DK.sections; if (j < 0 || j >= s.length) return; [s[i], s[j]] = [s[j], s[i]]; return render(); }
  if (a === 'd-clear') { DK.sections = []; DK.title = ''; DK.msg = ''; DK.links = []; DK.blank = true; DK.tpl = ''; return render(); }
  if (a === 'd-tpl') { if (DK.edited && DK.sections.length && !confirm('Replace your slides with the template?')) return; DK.blank = false; loadTemplate(true); DK.msg = ''; return render(); }
  if (a === 'd-preview') return deckPreview();
  if (a === 'd-pvclose') { DK.pv = null; return render(); }
  if (a === 'd-pvopen') return openSlide(+b.dataset.i);
  if (a === 'd-pvnav') return openSlide(DK.pvOpen + +b.dataset.d);
  if (a === 'd-pptx') return deckPPTX();
  if (a === 'd-drive') return deckDrive();
});
document.addEventListener('change', e => {
  const t = e.target, a = t.dataset && t.dataset.ca;
  if (a === 'skill-import') { const fl = [...t.files]; t.value = ''; return importSkills(fl); }
  if (t.dataset && t.dataset.dk) { DK[t.dataset.dk] = t.value; if (DK.pv) DK.pvStale = true; if ((t.dataset.dk === 'type' || t.dataset.dk === 'client') && DK.tpl && !DK.edited) loadTemplate(true); if (t.dataset.dk === 'type' || t.dataset.dk === 'client') render(); }
});
document.addEventListener('input', e => {
  const t = e.target; if (!t.dataset) return;
  if (t.dataset.ca === 'skill-q') { SKF.q = t.value; if (SKF.hits) { SKF.hits = null; SKF.msg = ''; } return filterSkills(); }
  if (t.dataset.dk) { DK[t.dataset.dk] = t.value; if (t.dataset.dk === 'title') DK.edited = true; if (DK.pv) DK.pvStale = true; return; }
  if (t.dataset.oi !== undefined) { DK.edited = true; if (DK.pv) DK.pvStale = true; const s = DK.sections[+t.dataset.oi]; if (s) s[t.dataset.of] = t.dataset.of === 'points' ? t.value.split('\n') : t.value; }
});

window.AMC = { pages: { ai: pClaude, skills: pSkills, decks: pDecks }, connCards, parseOutline };
}
