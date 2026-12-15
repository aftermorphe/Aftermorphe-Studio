/* Studio: internal Insights. Analytics (Aftermorphe's own Instagram, ads,
   website and leads, with a summary) and Expenses (every cost in INR and USD,
   converted at each day's rate). Loaded after instagram.js. */
(() => {
const P = window.AMP;
const { esc, hd, api, pill, fdt } = P;
const render = () => P.render();
const COLS = ['pink', 'lav', 'butter', 'sage', 'peach', 'sky'];

// ---------- formatting ----------
const n0 = v => Math.round(+v || 0).toLocaleString('en-IN');
const nK = v => { v = +v || 0; const a = Math.abs(v); return a >= 1e7 ? (v / 1e7).toFixed(2) + ' Cr' : a >= 1e5 ? (v / 1e5).toFixed(1) + ' L' : a >= 1e4 ? (v / 1e3).toFixed(1) + 'k' : n0(v); };
const pct = (v, d = 1) => (+v * 100 || 0).toFixed(d) + '%';
const inr = (v, d = 0) => '₹' + (+v || 0).toLocaleString('en-IN', { minimumFractionDigits: d, maximumFractionDigits: d });
const usd = (v, d = 2) => '$' + (+v || 0).toLocaleString('en-US', { minimumFractionDigits: d, maximumFractionDigits: d });
const money = (v, cur) => { try { return (+v || 0).toLocaleString(cur === 'INR' ? 'en-IN' : 'en-US', { style: 'currency', currency: cur || 'INR', maximumFractionDigits: cur === 'INR' ? 0 : 2 }); } catch (_) { return n0(v) + ' ' + (cur || ''); } };
const secs = v => { v = Math.round(+v || 0); return v >= 60 ? Math.floor(v / 60) + 'm ' + (v % 60) + 's' : v + 's'; };
const mon = k => new Date(k + '-01T00:00:00').toLocaleDateString('en-IN', { month: 'short', year: '2-digit' });
const dd = k => new Date(k + 'T00:00:00').toLocaleDateString('en-IN', { day: 'numeric', month: 'short' });
const tile = (lab, val, sub, c) => `<div class="stile" style="background:var(--${c})"><small>${lab}</small><b>${val}</b><span>${sub || ''}</span></div>`;
// change against the period before; lower=true when going down is good (cost per lead)
function delta(cur, prev, lower) {
  cur = +cur || 0; prev = +prev || 0;
  if (!prev) return cur ? '<em class="andl">new this period</em>' : '';
  const ch = (cur - prev) / prev, good = lower ? ch < 0 : ch > 0;
  if (Math.abs(ch) < 0.005) return '<em class="andl">same as before</em>';
  return `<em class="andl ${good ? 'up' : 'down'}">${ch > 0 ? '▲' : '▼'} ${Math.abs(ch * 100).toFixed(0)}% vs previous</em>`;
}
function hbars(list, fmt, col) {
  if (!list || !list.length) return '<p class="sempty">No data yet.</p>';
  const max = Math.max(1, ...list.map(x => +x.value || +x.usd || 0));
  return `<div class="hbars wide">${list.map(x => { const v = x.value ?? x.usd; return `<div class="hbar"><span title="${esc(x.name)}">${esc(x.name)}</span><i style="width:${Math.max(1, Math.round(v / max * 100))}%;background:var(--${col || 'pink'})"></i><span>${fmt ? fmt(x) : n0(v)}</span></div>`; }).join('')}</div>`;
}
// many thin bars, for daily series
function dbars(rows, key, fmt, col, label) {
  if (!rows || !rows.length) return '<p class="sempty">No data yet.</p>';
  const vals = rows.map(r => Math.max(0, +r[key] || 0)), max = Math.max(1, ...vals), tot = vals.reduce((a, b) => a + b, 0);
  return `<div class="dbars" role="img" aria-label="${esc(label || key)} per day">${rows.map((r, i) => `<i style="height:${vals[i] ? Math.max(3, Math.round(vals[i] / max * 100)) : 0}%;background:var(--${col || 'pink'})" title="${esc(dd(r.day || r.name))}: ${esc(fmt ? fmt(vals[i]) : n0(vals[i]))}"></i>`).join('')}</div><div class="dbax"><span>${esc(dd(rows[0].day || rows[0].name))}</span><span>total ${esc(fmt ? fmt(tot) : n0(tot))} · peak ${esc(fmt ? fmt(max) : n0(max))}</span><span>${esc(dd(rows[rows.length - 1].day || rows[rows.length - 1].name))}</span></div>`;
}
const panel = (title, body, sub) => `<div class="spanel"><h2>${title}</h2>${sub ? `<p class="note" style="margin:-6px 0 12px">${sub}</p>` : ''}${body}</div>`;
const seg = (attr, cur, opts, label) => `<div class="sseg" role="group" aria-label="${esc(label)}">${opts.map(([v, l]) => `<button type="button" data-an="${attr}" data-v="${v}" aria-pressed="${String(cur) === String(v)}">${l}</button>`).join('')}</div>`;

// =====================================================================
// Analytics
// =====================================================================
const AN = { days: 30, tab: 'summary', act: '', data: {}, err: '', loading: false, accts: null, showAll: false };
try { AN.days = +localStorage.getItem('am-an-days') || 30; AN.tab = localStorage.getItem('am-an-tab') || 'summary'; AN.act = localStorage.getItem('am-an-act') || ''; AN.ig = localStorage.getItem('am-an-ig') || ''; } catch (_) { }
const anKey = () => AN.days + '|' + AN.act + '|' + (AN.ig || '');
async function loadAccts() {
  AN.accts = { loading: true, accounts: [] };
  try { AN.accts = await api('GET', '/api/analytics/adaccounts'); } catch (e) { AN.accts = { accounts: [], error: e.message }; }
  if (P.page() === 'analytics') render();
}

async function loadAN(fresh) {
  if (AN.loading) return; AN.loading = true; AN.err = ''; render();
  const k = anKey();
  try { AN.data[k] = await api('GET', `/api/analytics?days=${AN.days}${AN.act ? '&act=' + encodeURIComponent(AN.act) : ''}${AN.ig ? '&ig=' + encodeURIComponent(AN.ig) : ''}${fresh ? '&fresh=1' : ''}`); } catch (e) { AN.err = e.message; }
  AN.loading = false; if (P.page() === 'analytics') render();
}

function pAnalytics() {
  const d = AN.data[anKey()];
  if (!d && !AN.loading && !AN.err) loadAN();
  const btns = seg('days', AN.days, [[7, '7d'], [14, '14d'], [30, '30d'], [90, '90d']], 'Period') + `<button type="button" class="sbtn ghost" data-an="refresh"${AN.loading ? ' disabled' : ''}>${AN.loading ? 'Loading…' : 'Refresh'}</button>`;
  let h = hd('Internal', 'analytics', d ? `${fdt(d.from)} – ${fdt(d.to)} · compared with ${fdt(d.prevFrom)} – ${fdt(d.prevTo)}${d.cachedAt ? ' · updated ' + new Date(d.cachedAt).toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit' }) : ''}` : 'Aftermorphe’s own Instagram, ads, website and leads.', btns);
  h += `<div class="antabs">${seg('tab', AN.tab, [['summary', 'Overall summary'], ['instagram', 'Instagram'], ['ads', 'Instagram ads'], ['website', 'Website']], 'Section')}</div>`;
  if (AN.err) return h + `<div class="spanel"><p>${esc(AN.err)}</p></div>`;
  if (!d) return h + '<p class="sempty">Pulling the numbers from Meta, the website counter and leads… this takes a few seconds.</p>';
  return h + ({ summary: anSummary, instagram: anInsta, ads: anAds, website: anWeb }[AN.tab] || anSummary)(d);
}

function anSummary(d) {
  const s = d.summary || {}, ig = d.instagram || {}, ad = d.ads || {}, w = d.website || {}, l = d.leads || {};
  let h = `<div class="stiles six">
    ${tile('Followers', nK(s.followers), s.newFollowers ? '+' + n0(s.newFollowers) + ' this period' : '@aftermorphe', 'pink')}
    ${tile('Instagram reach', nK(s.igReach), delta(s.igReach, s.prevIgReach), 'lav')}
    ${tile('Engagement rate', s.posts ? pct(s.igEngagement) : '—', `${n0(s.igInteractions)} interactions · ${n0(s.posts)} posts`, 'butter')}
    ${tile('Ad spend', ad.configured ? inr(s.adSpendInr) : '—', ad.configured ? delta(s.adSpendInr, s.prevAdSpendInr, true) : 'connect the ad account', 'peach')}
    ${tile('Leads', n0(s.leads), (s.costPerLeadInr ? inr(s.costPerLeadInr) + ' per lead · ' : '') + delta(s.leads, s.prevLeads), 'sage')}
    ${tile('Website visitors', nK(s.visitors), (s.conversion ? pct(s.conversion) + ' became leads · ' : '') + delta(s.visitors, s.prevVisitors), 'sky')}</div>`;
  // Funnel: attention to customers.
  const steps = [['Reached on Instagram', s.igReach], ['Visited the profile', s.profileViews], ['Tapped the website link', s.websiteClicks], ['Visited the website', s.visitors], ['Became leads', s.leads], ['Won', s.won]];
  const fmax = Math.max(1, ...steps.map(x => +x[1] || 0));
  const funnel = `<div class="anfun">${steps.map(([lab, v], i) => `<div><span>${lab}</span><i style="width:${Math.max(1.5, (+v || 0) / fmax * 100)}%;background:var(--${COLS[i]})"></i><b>${n0(v)}</b>${i && steps[i - 1][1] && (+v || 0) <= steps[i - 1][1] ? `<small>${pct((+v || 0) / steps[i - 1][1])} of the step before</small>` : '<small></small>'}</div>`).join('')}</div>`;
  h += `<div class="sgrid2">${panel('From attention to clients', funnel, 'Instagram account numbers cover up to 30 days (Meta’s limit)')}${panel('Where leads came from', hbars(l.sources, null, 'sage'), `${n0(l.total)} leads this period · ${n0(l.website)} from the website form`)}</div>`;
  h += `<div class="sgrid2">${panel('Website visitors per day', dbars(w.daily, 'visitors', null, 'sky', 'Visitors'))}${panel('Leads per day', dbars(l.daily, 'leads', null, 'sage', 'Leads'))}</div>`;
  h += `<div class="sgrid2">${panel('Instagram reach per day', ig.daily && ig.daily.length ? dbars(ig.daily, 'reach', null, 'lav', 'Reach') : `<p class="sempty">${esc(ig.note || 'Daily reach isn’t available yet.')}</p>`)}${panel('Ad spend per day', ad.configured && ad.daily ? dbars(ad.daily, 'spend', v => money(v, ad.currency), 'peach', 'Spend') : `<p class="sempty">${esc(ad.note || ad.error || 'No ad data.')}</p>`)}</div>`;
  const probs = [ig.error && 'Instagram: ' + ig.error, ...(ig.errors || []).map(e => 'Instagram ' + e), ad.error && 'Ads: ' + ad.error, w.error && 'Website: ' + w.error, l.error && 'Leads: ' + l.error].filter(Boolean);
  if (probs.length) h += `<p class="adminnote">${esc(probs.join(' · '))}</p>`;
  return h;
}

function anInsta(d) {
  const ig = d.instagram || {};
  if (!ig.configured) return `<div class="spanel pjsetup"><div><h2>Connect Instagram</h2><p style="margin:0">${esc(ig.note || '')}</p></div><button type="button" class="sbtn" data-cat-go="keys:meta">Open Meta settings</button></div>`;
  if (ig.error) return `<p class="adminnote">${esc(ig.error)}</p>`;
  const a = ig.account || {}, t = ig.account30 || {}, pa = ig.prevAccount || {}, p = ig.posts || {}, pp = ig.prevPosts || {};
  let h = `<div class="stiles six">
    ${tile('Followers', nK(a.followers), `following ${n0(a.following)} · ${n0(a.media)} posts`, 'pink')}
    ${tile('Accounts reached', nK(t.reach), delta(t.reach, pa.reach), 'lav')}
    ${tile('Views', nK(t.views), delta(t.views, pa.views), 'butter')}
    ${tile('Accounts engaged', nK(t.accounts_engaged), delta(t.accounts_engaged, pa.accounts_engaged), 'sage')}
    ${tile('Profile visits', nK(t.profile_views), delta(t.profile_views, pa.profile_views), 'peach')}
    ${tile('Website taps', nK(t.website_clicks), delta(t.website_clicks, pa.website_clicks), 'sky')}</div>`;
  h += `<div class="stiles six">
    ${tile('Posts published', n0(p.posts), delta(p.posts, pp.posts), 'bg')}
    ${tile('Avg reach per post', nK(p.avgReach), delta(p.avgReach, pp.avgReach), 'bg')}
    ${tile('Engagement rate', pct(p.engagementRate), 'interactions ÷ reach · ' + delta(p.engagementRate, pp.engagementRate), 'bg')}
    ${tile('Interactions', nK(p.interactions), `♥ ${n0(p.likes)} · 💬 ${n0(p.comments)}`, 'bg')}
    ${tile('Saves', nK(p.saves), delta(p.saves, pp.saves), 'bg')}
    ${tile('Shares', nK(p.shares), delta(p.shares, pp.shares), 'bg')}</div>`;
  if (ig.accountNote) h += `<p class="note">${esc(ig.accountNote)}</p>`;
  const F = ig.formats || [];
  const ftbl = F.length ? `<table class="stbl stack"><thead><tr><th>Format</th><th class="n">Posts</th><th class="n">Avg reach</th><th class="n">Avg views</th><th class="n">Avg interactions</th><th class="n">Engagement</th><th class="n">Avg saves</th><th class="n">Avg shares</th></tr></thead><tbody>${F.map(f => `<tr><td data-l="Format"><b>${esc(f.format.toLowerCase())}</b></td><td class="n" data-l="Posts">${f.posts}</td><td class="n" data-l="Avg reach">${n0(f.avgReach)}</td><td class="n" data-l="Avg views">${n0(f.avgViews)}</td><td class="n" data-l="Avg interactions">${n0(f.avgInteractions)}</td><td class="n" data-l="Engagement">${pct(f.engagementRate)}</td><td class="n" data-l="Avg saves">${n0(f.avgSaves)}</td><td class="n" data-l="Avg shares">${n0(f.avgShares)}</td></tr>`).join('')}</tbody></table>` : '<p class="sempty">No posts in this period.</p>';
  h += panel('What works, by format', ftbl);
  const wk = ig.weekdays || [], wmax = Math.max(1, ...wk.map(x => x.avgReach));
  h += `<div class="sgrid2">${panel('Reach and new followers per day', ig.daily && ig.daily.length ? dbars(ig.daily, 'reach', null, 'lav', 'Reach') + '<div style="height:14px"></div>' + dbars(ig.daily, 'follows', null, 'pink', 'New followers') : '<p class="sempty">Daily insights aren’t available yet.</p>', 'Top: accounts reached · bottom: new followers (last 30 days at most)')}${panel('Best day to post', `<div class="vbars" style="height:190px">${wk.map(x => `<div><em>${x.posts ? nK(x.avgReach) : ''}</em><i style="height:${Math.round(x.avgReach / wmax * 130)}px;background:var(--butter)"></i>${x.day}<small>${x.posts || ''}</small></div>`).join('')}</div>`, 'Average reach of posts published on each day (small number: posts)')}</div>`;
  const allTop = ig.top || [], top = AN.showAll ? allTop : allTop.slice(0, 6);
  h += panel(`Top posts this period${allTop.length ? ' · ' + allTop.length + ' posts' : ''}`, top.length ? `<div class="iggrid">${top.map(p => `<a class="igpost" href="${esc(p.permalink)}" target="_blank" rel="noopener">${P.igImg(p)}<span class="igstats"><b>${esc((p.type || '').toLowerCase())} · ${esc(fdt(String(p.time).slice(0, 10)))}</b><small>reach ${n0(p.reach)} · ${n0(p.interactions)} interactions · ${pct(p.er)}</small><small>♥ ${n0(p.likes)} · 💬 ${n0(p.comments)} · saves ${n0(p.saves)} · shares ${n0(p.shares)}</small></span></a>`).join('')}</div>${allTop.length > 6 ? `<p style="margin:14px 0 0"><button type="button" class="sbtn ghost" data-an="allposts">${AN.showAll ? 'Show top 6' : 'Show all ' + allTop.length + ' posts'}</button></p>` : ''}` : '<p class="sempty">No posts in this period.</p>', 'Ranked by likes + comments + saves + shares');
  if (ig.errors && ig.errors.length) h += `<p class="adminnote">${esc(ig.errors.join(' · '))}</p>`;
  return h;
}

function acctPicker(ad) {
  if (!AN.accts) loadAccts();
  const L = (AN.accts && AN.accts.accounts) || [], cur = ad.account || '', def = ad.default || (AN.accts && AN.accts.default) || '';
  const opts = L.slice();
  if (cur && !opts.some(x => x.id === cur)) opts.unshift({ id: cur, name: cur.replace('act_', '') });
  const lab = x => `${x.name}${x.id === def ? ' (default)' : ''} · ${x.id.replace('act_', '')}`;
  const sel = opts.length ? `<select data-an="act" aria-label="Ad account"><option value=""${AN.act ? '' : ' selected'}>Default${def ? ' · ' + esc(def.replace('act_', '')) : ''}</option>${opts.map(x => `<option value="${esc(x.id)}"${AN.act === x.id ? ' selected' : ''}>${esc(lab(x))}</option>`).join('')}</select>` : `<span class="note">${AN.accts && AN.accts.loading ? 'Loading ad accounts…' : 'No other ad accounts shared with Studio.'}</span>`;
  const name = (opts.find(x => x.id === cur) || {}).name;
  const IG = ad.igAccounts || [], m = v => money(v, ad.currency), cur2 = ad.ig || 'all';
  const igName = x => x.name || 'Instagram account ' + x.id;
  const igSel = IG.length ? `<label class="anig"><span>Instagram account</span><select data-an="ig" aria-label="Instagram account"><option value="all"${cur2 === 'all' ? ' selected' : ''}>All accounts in this ad account</option>${IG.map(x => `<option value="${esc(x.id)}"${cur2 === x.id ? ' selected' : ''}>${esc(igName(x))} · ${esc(m(x.spend))} · ${x.ads} ad${x.ads === 1 ? '' : 's'}</option>`).join('')}</select></label>` : '';
  const shownIG = cur2 === 'all' ? 'all Instagram accounts' : igName(IG.find(x => x.id === cur2) || { id: cur2 });
  return `<div class="spanel anacct"><div><h2>Ad account</h2><p class="note" style="margin:0">Showing <b>${esc(name || cur.replace('act_', '') || 'none')}</b>${cur ? ' · ' + esc(cur.replace('act_', '')) : ''}. Numbers below are for <b>${esc(shownIG)}</b> in this ad account.${AN.accts && AN.accts.error ? ' ' + esc(AN.accts.error) : ''}</p></div><div class="anpick">${igSel}<label class="anig"><span>Ad account</span>${sel}</label></div></div>`;
}

function anAds(d) {
  const ad = d.ads || {};
  return acctPicker(ad) + anAdsBody(ad);
}
function anAdsBody(ad) {
  if (!ad.configured) return `<div class="spanel"><h2>Connect Aftermorphe’s ad account</h2><ol class="ansteps"><li>In Meta Business Settings → <b>Ad accounts</b>, open Aftermorphe’s ad account and choose <b>Assign people / partners</b>; give the <b>AuditReader</b> system user <b>View performance</b>.</li><li>Make sure the system user’s token includes <b>ads_read</b>.</li><li>In Studio → <b>Connections → API keys → Meta</b>, paste the ad account’s number (without “act_”) into <b>Aftermorphe’s own ad account ID</b> and save.</li></ol><button type="button" class="sbtn" data-cat-go="keys:meta">Open Meta settings</button></div>`;
  if (ad.error) return `<p class="adminnote">Meta Ads: ${esc(ad.error)}</p>`;
  const own = (ad.igAccounts || []).find(x => x.id === ad.ig);
  if (ad.ig && ad.ig === ad.own && own && !own.ads) {
    const others = (ad.igAccounts || []).filter(x => x.id !== ad.ig && x.ads);
    return `<div class="spanel"><h2>No ads for ${esc(own.name || 'this account')} yet</h2><p style="margin:0;max-width:70ch">${esc(own.name || 'This Instagram account')} has no ads in this ad account in the last ${AN.days} days.${others.length ? ` The ads here run as other Instagram accounts (${esc(others.map(x => x.name || x.id).join(', '))}); pick one in <b>Instagram account</b> above to see them.` : ''}</p></div>`;
  }
  const t = ad.totals || {}, p = ad.prev || {}, c = ad.currency, m = v => money(v, c), rt = ad.resultType || 'Results';
  let h = `<div class="stiles six">
    ${tile('Amount spent', m(t.spend), delta(t.spend, p.spend, true), 'peach')}
    ${tile('Impressions', nK(t.impressions), delta(t.impressions, p.impressions), 'lav')}
    ${tile('Reach', nK(t.reach), 'summed across ads · frequency ' + (+t.frequency || 0).toFixed(2), 'butter')}
    ${tile('Link clicks', nK(t.clicks), 'CTR ' + pct(t.ctr, 2) + ' · ' + delta(t.clicks, p.clicks), 'sky')}
    ${tile(esc(rt), n0(t.results), (t.results ? m(t.costPerResult) + ' each · ' : '') + delta(t.results, p.results), 'sage')}
    ${tile(t.revenue > 0 ? 'ROAS' : 'CPM', t.revenue > 0 ? (+t.roas).toFixed(2) + 'x' : m(t.cpm), t.revenue > 0 ? m(t.revenue) + ' revenue' : 'cost per 1,000 impressions · CPC ' + m(t.cpc), 'pink')}</div>`;
  h += panel('Spend per day', dbars(ad.daily, 'spend', m, 'peach', 'Spend'));
  const C = ad.campaigns || [];
  h += panel('Campaigns', C.length ? `<table class="stbl stack"><thead><tr><th>Campaign</th><th class="n">Spend</th><th class="n">Impressions</th><th class="n">Clicks</th><th class="n">CTR</th><th class="n">${esc(rt)}</th><th class="n">Cost each</th></tr></thead><tbody>${C.map(x => `<tr><td data-l="Campaign"><b>${esc(x.name)}</b></td><td class="n" data-l="Spend">${m(x.spend)}</td><td class="n" data-l="Impressions">${n0(x.impressions)}</td><td class="n" data-l="Clicks">${n0(x.clicks)}</td><td class="n" data-l="CTR">${pct(x.ctr, 2)}</td><td class="n" data-l="${esc(rt)}">${n0(x.results)}</td><td class="n" data-l="Cost each">${x.results ? m(x.costPerResult) : '—'}</td></tr>`).join('')}</tbody></table>` : '<p class="sempty">No ad spend in this period.</p>');
  const A = ad.topAds || [];
  if (A.length) h += panel('Top ads by spend', `<table class="stbl stack"><thead><tr><th>Ad</th><th class="n">Spend</th><th class="n">Impressions</th><th class="n">CTR</th><th class="n">Results</th><th class="n">Cost each</th></tr></thead><tbody>${A.map(x => `<tr><td data-l="Ad"><span class="anad">${x.thumb ? `<img src="${esc(x.thumb)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : ''}<span><b>${esc(x.name)}</b><small>${esc(x.campaign || '')}</small></span></span></td><td class="n" data-l="Spend">${m(x.spend)}</td><td class="n" data-l="Impressions">${n0(x.impressions)}</td><td class="n" data-l="CTR">${pct(x.ctr, 2)}</td><td class="n" data-l="Results">${n0(x.results)} <small>${esc(x.resultType || '')}</small></td><td class="n" data-l="Cost each">${x.results ? m(x.costPerResult) : '—'}</td></tr>`).join('')}</tbody></table>`);
  if (ad.notes && ad.notes.length) h += `<p class="note">${esc(ad.notes.join(' · '))}</p>`;
  return h;
}

function anWeb(d) {
  const w = d.website || {}, t = w.totals || {}, p = w.prev || {};
  let h = `<div class="stiles six">
    ${tile('Visitors', nK(t.visitors), delta(t.visitors, p.visitors), 'sky')}
    ${tile('Page views', nK(t.views), delta(t.views, p.views), 'lav')}
    ${tile('Sessions', nK(t.sessions), (+t.viewsPerSession || 0).toFixed(1) + ' pages per session', 'butter')}
    ${tile('New visitors', nK(t.newVisitors), n0(t.returning) + ' returning', 'sage')}
    ${tile('Bounce rate', t.sessions ? pct(t.bounceRate, 0) : '—', 'left after one page · ' + delta(t.bounceRate, p.bounceRate, true), 'peach')}
    ${tile('Time on page', t.avgTimeSec ? secs(t.avgTimeSec) : '—', delta(t.avgTimeSec, p.avgTimeSec), 'pink')}</div>`;
  if (w.error) h += `<p class="adminnote">${esc(w.error)}</p>`;
  h += panel('Visitors per day', dbars(w.daily, 'visitors', null, 'sky', 'Visitors') + '<div style="height:14px"></div>' + dbars(w.daily, 'views', null, 'lav', 'Page views'), 'Top: visitors · bottom: page views');
  h += `<div class="sgrid2">${panel('Where visits come from', hbars(w.sources, null, 'sky'), 'Sessions by referring site or UTM source')}${panel('Top pages', hbars((w.pages || []).map(x => ({ name: x.name === '/' ? 'Home page' : x.name.replace(/^\/guides\//, 'Guide: '), value: x.value })), null, 'lav'), 'Page views')}</div>`;
  const hrs = w.hours || [], hmax = Math.max(1, ...hrs);
  h += `<div class="sgrid2">${panel('When people visit (India time)', `<div class="dbars hrs">${hrs.map((v, i) => `<i style="height:${v ? Math.max(3, Math.round(v / hmax * 100)) : 0}%;background:var(--butter)" title="${String(i).padStart(2, '0')}:00 — ${n0(v)} views"></i>`).join('')}</div><div class="dbax"><span>00:00</span><span>12:00</span><span>23:00</span></div>`)}${panel('Devices', hbars(w.devices, null, 'sage'), 'Visitors')}</div>`;
  if (w.campaigns && w.campaigns.length) h += panel('UTM campaigns', hbars(w.campaigns, null, 'peach'), 'Sessions from links tagged with utm_campaign');
  h += `<p class="note">${esc(w.tracking || '')} Add <code>?utm_source=instagram&amp;utm_campaign=…</code> to links in bios, stories and ads to see them here.</p>`;
  return h;
}

// =====================================================================
// Expenses
// =====================================================================
const EX = { cur: 'INR', range: '6m', data: null, err: '', loading: false, sig: '', cat: '' };
try { EX.cur = localStorage.getItem('am-excur') || 'INR'; EX.range = localStorage.getItem('am-exrange') || '6m'; } catch (_) { }
const ymd = d => d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
function rangeFrom(r) {
  const t = new Date();
  if (r === 'month') return ymd(new Date(t.getFullYear(), t.getMonth(), 1));
  if (r === '3m') return ymd(new Date(t.getFullYear(), t.getMonth() - 2, 1));
  if (r === 'year') return ymd(new Date(t.getFullYear(), 0, 1));
  if (r === 'all') return '2024-01-01';
  return ymd(new Date(t.getFullYear(), t.getMonth() - 5, 1));
}
const expSig = () => (P.D().expenses || []).map(x => x._id + ':' + x.amount + ':' + x.date + ':' + x.currency + ':' + x.repeat).join('|') + '#' + (P.D().gens || []).length;

async function loadEX() {
  if (EX.loading) return; EX.loading = true; EX.sig = expSig();
  try { EX.data = await api('GET', '/api/expenses?from=' + rangeFrom(EX.range)); EX.err = ''; } catch (e) { EX.err = e.message; }
  EX.loading = false; if (P.page() === 'expenses') render();
}

function pExpenses() {
  if ((!EX.data && !EX.err) || (!EX.loading && EX.data && EX.sig !== expSig())) loadEX();
  const c = EX.cur, k = c === 'INR' ? 'inr' : 'usd', m = v => c === 'INR' ? inr(v, Math.abs(v) < 100 ? 2 : 0) : usd(v), o = v => c === 'INR' ? usd(v) : inr(v);
  const ok = c === 'INR' ? 'usd' : 'inr';
  const btns = seg('cur', c, [['INR', '₹ INR'], ['USD', '$ USD']], 'Currency') +
    `<label class="anrange"><span class="sr">Period</span><select data-an="range">${[['month', 'This month'], ['3m', 'Last 3 months'], ['6m', 'Last 6 months'], ['year', 'This year'], ['all', 'All time']].map(([v, l]) => `<option value="${v}"${EX.range === v ? ' selected' : ''}>${l}</option>`).join('')}</select></label>` +
    P.newBtn('expenses', 'Add expense');
  let h = hd('Internal', 'expenses', 'API and running costs. Dollar costs are converted at that day’s USD→INR rate; switch the currency to see every total in the other one.', btns);
  if (EX.err) return h + `<div class="spanel"><p>${esc(EX.err)}</p></div>`;
  const d = EX.data;
  if (!d) return h + '<p class="sempty">Adding up costs…</p>';
  const T = d.totals || {}, tot = T[k], mtd = c === 'INR' ? T.mtdInr : T.mtdUsd, per = c === 'INR' ? T.perDayInr : T.perDayUsd;
  const apiCost = (d.byCategory || []).find(g => g.name === 'AI & APIs');
  h += `<div class="stiles">
    ${tile('Total spent', m(tot), `${fdt(d.from)} – ${fdt(d.to)} · ${o(T[ok])}`, 'pink')}
    ${tile('This month so far', m(mtd), 'about ' + m(per) + ' a day across the period', 'lav')}
    ${tile('AI & API costs', m(apiCost ? apiCost[k] : 0), apiCost ? apiCost.count + ' charges · ' + o(apiCost[ok]) : 'none in this period', 'butter')}
    ${tile('USD → INR today', '₹' + (+d.rate || 0).toFixed(2), d.rateEstimated ? 'estimated (rates unavailable)' : 'for $1 · daily reference rate', 'sage')}</div>`;
  if (d.rateNote) h += `<p class="adminnote">${esc(d.rateNote)}</p>`;
  const M = d.months || [], mmax = Math.max(1, ...M.map(x => x[k]));
  h += `<div class="sgrid2">${panel('Spend by month', `<div class="vbars">${M.map(x => `<div><em>${x[k] ? m(x[k]) : ''}</em><i style="height:${Math.round(x[k] / mmax * 170)}px"></i>${esc(mon(x.name))}</div>`).join('')}</div>`, c === 'INR' ? 'In rupees, each dollar cost at its own day’s rate' : 'In dollars; rupee costs converted at their day’s rate')}${panel('By category', hbars((d.byCategory || []).map(g => ({ name: g.name, value: g[k] })), x => m(x.value), 'peach'))}</div>`;
  const D30 = (d.daily || []).map(x => ({ day: x.name, v: x[k] }));
  h += `<div class="sgrid2">${panel('Last 30 days', dbars(D30, 'v', m, 'pink', 'Spend'))}${panel('Image generation, by model', hbars((d.byModel || []).map(g => ({ name: g.name || '—', value: g[k], count: g.count })), x => m(x.value) + ` · ${x.count}`, 'lav'), d.director && d.director.runs ? `Creative director: ${n0(d.director.runs)} runs, ${n0(d.director.input)} input + ${n0(d.director.output)} output tokens (billed by OpenAI on top; not priced here)` : 'Logged automatically from Generate')}</div>`;
  h += `<div class="sgrid2">${panel('By client', hbars((d.byClient || []).map(g => ({ name: g.name === '—' ? 'Aftermorphe (internal)' : g.name, value: g[k] })), x => m(x.value), 'sky'))}${panel('By vendor', hbars((d.byVendor || []).map(g => ({ name: g.name, value: g[k] })), x => m(x.value), 'sage'))}</div>`;
  const cats = [...new Set((d.items || []).map(i => i.category))];
  const rows = (d.items || []).filter(i => !EX.cat || i.category === EX.cat);
  const tbl = rows.length ? `<table class="stbl stack"><thead><tr><th>Date</th><th>Expense</th><th>Category</th><th>Vendor · model</th><th>Client</th><th class="n">Paid</th><th class="n">Rate</th><th class="n">${c}</th><th></th></tr></thead><tbody>${rows.map(i => `<tr><td data-l="Date">${esc(fdt(i.date))}</td><td data-l="Expense"><b>${esc(i.title || '(untitled)')}</b>${i.auto ? ' ' + pill('auto', 'bg') : ''}${i.repeat ? ' ' + pill(i.repeat, 'butter') : ''}${i.images ? `<small> · ${n0(i.images)} image${i.images === 1 ? '' : 's'}</small>` : ''}</td><td data-l="Category">${esc(i.category)}</td><td data-l="Vendor">${esc([i.vendor, i.model].filter(Boolean).join(' · ') || '—')}</td><td data-l="Client">${esc(i.client || '—')}</td><td class="n" data-l="Paid">${i.currency === 'USD' ? usd(i.amount, i.amount < 1 ? 3 : 2) : inr(i.amount, 2)}</td><td class="n" data-l="Rate">₹${(+i.rate || 0).toFixed(2)}</td><td class="n" data-l="${c}"><b>${c === 'INR' ? inr(i.inr, 2) : usd(i.usd, i.usd < 1 ? 3 : 2)}</b></td><td class="n">${i.id ? `<button type="button" class="sm" data-pa="edit" data-k="expenses" data-id="${esc(i.id)}">Edit</button>` : ''}</td></tr>`).join('')}</tbody></table>${d.truncated ? '<p class="note">Showing the latest 600 entries.</p>' : ''}` : '<p class="sempty">No expenses in this period. Image generations appear here automatically; add subscriptions, hosting and other costs with “Add expense”.</p>';
  h += `<div class="spanel"><div class="anhead"><h2>All expenses</h2>${cats.length > 1 ? `<select data-an="cat" aria-label="Category"><option value="">All categories</option>${cats.map(x => `<option${EX.cat === x ? ' selected' : ''}>${esc(x)}</option>`).join('')}</select>` : ''}</div>${tbl}</div>`;
  h += `<p class="note">Rates: ${esc(d.rateSource || '')}. Weekends and holidays use the previous working day’s rate. Monthly and yearly expenses repeat from their start date.</p>`;
  return h;
}

// ---------- events ----------
document.addEventListener('click', e => {
  const b = e.target.closest('button[data-an]'); if (!b) return;
  const a = b.dataset.an, v = b.dataset.v;
  if (a === 'days') { AN.days = +v; try { localStorage.setItem('am-an-days', v); } catch (_) { } return AN.data[anKey()] ? render() : loadAN(); }
  if (a === 'tab') { AN.tab = v; try { localStorage.setItem('am-an-tab', v); } catch (_) { } return render(); }
  if (a === 'refresh') { if (AN.tab === 'ads') loadAccts(); return loadAN(true); }
  if (a === 'allposts') { AN.showAll = !AN.showAll; return render(); }
  if (a === 'cur') { EX.cur = v; try { localStorage.setItem('am-excur', v); } catch (_) { } return render(); }
});
document.addEventListener('change', e => {
  const s = e.target.closest('select[data-an]'); if (!s) return;
  if (s.dataset.an === 'range') { EX.range = s.value; try { localStorage.setItem('am-exrange', s.value); } catch (_) { } EX.data = null; return loadEX(); }
  if (s.dataset.an === 'cat') { EX.cat = s.value; render(); }
  if (s.dataset.an === 'act') { AN.act = s.value; AN.ig = ''; try { localStorage.setItem('am-an-act', s.value); localStorage.setItem('am-an-ig', ''); } catch (_) { } return AN.data[anKey()] ? render() : loadAN(); }
  if (s.dataset.an === 'ig') { AN.ig = s.value; try { localStorage.setItem('am-an-ig', s.value); } catch (_) { } return AN.data[anKey()] ? render() : loadAN(); }
});

window.AMC.pages.analytics = pAnalytics;
window.AMC.pages.expenses = pExpenses;
})();
