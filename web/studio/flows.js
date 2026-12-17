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
const FL = { zoom: 1, list: null, blocks: null, info: {}, view: 'list', tab: 'flows', rec: null, g: null, sel: '', selEdge: -1, dirty: false, saving: false, running: false, runs: null, showRuns: false, lastRun: null, del: '', check: '', tpl: false, focusKey: '', hook: '',
  ob: null, obFilter: 'Draft', obSel: new Set(), obOpen: '', obBusy: false, set: null, setBusy: false };
const ERR_ROUTE = 'Send to the error output';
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
  link: '<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1"/><path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/>',
  table: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 10h18M3 15h18M9 4v16"/>',
  globe: '<circle cx="12" cy="12" r="8.5"/><path d="M3.5 12h17M12 3.5c2.5 2.5 3.5 5.5 3.5 8.5s-1 6-3.5 8.5c-2.5-2.5-3.5-5.5-3.5-8.5s1-6 3.5-8.5z"/>',
  code: '<path d="M8 8l-4 4 4 4M16 8l4 4-4 4M13.5 5l-3 14"/>',
  branch: '<circle cx="6" cy="5" r="2"/><circle cx="6" cy="19" r="2"/><circle cx="18" cy="9" r="2"/><path d="M6 7v10M18 11c0 4-6 3-11.5 6.5"/>',
  edit: '<path d="M4 20h4L19 9l-4-4L4 16z"/><path d="M13.5 6.5l4 4"/>',
  sort: '<path d="M7 4v16M4 17l3 3 3-3M17 20V4M14 7l3-3 3 3"/>',
  shield: '<path d="M12 3l7 3v5c0 5-3 8.5-7 10-4-1.5-7-5-7-10V6z"/><path d="M9 12l2 2 4-4"/>',
  phone: '<path d="M6 3h3l2 5-2.5 1.5a11 11 0 0 0 6 6L16 13l5 2v3a3 3 0 0 1-3 3A16 16 0 0 1 3 6a3 3 0 0 1 3-3z"/>',
  target: '<circle cx="12" cy="12" r="8.5"/><circle cx="12" cy="12" r="5"/><circle cx="12" cy="12" r="1.5"/>',
  image: '<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="10" r="2"/><path d="M21 16l-5-5-9 9"/>',
  chat: '<path d="M4 18l1.5-4A7.5 7.5 0 1 1 9 18.5z"/>',
  bell: '<path d="M6 16V11a6 6 0 0 1 12 0v5l2 2H4z"/><path d="M10 20a2 2 0 0 0 4 0"/>',
  gear: '<circle cx="12" cy="12" r="3"/><path d="M12 2.5v3M12 18.5v3M2.5 12h3M18.5 12h3M5.3 5.3l2.1 2.1M16.6 16.6l2.1 2.1M5.3 18.7l2.1-2.1M16.6 7.4l2.1-2.1"/>',
};
const ic = n => `<svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">${ICON[n] || ''}</svg>`;
const blk = t => (FL.blocks || []).find(b => b.type === t) || { name: t, fields: [], color: 'bg', icon: '' };
const uid = () => 'n' + Math.random().toString(36).slice(2, 8);
const fieldsOf = n => (blk(n.type).fields || []).concat(blk(n.type).trigger ? [] : (FL.info.common || []));
const cfgv = (n, k) => { const v = (n.cfg || {})[k]; if (v !== undefined && v !== '' && v !== null) return v; const f = fieldsOf(n).find(x => x.key === k); return f ? f.default : undefined; };
// portsOf mirrors the server: named outputs, Route-by-value's values, and
// an error output when the block sends failures there.
function portsOf(n) {
  const b = blk(n.type); let ps;
  if (n.type === 'switch') { ps = String(cfgv(n, 'values') || '').split(',').map(x => x.trim()).filter(Boolean); ps.push('other'); }
  else ps = (b.ports && b.ports.length) ? b.ports.slice() : [''];
  if (!b.trigger && cfgv(n, 'onError') === ERR_ROUTE) ps.push('error');
  return ps;
}
const PORT_TONE = { found: 'ok', risky: 'mid', 'not found': 'bad', valid: 'ok', yes: 'ok', HOT: 'ok', review: 'mid', WARM: 'mid', invalid: 'bad', no: 'bad', error: 'bad', COLD: 'bad' };
const portLabel = p => p === '' ? '' : p === 'yes' ? 'Yes' : p === 'no' ? 'No' : p === 'other' ? 'Other' : p === 'error' ? 'Error' : p.charAt(0).toUpperCase() + p.slice(1);

// ---------------- templates ----------------
const TPL = [
  { name: 'US brands running Meta ads', blurb: 'The US version: small US brands (1k–50k Instagram followers) with several Meta ads live in your niches → their website → the founder’s verified email (AnyMail Finder, then Findymail, then LeadMagic) → an icebreaker about their ads → your sheet → “Email them (US)” drafts that go out in US business hours with your US postal address.', icon: 'chart', color: 'sky',
    seed: { tab: 'Niches', headers: ['Niche', 'Country', 'Status', 'Last run'], rows: [['Skincare', 'US', 'run'], ['Supplements', 'US', 'run'], ['Fitness', 'US', 'run'], ['Coffee', 'US', ''], ['Pet food', 'US', ''], ['Candles', 'US', '']] },
    g: { nodes: [
      { id: 'a', type: 'trigger.schedule', x: 40, y: 40, cfg: { mode: 'On days', days: ['Mon', 'Wed', 'Fri'], time: '20:00' } },
      { id: 'b', type: 'sheets.read', x: 310, y: 40, cfg: { sheet: '', tab: 'Niches', rules: 'Status | equals | run', max: 6 } },
      { id: 'c', type: 'apify.run', x: 580, y: 40, cfg: { actor: 'automation-lab/facebook-ads-library', max: 300, input: '{"searchQueries": ["{{Niche}}"], "country": "US", "activeStatus": "active", "maxAds": 200, "includeAdDetails": true, "sortBy": "impressions"}' } },
      { id: 'd', type: 'set', x: 850, y: 40, cfg: { fields: 'brand = {{pageName}}\ninstagram = {{adDetails.advertiser.instagramUsername}}\nigFollowers = {{adDetails.advertiser.instagramFollowers}}\nwebsite = {{linkUrl}}\ndomain = {{linkUrl | domain}}' } },
      { id: 'e', type: 'group', x: 40, y: 270, cfg: { by: '{{pageId}}', count: 'adsRunning', min: 'startDate', max: 'startDate', list: 'bodyText' } },
      { id: 'f', type: 'set', x: 310, y: 270, cfg: { fields: 'daysAdvertising = {{firstStartDate | days_since}}\nadLibrary = https://www.facebook.com/ads/library/?active_status=active&ad_type=all&country=US&view_all_page_id={{pageId}}' } },
      { id: 'g', type: 'filter', x: 580, y: 270, cfg: { rules: 'igFollowers | at least | 1000\nigFollowers | at most | 50000\nadsRunning | at least | 3\ndomain | is not empty |\ndomain | is not one of | facebook.com, instagram.com, fb.me, wa.me, linktr.ee, bit.ly, amazon.com, apps.apple.com, play.google.com' } },
      { id: 'h', type: 'dedupe', x: 850, y: 270, cfg: { key: '{{domain}}', leads: true } },
      { id: 'i', type: 'email.find', x: 40, y: 500, cfg: { domain: '{{domain}}', services: 'anymailfinder, findymail, leadmagic', category: 'ceo', use: true, max: 40 } },
      { id: 'j', type: 'web.crawl', x: 310, y: 500, cfg: { field: 'website', pages: 2 } },
      { id: 'k', type: 'ai.write', x: 580, y: 500, cfg: { field: 'icebreaker', prompt: 'Write a cold-email icebreaker to {{dmName}} ({{dmTitle}}), at {{brand}}, a US {{Niche}} brand with {{igFollowers}} Instagram followers.\n\nThey have {{adsRunning}} Meta ads live and have been advertising for about {{daysAdvertising}} days. Some ad copy: {{bodyTexts | join: / | truncate: 900}}\nTheir site: {{siteTitle}}. {{siteDescription}} {{siteText | truncate: 1500}}\n\nRules: 3–4 short sentences in plain American English. Mention one specific detail from their ads or site, note that they are investing in ads consistently, and lead into one idea to get more sales from that spend (creatives, landing page or retargeting). No flattery, no emojis, no greeting, no sign-off.' } },
      { id: 'l', type: 'sheets.write', x: 850, y: 500, cfg: { sheet: '', tab: 'US brands', key: 'Key', columns: 'Key = {{domain}}\nBrand = {{brand}}\nNiche = {{Niche}}\nName = {{dmName}}\nTitle = {{dmTitle}}\nEmail = {{email}}\nFound by = {{dmSource}}\nInstagram = {{instagram}}\nFollowers = {{igFollowers}}\nActive ads = {{adsRunning}}\nAdvertising for (days) = {{daysAdvertising}}\nWebsite = {{website}}\nIcebreaker = {{icebreaker}}\nAd Library = {{adLibrary}}\nUpdated = {{now}}' } },
      { id: 'm', type: 'email.send.us', x: 580, y: 730, cfg: { mode: 'Draft (Outbox)', subject: 'Your {{brand}} ads\nQuick idea for {{brand}}', body: 'Hi {{firstName | default: there}},\n\n{{icebreaker}}\n\nWould a short teardown of your current ads be useful? Happy to send it over.' } },
      { id: 'n', type: 'lead.add', x: 850, y: 730, cfg: { service: 'Meta ads (US)', temp: 'Warm', tags: 'us, meta-ads, {{Niche}}', notes: '{{dmName}}, {{dmTitle}}. {{adsRunning}} Meta ads live, ~{{daysAdvertising}} days, {{igFollowers}} IG followers.\nAd Library: {{adLibrary}}\n\n{{icebreaker}}', map: 'name = {{dmName | default: brand}}\ncompany = {{brand}}\nemail = {{email}}\nwebsite = {{website}}\ninstagram = {{instagram}}' } },
      { id: 'o', type: 'sheets.write', x: 310, y: 730, cfg: { sheet: '', tab: 'US no email', columns: 'Key = {{domain}}\nBrand = {{brand}}\nNiche = {{Niche}}\nInstagram = https://instagram.com/{{instagram}}\nFollowers = {{igFollowers}}\nActive ads = {{adsRunning}}\nWebsite = {{website}}\nResult = {{dmStatus | default: not found}} {{dmEmail}}\nAd Library = {{adLibrary}}\nUpdated = {{now}}' } },
      { id: 'q', type: 'sheets.write', x: 40, y: 960, cfg: { sheet: '', tab: 'Niches', mode: 'Update the row it came from', columns: 'Status = done\nLast run = {{now}}' } },
      { id: 'r', type: 'email.me', x: 850, y: 960, cfg: { subject: '{{count}} US brands drafted', intro: 'Check them in Workflows → Outbox (they send in US business hours once approved):', each: '{{brand}} · {{dmName}} ({{dmTitle}}) · {{email}} · {{adsRunning}} ads' } }],
      edges: [{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }, { from: 'b', to: 'q' }, { from: 'c', to: 'd' }, { from: 'd', to: 'e' }, { from: 'e', to: 'f' }, { from: 'f', to: 'g' }, { from: 'g', to: 'h' }, { from: 'h', to: 'i' },
        { from: 'i', port: 'valid', to: 'j' }, { from: 'j', to: 'k' }, { from: 'k', to: 'l' }, { from: 'l', to: 'm' }, { from: 'm', to: 'n' }, { from: 'n', to: 'r' },
        { from: 'i', port: 'risky', to: 'o' }, { from: 'i', port: 'not found', to: 'o' }] } },
  { name: 'Brands running Meta ads', blurb: 'Finds small brands (100–10k Instagram followers) that keep running Meta ads in your niches: scrapes the Meta Ad Library through Apify, groups ads by brand, keeps those with several ads live, reads their website, checks emails, writes an icebreaker about their ads, saves everything to your sheet and drafts emails in the Outbox.', icon: 'chart', color: 'peach',
    seed: { tab: 'Niches', headers: ['Niche', 'Country', 'Status', 'Last run'], rows: [['Skincare', 'IN', 'run'], ['Food', 'IN', 'run'], ['Gym', 'IN', 'run'], ['Supplements', 'IN', ''], ['Bakery', 'IN', ''], ['Fashion', 'IN', '']] },
    g: { nodes: [
      { id: 'a', type: 'trigger.schedule', x: 40, y: 40, cfg: { mode: 'On days', days: ['Mon', 'Wed', 'Fri'], time: '09:00' } },
      { id: 'b', type: 'sheets.read', x: 310, y: 40, cfg: { sheet: '', tab: 'Niches', rules: 'Status | equals | run', max: 6 } },
      { id: 'c', type: 'apify.run', x: 580, y: 40, cfg: { actor: 'automation-lab/facebook-ads-library', max: 300, input: '{"searchQueries": ["{{Niche}}"], "country": "{{Country | default: IN}}", "activeStatus": "active", "maxAds": 200, "includeAdDetails": true, "sortBy": "impressions"}' } },
      { id: 'd', type: 'set', x: 850, y: 40, cfg: { fields: 'brand = {{pageName}}\ninstagram = {{adDetails.advertiser.instagramUsername}}\nigFollowers = {{adDetails.advertiser.instagramFollowers}}\nwebsite = {{linkUrl}}\ndomain = {{linkUrl | domain}}' } },
      { id: 'e', type: 'group', x: 40, y: 270, cfg: { by: '{{pageId}}', count: 'adsRunning', min: 'startDate', max: 'startDate', list: 'bodyText' } },
      { id: 'f', type: 'set', x: 310, y: 270, cfg: { fields: 'daysAdvertising = {{firstStartDate | days_since}}\nadLibrary = https://www.facebook.com/ads/library/?active_status=active&ad_type=all&country={{Country | default: IN}}&view_all_page_id={{pageId}}' } },
      { id: 'g', type: 'filter', x: 580, y: 270, cfg: { rules: 'igFollowers | at least | 100\nigFollowers | at most | 10000\nadsRunning | at least | 3' } },
      { id: 'h', type: 'dedupe', x: 850, y: 270, cfg: { key: '{{pageId}}', leads: true } },
      { id: 'i', type: 'if', x: 40, y: 500, cfg: { rules: 'domain | is not empty |\ndomain | is not one of | facebook.com, instagram.com, fb.me, wa.me, whatsapp.com, api.whatsapp.com, linktr.ee, bit.ly, play.google.com, apps.apple.com' } },
      { id: 'j', type: 'web.crawl', x: 310, y: 500, cfg: { field: 'website', pages: 3 } },
      { id: 'k', type: 'email.validate', x: 580, y: 500, cfg: { field: 'email', siteField: 'website' } },
      { id: 'l', type: 'ai.write', x: 850, y: 500, cfg: { field: 'icebreaker', prompt: 'Write a cold-email icebreaker to the founder of {{brand}}, a small {{Niche}} brand with {{igFollowers}} Instagram followers.\n\nWhat we know: they have {{adsRunning}} Meta ads running right now and have been advertising for about {{daysAdvertising}} days. Some of their ad copy: {{bodyTexts | join: / | truncate: 900}}\nTheir website says: {{siteTitle}}. {{siteDescription}} {{siteText | truncate: 1500}}\n\nRules: 3–4 short sentences. Mention one specific thing from their ads or site, notice that they are investing in ads consistently, and lead into one idea for getting more sales from that ad spend (better creatives, landing page or retargeting). Warm and plain, no flattery, no emojis, no greeting, no sign-off.' } },
      { id: 'm', type: 'sheets.write', x: 850, y: 730, cfg: { sheet: '', tab: 'Brands', mode: 'Update or add', key: 'Key', columns: 'Key = {{pageId}}\nBrand = {{brand}}\nNiche = {{Niche}}\nInstagram = {{instagram}}\nFollowers = {{igFollowers}}\nActive ads = {{adsRunning}}\nAdvertising for (days) = {{daysAdvertising}}\nFirst ad = {{firstStartDate}}\nWebsite = {{website}}\nEmail = {{email}}\nEmail check = {{emailStatus}}\nSample ad = {{bodyTexts | first | truncate: 300}}\nIcebreaker = {{icebreaker}}\nAd Library = {{adLibrary}}\nUpdated = {{now}}' } },
      { id: 'n', type: 'email.send', x: 580, y: 960, cfg: { mode: 'Draft (Outbox)', subject: 'Your {{brand}} ads\n{{brand}}: more from your ad spend', body: 'Hi {{firstName | default: there}},\n\n{{icebreaker}}\n\nHappy to share a quick teardown of your current ads. Worth a 15-minute call this week?' } },
      { id: 'o', type: 'lead.add', x: 850, y: 960, cfg: { service: 'Meta ads', temp: 'Warm', tags: 'meta-ads, {{Niche}}', notes: '{{adsRunning}} active Meta ads, advertising ~{{daysAdvertising}} days, {{igFollowers}} IG followers.\nAd Library: {{adLibrary}}\n\nIcebreaker:\n{{icebreaker}}', map: 'name = {{brand}}\nemail = {{email}}\nwebsite = {{website}}\ninstagram = {{instagram}}' } },
      { id: 'p', type: 'sheets.write', x: 310, y: 960, cfg: { sheet: '', tab: 'Instagram only', columns: 'Key = {{pageId}}\nBrand = {{brand}}\nNiche = {{Niche}}\nInstagram = https://instagram.com/{{instagram}}\nFollowers = {{igFollowers}}\nActive ads = {{adsRunning}}\nAdvertising for (days) = {{daysAdvertising}}\nLinks to = {{website}}\nEmails on site = {{emails | join: ,}}\nWhy = {{emailReasons | default: no website}}\nAd Library = {{adLibrary}}\nUpdated = {{now}}' } },
      { id: 'q', type: 'sheets.write', x: 580, y: 730, cfg: { sheet: '', tab: 'Niches', mode: 'Update the row it came from', columns: 'Status = done\nLast run = {{now}}' } },
      { id: 'r', type: 'email.me', x: 40, y: 960, cfg: { subject: '{{count}} brands running Meta ads drafted', intro: 'Check them in Workflows → Outbox:', each: '{{brand}} · {{igFollowers}} followers · {{adsRunning}} ads · {{email}}' } }],
      edges: [{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }, { from: 'b', to: 'q' }, { from: 'c', to: 'd' }, { from: 'd', to: 'e' }, { from: 'e', to: 'f' }, { from: 'f', to: 'g' }, { from: 'g', to: 'h' }, { from: 'h', to: 'i' },
        { from: 'i', port: 'yes', to: 'j' }, { from: 'j', to: 'k' }, { from: 'k', port: 'valid', to: 'l' }, { from: 'l', to: 'm' }, { from: 'm', to: 'n' }, { from: 'n', to: 'o' }, { from: 'o', to: 'r' },
        { from: 'i', port: 'no', to: 'p' }, { from: 'k', port: 'review', to: 'p' }, { from: 'k', port: 'invalid', to: 'p' }] } },
  { name: 'Lead machine', blurb: 'Reads cities and niches from your Google Sheet, finds businesses on Maps, reads their websites, checks every email (format, junk, mail servers), scores each one with AI, saves all of it to your sheet, drafts personal emails for the best in the Outbox and adds them to Leads.', icon: 'target', color: 'mint',
    g: { nodes: [
      { id: 'a', type: 'trigger.schedule', x: 40, y: 40, cfg: { mode: 'On days', days: ['Mon', 'Tue', 'Wed', 'Thu', 'Fri'], time: '08:00' } },
      { id: 'b', type: 'sheets.read', x: 310, y: 40, cfg: { sheet: '', tab: 'Searches', rules: 'Done | is empty |', max: 10 } },
      { id: 'c', type: 'maps.search', x: 580, y: 40, cfg: { query: '{{Niche}} in {{City}}', max: 20, noWebsite: false, minRating: 4, minReviews: 20 } },
      { id: 'd', type: 'dedupe', x: 850, y: 40, cfg: { key: '{{placeId}}', leads: true } },
      { id: 'e', type: 'web.crawl', x: 40, y: 270, cfg: { pages: 3 } },
      { id: 'f', type: 'email.validate', x: 310, y: 270, cfg: {} },
      { id: 'g', type: 'ai.score', x: 580, y: 270, cfg: { opener: true } },
      { id: 'h', type: 'sheets.write', x: 850, y: 270, cfg: { sheet: '', tab: 'Leads', mode: 'Update or add', key: 'Key' } },
      { id: 'i', type: 'if', x: 40, y: 520, cfg: { rules: 'score | at least | 60' } },
      { id: 'j', type: 'set', x: 310, y: 520, cfg: { fields: 'firstName = {{email | email_name}}' } },
      { id: 'k', type: 'email.send', x: 580, y: 520, cfg: { mode: 'Draft (Outbox)', subject: 'Quick idea for {{name}}\n{{name}}: more bookings from Google?', body: 'Hi {{firstName | default: there}},\n\n{{opener}}\n\nWe help businesses like yours turn Google reviews into bookings with a fast website and simple ads. I put together two ideas for {{name}} around {{painPoint}}.\n\nWorth a 15-minute call this week?' } },
      { id: 'l', type: 'lead.add', x: 850, y: 520, cfg: { temp: 'From score', notes: '{{why}}\n\nOpener: {{opener}}\nEmail check: {{emailStatus}} ({{emailReasons}})\nGoogle Maps: {{maps}}' } },
      { id: 'm', type: 'email.me', x: 850, y: 760, cfg: { subject: '{{count}} new leads drafted in the Outbox', intro: 'Check and approve them in Workflows → Outbox:', each: '{{name}} · {{tier}} {{score}} · {{email}}\n{{why}}' } },
      { id: 'n', type: 'sheets.write', x: 310, y: 760, cfg: { sheet: '', tab: 'Check by hand', columns: 'Key = {{placeId}}\nBusiness = {{name}}\nEmail = {{email}}\nWhy = {{emailReasons}}\nPhone = {{phone}}\nWebsite = {{website}}\nMaps = {{maps}}' } },
      { id: 'o', type: 'phone.format', x: 40, y: 760, cfg: {} },
      { id: 'p', type: 'sheets.write', x: 580, y: 760, cfg: { sheet: '', tab: 'No email', columns: 'Key = {{placeId}}\nBusiness = {{name}}\nPhone = {{phone}}\nWhatsApp = {{whatsapp}}\nRating = {{rating}}\nReviews = {{reviews}}\nMaps = {{maps}}' } }],
      edges: [{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }, { from: 'c', to: 'd' }, { from: 'd', to: 'e' }, { from: 'e', to: 'f' },
        { from: 'f', port: 'valid', to: 'g' }, { from: 'g', to: 'h' }, { from: 'h', to: 'i' }, { from: 'i', port: 'yes', to: 'j' }, { from: 'j', to: 'k' }, { from: 'k', to: 'l' }, { from: 'l', to: 'm' },
        { from: 'f', port: 'review', to: 'n' }, { from: 'f', port: 'invalid', to: 'o' }, { from: 'o', to: 'p' }] } },
  { name: 'Decision-maker outreach', blurb: 'The n8n build from Michele Torti’s video, in Studio: rows in your sheet with Status “run” → Google Maps → only businesses with a website → the CEO’s verified email (AnyMail Finder or Hunter) → their website text → an AI icebreaker → your “Emails” tab and Outbox drafts. Rows are marked “done” as soon as they’re picked up, so a paid search never repeats.', icon: 'target', color: 'pink',
    g: { nodes: [
      { id: 'a', type: 'trigger.schedule', x: 40, y: 40, cfg: { mode: 'Every few hours', every: 1, from: '08:00', to: '22:00' } },
      { id: 'b', type: 'sheets.read', x: 310, y: 40, cfg: { sheet: '', tab: 'Searches', rules: 'Status | equals | run', max: 5 } },
      { id: 'c', type: 'maps.search', x: 580, y: 40, cfg: { query: '{{Type}} in {{Location}}', max: '{{Number}}', noWebsite: false, minRating: 0 } },
      { id: 'd', type: 'filter', x: 850, y: 40, cfg: { rules: 'website | is not empty |' } },
      { id: 'e', type: 'dedupe', x: 40, y: 270, cfg: { key: '{{website | domain}}', leads: true } },
      { id: 'f', type: 'email.find', x: 310, y: 270, cfg: { domain: '{{website | domain}}', category: 'ceo', use: true } },
      { id: 'g', type: 'web.crawl', x: 580, y: 270, cfg: { pages: 2, text: true } },
      { id: 'h', type: 'ai.write', x: 850, y: 270, cfg: { field: 'icebreaker', prompt: 'Write a cold-email icebreaker for {{dmName | default: the owner}} ({{dmTitle}}) at {{name}}, a {{category | default: business}} in {{address}}.\n\nTheir website says:\n{{siteText | truncate: 3000}}\n\nRules: 3–4 short sentences, first name only, mention two specific, real details from their website (a service, a claim, their approach) and why they caught your eye, then one line that leads naturally into how we could help them get more customers. Sound like a person who actually read their site: warm, plain, no flattery, no buzzwords, no emojis, no sign-off.' } },
      { id: 'i', type: 'sheets.write', x: 40, y: 500, cfg: { sheet: '', tab: 'Emails', mode: 'Update or add', key: 'Email', columns: 'Full name = {{dmName}}\nEmail = {{email}}\nCompany name = {{name}}\nType = {{Type}}\nTitle = {{dmTitle}}\nLinkedIn = {{dmLinkedIn}}\nWebsite = {{website}}\nIcebreaker = {{icebreaker}}\nAdded = {{now}}' } },
      { id: 'j', type: 'email.send', x: 310, y: 500, cfg: { mode: 'Draft (Outbox)', onlyValid: false, subject: 'Quick question, {{firstName}}', body: 'Hi {{firstName | default: there}},\n\n{{icebreaker}}' } },
      { id: 'k', type: 'sheets.write', x: 580, y: 760, cfg: { sheet: '', tab: 'Searches', mode: 'Update the row it came from', columns: 'Status = done\nRun on = {{now}}' } },
      { id: 'l', type: 'email.me', x: 580, y: 500, cfg: { subject: '{{count}} decision-maker emails drafted', intro: 'Ready in Workflows → Outbox:', each: '{{dmName}} · {{dmTitle}} · {{name}} · {{email}}' } }],
      edges: [{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }, { from: 'c', to: 'd' }, { from: 'd', to: 'e' }, { from: 'e', to: 'f' },
        { from: 'f', port: 'valid', to: 'g' }, { from: 'g', to: 'h' }, { from: 'h', to: 'i' }, { from: 'i', to: 'j' }, { from: 'j', to: 'l' }, { from: 'b', to: 'k' }] } },
  { name: 'Follow up quiet leads', blurb: 'Every weekday at 10: leads you contacted 3+ days ago with no change get a short AI follow-up drafted in the Outbox, and a next step on the lead.', icon: 'mail', color: 'peach',
    g: { nodes: [
      { id: 'a', type: 'trigger.schedule', x: 40, y: 40, cfg: { mode: 'On days', days: ['Mon', 'Tue', 'Wed', 'Thu', 'Fri'], time: '10:00' } },
      { id: 'b', type: 'leads.find', x: 310, y: 40, cfg: { rules: 'status | equals | Contacted\ndaysQuiet | at least | 3\nemail | is not empty |', max: 20 } },
      { id: 'c', type: 'ai.write', x: 580, y: 40, cfg: { prompt: 'Write a two-sentence, friendly follow-up email to {{name}} at {{company}}. We first reached out about {{service}}. Notes: {{notes}}. No pressure, one simple question at the end.', field: 'message' } },
      { id: 'd', type: 'email.send', x: 40, y: 260, cfg: { mode: 'Draft (Outbox)', subject: 'Re: {{company}}', body: 'Hi {{name | first}},\n\n{{message}}', onlyValid: false } },
      { id: 'e', type: 'lead.update', x: 310, y: 260, cfg: { next: 'Check for a reply', nextIn: 3, note: 'Follow-up drafted by workflow on {{today}}' } }],
      edges: [{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }, { from: 'c', to: 'd' }, { from: 'd', to: 'e' }] } },
  { name: 'Find local businesses', blurb: 'Every weekday at 8: search Google Maps for businesses without a website, skip ones already in Leads, write an outreach message for each, add them to Leads and email you the list.', icon: 'pin', color: 'sage',
    g: { nodes: [
      { id: 'a', type: 'trigger.schedule', x: 40, y: 40, cfg: { days: ['Mon', 'Tue', 'Wed', 'Thu', 'Fri'], time: '08:00' } },
      { id: 'b', type: 'maps.search', x: 310, y: 40, cfg: { query: 'gyms in Ahmedabad', max: 20, noWebsite: true, minRating: 4 } },
      { id: 'c', type: 'dedupe', x: 580, y: 40, cfg: {} },
      { id: 'd', type: 'ai.write', x: 40, y: 250, cfg: {} },
      { id: 'w', type: 'whatsapp.link', x: 310, y: 250, cfg: {} },
      { id: 'e', type: 'lead.add', x: 580, y: 250, cfg: { notes: '{{message}}\n\nWhatsApp: {{whatsappLink}}\nGoogle Maps: {{maps}}' } },
      { id: 'f', type: 'email.me', x: 580, y: 460, cfg: { each: '{{name}} · {{phone}}\n{{whatsappLink}}\n{{message}}' } }],
      edges: [{ from: 'a', to: 'b' }, { from: 'b', to: 'c' }, { from: 'c', to: 'd' }, { from: 'd', to: 'w' }, { from: 'w', to: 'e' }, { from: 'e', to: 'f' }] } },
  { name: 'New lead follow-up', blurb: 'When a lead arrives: AI scores it and drafts a reply, Studio adds a “Reply to …” task with the draft, and pings you on Telegram.', icon: 'funnel', color: 'sky',
    g: { nodes: [
      { id: 'a', type: 'trigger.lead', x: 40, y: 40, cfg: {} },
      { id: 's', type: 'ai.score', x: 310, y: 40, cfg: { use: 'name,company,service,budget,notes,goals,website,city', opener: false } },
      { id: 'b', type: 'ai.write', x: 580, y: 40, cfg: { prompt: 'Write a warm, short reply email (under 120 words) to {{name}}, who contacted us about {{service}}. Their message: {{notes}}. Thank them, show you understood what they need, and suggest a 15-minute call this week.', field: 'draft' } },
      { id: 'c', type: 'task.add', x: 40, y: 260, cfg: { title: 'Reply to {{name}} ({{tier}})', due: 0, priority: 'High', notes: '{{email}} · {{phone}}\n{{why}}\n\nDraft:\n{{draft}}' } },
      { id: 'd', type: 'notify.chat', x: 310, y: 260, cfg: { to: 'Telegram', each: true, text: 'New lead: {{name}} · {{tier}} {{score}}\n{{service}} · {{email}}\n{{why}}' } }],
      edges: [{ from: 'a', to: 's' }, { from: 's', to: 'b' }, { from: 'b', to: 'c' }, { from: 'c', to: 'd' }] } },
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
    if (!FL.ob) api('GET', '/api/outbox').then(r => { FL.ob = r; if (P.page() === 'flows' && FL.view !== 'edit') render(); }).catch(() => {});
  } catch (e) { FL.list = []; FL.blocks = FL.blocks || []; toast(e.message); }
  if (P.page() === 'flows') render();
}
function summary(rec) {
  let g; try { g = JSON.parse(rec.graph || '{}'); } catch (_) { g = {}; }
  const t = (g.nodes || []).find(n => blk(n.type).trigger);
  if (!t) return 'No start block';
  if (t.type === 'trigger.lead') return 'When a new lead arrives';
  if (t.type === 'trigger.webhook') return 'When another app calls its link';
  if (t.type === 'trigger.schedule' && cfgv(t, 'mode') === 'Every few hours') return `Every ${cfgv(t, 'every')} h, ${cfgv(t, 'from')}–${cfgv(t, 'to')}`;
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
  const maxX = Math.max(...FL.g.nodes.map(n => n.x + NW)) + 40, maxY = Math.max(...FL.g.nodes.map(n => n.y + Math.max(130, nodeH(n)))) + 40;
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
  if (t.seed) g.seed = JSON.parse(JSON.stringify(t.seed)); // first rows for "Create a new sheet"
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
  let h = tabsHead(`<button type="button" class="sbtn" data-fl="new">+ New workflow</button>`);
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
  const c = k => cfgv(n, k), cut = (v, k) => { v = String(v == null ? '' : v); return v.length > k ? v.slice(0, k) + '…' : v; };
  const rules = () => String(c('rules') || '').split('\n').filter(l => l.includes('|')).map(l => l.split('|').map(x => x.trim()).filter(Boolean).join(' ')).join(c('rules') && /match:\s*any/i.test(c('rules')) ? ' or ' : ' and ');
  const prov = () => { const id = c('provider') || FL.info.aiDefault, p = (FL.info.providers || []).find(x => x.id === id); return p ? p.name : id || 'AI'; };
  let t = '';
  switch (n.type) {
    case 'trigger.schedule': if (c('mode') === 'Every few hours') { t = `Every ${c('every')} h · ${c('from')}–${c('to')}`; break; } { const d = c('days') || []; t = `${d.length === 7 ? 'Every day' : d.join() === 'Mon,Tue,Wed,Thu,Fri' ? 'Weekdays' : d.join(', ') || 'No days'} · ${c('time')}`; } break;
    case 'trigger.lead': t = 'Website, Studio or Claude'; break;
    case 'trigger.manual': t = c('items') ? 'Run now · with test items' : 'When you press Run now'; break;
    case 'trigger.webhook': t = 'POST JSON to its private link'; break;
    case 'maps.search': t = `“${c('query')}” · up to ${c('max')}${c('noWebsite') ? ' · no website' : ''}${c('minRating') ? ' · ' + c('minRating') + '★+' : ''}`; break;
    case 'sheets.read': t = `${c('sheet') ? 'Tab ' + (c('tab') || 'first') : '⚠ paste the sheet link'}${c('rules') ? ' · ' + rules() : ''}`; break;
    case 'sheets.write': t = `${c('sheet') ? '' : '⚠ paste the sheet link · '}${c('mode') === 'Always add' ? 'Add to' : 'Update or add in'} “${c('tab')}”`; break;
    case 'leads.find': t = rules() || 'All leads'; break;
    case 'web.crawl': t = `{{${c('field')}}} + ${c('pages')} pages`; break;
    case 'http.request': t = `${c('method')} ${cut(c('url'), 60)}`; break;
    case 'apify.run': t = `${c('actor')} · up to ${c('max')}`; break;
    case 'instagram.lookup': t = `@{{${c('field')}}} → followers, engagement`; break;
    case 'group': t = `One per ${c('by')}${c('count') ? ' · count → ' + c('count') : ''}`; break;
    case 'filter': case 'if': t = rules(); break;
    case 'switch': t = `By {{${c('field')}}}`; break;
    case 'set': t = String(c('fields') || '').split('\n').map(l => l.split('=')[0].trim()).filter(Boolean).join(', '); break;
    case 'split': t = `{{${c('field')}}} → {{${c('as')}}}`; break;
    case 'limit': t = `First ${c('n')}`; break;
    case 'sort': t = `${c('field')} · ${c('order')}`; break;
    case 'wait': t = `${c('secs')} seconds`; break;
    case 'dedupe': t = `Match ${c('key')}${c('leads') ? ' · and Leads' : ''}`; break;
    case 'email.validate': t = 'MX, junk, disposable, role, free'; break;
    case 'email.verify': t = `Up to ${c('max')} a run`; break;
    case 'email.find': t = `${String(c('category')).toUpperCase()} at ${c('domain')} · ${c('services')}`; break;
    case 'email.send.us': t = `🇺🇸 ${String(c('mode')).startsWith('Send') ? 'Sends in US hours' : 'Drafts to Outbox'} · to ${c('to')}`; break;
    case 'phone.format': t = `{{${c('field')}}} · ${c('country')}`; break;
    case 'ai.write': t = `${prov()} → {{${c('field')}}} · ${cut(c('prompt'), 50)}`; break;
    case 'ai.score': t = `${prov()} · 0–100, HOT/WARM/COLD${c('opener') ? ' + opener' : ''}`; break;
    case 'ai.extract': t = `${prov()} → ` + String(c('fields') || '').split('\n').map(l => l.split('=')[0].trim()).filter(Boolean).join(', '); break;
    case 'lead.add': t = `Service: ${c('service') || '—'} · ${c('temp')}`; break;
    case 'lead.update': t = [c('status') !== 'Keep' && c('status'), c('temp') !== 'Keep' && c('temp'), c('next')].filter(Boolean).join(' · ') || 'Notes and tags'; break;
    case 'task.add': t = `“${c('title')}”`; break;
    case 'post.draft': t = `${c('format')} · Drafting`; break;
    case 'email.send': t = `${String(c('mode')).startsWith('Send') ? '✉ Sends (queued)' : '📝 Drafts to Outbox'} · to ${c('to')}`; break;
    case 'whatsapp.link': t = `wa.me link · {{${c('phone')}}}`; break;
    case 'email.me': t = `To ${FL.info.admin || 'you'} · “${cut(c('subject'), 40)}”`; break;
    case 'notify.chat': t = `${c('to')}${c('each') ? ' · one per item' : ''}`; break;
    case 'report': t = `Last ${c('days')} days`; break;
  }
  if (n.off) t = '⏸ Off · ' + t;
  return t;
}
const stepOf = n => FL.lastRun && (FL.lastRun.steps || []).find(x => x.node === n.id);
function runBadge(n) {
  const r = FL.lastRun; if (!r) return '';
  const s = stepOf(n); if (!s) return blk(n.type).trigger ? '<span class="flbadge ok">started</span>' : '';
  if (s.err) return `<span class="flbadge bad" title="${esc(s.err)}">error</span>`;
  return `<span class="flbadge${s.out ? ' ok' : ''}${s.failed ? ' bad' : ''}" title="${esc(s.note || '')}">${s.in} → ${s.out}${s.failed ? ` · ${s.failed} failed` : ''}</span>`;
}
const multi = n => { const p = portsOf(n); return p.length > 1 || p[0] !== ''; };
const PORT_TOP = 46, PORT_STEP = 24;
const nodeH = n => multi(n) ? Math.max(96, PORT_TOP + portsOf(n).length * PORT_STEP + 6) : 0;
function nodeHTML(n) {
  const b = blk(n.type), sel = FL.sel === n.id, st = stepOf(n);
  const ports = multi(n) ? portsOf(n).map((p, i) => `<span class="flpl ${PORT_TONE[p] || ''}" style="top:${PORT_TOP + i * PORT_STEP}px">${esc(portLabel(p))}${st && st.ports && st.ports[p] != null ? ` <i>${st.ports[p]}</i>` : ''}<span class="flport out" data-port="out" data-pn="${esc(p)}" title="Drag to connect the ${esc(portLabel(p))} items"></span></span>`).join('')
    : '<span class="flport out" data-port="out" data-pn="" title="Drag to connect"></span>';
  return `<div class="flnode${sel ? ' sel' : ''}${b.trigger ? ' trig' : ''}${n.off ? ' off' : ''}${multi(n) ? ' multi' : ''}" data-node="${esc(n.id)}" style="left:${n.x}px;top:${n.y}px;--c:var(--${b.color || 'bg'})${multi(n) ? `;min-height:${nodeH(n)}px` : ''}" tabindex="0" role="button" aria-label="${esc(n.name || b.name)} block">
    ${b.trigger ? '' : '<span class="flport in" data-port="in" title="Input"></span>'}
    <div class="flnh"><span class="flic">${ic(b.icon)}</span><b>${esc(n.name || b.name)}</b>${b.outside ? '<span class="flout" title="Reaches outside Studio">↗</span>' : ''}${runBadge(n)}</div>
    <div class="flnb">${esc(nodeSummary(n))}</div>${ports}</div>`;
}
const portXY = (n, side, port) => {
  if (side !== 'out') return [n.x, n.y + PORT_Y];
  if (!multi(n)) return [n.x + NW, n.y + PORT_Y];
  const i = Math.max(0, portsOf(n).indexOf(port || ''));
  return [n.x + NW, n.y + PORT_TOP + i * PORT_STEP + 9];
};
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
    const d = edgePath(portXY(a, 'out', e.port), portXY(b, 'in'));
    return `<g class="fledge${FL.selEdge === i ? ' sel' : ''} ${PORT_TONE[e.port] || ''}"><path d="${d}" class="flhit" data-edge="${i}"/><path d="${d}" class="flline"/></g>`;
  }).join('') + (FL.link ? `<path d="${edgePath(FL.link.a, FL.link.b)}" class="flline temp"/>` : '');
}
function drawEdges() { const s = document.getElementById('fledges'); if (s) s.innerHTML = edgesSVG(); }
function stageSize() {
  const xs = FL.g.nodes.map(n => n.x + NW + 300), ys = FL.g.nodes.map(n => n.y + 420);
  return [Math.max(1400, ...xs), Math.max(800, ...ys)];
}
function upstreamFields(id) {
  const seen = new Set(), out = new Set(), q = [id];
  const keysOf = v => String(v || '').split('\n').map(l => l.split('=')[0].trim()).filter(Boolean);
  while (q.length) {
    const cur = q.shift();
    FL.g.edges.filter(e => e.to === cur).forEach(e => {
      if (seen.has(e.from)) return; seen.add(e.from); q.push(e.from);
      const n = FL.g.nodes.find(x => x.id === e.from); if (!n) return;
      (blk(n.type).gives || []).filter(f => !f.startsWith('(')).forEach(f => out.add(f));
      if (n.type === 'ai.write') out.add(cfgv(n, 'field'));
      if (n.type === 'http.request') out.add(cfgv(n, 'field'));
      if (n.type === 'split') out.add(cfgv(n, 'as'));
      if (n.type === 'set' || n.type === 'ai.extract') keysOf(cfgv(n, 'fields')).forEach(k => out.add(k));
      if (n.type === 'trigger.manual') (String(cfgv(n, 'items') || '').match(/^\s*[\w.]+(?=\s*=)/gm) || []).forEach(k => out.add(k.trim()));
      if (e.port === 'error') out.add('error');
    });
  }
  out.add('workflow'); out.add('today'); out.add('now');
  return [...out].filter(Boolean);
}
const shown = (n, f) => { if (!f.when) return true; const [k, vs] = f.when.split('='); return vs.split('|').includes(String(cfgv(n, k))); };
function rulesHTML(n, f) {
  const lines = String(cfgv(n, f.key) || '').split('\n');
  const anyOf = lines.some(l => /^\s*match:\s*any\s*$/i.test(l));
  const rows = lines.filter(l => l.includes('|')).map(l => { const p = l.split('|'); return [p[0] || '', p[1] || '', p.slice(2).join('|') || ''].map(x => x.trim()); });
  const ops = FL.info.ops || [];
  const noVal = o => ['is empty', 'is not empty', 'is a valid email', 'is true', 'is false'].includes(o);
  return `<fieldset class="flrules" data-flrules="${esc(f.key)}"><legend>${esc(f.label)}${f.hint ? `<small>${esc(f.hint)}</small>` : ''}</legend>
    ${rows.length > 1 ? `<select data-flrule-any aria-label="Match"><option value="all"${anyOf ? '' : ' selected'}>All of these</option><option value="any"${anyOf ? ' selected' : ''}>Any of these</option></select>` : ''}
    ${rows.map((r, i) => `<div class="flrule" data-i="${i}"><input type="text" data-part="field" value="${esc(r[0])}" placeholder="field" aria-label="Field"><select data-part="op" aria-label="Rule">${ops.map(o => `<option${o === r[1] ? ' selected' : ''}>${esc(o)}</option>`).join('')}</select>${noVal(r[1]) ? '<input type="hidden" data-part="value" value="">' : `<input type="text" data-part="value" value="${esc(r[2])}" placeholder="value" aria-label="Value">`}<button type="button" class="linkbtn" data-fl="rule-del" data-i="${i}" aria-label="Remove rule">✕</button></div>`).join('')}
    <button type="button" class="linkbtn" data-fl="rule-add">+ Add a rule</button></fieldset>`;
}
function readRules(fs) {
  const any = fs.querySelector('[data-flrule-any]');
  const rows = [...fs.querySelectorAll('.flrule')].map(r => ['field', 'op', 'value'].map(k => (r.querySelector(`[data-part="${k}"]`) || {}).value || '').join(' | ').trim());
  return (any && any.value === 'any' ? 'match: any\n' : '') + rows.join('\n');
}
function fieldHTML(n, f) {
  const v = cfgv(n, f.key), id = `flf-${f.key}`, attrs = `id="${id}" data-flf="${esc(f.key)}" data-kind="${esc(f.kind)}"`;
  let input;
  switch (f.kind) {
    case 'textarea': input = `<textarea ${attrs} rows="${f.key === 'prompt' || f.key === 'body' ? 7 : 4}">${esc(v == null ? '' : v)}</textarea>`; break;
    case 'pairs': input = `<textarea ${attrs} class="mono" rows="${Math.min(12, Math.max(3, String(v || '').split('\n').length + 1))}" spellcheck="false">${esc(v == null ? '' : v)}</textarea>`; break;
    case 'number': input = `<input type="number" ${attrs} value="${esc(v == null ? '' : v)}">`; break;
    case 'select': input = `<select ${attrs}>${(f.options || []).map(o => `<option${String(v) === o ? ' selected' : ''}>${esc(o)}</option>`).join('')}</select>`; break;
    case 'provider': {
      const ps = FL.info.providers || [], d = ps.find(p => p.id === FL.info.aiDefault);
      input = `<select ${attrs}><option value="">Default${d ? ' (' + esc(d.name) + ')' : ''}</option>${ps.map(p => `<option value="${esc(p.id)}"${v === p.id ? ' selected' : ''}>${esc(p.name)}${p.ready ? '' : ' · not set up'}</option>`).join('')}</select>`;
      const p = ps.find(x => x.id === (v || FL.info.aiDefault));
      if (p && !p.ready) input += `<small class="flwarn">Add the ${esc(p.name)} key in Connections first.</small>`;
      break;
    }
    case 'model': {
      const p = (FL.info.providers || []).find(x => x.id === (cfgv(n, 'provider') || FL.info.aiDefault));
      input = `<input type="text" ${attrs} list="flmodels" value="${esc(v == null ? '' : v)}" placeholder="${esc(p ? p.default : '')}"><datalist id="flmodels">${(p ? p.models : []).map(m => `<option value="${esc(m)}">`).join('')}</datalist>`; break;
    }
    case 'rules': return rulesHTML(n, f);
    case 'bool': return `<label class="flcheck"><input type="checkbox" ${attrs}${v ? ' checked' : ''}> ${esc(f.label)}</label>`;
    case 'time': input = `<input type="time" ${attrs} value="${esc(v || '08:00')}">`; break;
    case 'days': { const d = v || []; return `<fieldset class="fldays"><legend>${esc(f.label)}</legend>${['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'].map(x => `<label><input type="checkbox" data-fl-day="${x}"${d.includes(x) ? ' checked' : ''}><span>${x}</span></label>`).join('')}</fieldset>`; }
    default: input = `<input type="text" ${attrs} value="${esc(v == null ? '' : v)}">`;
  }
  return `<label for="${id}">${esc(f.label)}${f.hint ? `<small>${esc(f.hint)}</small>` : ''}</label>${input}`;
}
function hookHTML() {
  if (!FL.rec || !FL.rec._id) return '<p class="adminnote">Save the workflow to get its private link.</p>';
  if (!FL.hook) return '<button type="button" class="sbtn ghost" data-fl="hook">Show its link</button>';
  return `<label for="flhook">Private link (POST JSON here)<small>Anyone with it can start the workflow while it's on. ?name=value adds a field.</small></label><input id="flhook" type="text" readonly value="${esc(FL.hook)}"><button type="button" class="sbtn ghost sm2" data-fl="copy-hook">Copy</button>`;
}
function inspector() {
  if (FL.showRuns) return runsPanel();
  const n = FL.g.nodes.find(x => x.id === FL.sel);
  if (FL.selEdge >= 0) { const e = FL.g.edges[FL.selEdge] || {}; return `<div class="flinsp"><h3>Connection</h3><p class="note">${e.port ? `Items from the <b>${esc(portLabel(e.port))}</b> output flow along this line.` : 'Items flow from one block to the next along this line.'}</p><button type="button" class="sbtn ghost igdel" data-fl="del-edge">Remove connection</button></div>`; }
  if (!n) return `<div class="flinsp"><h3>How it works</h3><ol class="flhow"><li>Drag a block from the left onto the canvas.</li><li>Drag from a block's right-hand dot to the next block to connect them. Blocks like <b>If / else</b> and <b>Check emails</b> have one dot per outcome.</li><li>Click a block to change its settings here. Use <code>{{field}}</code> to put in an item's details.</li><li>Save, then Run now to try it. Turn it <b>On</b> to run by itself.</li></ol><p class="note">Shared choices (your AI, ideal customer, email signature, daily limit, email rules) are in <button type="button" class="linkbtn" data-fl="tab" data-v="settings">Workflow settings</button>.</p>${warnings()}</div>`;
  const b = blk(n.type), up = upstreamFields(n.id), fs = (b.fields || []).filter(f => shown(n, f));
  const main = fs.filter(f => !f.adv), adv = fs.filter(f => f.adv).concat(b.trigger ? [] : (FL.info.common || []));
  const textish = fs.some(f => ['text', 'textarea', 'pairs'].includes(f.kind));
  return `<div class="flinsp"><div class="flinsph"><span class="flic" style="background:var(--${b.color})">${ic(b.icon)}</span><h3>${esc(n.name || b.name)}</h3></div><p class="note">${esc(b.blurb || '')}</p>
    ${b.cost ? `<p class="flcost">💳 ${esc(b.cost)}</p>` : ''}${need(n.type)}
    ${n.type === 'trigger.webhook' ? `<div class="flfields">${hookHTML()}</div>` : ''}
    ${n.type.startsWith('sheets.') && FL.info.gmail ? `<p class="flcost">${cfgv(n, 'sheet') ? 'Need a fresh one?' : 'No sheet yet?'} <button type="button" class="linkbtn" data-fl="new-sheet"${FL.sheetBusy ? ' disabled' : ''}>${FL.sheetBusy ? 'Creating…' : 'Create a new sheet for this workflow'}</button> (every tab and column it uses, in your Google Drive).</p>` : ''}
    <div class="flfields">${main.map(f => fieldHTML(n, f)).join('')}</div>
    ${textish && up.length ? `<div class="flvars"><small>Click to insert into the last box you typed in:</small>${up.map(f => `<button type="button" class="tag" data-fl="var" data-v="${esc(f)}">{{${esc(f)}}}</button>`).join('')}<small class="flfilters">Filters: ${(FL.info.filters || []).map(x => `<code>${esc(x)}</code>`).join(' ')}</small></div>` : ''}
    <details class="fladv"${FL.advOpen ? ' open' : ''}><summary>More settings</summary><div class="flfields">
      <label for="fln-name">Label on the canvas<small>Blank uses “${esc(b.name)}”</small></label><input id="fln-name" type="text" data-fln="name" value="${esc(n.name || '')}" maxlength="60">
      ${adv.map(f => fieldHTML(n, f)).join('')}
      <label for="fln-note">Note for yourself</label><textarea id="fln-note" data-fln="note" rows="2">${esc(n.note || '')}</textarea>
      ${b.trigger ? '' : `<label class="flcheck"><input type="checkbox" data-fln="off"${n.off ? ' checked' : ''}> Turn this block off (items pass straight through)</label>`}
    </div></details>
    ${b.trigger ? '' : `<div class="flinspbtns"><button type="button" class="sbtn ghost" data-fl="dup-node">Duplicate</button><button type="button" class="sbtn ghost igdel" data-fl="del-node">Remove block</button></div>`}</div>`;
}
function need(type) {
  const i = FL.info, b = blk(type);
  if (type === 'maps.search' && !i.maps) return '<p class="adminnote">Add a Google Maps key in Connections → API keys → Google Maps first.</p>';
  if (type.startsWith('ai.') && !(i.providers || []).some(p => p.ready)) return '<p class="adminnote">Add an AI key (OpenAI, Gemini, Claude, OpenRouter or a custom one) in Connections first.</p>';
  if (type === 'email.me' && !i.email) return '<p class="adminnote">Connect Gmail (Connections) or SMTP so Studio can email you.</p>';
  if ((type.startsWith('sheets.') || type.startsWith('email.send')) && !i.gmail) return '<p class="adminnote">Connect Google in Connections first (reconnect if you connected before Sheets were added, so Studio can open your sheets).</p>';
  if (type === 'email.verify' && !i.verifier) return '<p class="adminnote">Add a verifier (NeverBounce, ZeroBounce, MillionVerifier or Hunter) in Connections → Email verifier.</p>';
  if (type === 'apify.run' && !i.apify) return '<p class="adminnote">Add your Apify API token in Connections → Apify first.</p>';
  if (type === 'instagram.lookup' && !i.meta) return '<p class="adminnote">Connect Meta and Studio’s Instagram account in Connections first.</p>';
  if (type === 'email.find' && !i.finder) return '<p class="adminnote">Add AnyMail Finder (Connections → Decision-maker email finder), Findymail or LeadMagic in Connections first.</p>';
  if (type === 'email.send.us' && !i.usPostal) return '<p class="adminnote">US law (CAN-SPAM) needs your postal address in every US email: add it under <b>US outreach</b> in Workflows → Settings.</p>';
  if (type === 'notify.chat' && !i.slack && !i.telegram) return '<p class="adminnote">Connect Slack or Telegram in Connections first.</p>';
  if (type === 'email.send') return '<p class="flcost">Drafts wait in <b>Outbox</b> for you. Sends go out spaced over your sending hours, up to your daily limit, never to unsubscribed people (Workflow settings).</p>';
  return b.outside ? '' : '';
}
function warnings() {
  const types = new Set(FL.g.nodes.map(n => n.type));
  return [...types].filter(t => t !== 'email.send').map(need).join('');
}
function runsPanel() {
  const R = FL.runs;
  const one = r => `<details class="flrun"${r === FL.lastRun || (FL.lastRun && r.id === FL.lastRun.id) ? ' open' : ''}><summary>${pill(r.status, STATUS[r.status])}<span>${esc(r.started)}</span><small>${esc(r.why || '')} · ${r.secs}s · ${r.items} item${r.items === 1 ? '' : 's'}</small></summary>
    ${r.error ? `<p class="adminnote">${esc(r.error)}</p>` : ''}<ol class="flsteps">${(r.steps || []).map(s => `<li class="${s.err ? 'bad' : ''}"><b>${esc(s.name)}</b> <span>${s.in} in → ${s.ports ? Object.entries(s.ports).map(([k, v]) => `${esc(portLabel(k) || 'out')} ${v}`).join(' · ') : s.out + ' out'}${s.failed ? ` · ${s.failed} failed` : ''}</span>${s.note ? `<small>${esc(s.note)}</small>` : ''}${s.err ? `<small class="bad">${esc(s.err)}</small>` : ''}${(s.sample || []).length ? `<div class="flsample">${s.sample.slice(0, 2).map(it => `<div>${Object.entries(it).filter(([k, v]) => v !== '' && v != null).slice(0, 8).map(([k, v]) => `<span><i>${esc(k)}</i> ${esc(String(v)).slice(0, 160)}</span>`).join('')}</div>`).join('')}</div>` : ''}</li>`).join('')}</ol></details>`;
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

function tabsHead(actions) {
  const L = FL.list || [], ob = FL.ob, drafts = ob ? ob.emails.filter(x => x.status === 'Draft').length : 0;
  const tab = (v, label) => `<button type="button" data-fl="tab" data-v="${v}" aria-pressed="${FL.tab === v}">${label}</button>`;
  return hd('Workflows', L.length ? String(L.length) : 'automations', 'Drag blocks, connect them, and Studio runs them by hand, on a schedule, by webhook or when a lead arrives.', actions || '') +
    `<div class="fltabs"><div class="sseg" role="group" aria-label="Workflows sections">${tab('flows', 'Workflows')}${tab('outbox', 'Outbox' + (drafts ? ` <small>${drafts}</small>` : ''))}${tab('settings', 'Settings')}</div></div>`;
}

// newSheet creates one Google Sheet with every tab and column this
// workflow's sheet blocks use, then fills its link into all of them.
async function newSheet() {
  const tabs = [], heads = {}, add = (t, cols) => { if (!t) return; if (!heads[t]) { heads[t] = []; tabs.push(t); } cols.forEach(c => { if (c && !heads[t].includes(c)) heads[t].push(c); }); };
  const seed = FL.g.seed;
  if (seed) add(seed.tab, seed.headers || []);
  FL.g.nodes.filter(n => n.type.startsWith('sheets.')).forEach(n => {
    const tab = cfgv(n, 'tab') || 'Sheet1';
    if (n.type === 'sheets.write') add(tab, String(cfgv(n, 'columns') || '').split('\n').map(l => l.split('=')[0].trim()));
    else add(tab, String(cfgv(n, 'rules') || '').split('\n').filter(l => l.includes('|')).map(l => l.split('|')[0].trim()).concat(['Status']));
  });
  if (!tabs.length) return toast('This workflow has no sheet blocks.');
  FL.sheetBusy = true; render();
  try {
    const r = await api('POST', '/api/flows/sheet', { title: (FL.rec && FL.rec.name || 'Studio workflow') + ' · Studio', tabs, headers: tabs.map(t => heads[t]), rows: seed && seed.tab === tabs[0] ? seed.rows || [] : [] });
    FL.g.nodes.filter(n => n.type.startsWith('sheets.')).forEach(n => { n.cfg = n.cfg || {}; n.cfg.sheet = r.url; });
    touch(); toast('Sheet created in your Google Drive and linked to every sheet block. Save the workflow to keep it.');
    window.open(r.url, '_blank', 'noopener');
  } catch (e) { toast(e.message); }
  FL.sheetBusy = false; render(); checkGraph();
}

// ---------------- outbox ----------------
async function loadOutbox() {
  try { FL.ob = await api('GET', '/api/outbox'); } catch (e) { toast(e.message); FL.ob = FL.ob || { emails: [] }; }
  if (P.page() === 'flows' && FL.tab === 'outbox') render();
}
const OB_TONE = { Draft: 'butter', Queued: 'sky', Sent: 'sage', Failed: 'pink', Skipped: 'bg', Discarded: 'bg' };
function outboxView() {
  const ob = FL.ob;
  if (!ob) return tabsHead() + '<p class="sempty">Loading…</p>';
  const counts = {}; ob.emails.forEach(x => { counts[x.status] = (counts[x.status] || 0) + 1; });
  const list = ob.emails.filter(x => FL.obFilter === 'All' || x.status === FL.obFilter);
  const filt = ['Draft', 'Queued', 'Sent', 'Failed', 'All'].map(f => `<button type="button" data-fl="ob-filter" data-v="${f}" aria-pressed="${FL.obFilter === f}">${f === 'Draft' ? 'Drafts' : f}${f !== 'All' && counts[f] ? ` <small>${counts[f]}</small>` : ''}</button>`).join('');
  const sel = [...FL.obSel].filter(id => list.some(x => x._id === id));
  const bar = `<div class="obbar"><label class="flcheck"><input type="checkbox" data-ob-all${sel.length && sel.length === list.length ? ' checked' : ''}> Select all</label>
    <span class="flsp"></span>${sel.length ? `<span class="note">${sel.length} selected</span>
    <button type="button" class="sbtn ghost sm2" data-fl="ob-do" data-v="queue"${FL.obBusy ? ' disabled' : ''}>Approve to send</button>
    <button type="button" class="sbtn sm2" data-fl="ob-do" data-v="send"${FL.obBusy || !ob.gmail ? ' disabled' : ''}>Send now</button>
    <button type="button" class="sbtn ghost igdel sm2" data-fl="ob-do" data-v="discard"${FL.obBusy ? ' disabled' : ''}>Discard</button>` : ''}</div>`;
  const row = x => {
    const open = FL.obOpen === x._id, editable = ['Draft', 'Queued', 'Failed'].includes(x.status);
    return `<div class="obrow${open ? ' open' : ''}"><input type="checkbox" data-ob-sel="${esc(x._id)}"${FL.obSel.has(x._id) ? ' checked' : ''} aria-label="Select">
      <button type="button" class="obmain" data-fl="ob-open" data-id="${esc(x._id)}"><b>${x.region === 'US' ? '🇺🇸 ' : ''}${esc(x.name || x.to)}</b><small>${esc(x.to)}${x.check ? ' · ' + esc(x.check) : ''}</small><span>${esc(x.subject)}</span></button>
      <span class="obmeta">${pill(x.status, OB_TONE[x.status])}<small>${esc((x.sent || x.created || '').slice(0, 16))}</small><small>${esc(x.flow || '')}</small></span>
      ${open ? `<div class="obedit">${x.error ? `<p class="adminnote">${esc(x.error)}</p>` : ''}
        <label>To<input type="email" data-ob-f="to" value="${esc(x.to)}"${editable ? '' : ' readonly'}></label>
        <label>Subject<input type="text" data-ob-f="subject" value="${esc(x.subject)}"${editable ? '' : ' readonly'}></label>
        <label>Message<textarea data-ob-f="body" rows="12"${editable ? '' : ' readonly'}>${esc(x.body)}</textarea></label>
        ${editable ? `<div class="flinspbtns"><button type="button" class="sbtn ghost" data-fl="ob-save" data-id="${esc(x._id)}">Save changes</button>
          ${x.status !== 'Queued' ? `<button type="button" class="sbtn ghost" data-fl="ob-one" data-v="queue" data-id="${esc(x._id)}">Approve to send</button>` : `<button type="button" class="sbtn ghost" data-fl="ob-one" data-v="draft" data-id="${esc(x._id)}">Back to drafts</button>`}
          <button type="button" class="sbtn" data-fl="ob-one" data-v="send" data-id="${esc(x._id)}"${ob.gmail ? '' : ' disabled'}>Send now</button>
          <button type="button" class="sbtn ghost igdel" data-fl="ob-one" data-v="discard" data-id="${esc(x._id)}">Discard</button></div>` : ''}</div>` : ''}</div>`;
  };
  const regs = (ob.regions || []).map(r => `${r.name === 'US' ? '🇺🇸 US' : '🇮🇳 India'}: <b>${r.sentToday}</b> of <b>${r.cap}</b> today, ${esc(r.window)} ${esc(r.zone.split('/').pop().replace('_', ' '))} time${r.weekdays ? ' (weekdays)' : ''}, ${r.open ? 'open now' : 'closed now'}${r.ready ? '' : ' · <b>add your US postal address in Settings</b>'}`).join('<br>');
  return tabsHead() + `<div class="spanel obhead"><p class="note">${regs || `<b>${ob.sentToday}</b> of <b>${ob.dailyCap}</b> sent today`}<br>${ob.optouts} unsubscribed.
      Approved emails go out one at a time, spaced out, within your limit. ${ob.gmail ? '' : '<b>Connect Google in Connections to send.</b>'}</p>
      <form class="oboptout" data-ob-optout><input type="email" placeholder="someone@business.com" aria-label="Email to unsubscribe" required><button type="submit" class="sbtn ghost sm2">Unsubscribe them</button></form></div>
    <div class="fltabs"><div class="sseg" role="group" aria-label="Filter">${filt}</div></div>
    ${list.length ? bar + `<div class="oblist">${list.map(row).join('')}</div>` : `<p class="sempty">${FL.obFilter === 'Draft' ? 'No drafts. An “Email them” block set to Draft puts emails here for you to check.' : 'Nothing here.'}</p>`}`;
}
async function obAct(ids, what, extra) {
  FL.obBusy = true; render();
  try {
    const r = await api('POST', '/api/outbox/act', Object.assign({ ids, do: what }, extra || {}));
    toast(r.error ? `${r.done} done. ${r.error}` : `${r.done} ${({ queue: 'approved to send', send: 'sent', discard: 'discarded', draft: 'back in drafts', edit: 'saved' })[what] || 'done'}.`);
    FL.obSel.clear();
  } catch (e) { toast(e.message); }
  FL.obBusy = false; await loadOutbox();
}
function obClick(a, b) {
  if (a === 'ob-filter') { FL.obFilter = b.dataset.v; FL.obSel.clear(); render(); return true; }
  if (a === 'ob-open') { FL.obOpen = FL.obOpen === b.dataset.id ? '' : b.dataset.id; render(); return true; }
  if (a === 'ob-do') { obAct([...FL.obSel], b.dataset.v); return true; }
  if (a === 'ob-one') { obAct([b.dataset.id], b.dataset.v); return true; }
  if (a === 'ob-save') {
    const box = b.closest('.obrow'), v = k => box.querySelector(`[data-ob-f="${k}"]`).value;
    obAct([b.dataset.id], 'edit', { to: v('to'), subject: v('subject'), body: v('body') }); return true;
  }
  return false;
}
document.addEventListener('change', e => {
  const t = e.target; if (P.page() !== 'flows' || FL.tab !== 'outbox' || !t.dataset) return;
  if (t.dataset.obSel) { t.checked ? FL.obSel.add(t.dataset.obSel) : FL.obSel.delete(t.dataset.obSel); render(); }
  if ('obAll' in t.dataset) { const list = FL.ob.emails.filter(x => FL.obFilter === 'All' || x.status === FL.obFilter); FL.obSel = new Set(t.checked ? list.map(x => x._id) : []); render(); }
});
document.addEventListener('submit', async e => {
  const f = e.target; if (!f.matches || !f.matches('[data-ob-optout]')) return;
  e.preventDefault(); const inp = f.querySelector('input');
  try { await api('POST', '/api/outbox/optout', { email: inp.value }); toast(inp.value + ' is unsubscribed.'); inp.value = ''; loadOutbox(); } catch (err) { toast(err.message); }
});

// ---------------- settings ----------------
async function loadSettings() {
  try { FL.set = await api('GET', '/api/flows/settings'); } catch (e) { toast(e.message); }
  if (P.page() === 'flows' && FL.tab === 'settings') render();
}
const SET_FORM = [
  ['AI', 'Used by every AI block unless the block picks its own.', [
    ['aiProvider', 'Default AI', 'provider'], ['aiModel', 'Default model', 'model', 'Blank uses the provider’s standard model'],
    ['business', 'About your business (the AI’s brief)', 'textarea', 'Who you are and how you write. Every AI block starts with this.'],
    ['icp', 'Ideal customer', 'textarea', 'What a great prospect looks like. “Score leads with AI” rates each business against this.'],
    ['hot', 'HOT from score', 'number'], ['warm', 'WARM from score', 'number']]],
  ['Outreach emails', 'For “Email them” blocks and the Outbox.', [
    ['senderName', 'Sender name', 'text'], ['replyTo', 'Replies go to', 'email', 'Blank: the connected Gmail address'],
    ['signature', 'Signature', 'textarea'], ['unsubscribe', 'Unsubscribe line', 'text', '{{link}} becomes each person’s own unsubscribe link'],
    ['dailyCap', 'Most emails a day', 'number', 'Start low (20–40) to protect your Gmail account'], ['gapSecs', 'Seconds between emails', 'number'],
    ['sendFrom', 'Send from', 'time'], ['sendTo', 'Send until', 'time'], ['postal', 'Postal address (optional)', 'textarea', 'Added under India emails when filled in']]],
  ['US outreach', 'For “Email them (US)” blocks. US law (CAN-SPAM) needs a real postal address in every email (a street address, P.O. box or registered mailbox); US emails don’t go out without it.', [
    ['usPostal', 'Postal address', 'textarea', 'Required for US emails'], ['usSenderName', 'Sender name', 'text'], ['usReplyTo', 'Replies go to', 'email', 'Blank: same as India'],
    ['usSignature', 'Signature', 'textarea'], ['usZone', 'US time zone', 'select', 'Hours below are in this zone', ['America/New_York', 'America/Chicago', 'America/Denver', 'America/Los_Angeles']],
    ['usSendFrom', 'Send from', 'time'], ['usSendTo', 'Send until', 'time'], ['usDailyCap', 'Most US emails a day', 'number'], ['usWeekdays', 'Only Monday to Friday', 'bool']]],
  ['Email checks', 'How “Check emails” sorts addresses into Valid, Review and Invalid.', [
    ['roleOk', 'Role addresses (info@, sales@…) count as valid', 'bool'], ['freeOk', 'Free addresses (gmail.com…) count as valid', 'bool'],
    ['siteDom', 'Only addresses on the business’s own website domain count as valid', 'bool'], ['minScore', 'Lowest score for Valid (1–100)', 'number'],
    ['blocked', 'Never email these domains or addresses', 'textarea', 'Commas or one per line: competitors, clients, your own domain'],
    ['rolePrefixes', 'More role prefixes', 'text'], ['freeProviders', 'More free providers', 'text'], ['disposable', 'More throwaway domains', 'text'], ['junk', 'More junk patterns', 'text', 'Text that marks an address as fake, e.g. yourname, domain.com']]],
  ['Limits per run', 'Keep a run from spending too much.', [['maxAi', 'AI calls', 'number'], ['maxLeads', 'Leads added', 'number'], ['maxCrawl', 'Websites read', 'number'], ['country', 'Phone country', 'select', '', ['IN', 'US', 'GB', 'AE', 'SG', 'AU', 'CA']]]],
];
function settingsView() {
  const S = FL.set;
  if (!S) return tabsHead() + '<p class="sempty">Loading…</p>';
  const v = S.settings, ps = S.providers || [];
  const inp = ([k, label, kind, hint, opts]) => {
    const val = v[k], id = 'fs-' + k, a = `id="${id}" data-fs="${k}" data-kind="${kind}"`;
    let i;
    if (kind === 'bool') return `<label class="flcheck"><input type="checkbox" ${a}${val ? ' checked' : ''}> ${esc(label)}</label>`;
    if (kind === 'textarea') i = `<textarea ${a} rows="3">${esc(val || '')}</textarea>`;
    else if (kind === 'provider') i = `<select ${a}><option value="">First one set up${S.aiDefault ? ' (' + esc((ps.find(p => p.id === S.aiDefault) || {}).name || S.aiDefault) + ')' : ''}</option>${ps.map(p => `<option value="${p.id}"${val === p.id ? ' selected' : ''}>${esc(p.name)}${p.ready ? '' : ' · not set up'}</option>`).join('')}</select>`;
    else if (kind === 'model') { const p = ps.find(x => x.id === (v.aiProvider || S.aiDefault)); i = `<input type="text" ${a} list="fsmodels" value="${esc(val || '')}" placeholder="${esc(p ? p.default : '')}"><datalist id="fsmodels">${(p ? p.models : []).map(m => `<option value="${esc(m)}">`).join('')}</datalist>`; }
    else if (kind === 'select') i = `<select ${a}>${opts.map(o => `<option${val === o ? ' selected' : ''}>${o}</option>`).join('')}</select>`;
    else i = `<input type="${kind === 'number' ? 'number' : kind === 'time' ? 'time' : kind === 'email' ? 'email' : 'text'}" ${a} value="${esc(val == null ? '' : val)}">`;
    return `<label for="${id}">${esc(label)}${hint ? `<small>${esc(hint)}</small>` : ''}</label>${i}`;
  };
  return tabsHead(`<button type="button" class="sbtn" data-fl="set-save"${FL.setBusy ? ' disabled' : ''}>${FL.setBusy ? 'Saving…' : 'Save settings'}</button>`) +
    `<p class="note">Only you can change these: Studio has a single admin login, and Claude’s connector can’t read or edit workflows or their settings. Keys stay in Connections${S.secrets && S.secrets.length ? `; workflow secrets set: ${S.secrets.map(x => `<code>{{secret.${esc(x)}}}</code>`).join(' ')}` : ' (add API keys for HTTP request blocks under Connections → Workflow secrets)'}.</p>
    <div class="flsetgrid">${SET_FORM.map(([title, blurb, fields]) => `<section class="spanel"><h2>${esc(title)}</h2><p class="note">${esc(blurb)}</p><div class="flfields">${fields.map(inp).join('')}</div></section>`).join('')}</div>`;
}
async function saveSettings() {
  const out = Object.assign({}, FL.set.settings);
  document.querySelectorAll('[data-fs]').forEach(el => {
    const k = el.dataset.fs, kind = el.dataset.kind;
    out[k] = kind === 'bool' ? el.checked : kind === 'number' ? (el.value === '' ? 0 : +el.value) : el.value;
  });
  FL.setBusy = true; render();
  try { const r = await api('PUT', '/api/flows/settings', out); FL.set.settings = r.settings; toast('Workflow settings saved.'); FL.info = Object.assign(FL.info, (await api('GET', '/api/flows/blocks'))); }
  catch (e) { toast(e.message); }
  FL.setBusy = false; render();
}

function pFlows() {
  if (FL.list === null) { loadAll(); return hd('Workflows', 'automations', '', '') + '<p class="sempty">Loading…</p>'; }
  if (FL.view === 'edit' && FL.rec) return editView();
  if (FL.tab === 'outbox') return outboxView();
  if (FL.tab === 'settings') return settingsView();
  return listView();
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
  if (from && from.id !== n.id && !FL.g.edges.some(e => e.from === from.id && e.to === n.id)) { const p0 = portsOf(from)[0]; const e2 = { from: from.id, to: n.id }; if (p0) e2.port = p0; FL.g.edges.push(e2); }
  FL.sel = n.id; FL.selEdge = -1; touch(); render(); checkGraph();
}
function nextSpot() {
  const last = FL.g.nodes[FL.g.nodes.length - 1];
  if (!last) return [40, 50];
  return last.x + NW + 38 > 900 ? [40, last.y + 230] : [last.x + NW + 38, last.y];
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
    if (a === 'new') { FL.tpl = !FL.tpl; FL.tab = 'flows'; return render(); }
    if (a === 'tab') { if (FL.view === 'edit' && FL.dirty && !confirm('Leave without saving your changes?')) return; FL.view = 'list'; FL.rec = null; FL.tab = b.dataset.v; if (FL.tab === 'outbox') loadOutbox(); if (FL.tab === 'settings') loadSettings(); return render(); }
    if (a === 'hook') { api('GET', `/api/flows/${FL.rec._id}/hook`).then(r => { FL.hook = r.url; render(); }).catch(err => toast(err.message)); return; }
    if (a === 'copy-hook') { navigator.clipboard?.writeText(FL.hook).then(() => toast('Link copied.')); return; }
    if (a === 'new-sheet') { newSheet(); return; }
    if (a === 'dup-node') { const n = FL.g.nodes.find(x => x.id === FL.sel); if (!n) return; const c = JSON.parse(JSON.stringify(n)); c.id = uid(); c.x += 30; c.y += 40; FL.g.nodes.push(c); FL.sel = c.id; touch(); render(); return checkGraph(); }
    if (a === 'rule-add' || a === 'rule-del') {
      const fs = b.closest('[data-flrules]'); if (!fs) return;
      let txt = readRules(fs);
      if (a === 'rule-add') txt = (txt ? txt + '\n' : '') + ' | is not empty | ';
      else { const keep = txt.split('\n'); const rows = keep.filter(l => l.includes('|')); rows.splice(+b.dataset.i, 1); txt = (keep[0] && keep[0].startsWith('match:') ? keep[0] + '\n' : '') + rows.join('\n'); }
      setCfg(fs.dataset.flrules, txt); render(); return checkGraph();
    }
    if (FL.tab === 'outbox' && obClick(a, b)) return;
    if (FL.tab === 'settings' && a === 'set-save') return saveSettings();
    if (a === 'tpl') return newFromTpl(TPL[+b.dataset.i]);
    if (a === 'open') { const r = (FL.list || []).find(x => x._id === id); if (r) { FL.hook = ''; openFlow(r); } return; }
    if (a === 'back') { if (FL.dirty && !confirm('Leave without saving your changes?')) return; FL.view = 'list'; FL.rec = null; FL.tab = 'flows'; return render(); }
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
    const pn = port.dataset.pn || '';
    e.preventDefault(); drag = { kind: 'link', from: n.id, port: pn }; FL.link = { a: portXY(n, 'out', pn), b: portXY(n, 'out', pn) };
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
    if (to && !blk(to.type).trigger && !FL.g.edges.some(x => x.from === d.from && (x.port || '') === d.port && x.to === to.id)) { const e2 = { from: d.from, to: to.id }; if (d.port) e2.port = d.port; FL.g.edges.push(e2); touch(); render(); return checkGraph(); }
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
  if (t.dataset.flf && t.type !== 'checkbox' && t.tagName !== 'SELECT') setCfg(t.dataset.flf, t.type === 'number' ? (t.value === '' ? '' : +t.value) : t.value);
  if (t.dataset.part) { const fs = t.closest('[data-flrules]'); if (fs) setCfg(fs.dataset.flrules, readRules(fs)); }
  if (t.dataset.fln && t.type !== 'checkbox') { const n = FL.g.nodes.find(x => x.id === FL.sel); if (n) { n[t.dataset.fln] = t.value; if (!t.value) delete n[t.dataset.fln]; touch(); const h = document.querySelector(`.flnode[data-node="${n.id}"] .flnh b`); if (h && t.dataset.fln === 'name') h.textContent = t.value || blk(n.type).name; } }
  if ('flName' in t.dataset && FL.rec) { FL.rec.name = t.value; touch(); }
  if (t.dataset.fs && FL.set && t.type !== 'checkbox') FL.set.settings[t.dataset.fs] = t.dataset.kind === 'number' ? +t.value : t.value;
});
document.addEventListener('change', async e => {
  const t = e.target; if (!t.dataset || P.page() !== 'flows') return;
  if (t.dataset.flf && t.type === 'checkbox') { setCfg(t.dataset.flf, t.checked); render(); return checkGraph(); }
  if (t.dataset.flf && t.tagName === 'SELECT') { setCfg(t.dataset.flf, t.value); render(); return checkGraph(); }
  if (t.dataset.flf === 'values') { render(); return checkGraph(); } // Route by value's outputs
  if (t.dataset.flf) checkGraph();
  if (t.dataset.part === 'op' || 'flruleAny' in t.dataset) { const fs = t.closest('[data-flrules]'); if (fs) { setCfg(fs.dataset.flrules, readRules(fs)); render(); return checkGraph(); } }
  if (t.dataset.fln === 'off') { const n = FL.g.nodes.find(x => x.id === FL.sel); if (n) { if (t.checked) n.off = true; else delete n.off; touch(); render(); } return; }
  if (t.dataset.fs) { // settings form
    FL.set.settings[t.dataset.fs] = t.type === 'checkbox' ? t.checked : t.dataset.kind === 'number' ? +t.value : t.value;
    if (t.dataset.kind === 'provider') render();
    return;
  }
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
document.addEventListener('toggle', e => { if (e.target.classList && e.target.classList.contains('fladv')) FL.advOpen = e.target.open; }, true);
window.addEventListener('beforeunload', e => { if (FL.view === 'edit' && FL.dirty) { e.preventDefault(); e.returnValue = ''; } });

window.AMC.pages.flows = pFlows;
})();
