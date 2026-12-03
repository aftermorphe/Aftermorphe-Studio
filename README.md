# Aftermorphe Studio

The Aftermorphe website and **Studio**, the agency's lead CRM — one fast Go binary, with **Notion as the database**.

- **Public site** (`/`): served as pre-compressed static files with ETags. The "free audit" form writes leads straight into Notion.
- **Studio** (`/studio/`): a password-protected pipeline board with 7 stages, drag and drop, lead scoring, Hot/Warm/Cold temperature, a weighted forecast, filters, a table view, a detailed lead profile with an activity timeline, CSV import (Meta lead ads, Google Ads lead forms, Typeform, Sheets), and optional Claude features (qualify a lead, read a pasted DM or email into fields).
- **Notion**: the source of truth. Everything Studio saves lands in your Notion Leads and Activities databases. Edits made in Notion show up in Studio within `SYNC_INTERVAL_SECONDS`.

Why it's fast: Notion answers in roughly 300–800 ms and allows about 3 requests a second, so the server keeps every lead **in memory**, syncs changes from Notion in the background, and writes edits through to Notion immediately. Studio reads are served from memory in under a millisecond. See [docs/ADR-002-go-notion.md](docs/ADR-002-go-notion.md).

No third-party Go dependencies: standard library only (Go 1.24).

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
| Skills | Skills (your own and imported SKILL.md files; six built-in skills ship with Studio) |
| Decks & carousels → Your designs | Designs (decks saved to Drive or created in Canva) |

The public site reads visible testimonials, projects and prices from `/api/public/site` (cached 30 seconds), so edits in Studio or Notion appear without a deploy.

## Google: Gmail, Calendar & Meet, Drive, Sheets

Studio connects to one Google account (the agency's). In **Connections → Connect Google** the admin approves access once; Studio stores only the refresh token, in the Secret Manager secret named by `GOOGLE_TOKEN_SECRET`.

What it does: send email from Gmail (lead drawer, client and invoice forms, with templates), schedule calls with Meet links (invites sent, logged on the lead), list upcoming meetings on Home, keep files in an "Aftermorphe Studio" Drive folder (Files page), and export any table to a new Google Sheet.

Scopes: `gmail.send`, `calendar.events`, `drive.file` (only files Studio created), plus `openid email`.

Setup (Google Cloud project): enable the Gmail, Calendar, Drive and Sheets APIs; configure the OAuth consent screen (External, In production); create an OAuth client of type Web application with redirect URI `<PUBLIC_URL>/api/google/callback`. Then set `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` (secret) and `GOOGLE_TOKEN_SECRET=GOOGLE_TOKEN`, create that secret with any placeholder value, and give the service account Secret Version Manager on it.

## Claude: Ask Claude, skills, deck outlines

With `ANTHROPIC_API_KEY` set, Studio calls the Claude API from the server (the key never reaches the browser):

- **Ask Claude** is a chat that reads Studio data through tools (`get_records` for leads, clients, campaigns, invoices, tasks, content, designs, prices and Drive files), can add tasks and content ideas, and opens drafts the admin reviews: an email (sent from Gmail only when the admin clicks Send), a meeting, or a deck outline for the deck builder. Files can be attached from the computer or Drive: PDFs, images and text/CSV (up to 10 MB each, 20 MB in total). Google Docs and Sheets are read as text and CSV.
- **Skills** are instructions Claude follows. Pick one in Ask Claude; the deck builder uses the matching built-in skill. Import `SKILL.md` files (front matter `name` and `description`, then instructions); scripts in a skill don't run.
- **Lead helpers**: "Qualify with Claude" and "Paste a DM" in the lead drawer.

Usage is billed to the Anthropic account that owns the key; set a monthly spend limit in the Anthropic Console. `ANTHROPIC_MODEL` picks the model.

## Decks & carousels: PowerPoint, Drive and Canva

The deck builder takes a brief (client, deck type, slide count, style, attached files), has Claude draft an outline, and lets the admin edit it. Studio then builds a branded `.pptx` itself (16:9 decks with a cover, or 1080×1350 Instagram carousels; three styles) that can be:

- downloaded (opens in PowerPoint, Keynote, Google Slides),
- saved to the Drive folder, or
- imported into **Canva** as an editable design, then exported from "Your designs" as PDF, PowerPoint or PNG (download links, or saved straight to Drive).

Canva setup: create an integration at canva.com/developers (Your integrations → Create an integration). Tick the scopes `design:content:read`, `design:content:write`, `design:meta:read` and `profile:read`, and add the redirect URL `<PUBLIC_URL>/api/canva/callback`. Then set `CANVA_CLIENT_ID`, `CANVA_CLIENT_SECRET` (secret) and `CANVA_TOKEN_SECRET=CANVA_TOKEN`, create that secret with the value `none`, and give the service account Secret Version Manager on it. Canva rotates its refresh token on every refresh, so Studio stores each new one and destroys older versions. Design imports and exports don't use Canva API credits.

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
| `ANTHROPIC_API_KEY` | no | Turns on Ask Claude, deck outlines and the lead helpers |
| `ANTHROPIC_MODEL` | no | Defaults to `claude-sonnet-5-5` |
| `ANTHROPIC_BASE_URL` | no | A proxy or test server instead of api.anthropic.com |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_TOKEN_SECRET` | no | Google connection (see above) |
| `CANVA_CLIENT_ID`, `CANVA_CLIENT_SECRET`, `CANVA_TOKEN_SECRET` | no | Canva connection (see above) |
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
| `GET /api/leads` | all leads with score and temperature |
| `POST /api/leads` | create (`?force=1` skips the duplicate check, otherwise 409) |
| `PUT /api/leads/{id}` · `DELETE /api/leads/{id}` | update · move to Notion trash |
| `PATCH /api/leads/{id}/stage` | `{stage, lostReason}`, logs the change on the timeline |
| `GET`/`POST /api/leads/{id}/activities` | timeline |
| `POST /api/leads/import` | up to 200 rows, skips duplicates |
| `POST /api/ai/qualify` · `POST /api/ai/extract` | lead helpers |
| `POST /api/ai/chat` | Ask Claude: `{messages:[{role,text}], skill, files:[{name,type,data}\|{drive}]}` → `{text, actions, changed, skipped}` |
| `GET /api/skills` · `POST /api/skills/import` | built-in and saved skills · import SKILL.md files |
| `POST /api/decks/outline` | Claude drafts an outline `{type, client, brief, count, files}` |
| `POST /api/decks/pptx` · `/drive` · `/canva` | build the deck: download, save to Drive, import into Canva |
| `GET /api/canva/status` · `/start` · `/callback` · `POST /api/canva/disconnect` | Canva connection |
| `GET /api/canva/import/{job}` · `GET /api/canva/open/{designId}` · `POST /api/canva/export` | import status, open with a fresh link, export |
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
internal/ai        Anthropic Messages API client (tools, file attachments)
internal/skills    built-in skills and SKILL.md parsing
internal/pptx      branded PowerPoint builder (standard library only)
internal/canva     Canva Connect client (OAuth with PKCE, imports, exports)
internal/google    Gmail, Calendar, Drive, Sheets
internal/coll      simple Notion-backed collections
web/site           public website
web/studio         Studio app (vanilla JS, no build step)
```

## Security notes

- Studio refuses to save anything that looks like a password. Ask clients for partner/agency access to their ad accounts instead.
- Passwords: PBKDF2-HMAC-SHA256, 600,000 iterations. Sessions: HMAC-signed, HttpOnly, Secure, SameSite=Lax, 7 days.
- Login and the public form are rate-limited per IP. Responses carry CSP, HSTS, nosniff and a strict referrer policy.

## Roadmap

Done: leads CRM, clients, campaigns, invoices, content planner, tasks, website content and prices from Notion, Google (Gmail, Calendar with Meet, Drive, Sheets), Ask Claude with skills, and the deck builder with Canva. Next: a custom domain, and an optional OpenAI model alongside Claude.
