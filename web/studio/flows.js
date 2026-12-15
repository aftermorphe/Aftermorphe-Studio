/* Studio: Workflows. Drag blocks onto a canvas, connect them, and Studio runs
   them by hand, on a schedule or when a lead arrives. Blocks and limits come
   from the server (/api/flows/blocks); workflows are saved in the "flows"
   collection and each run is logged. Loaded after ads.js. */
(() => {
const P = window.AMP;
const { esc, hd, api, toast, pill } = P;
// Re-rendering replaces the canvas: keep its scroll position.
const render = () => {
  const c = document.getElementById('flcanvas'), at = c ? [c.scrollLeft, c.scrollTop] : null;
  P.render();
  const n = at && document.getElementById('flcanvas'); if (n) { n.scrollLeft = at[0]; n.scrollTop = at[1]; }
};
const NW = 232, PORT_Y = 30; // node width, port height from the node's top
const FL = { zoom: 1, list: null, blocks: null, info: {}, view: 'list', rec: null, g: null, sel: '', selEdge: -1, dirty: false, saving: false, running: false, runs: null, showRuns: false, lastRun: null, del: '', check: '', tpl: false, focusKey: '' };
const STATUS = { Done: 'sage', Failed: 'pink', 'Nothing to do': 'bg' };
const ICON = {
  hand: '<path d="M8 13V5.5a1.5 1.5 0 0 1 3 0V11"/><path d="M11 10.5V4.5a1.5 1.5 0 0 1 3 0V11"/><path d="M14 10.5V6a1.5 1.5 0 0 1 3 0v7a6 6 0 0 1-6 6h-.5a6 6 0 0 1-5-2.7L3 13.5a1.5 1.5 0 0 1 2.4-1.8L8 14"/>',
  clock: '<circle cx="12" cy="12" r="8"/><path d="M12 8v4l3 2"/>',
  funnel: '<path d="M4 5h16l-6 7v6l-4 2v-8z"/>',
  pin: '<path d="M12 21s-6-5.5-6-11a6 6 0 0 1 12 0c0 5.5-6 11-6 11z"/><circle cx="12" cy="10" r="2.2"/>',
  filter: '<path d="M4 6h16M7 12h10M10 18h4"/>',
  copy: '<rect x="8" y="8" width="11" height="11" rx="2"/><path d="M5 15V6a1 1 0 0 1 1-1h9"/>',
  list: '<path d="M9 6h11M9 12h11M9 18h11"/><circle cx="4.5" cy="6" r="1"/><circle cx="4.5" cy="12" r="1"/><circle cx="4.5" cy="18" r="1"/>',
  sparkle: '<path d="M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8z"/><path d="M19 15l.7 2 2 .7-2 .7-.7 2-.7-2-2-.7 2-.7z"/>',
  plus: '<circle cx="12" cy="12" r="8"/><path d="M12 8v8M8 12h8"/>',
  check: '<rect x="4" y="4" width="16" height="16" rx="3"/><path d="M8 12l3 3 5-6"/>',
  chart: '<path d="M4 20V4M4 20h16"/><path d="M8 16v-4M12 16V8M16 16v-6"/>',
  mail: '<rect x="3" y="6" width="18" height="12" rx="2"/><path d="M3 7l9 6 9-6"/>',
};
const ic = n => `<svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">${ICON[n] || ''}</svg>`;
const blk = t => (FL.blocks || []).find(b => b.type === t) || { name: t, fields: [], color: 'bg', icon: '' };
const uid = () => 'n' + Math.random().toString(36).slice(2, 8);
const cfgv = (n, k) => { const v = (n.cfg || {})[k]; if (v !== undefined && v !== '' && v !== null) return v; const f = blk(n.type).fields.find(x => x.key === k); return f ? f.default : undefined; };

// ---------------- templates ----------------
const TPL = [
  { name: 'Find local businesses', blurb: 'Every weekday at 8: search Google Maps for businesses without a website, skip ones already in Leads, write an outreach message for each, add them to Leads and email you the list.', icon: 'pin', color: 'sage',
    g: { nodes: [
      { id: 'a', type: 'trigger.schedule', x: 40, y: 40, cfg: { days: ['Mon', 'Tue', 'Wed', 'Thu', 'Fri'], time: '08:00' } },
      { id: 'b', type: 'maps.search', x: 310, y: 40, cfg: { query: 'gyms in Ahmedabad', max: 20, noWebsite: true, minRating: 4 } },
      { id: 'c', type: 'dedupe', x: 580, y: 40, cfg: {} },
      { id: 'd', type: 'ai.write', x: 40, y: 250, cfg: {} },
      { id: 'e', type: 'lead.add', x: 310, y: 250, cfg: {} },
      { id: 'f', type: 'email.me', x: 580, y: 250, cfg: {} }],
      edges: [{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }, { from: 'c', to: 'd' }, { from: 'd', to: 'e' }, { from: 'e', to: 'f' }] } },
  { name: 'New lead follow-up', blurb: 'When a lead arrives: Gemini drafts a reply email, Studio adds a “Reply to …” task with the draft, and emails you the lead and the draft.', icon: 'funnel', color: 'sky',
    g: { nodes: [
      { id: 'a', type: 'trigger.lead', x: 40, y: 40, cfg: {} },
      { id: 'b', type: 'ai.write', x: 310, y: 40, cfg: { prompt: 'Write a warm, short reply email (under 120 words) to {{name}}, who contacted Aftermorphe, a growth agency, about {{service}}. Their message: {{notes}}. Thank them, show you understood what they need, and suggest a 15-minute call this week. Sign off as Sagnik, Aftermorphe.', field: 'draft' } },
      { id: 'c', type: 'task.add', x: 580, y: 40, cfg: { title: 'Reply to {{name}}', due: 0, priority: 'High', notes: '{{email}} · {{phone}}\n\nDraft:\n{{draft}}' } },
      { id: 'd', type: 'email.me', x: 580, y: 250, cfg: { subject: 'New lead: {{name}}', intro: '', each: '{{name}} · {{company}}\n{{email}} · {{phone}}\nAsked about: {{service}}\n\nTheir message:\n{{notes}}\n\nDraft reply:\n{{draft}}' } }],
      edges: [{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }, { from: 'c', to: 'd' }] } },
  { name: 'Weekly report', blurb: 'Every Monday at 9: @aftermorphe’s Instagram numbers, ad spend and results, and new leads for the last 7 days, emailed to you.', icon: 'chart', color: 'peach',
    g: { nodes: [
      { id: 'a', type: 'trigger.schedule', x: 40, y: 40, cfg: { days: ['Mon'], time: '09:00' } },
      { id: 'b', type: 'report', x: 310, y: 40, cfg: { days: '7' } },
      { id: 'c', type: 'email.me', x: 580, y: 40, cfg: { subject: '{{subject}}', intro: '', each: '{{report}}' } }],
      edges: [{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }] } },
  { name: 'Blank', blurb: 'Start from an empty canvas.', icon: 'plus', color: 'bg', g: { nodes: [{ id: 'a', type: 'trigger.manual', x: 40, y: 50, cfg: {} }], edges: [] } },
];

// ---------------- data ----------------
async function loadAll() {
  try {
    const [b, l] = await Promise.all([api('GET', '/api/flows/blocks'), api('GET', '/api/c/flows')]);
    FL.blocks = b.blocks; FL.info = b; FL.list = l;
  } catch (e) { FL.list = []; FL.blocks = FL.blocks || []; toast(e.message); }
  if (P.page() === 'flows') render();
}
function summary(rec) {
  let g; try { g = JSON.parse(rec.graph || '{}'); } catch (_) { g = {}; }
  const t = (g.nodes || []).find(n => blk(n.type).trigger);
  if (!t) return 'No start block';
  if (t.type === 'trigger.lead') return 'When a new lead arrives';
  if (t.type === 'trigger.schedule') {
    const d = cfgv(t, 'days') || [], tm = cfgv(t, 'time') || '';
    const days = d.length === 7 ? 'Every day' : d.join() === 'Mon,Tue,Wed,Thu,Fri' ? 'Weekdays' : d.join(', ');
    return `${days} at ${tm}`;
  }
  return 'By hand';
}
// fit zooms so every block shows in the canvas.
function fit() {
  const c = document.getElementById('flcanvas'); if (!c || !FL.g.nodes.length) return;
  const maxX = Math.max(...FL.g.nodes.map(n => n.x + NW)) + 40, maxY = Math.max(...FL.g.nodes.map(n => n.y + 130)) + 40;
  FL.zoom = Math.max(0.6, Math.min(1, Math.floor(Math.min(c.clientWidth / maxX, c.clientHeight / maxY) * 20) / 20));
  render(); const n = document.getElementById('flcanvas'); if (n) { n.scrollLeft = 0; n.scrollTop = 0; }
}
function openFlow(rec) {
  let g; try { g = JSON.parse(rec.graph || '{}'); } catch (_) { g = {}; }
  FL.rec = Object.assign({}, rec); FL.g = { nodes: g.nodes || [], edges: g.edges || [] };
  FL.view = 'edit'; FL.sel = ''; FL.selEdge = -1; FL.dirty = false; FL.runs = null; FL.lastRun = null; FL.showRuns = false; FL.check = '';
  FL.zoom = 1; render(); fit(); checkGraph(); loadRuns();
}
function newFromTpl(t) {
  const g = JSON.parse(JSON.stringify(t.g));
  FL.rec = { name: t.name === 'Blank' ? 'New workflow' : t.name, on: false };
  FL.g = g; FL.view = 'edit'; FL.sel = ''; FL.dirty = true; FL.runs = []; FL.lastRun = null; FL.tpl = false; FL.showRuns = false;
  FL.zoom = 1; render(); fit(); checkGraph();
}
async function checkGraph() {
  try { const r = await api('POST', '/api/flows/check', FL.g); FL.check = r.ok ? '' : r.error; }
  catch (e) { FL.check = e.message; }
  const el = document.getElementById('flcheck'); if (el) el.innerHTML = checkHTML();
}
const checkHTML = () => FL.check ? `<span class="flwarn">⚠ ${esc(FL.check)}</span>` : '<span class="flok">✓ Ready to run</span>';
async function save(quiet) {
  if (!FL.rec) return;
  FL.saving = true; render();
  const t = FL.g.nodes.find(n => blk(n.type).trigger);
  await checkGraph();
  const body = Object.assign({}, FL.rec, { graph: JSON.stringify(FL.g), trigger: t ? t.type : '' });
  if (FL.check && body.on) { body.on = false; toast('Saved but turned off: ' + FL.check); }
  try {
    const rec = FL.rec._id ? await api('PUT', '/api/c/flows/' + FL.rec._id, body) : await api('POST', '/api/c/flows', body);
    FL.rec = rec; FL.dirty = false;
    FL.list = [rec].concat((FL.list || []).filter(x => x._id !== rec._id));
    if (!quiet) toast('Workflow saved.');
  } catch (e) { toast(e.message); }
  FL.saving = false; render();
}
async function loadRuns() {
  if (!FL.rec || !FL.rec._id) { FL.runs = []; return; }
  try { FL.runs = (await api('GET', `/api/flows/${FL.rec._id}/runs`)).runs || []; } catch (_) { FL.runs = []; }
  if (FL.view === 'edit') render();
}
async function runNow(rec) {
  if (FL.view === 'edit' && (FL.dirty || !FL.rec._id)) await save(true);
  const id = (rec || FL.rec)._id; if (!id) return;
  FL.running = id; render();
  try {
    const r = await api('POST', `/api/flows/${id}/run`);
    FL.lastRun = r; toast(r.status === 'Failed' ? 'Run failed: ' + (r.error || '') : r.status === 'Done' ? `Done · ${r.items} item${r.items === 1 ? '' : 's'}` : 'Nothing to do this time.');
    FL.showRuns = FL.view === 'edit';
    const l = await api('GET', '/api/c/flows'); FL.list = l;
    if (FL.view === 'edit') { const me = l.find(x => x._id === id); if (me) FL.rec = Object.assign({}, FL.rec, { lastRun: me.lastRun, lastStatus: me.lastStatus }); loadRuns(); }
  } catch (e) { toast(e.message); }
  FL.running = ''; render();
}

// ---------------- list ----------------
function listView() {
  const L = FL.list || [];
  const tpls = `<div class="fltpls">${TPL.map((t, i) => `<button type="button" class="fltpl" data-fl="tpl" data-i="${i}" style="--c:var(--${t.color})"><span class="flic">${ic(t.icon)}</span><b>${esc(t.name)}</b><small>${esc(t.blurb)}</small></button>`).join('')}</div>`;
  let h = hd('Workflows', L.length ? String(L.length) : 'automations', 'Drag blocks, connect them, and Studio runs them by hand, on a schedule or when a lead arrives.', `<button type="button" class="sbtn" data-fl="new">+ New workflow</button>`);
  if (!L.length || FL.tpl) h += `<div class="spanel"><h2>${L.length ? 'Start from a template' : 'Start with a template'}</h2>${tpls}</div>`;
  if (!L.length) return h;
  h += `<div class="fllist">${L.map(r => {
    const st = String(r.lastStatus || '').split(':')[0];
    return `<div class="flrow"><button type="button" class="flrowmain" data-fl="open" data-id="${esc(r._id)}"><b>${esc(r.name || 'Untitled')}</b><small>${esc(summary(r))}${r.lastRun ? ' · last run ' + esc(r.lastRun.slice(0, 16)) : ''}</small>${r.lastStatus ? `<small class="flrowst">${pill(st, STATUS[st])} ${esc(String(r.lastStatus).slice(st.length + 1, 140))}</small>` : ''}</button>
      <label class="flsw" title="${r.on ? 'On: runs by itself' : 'Off: only runs when you press Run now'}"><input type="checkbox" data-fl-on="${esc(r._id)}"${r.on ? ' checked' : ''}><span></span>${r.on ? 'On' : 'Off'}</label>
      <button type="button" class="sbtn ghost sm2" data-fl="run" data-id="${esc(r._id)}"${FL.running ? ' disabled' : ''}>${FL.running === r._id ? 'Running…' : 'Run now'}</button>
      <button type="button" class="sbtn sm2 ${FL.del === r._id ? 'warn' : 'ghost igdel'}" data-fl="del" data-id="${esc(r._id)}">${FL.del === r._id ? 'Confirm delete' : 'Delete'}</button></div>`;
  }).join('')}</div>`;
  return h;
}

// ---------------- editor ----------------
function nodeSummary(n) {
  const c = k => cfgv(n, k);
  switch (n.type) {
    case 'trigger.schedule': { const d = c('days') || []; return `${d.length === 7 ? 'Every day' : d.join() === 'Mon,Tue,Wed,Thu,Fri' ? 'Weekdays' : d.join(', ') || 'No days'} · ${c('time')}`; }
    case 'trigger.lead': return 'Website, Studio or Claude';
    case 'trigger.manual': return 'When you press Run now';
    case 'maps.search': return `“${c('query')}” · up to ${c('max')}${c('noWebsite') ? ' · no website' : ''}`;
    case 'filter': return `${c('field')} ${c('op')} ${['is empty', 'is not empty'].includes(c('op')) ? '' : c('value')}`;
    case 'limit': return `First ${c('n')}`;
    case 'dedupe': return 'Same phone, email or name';
    case 'ai.write': return `→ {{${c('field')}}} · ${String(c('prompt') || '').slice(0, 60)}…`;
    case 'lead.add': return `Service: ${c('service') || '—'} · ${c('temp')}`;
    case 'task.add': return `“${c('title')}”`;
    case 'report': return `Last ${c('days')} days`;
    case 'email.me': return `To ${FL.info.admin || 'you'} · “${String(c('subject') || '').slice(0, 40)}”`;
  }
  return '';
}
function runBadge(n) {
  const r = FL.lastRun; if (!r) return '';
  const s = (r.steps || []).find(x => x.node === n.id); if (!s) return blk(n.type).trigger ? '<span class="flbadge ok">started</span>' : '';
  if (s.err) return `<span class="flbadge bad" title="${esc(s.err)}">error</span>`;
  return `<span class="flbadge${s.out ? ' ok' : ''}" title="${esc(s.note || '')}">${s.in} → ${s.out}</span>`;
}
function nodeHTML(n) {
  const b = blk(n.type), sel = FL.sel === n.id;
  return `<div class="flnode${sel ? ' sel' : ''}${b.trigger ? ' trig' : ''}" data-node="${esc(n.id)}" style="left:${n.x}px;top:${n.y}px;--c:var(--${b.color || 'bg'})" tabindex="0" role="button" aria-label="${esc(b.name)} block">
    ${b.trigger ? '' : '<span class="flport in" data-port="in" title="Input"></span>'}
    <div class="flnh"><span class="flic">${ic(b.icon)}</span><b>${esc(b.name)}</b>${runBadge(n)}</div>
    <div class="flnb">${esc(nodeSummary(n))}</div>
    <span class="flport out" data-port="out" title="Drag to connect"></span></div>`;
}
const portXY = (n, side) => side === 'out' ? [n.x + NW, n.y + PORT_Y] : [n.x, n.y + PORT_Y];
function edgePath(a, b) {
  const [x1, y1] = a, [x2, y2] = b;
  if (x2 < x1 + 30 && Math.abs(y2 - y1) > 60) { // going back to the left: route through the gap between rows
    const my = y1 + (y2 - y1) * 0.55, r = 34;
    return `M${x1},${y1} C${x1 + r},${y1} ${x1 + r},${my} ${x1},${my} L${x2},${my} C${x2 - r},${my} ${x2 - r},${y2} ${x2},${y2}`;
  }
  const dx = Math.max(40, Math.abs(x2 - x1) / 2);
  return `M${x1},${y1} C${x1 + dx},${y1} ${x2 - dx},${y2} ${x2},${y2}`;
}
function edgesSVG() {
  const byId = Object.fromEntries(FL.g.nodes.map(n => [n.id, n]));
  return FL.g.edges.map((e, i) => {
    const a = byId[e.from], b = byId[e.to]; if (!a || !b) return '';
    const d = edgePath(portXY(a, 'out'), portXY(b, 'in'));
    return `<g class="fledge${FL.selEdge === i ? ' sel' : ''}"><path d="${d}" class="flhit" data-edge="${i}"/><path d="${d}" class="flline"/></g>`;
  }).join('') + (FL.link ? `<path d="${edgePath(FL.link.a, FL.link.b)}" class="flline temp"/>` : '');
}
function drawEdges() { const s = document.getElementById('fledges'); if (s) s.innerHTML = edgesSVG(); }
function stageSize() {
  const xs = FL.g.nodes.map(n => n.x + NW + 300), ys = FL.g.nodes.map(n => n.y + 400);
  return [Math.max(1400, ...xs), Math.max(800, ...ys)];
}
function upstreamFields(id) {
  const seen = new Set(), out = new Set(), q = [id];
  while (q.length) {
    const cur = q.shift();
    FL.g.edges.filter(e => e.to === cur).forEach(e => { if (!seen.has(e.from)) { seen.add(e.from); q.push(e.from); const n = FL.g.nodes.find(x => x.id === e.from); if (n) { (blk(n.type).gives || []).forEach(f => out.add(f)); if (n.type === 'ai.write') out.add(cfgv(n, 'field')); } } });
  }
  return [...out];
}
function fieldHTML(n, f) {
  const v = cfgv(n, f.key), id = `flf-${f.key}`, attrs = `id="${id}" data-flf="${esc(f.key)}"`;
  let input;
  switch (f.kind) {
    case 'textarea': input = `<textarea ${attrs} rows="${f.key === 'prompt' ? 7 : 4}">${esc(v == null ? '' : v)}</textarea>`; break;
    case 'number': input = `<input type="number" ${attrs} value="${esc(v == null ? '' : v)}">`; break;
    case 'select': input = `<select ${attrs}>${(f.options || []).map(o => `<option${String(v) === o ? ' selected' : ''}>${esc(o)}</option>`).join('')}</select>`; break;
    case 'bool': return `<label class="flcheck"><input type="checkbox" ${attrs}${v ? ' checked' : ''}> ${esc(f.label)}</label>`;
    case 'time': input = `<input type="time" ${attrs} value="${esc(v || '08:00')}">`; break;
    case 'days': { const d = v || []; return `<fieldset class="fldays"><legend>${esc(f.label)}</legend>${['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'].map(x => `<label><input type="checkbox" data-fl-day="${x}"${d.includes(x) ? ' checked' : ''}><span>${x}</span></label>`).join('')}</fieldset>`; }
    default: input = `<input type="text" ${attrs} value="${esc(v == null ? '' : v)}">`;
  }
  return `<label for="${id}">${esc(f.label)}${f.hint ? `<small>${esc(f.hint)}</small>` : ''}</label>${input}`;
}
function inspector() {
  if (FL.showRuns) return runsPanel();
  const n = FL.g.nodes.find(x => x.id === FL.sel);
  if (FL.selEdge >= 0) return `<div class="flinsp"><h3>Connection</h3><p class="note">Items flow from one block to the next along this line.</p><button type="button" class="sbtn ghost igdel" data-fl="del-edge">Remove connection</button></div>`;
  if (!n) return `<div class="flinsp"><h3>How it works</h3><ol class="flhow"><li>Drag a block from the left onto the canvas.</li><li>Drag from a block's right-hand dot to the next block to connect them.</li><li>Click a block to change its settings here.</li><li>Save, then Run now to try it. Turn it <b>On</b> to run by itself.</li></ol>${warnings()}</div>`;
  const b = blk(n.type), up = upstreamFields(n.id);
  return `<div class="flinsp"><div class="flinsph"><span class="flic" style="background:var(--${b.color})">${ic(b.icon)}</span><h3>${esc(b.name)}</h3></div><p class="note">${esc(b.blurb || '')}</p>
    ${b.cost ? `<p class="flcost">💳 ${esc(b.cost)}</p>` : ''}${need(n.type)}
    <div class="flfields">${(b.fields || []).map(f => fieldHTML(n, f)).join('')}</div>
    ${up.length && (b.fields || []).some(f => f.kind === 'text' || f.kind === 'textarea') ? `<div class="flvars"><small>Click to insert into the last box you typed in:</small>${up.map(f => `<button type="button" class="tag" data-fl="var" data-v="${esc(f)}">{{${esc(f)}}}</button>`).join('')}</div>` : ''}
    ${b.trigger ? '' : `<button type="button" class="sbtn ghost igdel" data-fl="del-node">Remove block</button>`}</div>`;
}
function need(type) {
  const i = FL.info;
  if (type === 'maps.search' && !i.maps) return '<p class="adminnote">Add a Google Maps key in Connections → API keys → Google Maps first.</p>';
  if (type === 'ai.write' && !i.gemini) return '<p class="adminnote">Add the Gemini API key in Connections → API keys → Google AI first.</p>';
  if (type === 'email.me' && !i.email) return '<p class="adminnote">Connect Gmail (Connections) or SMTP so Studio can email you.</p>';
  return '';
}
function warnings() {
  const types = new Set(FL.g.nodes.map(n => n.type));
  return [...types].map(need).join('');
}
function runsPanel() {
  const R = FL.runs;
  const one = r => `<details class="flrun"${r === FL.lastRun || (FL.lastRun && r.id === FL.lastRun.id) ? ' open' : ''}><summary>${pill(r.status, STATUS[r.status])}<span>${esc(r.started)}</span><small>${esc(r.why || '')} · ${r.secs}s · ${r.items} item${r.items === 1 ? '' : 's'}</small></summary>
    ${r.error ? `<p class="adminnote">${esc(r.error)}</p>` : ''}<ol class="flsteps">${(r.steps || []).map(s => `<li class="${s.err ? 'bad' : ''}"><b>${esc(s.name)}</b> <span>${s.in} in → ${s.out} out</span>${s.note ? `<small>${esc(s.note)}</small>` : ''}${s.err ? `<small class="bad">${esc(s.err)}</small>` : ''}${(s.sample || []).length ? `<div class="flsample">${s.sample.slice(0, 2).map(it => `<div>${Object.entries(it).filter(([k, v]) => v !== '' && v != null).slice(0, 8).map(([k, v]) => `<span><i>${esc(k)}</i> ${esc(String(v)).slice(0, 160)}</span>`).join('')}</div>`).join('')}</div>` : ''}</li>`).join('')}</ol></details>`;
  const list = (FL.lastRun && !(R || []).some(r => r.id === FL.lastRun.id) ? [FL.lastRun] : []).concat(R || []);
  return `<div class="flinsp"><div class="flinsph"><h3>Runs</h3><button type="button" class="linkbtn" data-fl="hide-runs">Back to settings</button></div>${R === null ? '<p class="sempty">Loading…</p>' : list.length ? list.map(one).join('') : '<p class="sempty">No runs yet. Press Run now to try it.</p>'}</div>`;
}
function editView() {
  const r = FL.rec, [W, H] = stageSize();
  const groups = [];
  (FL.blocks || []).forEach(b => { let g = groups.find(x => x[0] === b.group); if (!g) groups.push(g = [b.group, []]); g[1].push(b); });
  const pal = `<aside class="flpal" aria-label="Blocks">${groups.map(([g, bs]) => `<div class="flpalg"><small>${esc(g)}</small>${bs.map(b => `<div class="flchip" draggable="true" data-type="${esc(b.type)}" title="${esc(b.blurb)}" style="--c:var(--${b.color})" tabindex="0" role="button"><span class="flic">${ic(b.icon)}</span>${esc(b.name)}</div>`).join('')}</div>`).join('')}</aside>`;
  const top = `<div class="fltop"><button type="button" class="sbtn ghost" data-fl="back">← Workflows</button><input class="flname" type="text" value="${esc(r.name || '')}" data-fl-name aria-label="Workflow name" maxlength="160">
    <label class="flsw"><input type="checkbox" data-fl-on="${esc(r._id || '')}"${r.on ? ' checked' : ''}><span></span>${r.on ? 'On' : 'Off'}</label>
    <span id="flcheck" class="flcheckst">${checkHTML()}</span><span class="flsp"></span>
    <button type="button" class="sbtn ghost" data-fl="runs">${FL.showRuns ? 'Settings' : 'Runs'}</button>
    <button type="button" class="sbtn ghost" data-fl="save"${FL.saving ? ' disabled' : ''}>${FL.saving ? 'Saving…' : FL.dirty ? 'Save' : 'Saved ✓'}</button>
    <button type="button" class="sbtn" data-fl="run"${FL.running ? ' disabled' : ''}>${FL.running ? 'Running…' : '▶ Run now'}</button></div>`;
  return top + `<div class="flwrap">${pal}<div class="flcanvwrap"><div class="flzoom" role="group" aria-label="Zoom"><button type="button" data-fl="zoom" data-v="-0.1" aria-label="Zoom out">−</button><span>${Math.round(FL.zoom * 100)}%</span><button type="button" data-fl="zoom" data-v="0.1" aria-label="Zoom in">+</button><button type="button" data-fl="fit">Fit</button></div><div class="flcanvas" id="flcanvas" tabindex="0" aria-label="Workflow canvas"><div class="flsizer" style="width:${W * FL.zoom}px;height:${H * FL.zoom}px"><div class="flstage" id="flstage" style="width:${W}px;height:${H}px;transform:scale(${FL.zoom})"><svg class="fledges" id="fledges" width="${W}" height="${H}">${edgesSVG()}</svg>${FL.g.nodes.map(nodeHTML).join('')}</div></div></div></div>${inspector()}</div>
`;
}

function pFlows() {
  if (FL.list === null) { loadAll(); return hd('Workflows', 'automations', '', '') + '<p class="sempty">Loading…</p>'; }
  return FL.view === 'edit' && FL.rec ? editView() : listView();
}

// ---------------- interaction ----------------
function touch() { FL.dirty = true; const b = document.querySelector('[data-fl="save"]'); if (b) b.textContent = 'Save'; }
function addNode(type, x, y) {
  const b = blk(type);
  if (b.trigger && FL.g.nodes.some(n => blk(n.type).trigger)) {
    const t = FL.g.nodes.find(n => blk(n.type).trigger); t.type = type; t.cfg = {}; // swap the start block
    FL.sel = t.id; touch(); render(); checkGraph(); return;
  }
  const n = { id: uid(), type, x: Math.max(10, Math.round(x)), y: Math.max(10, Math.round(y)), cfg: {} };
  FL.g.nodes.push(n);
  // connect from the selected block (or the last one) so clicks build a chain
  const from = FL.g.nodes.find(m => m.id === FL.sel) || FL.g.nodes[FL.g.nodes.length - 2];
  if (from && from.id !== n.id && !FL.g.edges.some(e => e.from === from.id && e.to === n.id)) FL.g.edges.push({ from: from.id, to: n.id });
  FL.sel = n.id; FL.selEdge = -1; touch(); render(); checkGraph();
}
function nextSpot() {
  const last = FL.g.nodes[FL.g.nodes.length - 1];
  if (!last) return [40, 50];
  return last.x + NW + 38 > 900 ? [40, last.y + 210] : [last.x + NW + 38, last.y];
}
function stagePoint(ev) {
  const st = document.getElementById('flstage'); const r = st.getBoundingClientRect();
  return [(ev.clientX - r.left) / FL.zoom, (ev.clientY - r.top) / FL.zoom];
}

document.addEventListener('click', e => {
  if (P.page() !== 'flows') return;
  const b = e.target.closest('[data-fl]');
  if (b) {
    const a = b.dataset.fl, id = b.dataset.id;
    if (a === 'new') { FL.tpl = !FL.tpl; return render(); }
    if (a === 'tpl') return newFromTpl(TPL[+b.dataset.i]);
    if (a === 'open') { const r = (FL.list || []).find(x => x._id === id); if (r) openFlow(r); return; }
    if (a === 'back') { if (FL.dirty && !confirm('Leave without saving your changes?')) return; FL.view = 'list'; FL.rec = null; return render(); }
    if (a === 'save') return save();
    if (a === 'run') return runNow(id ? (FL.list || []).find(x => x._id === id) : null);
    if (a === 'runs') { FL.showRuns = !FL.showRuns; if (FL.showRuns && FL.runs === null) loadRuns(); return render(); }
    if (a === 'hide-runs') { FL.showRuns = false; return render(); }
    if (a === 'zoom') { FL.zoom = Math.min(1.3, Math.max(0.4, Math.round((FL.zoom + +b.dataset.v) * 10) / 10)); return render(); }
    if (a === 'fit') return fit();
    if (a === 'del') {
      if (FL.del !== id) { FL.del = id; render(); setTimeout(() => { if (FL.del === id) { FL.del = ''; render(); } }, 5000); return; }
      FL.del = ''; api('DELETE', '/api/c/flows/' + encodeURIComponent(id)).then(() => { FL.list = FL.list.filter(x => x._id !== id); toast('Workflow deleted.'); render(); }).catch(err => toast(err.message)); return;
    }
    if (a === 'del-node') { FL.g.edges = FL.g.edges.filter(x => x.from !== FL.sel && x.to !== FL.sel); FL.g.nodes = FL.g.nodes.filter(x => x.id !== FL.sel); FL.sel = ''; touch(); render(); return checkGraph(); }
    if (a === 'del-edge') { FL.g.edges.splice(FL.selEdge, 1); FL.selEdge = -1; touch(); render(); return checkGraph(); }
    if (a === 'var') {
      const el = FL.focusKey && document.querySelector(`[data-flf="${FL.focusKey}"]`); if (!el) return toast('Click into a text box first.');
      const t = `{{${b.dataset.v}}}`, s0 = el.selectionStart ?? el.value.length, s1 = el.selectionEnd ?? el.value.length;
      el.value = el.value.slice(0, s0) + t + el.value.slice(s1); el.focus(); el.setSelectionRange(s0 + t.length, s0 + t.length);
      el.dispatchEvent(new Event('input', { bubbles: true })); return;
    }
  }
  if (FL.view !== 'edit') return;
  const chip = e.target.closest('.flchip');
  if (chip) { const [x, y] = nextSpot(); return addNode(chip.dataset.type, x, y); }
  const hit = e.target.closest('[data-edge]');
  if (hit) { FL.selEdge = +hit.dataset.edge; FL.sel = ''; FL.showRuns = false; return render(); }
});

// dragging blocks from the palette
document.addEventListener('dragstart', e => { const c = e.target.closest && e.target.closest('.flchip'); if (c) { e.dataTransfer.setData('text/x-flblock', c.dataset.type); e.dataTransfer.effectAllowed = 'copy'; } });
document.addEventListener('dragover', e => { if (e.target.closest && e.target.closest('#flcanvas')) { e.preventDefault(); e.dataTransfer.dropEffect = 'copy'; } });
document.addEventListener('drop', e => {
  const cv = e.target.closest && e.target.closest('#flcanvas'); if (!cv) return;
  const t = e.dataTransfer.getData('text/x-flblock'); if (!t) return;
  e.preventDefault(); const [x, y] = stagePoint(e); addNode(t, x - NW / 2, y - 24);
});

// moving blocks and drawing connections
let drag = null;
document.addEventListener('pointerdown', e => {
  if (P.page() !== 'flows' || FL.view !== 'edit' || e.button !== 0) return;
  const port = e.target.closest('[data-port="out"]'), node = e.target.closest('.flnode');
  if (port && node) {
    const n = FL.g.nodes.find(x => x.id === node.dataset.node); if (!n) return;
    e.preventDefault(); drag = { kind: 'link', from: n.id }; FL.link = { a: portXY(n, 'out'), b: portXY(n, 'out') };
    document.getElementById('flcanvas').setPointerCapture?.(e.pointerId); return;
  }
  if (node) {
    const n = FL.g.nodes.find(x => x.id === node.dataset.node); if (!n) return;
    const [px, py] = stagePoint(e);
    drag = { kind: 'move', id: n.id, dx: px - n.x, dy: py - n.y, moved: false, el: node };
    if (FL.sel !== n.id || FL.selEdge >= 0 || FL.showRuns) { FL.sel = n.id; FL.selEdge = -1; FL.showRuns = false; render(); drag.el = document.querySelector(`.flnode[data-node="${n.id}"]`); }
    return;
  }
  if (e.target.closest('#flstage') && !e.target.closest('[data-edge]')) { if (FL.sel || FL.selEdge >= 0) { FL.sel = ''; FL.selEdge = -1; render(); } }
});
document.addEventListener('pointermove', e => {
  if (!drag) return;
  const [px, py] = stagePoint(e);
  if (drag.kind === 'move') {
    const n = FL.g.nodes.find(x => x.id === drag.id); if (!n) return;
    n.x = Math.max(0, Math.round(px - drag.dx)); n.y = Math.max(0, Math.round(py - drag.dy)); drag.moved = true;
    if (drag.el) { drag.el.style.left = n.x + 'px'; drag.el.style.top = n.y + 'px'; }
    drawEdges();
  } else if (drag.kind === 'link') { FL.link.b = [px, py]; drawEdges(); }
});
document.addEventListener('pointerup', e => {
  if (!drag) return;
  const d = drag; drag = null;
  if (d.kind === 'move') { if (d.moved) { touch(); render(); } return; }
  FL.link = null;
  const tgt = document.elementFromPoint(e.clientX, e.clientY), node = tgt && tgt.closest('.flnode');
  if (node && node.dataset.node !== d.from) {
    const to = FL.g.nodes.find(x => x.id === node.dataset.node);
    if (to && !blk(to.type).trigger && !FL.g.edges.some(x => x.from === d.from && x.to === to.id)) { FL.g.edges.push({ from: d.from, to: to.id }); touch(); render(); return checkGraph(); }
  }
  drawEdges();
});
document.addEventListener('keydown', e => {
  if (P.page() !== 'flows' || FL.view !== 'edit') return;
  if (e.target.closest('input,textarea,select')) return;
  if ((e.key === 'Delete' || e.key === 'Backspace') && (FL.sel || FL.selEdge >= 0)) {
    e.preventDefault();
    if (FL.selEdge >= 0) { FL.g.edges.splice(FL.selEdge, 1); FL.selEdge = -1; }
    else { const n = FL.g.nodes.find(x => x.id === FL.sel); if (n && !blk(n.type).trigger) { FL.g.edges = FL.g.edges.filter(x => x.from !== n.id && x.to !== n.id); FL.g.nodes = FL.g.nodes.filter(x => x.id !== n.id); FL.sel = ''; } }
    touch(); render(); checkGraph();
  }
  if ((e.key === 'Enter' || e.key === ' ') && e.target.closest('.flchip')) { e.preventDefault(); const [x, y] = nextSpot(); addNode(e.target.closest('.flchip').dataset.type, x, y); }
  if ((e.metaKey || e.ctrlKey) && e.key === 's') { e.preventDefault(); save(); }
});

// settings
document.addEventListener('focusin', e => { const t = e.target; if (t.dataset && t.dataset.flf && (t.tagName === 'TEXTAREA' || t.type === 'text')) FL.focusKey = t.dataset.flf; });
function setCfg(k, v) {
  const n = FL.g.nodes.find(x => x.id === FL.sel); if (!n) return;
  n.cfg = n.cfg || {}; n.cfg[k] = v; touch();
  const box = document.querySelector(`.flnode[data-node="${n.id}"] .flnb`); if (box) box.textContent = nodeSummary(n);
}
document.addEventListener('input', e => {
  const t = e.target; if (!t.dataset || P.page() !== 'flows') return;
  if (t.dataset.flf && t.type !== 'checkbox') setCfg(t.dataset.flf, t.type === 'number' ? (t.value === '' ? '' : +t.value) : t.value);
  if ('flName' in t.dataset && FL.rec) { FL.rec.name = t.value; touch(); }
});
document.addEventListener('change', async e => {
  const t = e.target; if (!t.dataset || P.page() !== 'flows') return;
  if (t.dataset.flf && t.type === 'checkbox') { setCfg(t.dataset.flf, t.checked); return checkGraph(); }
  if (t.dataset.flf) checkGraph();
  if (t.dataset.flDay) {
    const n = FL.g.nodes.find(x => x.id === FL.sel); if (!n) return;
    const cur = new Set(cfgv(n, 'days') || []); t.checked ? cur.add(t.dataset.flDay) : cur.delete(t.dataset.flDay);
    setCfg('days', ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'].filter(d => cur.has(d))); return checkGraph();
  }
  if ('flOn' in t.dataset) {
    const id = t.dataset.flOn;
    if (FL.view === 'edit' && FL.rec) {
      if (t.checked && FL.check) { t.checked = false; return toast('Fix this first: ' + FL.check); }
      FL.rec.on = t.checked; return save(true).then(() => toast(t.checked ? 'Workflow is on.' : 'Workflow is off.'));
    }
    const r = (FL.list || []).find(x => x._id === id); if (!r) return;
    try { const up = await api('PUT', '/api/c/flows/' + id, Object.assign({}, r, { on: t.checked })); FL.list = FL.list.map(x => x._id === id ? up : x); toast(t.checked ? 'Workflow is on.' : 'Workflow is off.'); }
    catch (err) { toast(err.message); t.checked = !t.checked; }
    render();
  }
});
window.addEventListener('beforeunload', e => { if (FL.view === 'edit' && FL.dirty) { e.preventDefault(); e.returnValue = ''; } });

window.AMC.pages.flows = pFlows;
})();
