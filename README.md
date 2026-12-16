# Aftermorphe Studio

[![CI](https://github.com/aftermorphe/Aftermorphe-Studio/actions/workflows/ci.yml/badge.svg)](https://github.com/aftermorphe/Aftermorphe-Studio/actions/workflows/ci.yml)
[![Security](https://github.com/aftermorphe/Aftermorphe-Studio/actions/workflows/security.yml/badge.svg)](https://github.com/aftermorphe/Aftermorphe-Studio/actions/workflows/security.yml)
[![CodeQL](https://github.com/aftermorphe/Aftermorphe-Studio/actions/workflows/codeql.yml/badge.svg)](https://github.com/aftermorphe/Aftermorphe-Studio/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/aftermorphe/Aftermorphe-Studio/badge)](https://scorecard.dev/viewer/?uri=github.com/aftermorphe/Aftermorphe-Studio)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![Container](https://img.shields.io/badge/image-distroless%20%C2%B7%20non--root-2ea44f)

The website and back office of **Aftermorphe**, a growth agency for AI ads, SEO, websites and content. One Go binary serves the public site, **Studio** (the agency's CRM, content and billing workspace) and a **Claude connector** that lets Claude work inside Studio.

## What it does

| Area | Capabilities |
|---|---|
| **Leads & clients** | Pipeline board with scoring and forecast, lead timelines, CSV import, client projects with their Drive folders, campaigns, tasks |
| **Generate** | Campaign images with OpenAI (GPT Image 2, Flare drafts, Sunburst finals), product-locked references, skills as creative director, **voice dictation** of briefs, spend caps and approvals |
| **Instagram** | Plan, schedule and publish posts and carousels (with brand end card), queue with publish and delete, results of recent posts |
| **Post assistant** | Gemini checks images and captions, writes caption options, reel scripts and voiceovers, and searches skills by meaning |
| **Analytics** | Instagram, Instagram ads (per account) and website analytics, with cookie-free visit counting; expenses in INR and USD at daily rates |
| **Audits** | ₹999 Instagram & Meta Ads audits: client link, read-only data pull or CSV upload, computed metrics, written analysis, report and deck |
| **Money** | Invoices, quotations and proformas with GST (CGST/SGST/IGST, LUT), client pay links (UPI and Razorpay), part payments, ageing |
| **Workspace** | Gmail, Calendar with Meet, Drive and Sheets; branded PowerPoint decks and carousels; skills library |
| **Workflows** | Drag-and-drop automations with branches: Google Maps prospecting, website crawling, free email checks (MX, junk, disposable, role), optional paid verification, AI scoring with any provider (OpenAI, Gemini, Claude, OpenRouter, OpenAI-compatible), Google Sheets read and update, an Outbox for outreach drafts with daily limits and one-click unsubscribe, webhooks, Slack and Telegram |
| **Claude connector** | MCP server with 29 tools; image results, posts and the Instagram queue appear as interactive cards in Claude |

## Architecture

```mermaid
flowchart LR
  Browser["Site & Studio (vanilla JS)"] --> Server
  Claude["Claude (MCP connector + cards)"] --> Server
  subgraph Server["Go server · Cloud Run (asia-south1)"]
    Cache["In-memory cache"]
  end
  Server --> Notion[("Notion · CRM & content")]
  Server --> PG[("Postgres · payments ledger")]
  Server --> Google["Gmail · Calendar · Drive · Sheets"]
  Server --> Meta["Meta Graph · Instagram & Ads"]
  Server --> AI["OpenAI images · Gemini"]
  Server --> Razorpay
```

- **Notion is the database** for leads, clients, posts and every other collection. Studio keeps records in memory and writes through to Notion, so reads take under a millisecond despite Notion's ~3 requests/second limit ([ADR-002](docs/ADR-002-go-notion.md)).
- **Postgres** holds the payments ledger: frozen, hashed invoice versions, Razorpay orders and payments. Payment rows are append-only and payee bank details are encrypted (AES-256-GCM).
- **Secrets** live in Google Secret Manager. Keys pasted in Studio are stored there and never sent back to the browser.
- **Front end** is dependency-free JavaScript and CSS, served pre-compressed with ETags.
- **Dependencies:** the Go standard library plus `lib/pq`.

## Quick start

Requires Go 1.24 or newer.

```bash
cp .env.example .env
go run ./cmd/hashpw          # put the output in ADMIN_PASSWORD_HASH
openssl rand -hex 32         # put it in SESSION_SECRET; set ADMIN_EMAIL
make dev                     # in-memory data at http://localhost:8080
```

The site is at `/` and Studio at `/studio/`. Connecting Notion, Google, Meta, OpenAI, Gemini and Razorpay is covered in the [operations guide](docs/OPERATIONS.md).

```bash
make test                    # or: go test -race ./...
docker build -t aftermorphe-studio .
```

## Deployment

Production runs on **Google Cloud Run** (Mumbai), deployed continuously from `main` using the [Dockerfile](Dockerfile): a static binary on `distroless/static:nonroot`, about 12 MB. It scales to zero and fits within Cloud Run's free tier. A Cloud Scheduler job publishes scheduled Instagram posts on time. Vercel and Fly.io configurations are included as alternatives.

## Configuration

Settings are environment variables; [.env.example](.env.example) lists them with comments. The essentials:

| Variable | Purpose |
|---|---|
| `NOTION_TOKEN`, `NOTION_PARENT_PAGE` | Notion integration and the page that holds the databases |
| `ADMIN_EMAIL`, `ADMIN_PASSWORD` / `ADMIN_PASSWORD_HASH`, `SESSION_SECRET` | Studio sign-in |
| `PUBLIC_URL`, `TRUST_PROXY` | Public address and proxy headers |
| `DATABASE_URL`, `PAYEE_KEY` | Payments ledger and the key that encrypts payee details |
| `INTEGRATIONS_SECRET` | Secret Manager secret for keys pasted in Studio (OpenAI, Gemini, Meta, Razorpay…) |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_TOKEN_SECRET` | Google Workspace access |
| `META_ACCESS_TOKEN`, `META_BUSINESS_ID` | Instagram, ads and audits |
| `IMAGE_MONTHLY_CAP_USD`, `IMAGE_DAILY_LIMIT` | Image spend limits (defaults $25/month, 50/day) |

The full list is in the [operations guide](docs/OPERATIONS.md#configuration).

## Security

Every push and pull request is checked by **govulncheck**, **CodeQL**, **gosec**, **Trivy** (repository and container image) and **dependency review**. **OpenSSF Scorecard** and **Dependabot** run weekly, and secret scanning with push protection is enabled. Workflow actions are pinned to commit SHAs. See [SECURITY.md](SECURITY.md) for how to report a vulnerability and the security design.

## Repository layout

```
cmd/server            HTTP server
cmd/hashpw            password hash helper
cmd/notion-setup      creates the Notion databases
internal/httpapi      routes, Studio API, MCP connector and cards
internal/coll         Notion-backed collections with in-memory cache
internal/leads        lead store and scoring
internal/ledger       Postgres payments ledger (append-only, sealed payee)
internal/invoice      invoice totals and GST
internal/razorpay     payment gateway client
internal/imagegen     OpenAI image generation
internal/gemini       Gemini API client (text, vision, audio, speech, embeddings)
internal/meta         Instagram and Marketing API
internal/audit        audit metrics
internal/google       Gmail, Calendar, Drive, Sheets
internal/pptx         PowerPoint deck builder
internal/auth         sign-in, sessions, password reset
web/site              public website
web/studio            Studio front end
docs/                 operations guide and architecture decisions
```

## Documentation

- [Operations guide](docs/OPERATIONS.md): setup and use of every Studio area, including Notion, Google, Meta, Instagram publishing, Generate, audits, invoices, the Claude connector and the full configuration reference
- [ADR-002: Go with Notion as the database](docs/ADR-002-go-notion.md)
- [Security policy](SECURITY.md)

---

© Aftermorphe. All rights reserved.
