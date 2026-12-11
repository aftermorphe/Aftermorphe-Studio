/* Studio: a catalogue list in the style of Claude's Plugins page, used by
   Connections and Integrations. Search, filter tabs, grouped rows with an
   icon, a name, a one-line status, and a side panel with the details. */
(() => {
const P = window.AMP;
const { esc } = P;
const CAT = { tab: {}, open: null, q: {} };

const TINTS = ['pink', 'lav', 'butter', 'sage', 'peach', 'sky'];
// A monogram tile: the first letters of the name on a tint.
function mono(name, i) {
  const t = String(name || '?').replace(/\(.*\)/, '').trim().split(/\s+/);
  const l = (t[0][0] + (t[1] ? t[1][0] : (t[0][1] || ''))).toUpperCase();
  return `<span class="ctile" style="background:var(--${TINTS[(i || 0) % TINTS.length]})" aria-hidden="true">${esc(l)}</span>`;
}
const glyph = (svg, tint) => `<span class="ctile" style="background:var(--${tint})" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">${svg}</svg></span>`;

// page(o): o = { key, kicker, title, sub, actions, tabs: [[id,label,fn]], groups: [[label, test]], items, note }
// item = { id, name, icon, sub, meta, pill:[label,tint], q, detail: () => html }
function page(o) {
  const tab = CAT.tab[o.key] || o.tabs[0][0];
  const tf = (o.tabs.find(t => t[0] === tab) || o.tabs[0])[2] || (() => true);
  const q = (CAT.q[o.key] || '').trim().toLowerCase();
  const shown = o.items.filter(tf);
  const row = it => `<button type="button" class="crow" ${it.attrs || `data-cat="open" data-k="${esc(o.key)}" data-id="${esc(it.id)}"`} data-q="${esc((it.name + ' ' + (it.q || '') + ' ' + (it.sub || '')).toLowerCase())}"${q && !(it.name + ' ' + (it.q || '') + ' ' + (it.sub || '')).toLowerCase().includes(q) ? ' hidden' : ''}>
      ${it.icon}<span class="cmain"><b>${esc(it.name)}</b><span class="csub">${it.sub || ''}</span>${it.meta ? `<span class="cmeta">${it.meta}</span>` : ''}</span>
      ${it.pill ? `<span class="cpill ${it.pill[1] ? 'on' : ''}"${it.pill[1] ? ` style="--pc:var(--${it.pill[1]})"` : ''}>${esc(it.pill[0])}</span>` : ''}<span class="cmore" aria-hidden="true">···</span></button>`;
  const groups = (o.groups || [[null, () => true]]).map(([label, test]) => {
    const list = shown.filter(test);
    return list.length ? `<section class="cgroup">${label ? `<h2 class="ch">${esc(label)} <small>${list.length}</small></h2>` : ''}<div class="clist">${list.map(row).join('')}</div></section>` : '';
  }).join('');
  const open = CAT.open && CAT.open.k === o.key && o.items.find(i => i.id === CAT.open.id);
  return P.hd(o.kicker, o.title, o.sub, o.actions || '') + (o.top || '') +
    `<div class="cbar"><label class="csearch"><svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="11" cy="11" r="6.5"/><path d="M16 16l4 4"/></svg><input type="search" data-cat-q="${esc(o.key)}" placeholder="Search" value="${esc(CAT.q[o.key] || '')}" aria-label="Search ${esc(o.title)}"></label>
      <div class="sseg" role="group" aria-label="Show">${o.tabs.map(([id, l, f]) => `<button type="button" data-cat="tab" data-k="${esc(o.key)}" data-v="${esc(id)}" aria-pressed="${tab === id}">${esc(l)} <small>${o.items.filter(f || (() => true)).length}</small></button>`).join('')}</div></div>` +
    (groups || '<p class="sempty">Nothing here.</p>') + `<p class="sempty cnone" hidden>Nothing matches your search.</p>` + (o.note ? `<p class="note">${o.note}</p>` : '') + (o.after || '') +
    (open ? `<div class="cscrim" data-cat="close"></div><aside class="cpanel" role="dialog" aria-modal="true" aria-label="${esc(open.name)}">
      <div class="cph">${open.icon}<div><h2>${esc(open.name)}</h2><p>${open.sub || ''}</p></div><button type="button" class="ivx" data-cat="close" aria-label="Close">×</button></div>
      <div class="cpb">${open.detail()}</div></aside>` : '');
}

function openItem(k, id) { CAT.open = { k, id }; P.render(); setTimeout(() => { const f = document.querySelector('.cpanel input, .cpanel button:not([data-cat="close"])'); if (f) f.focus(); }, 30); }
function close() { if (!CAT.open) return false; CAT.open = null; P.render(); return true; }

document.addEventListener('click', e => {
  const g = e.target.closest('[data-cat-go]'); if (g) { const [pg, id] = g.dataset.catGo.split(':'); return goOpen('conn', 'conn', pg === 'keys' ? 'key:' + id : id); }
  const b = e.target.closest('[data-cat]'); if (!b) return;
  const a = b.dataset.cat;
  if (a === 'open') return openItem(b.dataset.k, b.dataset.id);
  if (a === 'close') return close();
  if (a === 'tab') { CAT.tab[b.dataset.k] = b.dataset.v; return P.render(); }
});
document.addEventListener('input', e => {
  const t = e.target; if (!t.dataset || t.dataset.catQ === undefined) return;
  CAT.q[t.dataset.catQ] = t.value;
  const q = t.value.trim().toLowerCase(); let any = false;
  document.querySelectorAll('.crow').forEach(r => { const hit = !q || r.dataset.q.includes(q); r.hidden = !hit; any = any || hit; });
  document.querySelectorAll('.cgroup').forEach(g => { g.hidden = ![...g.querySelectorAll('.crow')].some(r => !r.hidden); });
  const n = document.querySelector('.cnone'); if (n) n.hidden = any;
});
document.addEventListener('keydown', e => { if (e.key === 'Escape' && CAT.open) { e.stopPropagation(); close(); } }, true);
// Leaving the page closes the panel; goOpen opens one on another catalogue page.
document.addEventListener('click', e => { if (e.target.closest('[data-pa="go"]')) CAT.open = null; }, true);
window.addEventListener('hashchange', () => { CAT.open = null; });
function goOpen(page, k, id) { CAT.open = null; CAT.tab[k] = 'all'; P.go(page); CAT.open = { k, id }; P.render(); }
window.AMCat = { page, mono, glyph, openItem, close, goOpen, state: CAT };
})();
