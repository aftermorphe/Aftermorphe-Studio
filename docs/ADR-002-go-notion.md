# ADR-002: Go backend with Notion as the CRM database

**Status:** Accepted
**Date:** 2026-12-03
**Deciders:** Sagnik (founder)

## Context

The Studio prototype ran inside claude.ai with its own storage. Two things changed:

- The team wants **Notion to be the CRM**, so leads are visible and editable in Notion by anyone on the team, with Studio as a faster, richer view.
- The production app must be **"lightning fast"**, including the public website and Studio.

Constraints:
- Notion's API takes roughly 300–800 ms per request and allows about 3 requests per second per integration.
- Website leads must be captured without anyone logged in, which needs a server holding the Notion secret.
- A Claude (and later OpenAI) API key must never reach the browser.

## Decision

A single **Go** service (standard library only) that:

1. Serves the public site and the Studio app as embedded static files, pre-compressed with ETags.
2. Keeps **all leads in memory**, filled by a full Notion sync on boot, refreshed by incremental syncs (`last_edited_time`) every 30 s and a full resync every 10 minutes to catch deletions.
3. **Writes through** to Notion immediately on every change, then updates the cache from Notion's response.
4. Exposes a small authenticated JSON API to Studio plus one public endpoint for the website form.

Deployed on **Google Cloud Run** (Mumbai, scale to zero, inside the always-free allowance; Vercel's free plan forbids commercial use). Vercel Pro and Fly.io remain alternatives. Because the host may pause or start instances at any time, each request also checks the cache's age and syncs if it's stale, and public pages are cached on Vercel's edge.

## Options considered

### Option A: Go service with an in-memory cache (chosen)

| Dimension | Assessment |
|---|---|
| Complexity | Low–medium: about 2,000 lines, no dependencies |
| Cost | One small VM (~$2–5/month) |
| Performance | Reads under 1 ms from memory; writes bound by Notion (~0.5 s) |
| Familiarity | Go is easy to read for a data engineer; no frontend build step |

**Pros:** fast reads regardless of Notion latency, one binary, tiny memory footprint, secrets stay server-side, easy to test.
**Cons:** needs a long-running process (not serverless); the cache is per instance, so run one instance.

### Option B: Next.js on Vercel calling Notion per request

| Dimension | Assessment |
|---|---|
| Complexity | Medium (React, build pipeline) |
| Cost | Free tier, then usage-based |
| Performance | Every Studio read waits on Notion (~0.5 s+) unless a separate cache (KV/Redis) is added |
| Familiarity | Medium |

**Pros:** great for marketing pages, preview deployments.
**Cons:** serverless functions can't hold a warm in-memory cache; adding Redis or KV brings back the complexity we're avoiding.

### Option C: Notion only (no custom backend)

**Pros:** zero code. **Cons:** no custom scoring, forecasting, website capture with validation, or Claude features; Notion's UI is slower for pipeline work.

## Trade-off analysis

Notion latency is the dominant cost, not CPU. Go's advantage here is less raw speed than that it makes a long-running, low-memory process with a background sync loop trivial and dependable. That design, not the language alone, delivers instant Studio reads.

## Consequences

- **Easier:** Studio feels instant; Notion stays the single source of truth; adding OpenAI or Google OAuth later is server-side only.
- **Harder:** horizontal scaling needs a shared cache. Not needed at agency scale; revisit beyond a few thousand leads or several staff.
- **Revisit:** when Clients/Invoices move to Notion, apply the same cache pattern per database.

## Action items

1. [x] Leads + Activities databases, setup command, cached store, API, Studio pipeline, public form.
2. [ ] Run `notion-setup`, set secrets, deploy to Fly.io.
3. [ ] Next phase: Clients, Invoices, content planner, site content from Notion.
