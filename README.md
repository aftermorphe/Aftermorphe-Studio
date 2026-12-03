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

1. In Notion, go to **Settings → Connections → Develop or manage integrations** and create an **internal integration**. Copy its secret into `NOTION_TOKEN`.
2. Create a page called **Aftermorphe CRM**. On that page open **••• → Connections** and add your integration.
3. Create the databases:
   ```bash
   make notion-setup PARENT="https://www.notion.so/your-workspace/Aftermorphe-CRM-xxxxxxxx"
   ```
   It prints `NOTION_LEADS_DB` and `NOTION_ACTIVITIES_DB` for your `.env`.
4. In Notion, open **Leads**, add a **Board** view grouped by **Stage** (your pipeline inside Notion too), plus any views you like (Follow-ups due, Hot leads).
5. `make run` to use your real Notion workspace locally.

### Website leads with no code (optional)

Notion has built-in forms. On the Leads database, **+ New view → Form**, add the questions, and share the form link. Submissions become leads that Studio picks up on its next sync. The site's own form already posts to `/api/public/lead`, so you only need this for campaigns elsewhere.

## Deploy (Fly.io, Mumbai region)

```bash
fly launch --no-deploy --copy-config
fly secrets set NOTION_TOKEN=... NOTION_LEADS_DB=... NOTION_ACTIVITIES_DB=... \
  ADMIN_EMAIL=... ADMIN_PASSWORD_HASH='pbkdf2-sha256$...' SESSION_SECRET=... \
  ANTHROPIC_API_KEY=...   # optional
fly deploy
```

`fly.toml` keeps one machine always on, so the lead cache stays warm. Any host that runs a Docker image (Cloud Run, Render, a VPS) works too. Use a single instance: the cache is per process.

## Configuration

| Variable | Required | What it does |
|---|---|---|
| `NOTION_TOKEN` | yes* | Notion internal integration secret |
| `NOTION_LEADS_DB`, `NOTION_ACTIVITIES_DB` | yes* | Database IDs from `notion-setup` |
| `ADMIN_EMAIL`, `ADMIN_PASSWORD_HASH` | yes | Studio login (`go run ./cmd/hashpw`) |
| `SESSION_SECRET` | yes | 32+ random characters for signing the session cookie |
| `ANTHROPIC_API_KEY` | no | Turns on the Claude features in Studio |
| `ANTHROPIC_MODEL` | no | Defaults to `claude-sonnet-5-5` |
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
| `POST /api/ai/qualify` · `POST /api/ai/extract` | Claude features |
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
internal/ai        Anthropic Messages API client
web/site           public website
web/studio         Studio app (vanilla JS, no build step)
```

## Security notes

- Studio refuses to save anything that looks like a password. Ask clients for partner/agency access to their ad accounts instead.
- Passwords: PBKDF2-HMAC-SHA256, 600,000 iterations. Sessions: HMAC-signed, HttpOnly, Secure, SameSite=Lax, 7 days.
- Login and the public form are rate-limited per IP. Responses carry CSP, HSTS, nosniff and a strict referrer policy.

## Roadmap

Next phases, in the order agreed for the Studio prototype: Clients + Invoices databases, content planner, testimonials/work/prices managed from Notion, Gmail/Calendar via Google OAuth, Canva deck builder, and an optional OpenAI model alongside Claude.
