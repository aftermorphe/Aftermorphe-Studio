/* Studio → Calendar: one place for the week. Client calls come from the
   agency's Google Calendar (the source of truth, so a slot can only be booked
   once); tasks, planned posts, invoice due dates and lead follow-ups come from
   Studio. Booking shows free slots and a preview of the designed invitation
   the client gets; calls can be moved or cancelled with an email to the guest. */
(() => {
const P = window.AMP;
const { esc, hd, api, toast, pill } = P;
const D = () => P.D();
const render = () => P.render();
const TZ = 'Asia/Kolkata';
const HOUR_H = 52, H0 = 8, H1 = 21; // grid from 8 am to 9 pm
const LENS = [15, 30, 45, 60, 90];
// Time zones and the country → zone lookup come from the server (internal/tz).
const Z = { zones: [{ id: 'Asia/Kolkata', label: 'India', city: 'India' }, { id: 'Europe/London', label: 'United Kingdom', city: 'London' }, { id: 'America/New_York', label: 'US Eastern', city: 'New York' }, { id: 'Asia/Dubai', label: 'UAE', city: 'Dubai' }], countries: {}, loaded: false };
async function loadZones() { if (Z.loaded) return; try { const r = await api('GET', '/api/calendar/zones'); Z.zones = r.zones || Z.zones; Z.countries = r.countries || {}; Z.loaded = true; } catch (_) { } }
const zoneFor = (zone, country) => (zone && Z.zones.some(z => z.id === zone)) ? zone : (Z.countries[String(country || '').trim().replace(/\.$/, '').toLowerCase()] || '');
const zoneOf = id => Z.zones.find(z => z.id === id) || { id, label: id, city: id };
function inZone(iso, zone) { const f = new Intl.DateTimeFormat('en-GB', { timeZone: zone, weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit', hourCycle: 'h23' }); const o = {}; f.formatToParts(new Date(iso)).forEach(p => o[p.type] = p.value); return { h: +o.hour, m: +o.minute, day: `${o.weekday} ${o.day} ${o.month}` }; }
// the guest's local time for a slot on a date (India time HH:MM)
function guestTime(date, time, zone) { const p = inZone(`${date}T${time}:00+05:30`, zone); return { text: clock(p.h, p.m), day: p.day, odd: p.h < 8 || p.h >= 21 }; }
const KINDS = { call: ['Calls', 'sky'], task: ['Tasks', 'sage'], post: ['Posts', 'peach'], inv: ['Invoices due', 'butter'], fu: ['Follow-ups', 'lav'] };

// ---- dates in India time ----
const fmtParts = new Intl.DateTimeFormat('en-GB', { timeZone: TZ, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
function ist(d) { const o = {}; fmtParts.formatToParts(d).forEach(p => o[p.type] = p.value); return { ymd: `${o.year}-${o.month}-${o.day}`, h: +o.hour, m: +o.minute }; }
const todayIST = () => ist(new Date()).ymd;
const dOf = s => new Date(s + 'T12:00:00Z'); // a calendar date, safe from DST
const ymdOf = d => d.toISOString().slice(0, 10);
const addDays = (s, n) => { const d = dOf(s); d.setUTCDate(d.getUTCDate() + n); return ymdOf(d); };
const monday = s => { const d = dOf(s); const w = (d.getUTCDay() + 6) % 7; return addDays(s, -w); };
const dayName = (s, o) => dOf(s).toLocaleDateString('en-IN', Object.assign({ timeZone: 'UTC' }, o));
const clock = (h, m) => { const ap = h >= 12 ? 'pm' : 'am'; const hh = h % 12 || 12; return m ? `${hh}:${String(m).padStart(2, '0')} ${ap}` : `${hh} ${ap}`; };
const hm = s => { const [h, m] = s.split(':').map(Number); return clock(h, m); };
const timeOf = iso => { const p = ist(new Date(iso)); return clock(p.h, p.m); };
const minsBetween = (a, b) => Math.round((new Date(b) - new Date(a)) / 60000);

// ---- state ----
const S = { week: '', view: 'week', show: { call: true, task: true, post: true, inv: true, fu: true }, cache: {}, loading: '', err: '', sel: null, act: '', msg: '', slots: null, slotFor: '', mv: { date: '', time: '', minutes: 0 }, busy: false };
const B = { open: false, step: 'form', f: null, slots: null, slotKey: '', preview: null, pvTimer: 0, pvKey: '', err: '', busy: false, done: null };

function range() { const from = S.week, to = addDays(S.week, 7); return { from, to, key: from + '_' + to }; }
async function loadWeek(force) {
  if (!P.google()) return;
  const r = range();
  if (!force && (S.cache[r.key] || S.loading === r.key)) return;
  S.loading = r.key; S.err = '';
  try { S.cache[r.key] = (await api('GET', `/api/calendar?from=${r.from}&to=${r.to}`)).events || []; }
  catch (e) { S.err = e.message; }
  S.loading = '';
  if (P.page() === 'cal') render();
}
function refresh() { S.cache = {}; loadWeek(true); if (P.loadGoogle) P.loadGoogle(); }

// ---- everything on the calendar, as one list ----
function items(from, to) {
  const out = [];
  const inR = s => s && s >= from && s < to;
  (S.cache[from + '_' + to] || []).forEach(ev => {
    if (ev.allDay) { for (let d = ev.start; d < ev.end && d < to; d = addDays(d, 1)) if (d >= from) out.push({ kind: 'call', allDay: true, date: d, title: ev.title || '(no title)', ev }); return; }
    const p = ist(new Date(ev.start));
    out.push({ kind: 'call', date: p.ymd, start: ev.start, end: ev.end, title: ev.title || '(no title)', ev });
  });
  const data = D();
  (data.tasks || []).forEach(t => { if (!t.done && inR(t.due)) out.push({ kind: 'task', allDay: true, date: t.due, title: t.title, sub: t.client, pa: `data-pa="edit" data-k="tasks" data-id="${esc(t._id)}"`, hi: t.priority === 'High' }); });
  (data.posts || []).forEach(x => { if (inR(x.date) && x.status !== 'Published') out.push({ kind: 'post', allDay: true, date: x.date, title: (x.time ? hm(x.time) + ' · ' : '') + (x.title || 'Post'), sub: [x.brand, x.platform, x.format].filter(Boolean).join(' · '), pa: `data-pa="edit" data-k="posts" data-id="${esc(x._id)}"` }); });
  (data.inv || []).forEach(x => { const st = x.status || 'Draft'; if ((x.kind || 'Invoice') === 'Invoice' && inR(x.due) && !['Paid', 'Cancelled', 'Draft'].includes(st)) out.push({ kind: 'inv', allDay: true, date: x.due, title: (x.number || 'Invoice') + ' due', sub: x.client, pa: `data-pa="go" data-p="inv-edit" data-arg="${esc(x._id)}"` }); });
  (window.AM ? window.AM.leads() : []).forEach(l => { if (inR(l.next) && !['Won', 'Lost'].includes(l.status)) out.push({ kind: 'fu', allDay: true, date: l.next, title: 'Follow up: ' + l.name, sub: l.company, pa: `data-pa="open-lead" data-id="${esc(l.id)}"` }); });
  return out.filter(x => S.show[x.kind]);
}

// side-by-side lanes for overlapping calls in one day
function lanes(list) {
  const sorted = list.slice().sort((a, b) => new Date(a.start) - new Date(b.start));
  let group = [], end = 0; const out = [];
  const flush = () => { const cols = []; group.forEach(it => { let c = cols.findIndex(e => e <= +new Date(it.start)); if (c < 0) { c = cols.length; cols.push(0); } cols[c] = +new Date(it.end); it.col = c; }); group.forEach(it => it.cols = cols.length); out.push(...group); group = []; };
  sorted.forEach(it => { if (group.length && +new Date(it.start) >= end) flush(); group.push(it); end = Math.max(end, +new Date(it.end)); });
  if (group.length) flush();
  return out;
}

const ICON = {
  chevL: '<path d="M14.5 6l-6 6 6 6"/>', chevR: '<path d="M9.5 6l6 6-6 6"/>', x: '<path d="M6 6l12 12M18 6L6 18"/>',
  video: '<rect x="3.5" y="6.5" width="12" height="11" rx="2.5"/><path d="M15.5 10.5l5-3v9l-5-3"/>', clock: '<circle cx="12" cy="12" r="8"/><path d="M12 8v4l2.5 2"/>',
  user: '<circle cx="12" cy="8.5" r="3.5"/><path d="M5 20c.8-3.6 3.6-5.5 7-5.5s6.2 1.9 7 5.5"/>', ext: '<path d="M14 5h5v5"/><path d="M19 5l-8 8"/><path d="M17 14v5H5V7h5"/>', copy: '<rect x="8" y="8" width="11" height="11" rx="2"/><path d="M5 15V5h10"/>',
};
const ico = n => `<svg class="ico" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">${ICON[n]}</svg>`;

// ---- page ----
function pCal() {
  if (!Z.loaded) loadZones().then(() => { if (P.page() === 'cal') render(); });
  if (!S.week) S.week = monday(todayIST());
  if (!P.google()) return hd('Your', 'calendar', 'Client calls, tasks, posts and due dates in one week.') + `<div class="spanel"><p style="font-size:18px">The calendar uses your Google Calendar, so calls can’t be double-booked.</p><button type="button" class="sbtn" data-pa="g-connect">Connect Google</button></div>`;
  loadWeek();
  const r = range();
  const days = [...Array(7)].map((_, i) => addDays(S.week, i));
  const all = items(r.from, r.to);
  const t = todayIST();
  const label = `${dayName(days[0], { day: 'numeric', month: dayName(days[0], { month: 'short' }) === dayName(days[6], { month: 'short' }) ? undefined : 'short' })} – ${dayName(days[6], { day: 'numeric', month: 'short', year: 'numeric' })}`;
  const calls = all.filter(x => x.kind === 'call' && !x.allDay && new Date(x.start) >= new Date());
  const next = calls.sort((a, b) => new Date(a.start) - new Date(b.start))[0];
  const loading = S.loading === r.key && !S.cache[r.key];

  const bar = `<div class="calbar"><div class="calnav"><button type="button" class="sbtn ghost calicon" data-cal="prev" aria-label="Previous week">${ico('chevL')}</button><button type="button" class="sbtn ghost" data-cal="today">Today</button><button type="button" class="sbtn ghost calicon" data-cal="next" aria-label="Next week">${ico('chevR')}</button><h2>${esc(label)}</h2>${loading ? '<span class="note">Loading…</span>' : ''}</div>
    <div class="callegend">${Object.entries(KINDS).map(([k, [n, c]]) => `<button type="button" class="calkey" data-cal="kind" data-v="${k}" aria-pressed="${S.show[k]}"><i style="background:var(--${c})"></i>${n}</button>`).join('')}</div>
    <div class="sseg" role="group" aria-label="View"><button type="button" data-cal="view" data-v="week" aria-pressed="${S.view === 'week'}">Week</button><button type="button" data-cal="view" data-v="agenda" aria-pressed="${S.view === 'agenda'}">Agenda</button></div></div>`;

  let body;
  if (S.view === 'agenda') {
    body = `<div class="calagenda">${days.map(d => { const list = all.filter(x => x.date === d).sort((a, b) => (a.allDay ? 0 : 1) - (b.allDay ? 0 : 1) || String(a.start || '').localeCompare(String(b.start || ''))); return `<section class="calday${d === t ? ' today' : ''}"><h3><span>${dayName(d, { weekday: 'long' })}</span> ${dayName(d, { day: 'numeric', month: 'long' })}</h3>${list.length ? list.map(x => `<button type="button" class="calrow k-${x.kind}" ${x.ev ? `data-cal="ev" data-id="${esc(x.ev.id)}"` : x.pa}><i style="background:var(--${KINDS[x.kind][1]})"></i><b>${x.allDay ? (x.kind === 'call' ? 'All day' : KINDS[x.kind][0].replace(/s( due)?$/, '$1')) : esc(timeOf(x.start) + ' – ' + timeOf(x.end))}</b><span>${esc(x.title)}${x.sub ? `<small>${esc(x.sub)}</small>` : ''}</span>${x.ev && x.ev.meetLink ? ico('video') : ''}</button>`).join('') : `<p class="note">Nothing planned.${d >= t ? ` <button type="button" class="lnk calfree" data-cal="book" data-date="${d}">Book a call</button>` : ''}</p>`}</section>`; }).join('')}</div>`;
  } else {
    const hours = [...Array(H1 - H0)].map((_, i) => H0 + i);
    const now = ist(new Date());
    const allDayRow = days.map(d => { const list = all.filter(x => x.date === d && x.allDay); return `<div class="calad">${list.slice(0, 4).map(x => `<button type="button" class="calchip k-${x.kind}${x.hi ? ' hi' : ''}" ${x.ev ? `data-cal="ev" data-id="${esc(x.ev.id)}"` : x.pa} title="${esc(x.title + (x.sub ? ' · ' + x.sub : ''))}">${esc(x.title)}</button>`).join('')}${list.length > 4 ? `<button type="button" class="calmore" data-cal="view" data-v="agenda">+${list.length - 4} more</button>` : ''}</div>`; }).join('');
    const cols = days.map(d => {
      const list = lanes(all.filter(x => x.date === d && !x.allDay));
      const evs = list.map(x => {
        const p = ist(new Date(x.start)); const len = Math.max(15, minsBetween(x.start, x.end));
        const top = Math.max(0, (p.h - H0) * HOUR_H + p.m / 60 * HOUR_H), h = Math.max(22, len / 60 * HOUR_H - 3);
        const w = 100 / x.cols; const ev = x.ev;
        const studio = ev.private && ev.private.am;
        const pending = (ev.guests || []).some(g => g.response === 'needsAction'), declined = (ev.guests || []).length && ev.guests.every(g => g.response === 'declined');
        return `<button type="button" class="calev${S.sel === ev.id ? ' sel' : ''}${!ev.busy ? ' free' : ''}${declined ? ' declined' : ''}" style="top:${top}px;height:${h}px;left:calc(${x.col * w}% + 2px);width:calc(${w}% - 4px)" data-cal="ev" data-id="${esc(ev.id)}"><b>${esc(x.title)}</b>${h > 36 ? `<small>${esc(timeOf(x.start))} – ${esc(timeOf(x.end))}${ev.meetLink ? ' · Meet' : ''}</small>` : ''}${h > 56 && (studio && ev.private.amGuest || ev.guests && ev.guests.length) ? `<small>${esc(studio && ev.private.amGuest ? ev.private.amGuest : ev.guests.map(g => g.name || g.email).join(', '))}${pending ? ' · awaiting reply' : ''}</small>` : ''}</button>`;
      }).join('');
      const nowLine = d === now.ymd && now.h >= H0 && now.h < H1 ? `<div class="calnow" style="top:${(now.h - H0) * HOUR_H + now.m / 60 * HOUR_H}px"></div>` : '';
      return `<div class="calcol${d === t ? ' today' : ''}${d < t ? ' past' : ''}" data-date="${d}">${hours.map(h => `<div class="calhr${h >= 10 && h < 19 ? ' work' : ''}" data-cal="${d >= t ? 'slot' : ''}" data-date="${d}" data-h="${h}" ${d >= t ? `aria-label="Book a call ${dayName(d, { weekday: 'short', day: 'numeric', month: 'short' })} at ${clock(h, 0)}"` : ''}></div>`).join('')}${evs}${nowLine}</div>`;
    }).join('');
    body = `<div><div class="calgrid" style="--hh:${HOUR_H}px">
      <div class="calhead"><div></div>${days.map(d => `<div class="calhd${d === t ? ' today' : ''}"><small>${dayName(d, { weekday: 'short' })}</small><b>${dOf(d).getUTCDate()}</b></div>`).join('')}</div>
      <div class="calhead calads"><div class="note">All day</div>${allDayRow}</div>
      <div class="calbody" id="calbody"><div class="caltimes">${hours.map(h => `<div>${clock(h, 0)}</div>`).join('')}</div>${cols}</div></div>
      <p class="note calhint">Click an empty slot to book a call there. Shaded hours (10 am – 7 pm, India time) are when clients can book.</p></div>`;
  }
  const sel = S.sel && (S.cache[r.key] || []).find(e => e.id === S.sel);
  return hd('Your', 'calendar', next ? `Next call: <b>${esc(next.title)}</b>, ${esc(dayName(next.date, { weekday: 'short', day: 'numeric', month: 'short' }))} at ${esc(timeOf(next.start))}.` : 'Client calls from Google Calendar, with your tasks, posts, invoices and follow-ups.', `<a class="sbtn ghost" href="https://calendar.google.com/calendar/u/0/r/week/${S.week.replace(/-/g, '/')}" target="_blank" rel="noopener">Google Calendar ↗</a><button type="button" class="sbtn" data-cal="book">+ Schedule a call</button>`) +
    (S.err ? `<p class="smsg">${esc(S.err)}</p>` : '') + bar + `<div class="calwrap${sel ? ' has-sel' : ''}">${body}${sel ? drawer(sel) : ''}</div>`;
}

// ---- event drawer ----
const RSVP = { accepted: ['Going', 'sage'], declined: ['Declined', 'pink'], tentative: ['Maybe', 'butter'], needsAction: ['Awaiting reply', 'bg'] };
function drawer(ev) {
  const studio = ev.private && ev.private.am, branded = studio && ev.private.amStyle === 'branded';
  const len = ev.allDay ? 0 : minsBetween(ev.start, ev.end);
  const when = ev.allDay ? dayName(ev.start, { weekday: 'long', day: 'numeric', month: 'long' }) : `${dayName(ist(new Date(ev.start)).ymd, { weekday: 'long', day: 'numeric', month: 'long' })}<br>${esc(timeOf(ev.start))} – ${esc(timeOf(ev.end))} · ${len} min`;
  const past = !ev.allDay && new Date(ev.end) < new Date();
  let act = '';
  if (S.act === 'move') {
    act = `<div class="caldrawer-act"><h4>Move to a new time</h4><div class="calrow2"><label class="ivf"><span>Date</span><input type="date" data-calm="date" min="${todayIST()}" value="${esc(S.mv.date)}"></label><label class="ivf"><span>Length</span><select data-calm="minutes">${LENS.map(n => `<option value="${n}"${n === S.mv.minutes ? ' selected' : ''}>${n} min</option>`).join('')}</select></label></div>
      ${slotGrid(S.slots, S.mv.time, 'mv', ev.private && ev.private.amGuestTZ, S.mv.date)}
      <label class="ivf"><span>Note to the guest (optional)</span><textarea data-calm="msg" rows="2" maxlength="600" placeholder="e.g. Something came up at our end, sorry for the shuffle.">${esc(S.msg)}</textarea></label>
      <p class="note">${branded ? 'They get Aftermorphe’s “New time” email and their calendar updates.' : 'Google emails the guests the new time.'}</p>
      <div class="row"><button type="button" class="sbtn" data-cal="move-go"${S.mv.time && !S.busy ? '' : ' disabled'}>${S.busy ? 'Moving…' : 'Move and notify'}</button>${branded ? `<button type="button" class="sbtn ghost" data-cal="pv" data-kind="update">Preview email</button>` : ''}<button type="button" class="sbtn ghost" data-cal="act" data-v="">Back</button></div></div>`;
  } else if (S.act === 'cancel') {
    act = `<div class="caldrawer-act warnbox"><h4>Cancel this call?</h4><p class="note">It comes off your calendar${ev.guests && ev.guests.length ? ' and the guest’s, and they get an email' : ''}. This can’t be undone.</p>
      <label class="ivf"><span>Note to the guest (optional)</span><textarea data-calm="msg" rows="3" maxlength="600" placeholder="e.g. Something urgent came up. Could we find another time next week?">${esc(S.msg)}</textarea></label>
      <div class="row"><button type="button" class="sbtn warn" data-cal="cancel-go"${S.busy ? ' disabled' : ''}>${S.busy ? 'Cancelling…' : 'Cancel the call'}</button>${branded ? `<button type="button" class="sbtn ghost" data-cal="pv" data-kind="cancel">Preview email</button>` : ''}<button type="button" class="sbtn ghost" data-cal="act" data-v="">Keep it</button></div></div>`;
  }
  return `<aside class="caldrawer" aria-label="Event details"><div class="caldrawer-h"><span class="pdot" style="background:var(--sky)"></span><button type="button" class="pdots" data-cal="close" aria-label="Close">${ico('x')}</button></div>
    <h3>${esc(ev.title || '(no title)')}</h3>
    <p class="caldt">${ico('clock')}<span>${when}</span></p>
    ${!ev.allDay && ev.private && ev.private.amGuestTZ && ev.private.amGuestTZ !== TZ ? `<p class="caldt">${ico('user')}<span>${esc(inZone(ev.start, ev.private.amGuestTZ).day)}, ${esc(clock(inZone(ev.start, ev.private.amGuestTZ).h, inZone(ev.start, ev.private.amGuestTZ).m))} for ${esc(ev.private.amGuest ? ev.private.amGuest.split(' ')[0] : 'the guest')} <small class="note">(${esc(zoneOf(ev.private.amGuestTZ).city)})</small></span></p>` : ''}
    ${ev.meetLink ? `<p class="caldt">${(window.AMBrand && AMBrand.icon('googlemeet')) || ico('video')}<span><a href="${esc(ev.meetLink)}" target="_blank" rel="noopener">${esc(ev.meetLink.replace('https://', ''))}</a></span></p>` : ''}
    ${ev.guests && ev.guests.length ? `<div class="calguests">${ev.guests.map(g => `<div>${ico('user')}<span>${esc(g.name || g.email)}${g.name ? `<small>${esc(g.email)}</small>` : ''}</span>${pill(...(RSVP[g.response] || RSVP.needsAction))}</div>`).join('')}</div>` : ''}
    ${ev.description ? `<p class="caldesc">${esc(ev.description).replace(/\n/g, '<br>')}</p>` : ''}
    <p class="note">${studio ? `Booked from Studio${branded ? ' with Aftermorphe’s invitation' : ''}.` : 'Added in Google Calendar.'}${!ev.busy ? ' Marked as free time, so it doesn’t block bookings.' : ''}</p>
    <div class="row calacts">${ev.meetLink && !past ? `<a class="sbtn" href="${esc(ev.meetLink)}" target="_blank" rel="noopener">${(window.AMBrand && AMBrand.icon('googlemeet')) || ''} Join Meet</a><button type="button" class="sbtn ghost" data-pa="copy" data-v="${esc(ev.meetLink)}">${ico('copy')} Copy link</button>` : ''}<a class="sbtn ghost" href="${esc(ev.link)}" target="_blank" rel="noopener">${(window.AMBrand && AMBrand.icon('googlecalendar')) || ''} Open in Google Calendar ${ico('ext')}</a></div>
    ${ev.organizer && !ev.allDay && !past && !S.act ? `<div class="row calacts"><button type="button" class="sbtn ghost" data-cal="act" data-v="move">Reschedule</button><button type="button" class="sbtn ghost warn" data-cal="act" data-v="cancel">Cancel call</button></div>` : ''}
    ${!ev.organizer ? '<p class="note">Someone else organised this, so it can only be changed by them.</p>' : ''}${act}</aside>`;
}

function slotGrid(sl, cur, who, gz, date) {
  if (!sl) return `<div class="calslots"><p class="note">Checking your calendar…</p></div>`;
  if (sl.error) return `<div class="calslots"><p class="smsg">${esc(sl.error)}</p></div>`;
  const free = sl.list.filter(s => s.free).length;
  return `<div class="calslots" role="group" aria-label="Start time, India time"><div class="calslots-h"><span>Start time <small>India time${gz && gz !== TZ ? ` · theirs (${esc(zoneOf(gz).city)}) underneath` : ''}</small></span><small>${free ? `${free} free` : 'No free slots this day'}</small></div><div class="calslots-g">${sl.list.filter(s => !s.past || s.clash).map(s => `${(() => { const g = gz && gz !== TZ ? guestTime(date, s.time, gz) : null; return `<button type="button" class="calslot${s.time === cur ? ' on' : ''}${g && g.odd && s.free ? ' odd' : ''}" data-cal="pick" data-who="${who}" data-v="${s.time}"${s.free ? '' : ' disabled'} title="${s.free ? (g ? `${g.text} for them${g.odd ? ' (outside their usual hours)' : ''}` : 'Free') : s.past ? 'Already passed' : 'Booked: ' + esc(s.clash)}" aria-pressed="${s.time === cur}">${hm(s.time)}${g ? `<small>${esc(g.text)}</small>` : ''}</button>`; })()}`).join('')}</div>${sl.list.some(s => !s.free && s.clash) ? '<p class="note">Greyed-out times clash with a call that’s already booked.</p>' : ''}${gz && gz !== TZ && sl.list.some(s => s.free && guestTime(date, s.time, gz).odd) ? `<p class="note">Times with a dashed border are before 8 am or after 9 pm in ${esc(zoneOf(gz).city)}.</p>` : ''}</div>`;
}
async function fetchSlots(date, minutes, ignore) {
  try { const r = await api('GET', `/api/calendar/slots?date=${date}&minutes=${minutes}${ignore ? '&ignore=' + encodeURIComponent(ignore) : ''}`); return { list: r.slots || [] }; }
  catch (e) { return { error: e.message, list: [] }; }
}
async function moveSlots() {
  const key = [S.sel, S.mv.date, S.mv.minutes].join('|'); S.slotFor = key; S.slots = null; render();
  const sl = await fetchSlots(S.mv.date, S.mv.minutes, S.sel);
  if (S.slotFor !== key) return;
  S.slots = sl; if (S.mv.time && !sl.list.some(s => s.time === S.mv.time && s.free)) S.mv.time = '';
  render();
}

// ---- booking ----
function people() {
  const out = [];
  (D().clients || []).forEach(c => { if (c.email) out.push({ key: 'c:' + c._id, name: c.contact || c.name, company: c.name, email: c.email, client: c.name, zone: zoneFor(c.tz, c.country), country: c.country || '' }); });
  (window.AM ? window.AM.leads() : []).forEach(l => { if (l.email && !['Lost'].includes(l.status)) out.push({ key: 'l:' + l.id, name: l.name, company: l.company || '', email: l.email, lead: l.id, zone: zoneFor('', l.country), country: l.country || '' }); });
  return out;
}
async function book(o) {
  o = o || {};
  await loadZones();
  if (!P.google()) { P.go('conn'); return toast('Connect Google first: calls go into your Google Calendar with a Meet link.'); }
  const t = todayIST();
  let date = o.date || addDays(t, 1);
  if (dOf(date).getUTCDay() === 0) date = addDays(date, 1); // skip Sunday by default
  const who = o.lead ? people().find(p => p.lead === o.lead) : o.to ? people().find(p => p.email.toLowerCase() === String(o.to).toLowerCase()) : null;
  const biz = (D().biz && D().biz[0] && D().biz[0].name) || 'Aftermorphe';
  B.f = { who: who ? who.key : '', guest: who ? who.email : (o.to || ''), name: who ? who.name : (o.name || ''), lead: who ? who.lead || '' : (o.lead || ''), client: who ? who.client || '' : '',
    title: who ? `${biz} × ${who.company || who.name}` : o.name ? `${biz} × ${o.name}` : `Call with ${biz}`, date, time: o.time || '', minutes: 30, gtz: (who && who.zone) || 'Asia/Kolkata', gtzSrc: who && who.zone ? (who.country ? `From ${who.country}` : 'Saved on the client') : '', meet: true, style: 'branded',
    agenda: 'Your goals for the next 3 months\nWhat’s working in your marketing today\nBudget, timeline and next steps' };
  Object.assign(B, { open: true, step: 'form', slots: null, slotKey: '', preview: null, pvKey: '', err: '', busy: false, done: null });
  drawModal(); bookSlots(); queuePreview(true);
}
async function bookSlots() {
  const f = B.f, key = f.date + '|' + f.minutes; B.slotKey = key; B.slots = null; drawSlots();
  const sl = await fetchSlots(f.date, f.minutes);
  if (B.slotKey !== key) return;
  B.slots = sl;
  if (f.time && !sl.list.some(s => s.time === f.time && s.free)) { if (f.time) B.err = `${hm(f.time)} isn’t free on that day. Pick another time.`; f.time = ''; }
  drawSlots(); drawFoot();
}
function pvBody(kind) {
  const f = B.f;
  return { kind: kind || 'invite', title: f.title, date: f.date, time: f.time || '11:00', minutes: f.minutes, attendees: split(f.guest), guestName: f.name, guestTZ: f.gtz, description: f.agenda, meet: f.meet };
}
const split = v => String(v || '').split(/[,;\s]+/).filter(Boolean);
function queuePreview(now) {
  clearTimeout(B.pvTimer);
  B.pvTimer = setTimeout(async () => {
    if (B.f.style === 'google') { B.preview = null; drawPreview(); return; }
    const body = pvBody(), key = JSON.stringify(body);
    if (key === B.pvKey) return; B.pvKey = key;
    try { const r = await api('POST', '/api/calendar/preview', body); if (B.pvKey === key) { B.preview = r; drawPreview(); } } catch (e) { B.preview = { error: e.message }; drawPreview(); }
  }, now ? 0 : 350);
}
function modalEl() { let m = document.getElementById('calmodal'); if (!m) { m = document.createElement('div'); m.id = 'calmodal'; m.className = 'calmodal'; m.setAttribute('role', 'dialog'); m.setAttribute('aria-modal', 'true'); m.setAttribute('aria-labelledby', 'calmT'); document.body.appendChild(m); } return m; }
function close() { B.open = false; const m = document.getElementById('calmodal'); if (m) m.remove(); }
function drawModal() {
  const f = B.f, m = modalEl();
  if (B.step === 'done') {
    const d = B.done;
    m.innerHTML = `<div class="calm-card calm-done"><div class="calm-tick">✓</div><h2 id="calmT">Call booked</h2><p>${esc(f.title)}<br><b>${esc(dayName(f.date, { weekday: 'long', day: 'numeric', month: 'long' }))}, ${esc(hm(d.time))}</b> · ${f.minutes} minutes</p>
      <p class="note">${split(f.guest).length ? (f.style === 'branded' ? 'Aftermorphe’s invitation is on its way to ' : 'Google sent its invitation to ') + esc(split(f.guest).join(', ')) + '.' : 'No guests were invited.'} The slot is now blocked, so nobody else can book it.</p>
      ${d.meetLink ? `<p><a href="${esc(d.meetLink)}" target="_blank" rel="noopener">${esc(d.meetLink)}</a></p>` : ''}
      <div class="row">${d.meetLink ? `<button type="button" class="sbtn" data-pa="copy" data-v="${esc(d.meetLink)}">Copy Meet link</button><button type="button" class="sbtn ghost" data-pa="copy" data-v="${esc(`${f.title}\n${dayName(f.date, { weekday: 'long', day: 'numeric', month: 'long' })}, ${hm(d.time)} India time (${f.minutes} min)\nJoin: ${d.meetLink}`)}">Copy for WhatsApp</button>` : ''}<button type="button" class="sbtn ghost" data-cal="b-cal">See it in the calendar</button><button type="button" class="sbtn ghost" data-cal="b-close">Done</button></div></div>`;
    return;
  }
  const ppl = people();
  m.innerHTML = `<div class="calm-card"><div class="calm-h"><div><h2 id="calmT">Schedule a call</h2><p class="note">Goes into your Google Calendar. Times already booked can’t be picked.</p></div><button type="button" class="pdots" data-cal="b-close" aria-label="Close">${ico('x')}</button></div>
  <div class="calm-body"><div class="calm-form">
    <label class="ivf"><span>Who’s it with?</span><select data-calb="who"><option value="">Someone else (type their email below)</option>${ppl.length ? `<optgroup label="Clients">${ppl.filter(p => p.client).map(p => `<option value="${esc(p.key)}"${p.key === f.who ? ' selected' : ''}>${esc(p.company + (p.name && p.name !== p.company ? ' · ' + p.name : ''))}</option>`).join('')}</optgroup><optgroup label="Leads">${ppl.filter(p => p.lead).map(p => `<option value="${esc(p.key)}"${p.key === f.who ? ' selected' : ''}>${esc(p.name + (p.company ? ' · ' + p.company : ''))}</option>`).join('')}</optgroup>` : ''}</select></label>
    <div class="calrow2"><label class="ivf"><span>Guest email</span><input type="email" data-calb="guest" value="${esc(f.guest)}" placeholder="name@company.com" autocomplete="off"></label><label class="ivf"><span>Their name</span><input data-calb="name" value="${esc(f.name)}" placeholder="For “Hi Riya,”" maxlength="80"></label></div>
    <label class="ivf"><span>Title</span><input data-calb="title" value="${esc(f.title)}" maxlength="150"></label>
    <div class="calrow2"><label class="ivf"><span>Date</span><input type="date" data-calb="date" min="${todayIST()}" value="${esc(f.date)}"></label><div class="ivf"><span>Length</span><div class="pbill calLen" role="group" aria-label="Length">${LENS.map(n => `<button type="button" data-cal="len" data-v="${n}" aria-pressed="${n === f.minutes}">${n < 60 ? n + 'm' : n === 60 ? '1h' : '1½h'}</button>`).join('')}</div></div></div>
    <div id="calbslots"></div>
    <label class="ivf"><span>Guest’s time zone <small class="note" id="calgtzsrc">${esc(f.gtzSrc || 'The invite leads with their local time')}</small></span><select data-calb="gtz">${Z.zones.map(z => `<option value="${esc(z.id)}"${z.id === f.gtz ? ' selected' : ''}>${esc(z.label)}${z.city !== z.label ? ' · ' + esc(z.city) : ''} · ${esc(guestTime(todayIST(), ist(new Date()).h.toString().padStart(2, '0') + ':' + String(ist(new Date()).m).padStart(2, '0'), z.id).text)} now</option>`).join('')}</select></label>
    <label class="ivf"><span>What you’ll cover <small class="note">one point per line</small></span><textarea data-calb="agenda" rows="3" maxlength="1200">${esc(f.agenda)}</textarea></label>
    <div class="calopts"><label class="psw"><input type="checkbox" data-calb="meet"${f.meet ? ' checked' : ''}><i aria-hidden="true"></i><span>${(window.AMBrand && AMBrand.icon('googlemeet')) || ''} Google Meet link</span></label>
      <div class="pbill" role="group" aria-label="Invitation"><button type="button" data-cal="style" data-v="branded" aria-pressed="${f.style === 'branded'}">Aftermorphe invite</button><button type="button" data-cal="style" data-v="google" aria-pressed="${f.style === 'google'}">Google invite</button></div></div>
  </div><div class="calm-pv" id="calbpv"></div></div>
  <div class="calm-f" id="calbfoot"></div></div>`;
  drawSlots(); drawPreview(); drawFoot();
}
function drawSlots() { const el = document.getElementById('calbslots'); if (el) el.innerHTML = slotGrid(B.slots, B.f.time, 'b', B.f.gtz, B.f.date); }
function drawFoot() {
  const el = document.getElementById('calbfoot'); if (!el) return;
  const f = B.f, g = split(f.guest);
  const ready = f.title.trim() && f.date && f.time;
  el.innerHTML = `<p class="smsg" role="status">${esc(B.err)}</p><span class="note">${f.time ? `${esc(dayName(f.date, { weekday: 'short', day: 'numeric', month: 'short' }))} · ${esc(hm(f.time))} IST${f.gtz !== TZ ? ` (${esc(guestTime(f.date, f.time, f.gtz).day)}, ${esc(guestTime(f.date, f.time, f.gtz).text)} in ${esc(zoneOf(f.gtz).city)})` : ''} · ${f.minutes} min${g.length ? ' · ' + esc(g.join(', ')) : ' · no guests'}` : 'Pick a free start time'}</span><button type="button" class="sbtn ghost" data-cal="b-close">Cancel</button><button type="button" class="sbtn" data-cal="b-go"${ready && !B.busy ? '' : ' disabled'}>${B.busy ? 'Booking…' : g.length ? 'Book and send invite' : 'Book it'}</button>`;
}
function drawPreview() {
  const el = document.getElementById('calbpv'); if (!el) return;
  const f = B.f;
  if (f.style === 'google') { el.innerHTML = `<div class="calpv-empty"><h3>Google’s standard invite</h3><p class="note">Google Calendar emails the guest its usual invitation with Yes / No / Maybe buttons. Switch to “Aftermorphe invite” for the designed email.</p></div>`; return; }
  const p = B.preview;
  if (!p) { el.innerHTML = '<div class="calpv-empty"><p class="note">Preparing the preview…</p></div>'; return; }
  if (p.error) { el.innerHTML = `<div class="calpv-empty"><p class="smsg">${esc(p.error)}</p></div>`; return; }
  el.innerHTML = `<div class="calpv-h"><div><small>From</small><span>${esc(p.from)}${p.fromEmail ? ` &lt;${esc(p.fromEmail)}&gt;` : ''}</span></div><div><small>To</small><span>${esc((p.to || []).join(', ') || 'add a guest email')}</span></div><div><small>Subject</small><b>${esc(p.subject)}</b></div><div><small>Attached</small><span>invite.ics (adds it to their calendar)</span></div></div><iframe title="Email preview" sandbox="" referrerpolicy="no-referrer" srcdoc="${esc(p.html)}"></iframe>${f.time ? '' : '<p class="note calpv-note">Showing 11:00 am until you pick a time.</p>'}`;
}
async function submit() {
  const f = B.f; if (B.busy) return;
  if (!f.time) { B.err = 'Pick a free start time.'; return drawFoot(); }
  const g = split(f.guest);
  if (g.some(x => !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(x))) { B.err = 'Check the guest email.'; return drawFoot(); }
  B.busy = true; B.err = ''; drawFoot();
  try {
    const ev = await api('POST', '/api/google/meet', { title: f.title.trim(), date: f.date, time: f.time, minutes: f.minutes, timeZone: TZ, attendees: g, guestName: f.name.trim(), guestTZ: f.gtz, description: f.agenda, meet: f.meet, style: f.style, lead: f.lead, client: f.client });
    B.done = { time: f.time, meetLink: ev.meetLink, id: ev.id }; B.step = 'done'; drawModal(); refresh();
  } catch (e) {
    B.err = e.message;
    if (e.status === 409) { f.time = ''; bookSlots(); }
  }
  B.busy = false; if (B.step !== 'done') drawFoot();
}
function showPreview(p) {
  const m = modalEl();
  m.innerHTML = `<div class="calm-card calm-pvonly"><div class="calm-h"><div><h2 id="calmT">${esc(p.subject)}</h2><p class="note">To ${esc((p.to || []).join(', '))}</p></div><button type="button" class="pdots" data-cal="b-close" aria-label="Close">${ico('x')}</button></div><iframe title="Email preview" sandbox="" srcdoc="${esc(p.html)}"></iframe></div>`;
}

// ---- events ----
document.addEventListener('click', async e => {
  const m = document.getElementById('calmodal');
  if (m && e.target === m) return close();
  const b = e.target.closest('[data-cal]'); if (!b || !b.dataset.cal) return;
  const a = b.dataset.cal;
  if (a === 'prev' || a === 'next') { S.week = addDays(S.week, a === 'prev' ? -7 : 7); S.sel = null; return render(); }
  if (a === 'today') { S.week = monday(todayIST()); return render(); }
  if (a === 'view') { S.view = b.dataset.v; return render(); }
  if (a === 'kind') { S.show[b.dataset.v] = !S.show[b.dataset.v]; return render(); }
  if (a === 'slot') return book({ date: b.dataset.date, time: String(b.dataset.h).padStart(2, '0') + ':00' });
  if (a === 'book') return book(b.dataset.date ? { date: b.dataset.date } : {});
  if (a === 'ev') { S.sel = S.sel === b.dataset.id ? null : b.dataset.id; S.act = ''; S.msg = ''; return render(); }
  if (a === 'close') { S.sel = null; S.act = ''; return render(); }
  if (a === 'act') {
    S.act = b.dataset.v; S.msg = '';
    if (S.act === 'move') { const ev = (S.cache[range().key] || []).find(x => x.id === S.sel); const p = ist(new Date(ev.start)); S.mv = { date: p.ymd < todayIST() ? todayIST() : p.ymd, time: '', minutes: minsBetween(ev.start, ev.end) }; if (!LENS.includes(S.mv.minutes)) S.mv.minutes = 30; return moveSlots(); }
    return render();
  }
  if (a === 'pick') {
    if (b.dataset.who === 'mv') { S.mv.time = b.dataset.v; return render(); }
    B.f.time = b.dataset.v; B.err = ''; drawSlots(); drawFoot(); return queuePreview();
  }
  if (a === 'pv') {
    const ev = (S.cache[range().key] || []).find(x => x.id === S.sel); if (!ev) return;
    const p = ist(new Date(ev.start)), kind = b.dataset.kind;
    const body = { kind, title: ev.title, date: kind === 'update' ? S.mv.date : p.ymd, time: kind === 'update' ? (S.mv.time || '11:00') : `${String(p.h).padStart(2, '0')}:${String(p.m).padStart(2, '0')}`, minutes: kind === 'update' ? S.mv.minutes : minsBetween(ev.start, ev.end),
      attendees: (ev.guests || []).map(g => g.email), guestName: ev.private && ev.private.amGuest || '', guestTZ: ev.private && ev.private.amGuestTZ || '', description: ev.description, meet: !!ev.meetLink, message: S.msg, oldDate: p.ymd, oldTime: `${String(p.h).padStart(2, '0')}:${String(p.m).padStart(2, '0')}` };
    try { showPreview(await api('POST', '/api/calendar/preview', body)); } catch (err) { toast(err.message); }
    return;
  }
  if (a === 'move-go') {
    if (!S.mv.time || S.busy) return; S.busy = true; render();
    try { const r = await api('POST', `/api/calendar/${encodeURIComponent(S.sel)}/move`, { date: S.mv.date, time: S.mv.time, minutes: S.mv.minutes, message: S.msg }); toast(r.warning || 'Call moved and the guest has been told.'); S.act = ''; S.week = monday(S.mv.date); refresh(); }
    catch (err) { toast(err.message); if (err.status === 409) moveSlots(); }
    S.busy = false; return render();
  }
  if (a === 'cancel-go') {
    if (S.busy) return; S.busy = true; render();
    try { const r = await api('POST', `/api/calendar/${encodeURIComponent(S.sel)}/cancel`, { message: S.msg }); toast(r.warning || 'Call cancelled and the guest has been told.'); S.sel = null; S.act = ''; refresh(); }
    catch (err) { toast(err.message); }
    S.busy = false; return render();
  }
  // booking modal
  if (a === 'b-close') return close();
  if (a === 'b-go') return submit();
  if (a === 'b-cal') { close(); S.week = monday(B.f.date); S.sel = B.done && B.done.id; return P.go('cal'); }
  if (a === 'len') { B.f.minutes = +b.dataset.v; document.querySelectorAll('[data-cal="len"]').forEach(x => x.setAttribute('aria-pressed', String(x === b))); bookSlots(); return queuePreview(); }
  if (a === 'style') { B.f.style = b.dataset.v; document.querySelectorAll('[data-cal="style"]').forEach(x => x.setAttribute('aria-pressed', String(x === b))); drawPreview(); return queuePreview(true); }
});
document.addEventListener('input', e => {
  const t = e.target;
  if (t.dataset.calm) { if (t.dataset.calm === 'msg') S.msg = t.value; return; }
  const k = t.dataset.calb; if (!k || !B.f) return;
  if (k === 'meet') B.f.meet = t.checked; else if (k !== 'who' && k !== 'date' && k !== 'gtz') B.f[k] = t.value;
  if (k === 'guest' && !B.f.who) { const p = people().find(x => x.email.toLowerCase() === t.value.trim().toLowerCase()); if (p && p.zone && B.f.gtzSrc !== 'Set by you') { B.f.gtz = p.zone; B.f.gtzSrc = p.country ? `From ${p.country}` : 'Saved on the client'; const sel = document.querySelector('[data-calb="gtz"]'); if (sel) sel.value = p.zone; const h = document.getElementById('calgtzsrc'); if (h) h.textContent = B.f.gtzSrc; drawSlots(); } }
  if (k === 'guest' || k === 'title') drawFoot();
  queuePreview();
});
document.addEventListener('change', e => {
  const t = e.target;
  if (t.dataset.calm === 'date' || t.dataset.calm === 'minutes') { S.mv[t.dataset.calm] = t.dataset.calm === 'minutes' ? +t.value : t.value; S.mv.time = ''; return moveSlots(); }
  const k = t.dataset.calb; if (!k || !B.f) return;
  if (k === 'who') {
    const p = people().find(x => x.key === t.value); const biz = (D().biz && D().biz[0] && D().biz[0].name) || 'Aftermorphe';
    Object.assign(B.f, p ? { who: p.key, guest: p.email, name: p.name, lead: p.lead || '', client: p.client || '', title: `${biz} × ${p.company || p.name}`, gtz: p.zone || 'Asia/Kolkata', gtzSrc: p.zone ? (p.country ? `From ${p.country}` : 'Saved on the client') : (p.country ? `Couldn’t tell the time zone from “${p.country}”, so pick it` : 'No country saved, so pick their time zone') } : { who: '', lead: '', client: '', gtzSrc: '' });
    drawModal(); return queuePreview();
  }
  if (k === 'date') { B.f.date = t.value; B.f.time = ''; bookSlots(); return queuePreview(); }
  if (k === 'gtz') { B.f.gtz = t.value; B.f.gtzSrc = 'Set by you'; drawSlots(); drawFoot(); return queuePreview(); }
  if (k === 'meet') { B.f.meet = t.checked; return queuePreview(); }
});
document.addEventListener('keydown', e => { if (e.key === 'Escape' && document.getElementById('calmodal')) close(); });

// keep the week's scroll position across re-renders (opens at 9 am)
new MutationObserver(() => {
  const b = document.getElementById('calbody');
  if (b && !b.dataset.init) { b.dataset.init = '1'; b.scrollTop = S.scroll == null ? (9 - H0) * HOUR_H : S.scroll; b.addEventListener('scroll', () => { S.scroll = b.scrollTop; }, { passive: true }); }
}).observe(document.getElementById('smain') || document.body, { childList: true, subtree: true });

window.AMC.pages.cal = pCal;
window.AMCal = { book, refresh };
})();
