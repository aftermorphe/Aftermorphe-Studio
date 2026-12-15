# Security policy

## Reporting a vulnerability

Please report vulnerabilities privately at
**https://github.com/aftermorphe/Aftermorphe-Studio/security/advisories/new** (GitHub private vulnerability reporting). Do not open a public issue.

## Disclosure

We follow coordinated disclosure: we confirm the issue, fix it and release the fix before any details are made public, and credit the reporter if they wish. Advisories are published at https://github.com/aftermorphe/Aftermorphe-Studio/security/advisories.

Include what you found, how to reproduce it and the impact you expect. You will get an acknowledgement within 3 working days and a fix or mitigation plan within 14 days for confirmed issues.

## Supported versions

Only the latest `main` (what is deployed to production) receives fixes.

## How the code is checked

Every push and pull request runs:

| Check | What it covers |
|---|---|
| **govulncheck** | Known vulnerabilities in Go modules and the standard library that the code actually calls |
| **CodeQL** (security-extended) | Static analysis of the Go server and the browser JavaScript |
| **gosec** | Go security rules (injection, crypto, file and HTTP handling) |
| **Trivy** (Aqua Security) | Dependencies, committed secrets and misconfiguration in the repository, plus the built container image |
| **Dependency review** | New dependencies in pull requests with known high-severity advisories |
| **OpenSSF Scorecard** | Supply-chain practices (pinned actions, token permissions, branch protection) |
| **Dependabot** | Weekly update pull requests for Go modules, GitHub Actions and the Docker base image |

GitHub secret scanning with push protection is on. Findings are listed under **Security → Code scanning**.

## Design notes

- Studio is a single static Go binary on a distroless, non-root image with no shell.
- Studio sign-in uses PBKDF2 password hashes and signed, HTTP-only, secure session cookies, with rate-limited login and reset.
- API keys and tokens live in Google Secret Manager; keys pasted in Studio are never returned to the browser.
- Payee bank details are encrypted with AES-256-GCM; payment records in Postgres are append-only.
- Public links (invoices, audits, media for Instagram, pictures for Claude cards) are HMAC-signed and expire where appropriate.
- Responses carry a strict Content-Security-Policy, HSTS, `nosniff`, and a Permissions-Policy that blocks the camera and location and allows the microphone only for Studio itself.
