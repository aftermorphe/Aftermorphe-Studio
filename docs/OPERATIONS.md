# Aftermorphe Studio — operations guide

Step-by-step setup and day-to-day details for each part of Studio. For an overview, architecture and security, see the [README](../README.md).

## Quick start (no Notion needed)

```bash
cp .env.example .env
go run ./cmd/hashpw            # paste the output into ADMIN_PASSWORD_HASH
openssl rand -hex 32           # paste into SESSION_SECRET; set ADMIN_EMAIL too
make dev                       # in-memory leads, http://localhost:8080
```

Open http://localhost:8080 for the site and http://localhost:8080/studio/ for Studio.

## Set up Notion

1. In Notion, go to **Settings → Connections → Develop or manage integrations** and create an **internal integration** for your workspace. Copy its secret into `NOTION_TOKEN`.
2. Create a page called **Aftermorphe CRM**. On that page open **••• → Connections** and add your integration.
3. Put the page's link in `NOTION_PARENT_PAGE`. On first start the server finds the **Leads** and **Activities** databases on that page, or creates them with every field. Nothing else to run.
   (Prefer fixed IDs? `make notion-setup PARENT=<page link>` prints `NOTION_LEADS_DB` and `NOTION_ACTIVITIES_DB`, which take priority.)
4. In Notion, open **Leads** and add a **Board** view grouped by **Stage**, plus any views you like (Follow-ups due, Hot leads).

### Website leads with no code (optional)

Notion has built-in forms. On the Leads database, **+ New view → Form**, add the questions, and share the form link. Submissions become leads that Studio picks up on its next sync. The site's own form already posts to `/api/public/lead`, so you only need this for campaigns elsewhere.

## Deploy on Google Cloud Run (recommended: free)

Cloud Run runs the Docker image, scales to zero when idle and starts a new instance in well under a second (the image is ~12 MB, no runtime to boot). Business use is allowed. The always-free monthly allowance is 2 million requests plus 180,000 vCPU-seconds, far more than an agency site and CRM use. A Google Cloud billing account (card) is required, but you pay nothing inside the allowance; set a budget alert anyway.

1. In the Google Cloud console create a project (e.g. `aftermorphe`) and enable billing.
2. **Billing → Budgets & alerts**: add a budget of ₹100 with email alerts.
3. **Cloud Run → Deploy container → Service → Continuously deploy from a repository**. Connect GitHub, pick `aftermorphe/Aftermorphe-Studio`, branch `^main$`, build type **Dockerfile**.
4. Settings:
   - Region **asia-south1 (Mumbai)**
   - Authentication: **Allow unauthenticated invocations** (it's a public website)
   - Billing: **Request-based**; Minimum instances **0**; Maximum instances **2**
   - Memory **256 MiB**, CPU **1**, Concurrency **80**
5. **Variables & Secrets**: add `NOTION_PARENT_PAGE`, `ADMIN_EMAIL`, `TRUST_PROXY=true` as variables. Put `NOTION_TOKEN`, `ADMIN_PASSWORD`, `SESSION_SECRET` (any 64 random characters) and optionally `ANTHROPIC_API_KEY` in **Secret Manager** and reference them (the free allowance covers 6 secrets).
6. Create. Every push to `main` rebuilds and redeploys. Open `<service-url>/healthz`; `"notionReady": true` means Notion is connected.
7. Custom domain: **Cloud Run → Manage custom domains**, or put the domain on Cloudflare (free) and point it at the service.

How the cache behaves: each instance keeps leads in memory and, before answering, pulls changes from Notion if its copy is older than `SYNC_INTERVAL_SECONDS`. After an idle spell the first Studio request loads all leads (about a second per few hundred). Public pages never touch Notion.

## Deploy on Vercel (needs the paid Pro plan)

Vercel runs the Go server as-is: it detects `go.mod` and `cmd/server/main.go`, and the server listens on Vercel's `PORT`. `vercel.json` pins the function to Mumbai (`bom1`).

1. Import the GitHub repo into Vercel (Framework preset: Go). Every push to `main` deploys to production; pull requests get preview URLs.
2. In **Project → Settings → Environment Variables** add, marked **Sensitive**: `NOTION_TOKEN`, `ADMIN_PASSWORD` (12+ characters), `SESSION_SECRET`, and optionally `ANTHROPIC_API_KEY`. Add as plain: `NOTION_PARENT_PAGE`, `ADMIN_EMAIL`, `TRUST_PROXY=true`.
3. Redeploy. Open `/healthz`: `"notionReady": true` means the databases were found or created.

How the cache behaves on Vercel: each running instance keeps leads in memory. Before answering, a request checks the copy's age and pulls changes from Notion if it's older than `SYNC_INTERVAL_SECONDS`. A fresh instance loads everything on its first request, which takes about a second per few hundred leads. Public pages are cached on Vercel's edge (purged on every deploy), so the website itself never waits on the server.

**Plan:** Vercel's free Hobby plan is for personal, non-commercial use only, so a business site needs **Pro** ($20/month). Use Cloud Run to stay free.

## Deploy on Fly.io (alternative, always-on)

```bash
fly launch --no-deploy --copy-config
fly secrets set NOTION_TOKEN=... NOTION_PARENT_PAGE=... ADMIN_EMAIL=... ADMIN_PASSWORD=... SESSION_SECRET=...
fly deploy
```

`fly.toml` keeps one machine always on, so the cache stays warm. Any Docker host works too.

## Studio sections

Leads live in their own Notion databases (Leads, Activities). Everything else is a simple collection, each its own database on the same Notion page, created automatically on first use:

| Studio page | Notion database |
|---|---|
| Clients | Clients |
| Campaigns | Campaigns |
| Invoices | Invoices |
| Content planner | Content |
| Tasks | Tasks |
| Website → Testimonials / Work | Testimonials, Work (tick **Visible** to show on the site) |
| Website → Prices | Prices (seeded with the site's current packages and à la carte services) |
| Skills | Skills (your own and imported SKILL.md files; seven built-in skills ship with Studio) |
| Decks & carousels → Your designs | Designs (decks saved to Drive) |
| Generate → History | Generations (every image run: model, quality, cost, Drive links) |
| Insights → Expenses | Expenses (manual costs: subscriptions, hosting, freelancers…; image runs come from Generations) |
| Insights → Analytics | Website stats (one row per day from the site's own visit counter) |

The public site reads visible testimonials, projects and prices from `/api/public/site` (cached 30 seconds), so edits in Studio or Notion appear without a deploy.

## Google: Gmail, Calendar & Meet, Drive, Sheets

Studio connects to one Google account (the agency's). In **Connections → Connect Google** the admin approves access once; Studio stores only the refresh token, in the Secret Manager secret named by `GOOGLE_TOKEN_SECRET`.

What it does: send email from Gmail (lead drawer, client and invoice forms, with templates), schedule calls with Meet links (invites sent, logged on the lead), list upcoming meetings on Home, keep files in an "Aftermorphe Studio" Drive folder (Files page), and export any table to a new Google Sheet.

Scopes: `gmail.send`, `calendar.events`, `drive.file` (only files Studio created), `spreadsheets` (workflows read and update the admin's own sheets), plus `openid email`. If Google was connected before the Sheets scope was added, reconnect it once in Connections.

Setup (Google Cloud project): enable the Gmail, Calendar, Drive and Sheets APIs; configure the OAuth consent screen (External, In production); create an OAuth client of type Web application with redirect URI `<PUBLIC_URL>/api/google/callback`. Then set `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` (secret) and `GOOGLE_TOKEN_SECRET=GOOGLE_TOKEN`, create that secret with any placeholder value, and give the service account Secret Version Manager on it.

## Workflows (Automate → Workflows)

Workflows are graphs of blocks: one start block (by hand, on a schedule, a webhook or a new lead) and steps that pass a list of items along. **If / else**, **Route by value** and **Check emails** have one output per outcome, and any step can send failures to an **Error** output (More settings → If it still fails), retry, or be turned off. Text settings take templates: `{{name}}`, `{{response.data.0.id}}`, with filters such as `{{name | title}}`, `{{email | default: none}}` or `{{siteText | truncate: 400}}`.

- **Lead generation:** Read a Google Sheet → Find local businesses (one Maps search per row) → Remove duplicates → Read their website (homepage plus contact/about pages: emails, phones, social links) → Check emails (syntax, junk, disposable, null MX, MX/A records, role and free addresses; Valid, Review or Invalid) → Verify emails (optional, paid: NeverBounce, ZeroBounce, MillionVerifier or Hunter in Connections) → Score leads with AI (0–100, HOT/WARM/COLD, reason, opening line) → Save to a Google Sheet (update or add by a key column; creates the tab and headers) → Email them → Add to Leads. The **Lead machine** template wires all of it.
- **Decision makers:** “Find the decision maker” looks up the owner's or a department head's work email from the website domain with AnyMail Finder or Hunter (Connections → Decision-maker email finder), with Found / Not found outputs. Its outputs are Valid, Risky (may not exist: don't email) and Not found. The **Decision-maker outreach** template mirrors the popular n8n build: sheet rows with Status “run” (type, location, number) → Maps → businesses with a website → CEO email → website text → AI icebreaker → “Emails” tab and Outbox drafts; each search row is marked “done” when picked up so paid searches never repeat. “Save to a Google Sheet” can also update the row an item was read from (e.g. Status = done).
- **Brands running Meta ads:** “Run an Apify scraper” runs any Apify actor (token in Connections → Apify); the default is a Meta Ad Library scraper, because Meta's own Ad Library API returns no ordinary commercial ads outside the EU and no spend for any commercial ad. “Group by” turns ads into one item per advertiser with a count and first/last dates, `{{firstStartDate | days_since}}` gives days advertising, and “Look up their Instagram” adds followers and engagement through Studio's Instagram connection. The **Brands running Meta ads** template keeps brands with 100–10k followers and 3+ live ads (all editable), and “Create a new sheet for this workflow” (in any sheet block) makes the Google Sheet with every tab and column, seeded with niches.
- **US outreach:** “Email them (US)” uses the US sender, signature and **postal address** (required by CAN-SPAM; US emails won't draft or send without it), and queued US emails go out only in US business hours (time zone, hours, weekdays and daily limit under Workflow settings → US outreach). The Outbox shows each region's count and hours. “Find the decision maker” tries services in order (AnyMail Finder, Findymail, LeadMagic, Hunter: whichever are in Connections) until one returns a valid email. The **US brands running Meta ads** template runs the Meta Ad Library search for US niches through that chain.
- **AI blocks** use any provider set up in Connections (OpenAI, Gemini, Anthropic, OpenRouter or an OpenAI-compatible service); each block can pick its own provider and model.
- **Outreach email** never goes straight from a workflow: “Email them” either drafts to the **Outbox** (approve, edit, send or discard there) or queues the email. Queued emails go out one at a time within the sending hours, up to the daily limit, with a Reply-To, a signature and a one-click unsubscribe link (`/u/…`, with `List-Unsubscribe`). Unsubscribed addresses, blocked domains and anyone emailed in the last 30 days are skipped.
- **Workflow settings** (Workflows → Settings) hold everything blocks share: default AI and model, the business brief and ideal customer, HOT/WARM thresholds, sender name, reply-to, signature, unsubscribe line, daily limit, spacing and sending hours, email-check rules (role/free addresses, blocked domains, extra junk and disposable lists, minimum score) and per-run limits. Only the signed-in admin can change them; Claude's connector can't read or edit workflows, their settings or the Outbox.
- **HTTP request** blocks call any public API (private and cloud-metadata addresses are refused). Keys go in Connections → Workflow secrets and are used as `{{secret.name}}`; run logs never show them.
- **Webhook** workflows get a private signed link (shown in the start block after saving); POST a JSON object or list to start a run.
- Runs are logged (Runs button) with items in and out of each output and a few sample items.

## Client projects

**Clients → a client's name** opens their project: their Drive folders, every file in them (with thumbnails), what Studio generated for them, and their campaigns, content, tasks and audits. **Generate for <client>** opens Generate with that client chosen.

Everything is filed in one tree inside the "Aftermorphe Studio" Drive folder:

```
Aftermorphe Studio/
  Aftermorphe/        our own brand
  Prospects/<name>/   work for someone not onboarded yet
  Clients/<name>/     created when the client is added (or with "Set up folders");
                      the prospect folder moves here with everything in it
```

Each of those has `01 Brand assets`, `02 Images`, `03 Videos`, `04 Audio`, `05 Decks & docs`, `06 Audits`. Generated images go to `02 Images`; uploads on the project page go to the folder you pick (videos and audio are filed by type). The client's folder link is saved in their **Drive folder** field.

## Instagram: plan, schedule and publish

**Plan → Instagram** shows the connected account (followers, posts, today's API publishing allowance), the queue of planned posts and how recent posts did (likes, comments, reach, saves). **+ New post** opens the composer: caption (2,200 characters, 30 hashtags), format, date and time (India time), an AI-generated label, and media picked from the brand's Drive folders (up to 10 images for a carousel, or one video for a reel). **Save draft**, **Mark ready**, **Schedule** or **Publish now** (asks to confirm, because it's public).

Posts are the content plan's records, so the Content planner, this page and Claude (through the Studio connector: `instagram_overview`, `list_media`, `create_record`/`update_record` on posts) all work on the same list. **Scheduling and publishing are done only in the Studio panel**: Claude can draft posts and mark them Ready, but the server refuses Scheduled (and the publish fields) from the connector, there's no publish tool, and if Claude changes a scheduled post it goes back to Ready until you schedule it again. A post with status **Scheduled**, media and a date is published at its time (10:00 if no time is set); it becomes **Posted** with its Instagram link, or **Failed** with Meta's reason. Meta fetches the media from short-lived signed links to Studio (`/m/...`), and PNGs are sent as JPEG.

**End card.** Every post can close with the brand's end card (for Aftermorphe, the "Your brand, after the morph" slide). On the Instagram page, **End card** picks a slide from a live post and saves it to the brand's **01 Brand assets** folder as "End card …"; any image named that way there works too, and the newest one is used. Posts with **Add end card** ticked (the default for new posts, including Claude's) get it as the last slide when they're published, so a single image goes out as a two-slide carousel; reels and stories never get it, and it's never added twice or past 10 slides.

Each running Studio instance checks for due posts every minute. Cloud Run stops idle instances, so add a **Cloud Scheduler** job that calls the private link shown at the bottom of the Instagram page every 5 minutes (HTTP POST, no body). A post is claimed in Notion before it's sent, so two instances can't publish it twice.

**Set up publishing (once).**
1. In Business Suite → Settings → Business assets → **Instagram profiles**, add @aftermorphe to the Aftermorphe portfolio (log in to Instagram when asked).
2. On @aftermorphe, **Assign people** → AuditReader with **Content** and **Insights**.
3. In the developer app, make sure the Instagram publishing permission is available (Use cases → Instagram), then on AuditReader **Generate token** again with `instagram_content_publish` added to the existing permissions.
4. Paste the new token, and @aftermorphe's Instagram account ID (17841…), in **Connections → API keys → Meta** (this needs `INTEGRATIONS_SECRET`; or update the `META_ACCESS_TOKEN` secret and set `META_PUBLISH_IG`).
5. Add the Cloud Scheduler job above.

## Insights: Analytics and Expenses

**Insights → Analytics** is Aftermorphe's own marketing dashboard (7, 14, 30 or 90 days, each compared with the period before):

- **Overall summary**: followers, Instagram reach, engagement rate, ad spend (in ₹), leads and cost per lead, website visitors and the share who became leads; a funnel from Instagram reach → profile visits → website taps → website visitors → leads → won; leads by source; daily visitors, leads, Instagram reach and ad spend.
- **Instagram**: accounts reached, views, accounts engaged, profile visits, website taps (Meta keeps 30 days of account insights), posts published, average reach, engagement rate (interactions ÷ reach), saves and shares; results by format; daily reach and new followers; best day to post; top posts.
- **Instagram ads**: spend, impressions, reach, link clicks and CTR, results and cost per result, CPM/CPC or ROAS; spend per day; campaigns; top ads. Set up once: share Aftermorphe's ad account with the AuditReader system user (**View performance**), keep `ads_read` in its token, and enter the ad account number in **Connections → API keys → Meta → Aftermorphe's own ad account ID** (or `META_OWN_AD_ACCOUNT`).
- **Website**: visitors, page views, sessions, new vs returning, bounce rate, time on page; daily visits; sources (referring site or `utm_source`), top pages, devices, hours of the day (India time) and UTM campaigns. The public site counts visits itself with a small cookie-free script (`web/site/t.js` → `POST /api/public/hit`): bots, browsers with Do Not Track and anyone who has opened Studio in that browser aren't counted. Counts are kept per day in memory and added to the day's **Website stats** row in Notion every 2–3 minutes.

Results are cached for 10 minutes (**Refresh** fetches again).

**Insights → Expenses** adds up what Aftermorphe spends. Image generation costs are counted automatically from the Generations log (in USD); add everything else with **+ Add expense** (amount in ₹ or $, category, vendor, client, and **Repeats** once, monthly or yearly). Every cost is converted at **that day's** USD→INR reference rate (Frankfurter, from the European Central Bank and other central banks; weekends use the previous working day; rates are cached), so switch **₹ INR / $ USD** to see all totals in either currency. The page shows the total, this month so far, AI & API costs, today's rate, spend by month, by category, by client, by vendor and by image model, the last 30 days, and every entry. Creative director tokens are listed but not priced. Claude can add expenses through the connector (`create_record` type `expenses`).

## Studio files (Drive folders)

Everything Studio saves lives in the **Aftermorphe Studio** folder on Drive, one folder per brand:

```
Aftermorphe Studio/
  Aftermorphe/          our own work
  Clients/<client>/     (or the client's own Drive folder, once set up)
  Prospects/<name>/     audits and work before someone becomes a client
    01 Brand assets · 02 Images · 03 Videos · 04 Audio · 05 Decks & docs · 06 Audits · 07 Exports
```

Folders are made the first time something needs them: generated images go to the brand's **02 Images**, audit data, reports and audit decks to **06 Audits**, decks to **05 Decks & docs**, Sheets exports to Aftermorphe's **07 Exports**. **Create → Files** browses this tree (breadcrumbs, folders first, search), makes new folders, uploads into the folder you're in (from the top level, into Aftermorphe's folder for the file's type), and **Tidy up** moves loose files left at the top by older versions into their brand's folders.

## Invoices

**Money → Invoices** makes invoices, quotations and proformas (the feature set is modelled on Refrens, in Studio's own look).

- **List**: tabs for invoices, quotations and proformas; invoiced and received this month, outstanding and overdue; what clients owe by days overdue (ageing); filters by status and search. Each row shows the balance, the status (Draft, Sent, Partially paid, Paid, Overdue, Cancelled; quotations: Accepted, Declined) and **Seen** once the client opened the link.
- **Builder** with a live preview of the client's copy: number (INV-, QUO-, PRO- per year), dates with 7/15/30-day due shortcuts, PO number, INR or USD; billed by (from **Business details**: address, GSTIN, PAN, bank account, UPI ID, signatory, default terms) and billed to (pick a client to fill GSTIN, address and state, or save a new one to Clients); place of supply sets **CGST + SGST** (same state) or **IGST** (another state), **zero-rated under LUT** for clients outside India, or no GST (bill of supply); items with SAC/HSN, quantity, unit, rate and GST rate, or picked from the price list; percentage or flat discount, additional charges with their own GST, round-off and the total in words (lakh/crore for INR); bank and UPI details, notes, terms, signature line and accent colour.
- **Payments**: record part payments with date, method, reference and TDS deducted; the invoice turns Partially paid, then Paid, by itself.
- **Client link** (`/i/{id}/{signature}`): a read-only copy the client can download as PDF, pay by UPI (a `upi://` link for the balance) or, for quotations, accept or decline. Copy the link, a ready WhatsApp message, or email it from Studio. Quotations and proformas turn into invoices in one click; any document can be duplicated.

The server works out the totals from the line items on every save (`internal/invoice`), so the amount and status always match what the client sees, including invoices Claude creates through the connector.

## Calls with clients

**+ Schedule a call** on Home, **Call** on each client (Clients table and the client's project page) and **Schedule call** in a lead's drawer open the same form: title, date, time, length, guests (pick from clients and leads, or type emails) and agenda, with a Google Meet link. **Create and invite** creates the event in the agency Google Calendar and Google emails the invite to every guest; afterwards **Copy invite for WhatsApp** copies the time and Meet link to paste in a chat. Needs Google connected (Connect → Connections).

## API keys from Studio (Connections → API keys)

**Connect → Integrations** takes the API keys for generative providers: OpenAI (images now, Sora video later), Google Gemini API (Veo, Imagen), ElevenLabs (voice, music, sound effects), Suno (music, through the API service you use) and Seedance (BytePlus ModelArk video). Paste a key and **Save**; **Test key** checks it with a free read-only call (OpenAI, Google, ElevenLabs). Keys are never sent back to the browser, only their last 4 characters, and a new key works straight away without a redeploy. A key saved here wins over the same key set as a server setting (e.g. `OPENAI_API_KEY`); **Remove** goes back to the server setting.

Keys are kept together, as one JSON value, in the Secret Manager secret named by `INTEGRATIONS_SECRET`. One-time setup: **Secret Manager → Create secret** `STUDIO_INTEGRATIONS` (value `{}`), give the Cloud Run service account **Secret Manager Secret Accessor** and **Secret Manager Secret Version Manager** on it, and set `INTEGRATIONS_SECRET=STUDIO_INTEGRATIONS` on Cloud Run. Without it, keys pasted in Studio last until the next restart.

## Claude connector (uses your Claude plan, no API key)

Studio doesn't call Claude. Instead it is a **custom connector** (a remote MCP server at `/mcp`) that the admin adds to their own Claude account, so Claude runs on the admin's Claude plan and uses Studio's tools:

- `studio_overview`: pipeline by stage, follow-ups due, overdue invoices, unpaid totals, tasks due, content this week, retainers
- `list_records` (leads, clients, campaigns, invoices, tasks, posts, designs, prices, testimonials, work, Drive files) and `get_lead` (with its timeline)
- `create_lead`, `update_lead`, `log_activity`, `create_record`, `update_record`
- `list_skills`, `get_skill`: house styles Claude follows
- `upcoming_meetings`, `send_email` (Gmail), `schedule_meeting` (Calendar + Meet), only after the admin approves
- `build_deck`: a branded PowerPoint deck or carousel saved to Drive
- `generate_images`, `edit_image`: campaign images with OpenAI, saved to Drive (see below); `list_records` type `generations` lists past runs

Setup: Studio → **Claude** shows the connector URL. In Claude, open Customize → Connectors → Add custom connector, paste the URL and choose "No sign-in". The URL ends in a token derived from `SESSION_SECRET`; alternatively use `<PUBLIC_URL>/mcp` with a request header `Authorization: Bearer <token>`. Changing `SESSION_SECRET` rotates the token. The endpoint speaks MCP 2026-07-28 (stateless) and the older initialize-based versions, answers with JSON, never logs the token, and rate-limits requests.

For Canva designs on the brand kit, turn on Canva's own connector in Claude; Claude takes the outline from Studio and builds it there.

## Skills, decks & carousels

**Skills** are instructions Claude follows (seven built in, plus your own and imported `SKILL.md` files, kept in the Notion "Skills" database). Claude reads them through the connector.

**Decks & carousels**: write or paste an outline (for example one Claude wrote) and Studio builds a branded `.pptx` itself: a 16:9 deck with a cover, or 1080×1350 Instagram carousel slides, in three styles. Download it or save it to the Drive folder; saved decks are listed from the Notion "Designs" database. Claude can do the same with `build_deck`.

## Generate: campaign images (OpenAI)

**Create → Generate** turns a product photo into campaign visuals with OpenAI's Image API: **GPT Image 2.6 Flare** for fast drafts, **Sunburst** for finals, and **GPT Image 2** as a third option.

The page is the **History** (newest first, 10 runs a page, grouped by day) with a compact **prompt bar** docked at the bottom. When you generate, the bar clears for the next idea and the new run appears at the top of History with live progress. **Click any image** to open the viewer: the image large, its prompt and settings, and actions: Copy prompt, Use as reference, Use as product, Reuse prompt (puts the brief and settings back in the bar), More like this, Edit image (type the change; optionally on Sunburst), Final in Sunburst, Download and Open in Drive. Arrow keys move between images; Esc closes.

- The tiles at the top of the bar hold the product photo (kept as the subject; click it to say what mustn't change, e.g. "bottle, label, cap") and up to 8 **references**, each with one job (click a reference to change it). References guide the look; they aren't copied. You can also drop files onto the bar, or **paste** them straight into the brief (Ctrl/Cmd+V): images, GIFs and videos (a video or GIF is sent as a still frame). Each one is tagged in the order it was added — **@Image1**, **@Image2**, **@Video1** — and the tag is typed into the brief at the cursor, so you can write "the lighting of @Image2 on the product from @Image1". The tags reach the model with each reference.
- Type the brief, then use the pills: model (with its maker's logo), aspect ratio (1:1, 4:5, 9:16, 16:9), quality, number of variations, and the Direction preset (only when no skill is the director). **@** picks the creative director skill; the sliders button sets client and campaign (the campaign also filters the history). Press the arrow (or Cmd/Ctrl+Enter) to generate. The bar shows this month's spend against the cap.
- Model logos load from `web/studio/logos/<maker>.svg` (for example `openai.svg`). Add the official logo file there; until then a neutral badge with the maker's initial shows.
- History thumbnails come from Drive through `/api/images/thumb/{id}`, which serves only files that appear in the Generations log, scaled to 640 px (or `?w=` up to 2048 for the viewer) and cached in memory (48 MB).
- Every run stores its exact time in the **Time** column, so history is ordered correctly within a day.
- Generations tables made before a Studio update get any new columns added automatically the first time they're used, so logging keeps working.
- Pick a variation, then **Edit with prompt**, **More like this**, or **Final in Sunburst**.
- Every image is saved to the "Aftermorphe Studio" Drive folder (when Google is connected) and every run is logged in the Notion **Generations** database with its model, quality, size, prompt and cost.

**Creative director (your skill).** Pick a skill in **Creative director** (your imported ones, such as an ad-campaign skill, are offered; one whose name mentions a campaign is the default). Studio then runs it the way ChatGPT does: an OpenAI chat model (`OPENAI_DIRECTOR_MODEL`, default `chat-latest`, the latest model used in ChatGPT) reads the skill, your brief and the photos, writes the art direction and the final prompt, and GPT Image makes the images from that prompt. The prompt is shown under the results and saved in the Generations log, with the director's token use. The director runs only after the approval and budget checks pass, so a refused run costs nothing. Its tokens are logged but not yet counted in the image cost. While a skill is the director the Direction presets are switched off, so they can't override the skill's own look; they come back with "Studio template". Choose "Studio template" to skip the director.

Reference roles: Composition, **Whole look** (framing plus light, flash, grain and mood), Model & styling, Lighting & style, Mood & setting.

**Spend controls.** Costs are worked out from the token usage OpenAI reports, at standard-tier prices (December 2026: image output $30, image input $8, text input $5 per million tokens, the same for Flare and Sunburst). Sunburst runs need an explicit approval, with an estimate once there's history at that setting. New runs stop once the month's spend reaches `IMAGE_MONTHLY_CAP_USD` (default $25), and at most `IMAGE_DAILY_LIMIT` images (default 50) are made a day. Also set a monthly budget on your OpenAI project, because Studio's total only counts runs it made.

**Setup.**
1. At platform.openai.com create a project for Aftermorphe, add credit, set a monthly budget, and create an API key for that project. Image models may need your organization to be verified first.
2. Paste the key in **Connections → API keys → OpenAI** (see API keys below). Or the server-setting way: in Google Cloud, **Secret Manager → Create secret** `OPENAI_API_KEY` with the key, give the Cloud Run service account **Secret Manager Secret Accessor** on it, then in **Cloud Run → Edit & deploy new revision → Variables & Secrets** reference it as the environment variable `OPENAI_API_KEY`. Optionally add `IMAGE_MONTHLY_CAP_USD` and `IMAGE_DAILY_LIMIT` as plain variables.
3. Raise the Cloud Run **request timeout** to 300 seconds (a Sunburst run at high quality can take a few minutes).

Claude can do the same through the connector: it reads the **Ad image prompts** skill, shows you the brief, and calls `generate_images`. Product photos and references must be in the Studio Drive folder (upload them on the **Files** page). Sunburst calls need your yes.

## Audits: Instagram & Meta Ads

**Clients → Audits** runs an end-to-end audit of a client's Instagram and Meta ads.

1. **New audit** gives you a private link for the client (`/a/<token>`, not indexed). On that page the client either **shares read-only access** with Aftermorphe's Business ID (their Facebook Page, Instagram account and ad account, as a partner in Business Settings) or **uploads two CSV exports** (Meta Business Suite → Insights → Content → Export; Ads Manager → Ads → Export → CSV). The page links a downloadable step-by-step PDF, `web/site/guides/aftermorphe-audit-connection-guide.pdf` (served at `/guides/aftermorphe-audit-connection-guide.pdf`). The audit is a paid service (₹999).
2. In Studio, **Pull data** reads the client's posts, reel insights, account totals and ad results through Meta's official Graph API (read-only), or you use their uploads. Every pull and upload is saved as a new JSON file in the Studio Drive folder, so you keep history beyond Meta's 90-day window.
3. Studio works out the numbers: formats compared, posting rhythm, best days and times (IST), caption length, hashtags, calls to action, reels watch time and skip rate, best and worst posts with their hooks, and for ads spend, CTR, CPC, CPM, ROAS, cost per result, campaigns, ads that spent with nothing to show and ads shown too often.
4. **Write the analysis** has an AI turn those numbers into findings, recommendations and a 4-week plan, following an **audit skill**: your own skill whose name mentions an Instagram, social or Meta audit, or the built-in "Instagram & Meta Ads audit". It uses Claude when `ANTHROPIC_API_KEY` is set, otherwise OpenAI's `OPENAI_DIRECTOR_MODEL`. The AI is told to use only the numbers Studio worked out.
5. The client's link then shows the branded **report** (with Save as PDF), and **Make a deck in Drive** builds a PowerPoint.

In Claude, the connector has `create_audit`, `run_audit`, `audit_data`, `save_audit_analysis` and `make_audit_deck`, so Claude can run the audit and write the analysis itself.

### Set up Meta (once)

Uploads work without any of this. To pull data automatically:

1. **Business portfolio:** create one at business.facebook.com (free). Its **Business ID** is under Settings → Business info. Clients add this ID as a partner.
2. **Developer app:** at developers.facebook.com create an app of type **Business** and connect it to your business portfolio. Add the Marketing API (ad performance) and Instagram API (with Facebook Login) use cases. No app review is needed: Studio only reads assets shared with your own business, which standard access allows (rate-limited, which is fine for audits).
3. **System user:** Business Settings → Users → System users → Add a system user (e.g. "Studio"). Generate a token for your app with expiry **Never** and these permissions: `ads_read`, `business_management`, `pages_show_list`, `pages_read_engagement`, `instagram_basic`, `instagram_manage_insights`, `read_insights`.
4. **Server settings:** put the token in Secret Manager as `META_ACCESS_TOKEN` and reference it in Cloud Run, set `META_BUSINESS_ID`, and set `PUBLIC_URL` so the client links use your address.
5. **Each new client:** after they share access, go to Business Settings → System users → Studio → **Assign assets** and add their Instagram account (Insights), ad account (View performance) and Page if they have one. In Studio, **Find their accounts** lists what's shared and whether it's assigned yet.
   - **No Facebook Page is needed.** Studio reads Instagram straight from the account ID (a `17841…` number). Accounts without a Page are found through the ads that run as them; if the client runs no ads, paste the account ID when pulling.
   - **Shared ad accounts:** when an ad account also runs ads for other brands, Studio keeps only the ads that promote the client's own posts (matched by post ID or link) and says how many were left out.
6. **Easier connection for clients** (the client's page does this by itself):
   - **Public snapshot from the handle alone:** Business Discovery reads the client's public profile and recent posts (followers, likes, comments, views) without any permission from them. It runs as one of Aftermorphe's own Instagram accounts: set `META_DISCOVERY_IG` to that account's ID (a `17841…` number assigned to the Studio system user), or leave it empty to use the first Instagram account Studio can read.
   - **Requested access:** the client enters their ad account ID and Studio sends Meta's read-only (ANALYZE) access request; they approve it in Business Suite. Instagram can't be requested through the API, so they share it once as a partner (the page shows three steps). Meta limits who may send these requests; if it refuses, the page says so and the client shares by hand.
   - **Automatic assignment and pull:** Studio checks what has been shared (every minute while the client's page is open, or with **Check access**), assigns it to its system user and pulls the data. With the system user kept as **Employee** (the safer choice), Meta doesn't let it assign accounts to itself: Studio stops trying after the first refusal and emails `ADMIN_EMAIL` once per shared account with the Business Settings page to assign it (read-only) to the Studio system user. The next check then connects and pulls. With the Admin role, Studio assigns by itself.

## Admin password: change, forgot, reset

- **Change it in Studio:** sidebar → **Change password**. Every other signed-in device is signed out.
- **Forgot it:** **Forgot password?** on the sign-in page emails a link to `ADMIN_EMAIL`. The link works once, for 30 minutes.
- **Change it in Google Cloud:** Secret Manager → `ADMIN_PASSWORD` → **New version**, type the new password. With `ADMIN_PASSWORD_SECRET` set, Studio picks it up within 30 seconds; no redeploy.

Setup (Cloud Run):

1. Variables: `ADMIN_PASSWORD_SECRET=ADMIN_PASSWORD`, `PUBLIC_URL=https://<your site>`, `SMTP_USER=<gmail address>`.
2. Secret: `SMTP_PASSWORD` = a Gmail **app password** (Google Account → Security → 2-Step Verification → App passwords), exposed to the service as `SMTP_PASSWORD`.
3. Permission: give the service account **Secret Manager Secret Version Manager** on the `ADMIN_PASSWORD` secret, so Studio can save new versions and disable old ones.

New passwords are stored as PBKDF2 hashes, never in plain text; older versions are disabled after each change. Cloud Run reserves `/healthz`, so use `/health` there.

## Configuration

| Variable | Required | What it does |
|---|---|---|
| `NOTION_TOKEN` | yes* | Notion internal integration secret |
| `NOTION_PARENT_PAGE` | yes* | Link to the Notion page that holds (or will hold) the databases |
| `NOTION_LEADS_DB`, `NOTION_ACTIVITIES_DB` | no | Fixed database IDs; take priority over the parent page |
| `ADMIN_EMAIL` | yes | Studio login email |
| `ADMIN_PASSWORD` or `ADMIN_PASSWORD_HASH` | yes* | Studio password (12+ chars), or a hash from `go run ./cmd/hashpw` |
| `ADMIN_PASSWORD_SECRET` | no | Secret Manager secret holding the password; enables saving changes there |
| `PUBLIC_URL` | for resets | Site address used in reset emails |
| `SMTP_USER`, `SMTP_PASSWORD` | for resets | Mail account for reset emails (Gmail + app password). `SMTP_HOST`/`SMTP_PORT` default to smtp.gmail.com:587 |
| `SESSION_SECRET` | yes | 32+ random characters for signing the session cookie |
| `DATABASE_URL` | for payments | Postgres connection string for the payments ledger (Supabase in production). Unset: payments are kept in memory and invoices take no online payments |
| `PAYEE_KEY` | for payments | 32 random bytes in base64 (`openssl rand -base64 32`) that encrypt the payee bank details (AES-256-GCM). Keep it in Secret Manager |
| `ANTHROPIC_API_KEY` | no | Optional: turns on "Qualify with Claude" and "Paste a DM" in the lead drawer (API billing). Not needed for the Claude connector |
| `ANTHROPIC_MODEL` | no | Defaults to `claude-sonnet-5-5` |
| `OPENAI_API_KEY` | no | Turns on Generate and the image tools (OpenAI API billing); a key saved in Integrations replaces it |
| `META_PUBLISH_IG` | no | Instagram account ID to post to (or set it in Connections → API keys → Meta) |
| `META_OWN_AD_ACCOUNT` | no | Aftermorphe's own ad account number, for Insights → Analytics (or set it in Connections → API keys → Meta) |
| `INTEGRATIONS_SECRET` | no | Secret Manager secret for keys pasted on the Integrations page (e.g. `STUDIO_INTEGRATIONS`) |
| `OPENAI_IMAGE_DRAFT_MODEL`, `OPENAI_IMAGE_FINAL_MODEL`, `OPENAI_IMAGE_GPT2_MODEL` | no | Default `gpt-image-2.6-flare`, `gpt-image-2.6-sunburst` and `gpt-image-2` |
| `META_ACCESS_TOKEN` | for audits from Meta | System user token from your Business Manager (read-only permissions; see Audits) |
| `META_BUSINESS_ID` | for audits from Meta | Your Business ID, shown to clients on their audit page |
| `META_GRAPH_VERSION` | no | Default `v25.0` |
| `OPENAI_DIRECTOR_MODEL` | no | Chat model that runs a skill as creative director (default `chat-latest`) |
| `IMAGE_MONTHLY_CAP_USD` | no | New image runs stop once this month's spend reaches it (default 25; 0 = no cap) |
| `IMAGE_DAILY_LIMIT` | no | Most images a day (default 50; 0 = no limit) |
| `OPENAI_BASE_URL` | no | Only for a proxy or tests; default `https://api.openai.com/v1` |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_TOKEN_SECRET` | no | Google connection (see above) |
| `SYNC_INTERVAL_SECONDS` | no | How often to pull Notion edits (default 30, min 5) |
| `TRUST_PROXY` | no | `true` behind Fly or another proxy (correct client IPs for rate limits) |
| `ALLOWED_ORIGIN` | no | Extra origin allowed to post the public form |
| `SECURE_COOKIES` | no | `false` only for plain-http local development |
| `DEV_MEMORY_STORE` | no | `true` runs without Notion (*then the Notion vars aren't needed*) |

## API

All `/api/*` routes except the ones marked public need the Studio session cookie. Writes also need the header `X-Studio: 1` (CSRF protection).

| Method & path | |
|---|---|
| `POST /api/login`, `POST /api/logout` | public |
| `POST /api/public/lead` | public website form (rate-limited, honeypot, origin check) |
| `GET /i/{id}/{sig}`, `GET /api/public/inv/{id}/{sig}` | the client's copy of an invoice or quotation (signed link) |
| `POST /api/public/inv/{id}/{sig}/respond` | the client accepts or declines a quotation |
| `GET /api/inv/summary`, `GET /api/inv/{id}/link` | next numbers and ageing; the client link for an invoice |
| `POST /api/public/hit` | public website visit counter (rate-limited, bots ignored) |
| `GET /api/analytics?days=7\|14\|30\|90` | Instagram, ads, website and leads with a summary and the previous period (`&fresh=1` skips the 10-minute cache) |
| `GET /api/expenses?from=&to=` | costs in USD and INR at each day's rate, grouped by month, category, client, vendor and model |
| `GET /api/leads` | all leads with score and temperature |
| `POST /api/leads` | create (`?force=1` skips the duplicate check, otherwise 409) |
| `PUT /api/leads/{id}` · `DELETE /api/leads/{id}` | update · move to Notion trash |
| `PATCH /api/leads/{id}/stage` | `{stage, lostReason}`, logs the change on the timeline |
| `GET`/`POST /api/leads/{id}/activities` | timeline |
| `POST /api/leads/import` | up to 200 rows, skips duplicates |
| `POST /api/ai/qualify` · `POST /api/ai/extract` | lead helpers |
| `GET /api/skills` · `POST /api/skills/import` | built-in and saved skills · import SKILL.md files |
| `POST /api/decks/pptx` · `POST /api/decks/drive` | build a deck: download, or save to Drive |
| `GET /api/images/usage` | image spend this month, today's count, models and options |
| `POST /api/images/generate` · `POST /api/images/edit` | generate from a brief (product + references) · edit an image or make the final; 409 `needsApproval` for unapproved Sunburst runs |
| `GET /api/connector` | the Claude connector URL and token (signed-in admin only) |
| `POST /mcp` | the Claude connector (MCP); token in the URL (`/mcp/{token}`) or `Authorization: Bearer` |
| `GET /healthz` | health and Notion sync status |

## Project layout

```
cmd/server         the web server
cmd/notion-setup   creates the Notion databases
cmd/hashpw         makes the Studio password hash
internal/notion    tiny Notion REST client (rate limit, retries, pagination)
internal/leads     lead model, validation, scoring, Notion mapping, in-memory store
internal/httpapi   routes, middleware, static files, handlers
internal/auth      PBKDF2 passwords, signed session cookies
internal/ai        Anthropic Messages API client (optional lead helpers)
internal/imagegen  OpenAI Image API client (GPT Image 2.6), prompt builder, costs
internal/skills    built-in skills and SKILL.md parsing
internal/pptx      branded PowerPoint builder (standard library only)
internal/google    Gmail, Calendar, Drive, Sheets
internal/coll      simple Notion-backed collections
web/site           public website
web/studio         Studio app (vanilla JS, no build step)
```

## Security notes

- Studio refuses to save anything that looks like a password.
- Secret Manager: saving a new password or Google token destroys older versions (they can't be read back, and destroyed versions aren't billed). Ask clients for partner/agency access to their ad accounts instead.
- Passwords: PBKDF2-HMAC-SHA256, 600,000 iterations. Sessions: HMAC-signed, HttpOnly, Secure, SameSite=Lax, 7 days.
- Login and the public form are rate-limited per IP. Responses carry CSP, HSTS, nosniff and a strict referrer policy.

## Roadmap

Done: leads CRM, clients, campaigns, invoices, content planner, tasks, website content and prices from Notion, Google (Gmail, Calendar with Meet, Drive, Sheets), the Claude connector, skills, and the deck builder. Next: a custom domain, and an optional OpenAI model alongside Claude.
