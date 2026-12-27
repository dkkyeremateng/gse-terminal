# Changelog

All notable changes to GSE Terminal are documented here.

## [Unreleased]

### Added
- The React client in `web/` is now served by the Go binary at `/v2`, embedded via `go:embed` alongside the existing terminal. Client-side routes fall back to the app shell; content-hashed bundles are cached immutably and `index.html` is not cached at all.
- JSON authentication endpoints — `POST /v1/auth/login`, `/v1/auth/signup`, `/v1/auth/logout`, `/v1/auth/refresh` — for clients that cannot follow the HTML form handlers' redirect. They share the credential check, audit entries, rate limit, and session/refresh cookies with `/login` and `/signup`.
- A `.dockerignore`, so the frontend build stages' `npm ci` results are not overwritten by host `node_modules`.
- Opt-in, authenticated Model Context Protocol (MCP) endpoint at `POST /mcp`, enabled with `MCP_ENABLED=true`.
- Read-only MCP tools for latest quotes, bounded price history, market movers, market briefings, and Pro/Admin technical indicators.
- MCP request validation, protocol negotiation, rate limiting, and audit-log entries.
- Tests covering MCP protocol handling, authentication boundaries, tool validation, feature-flag configuration, and regressions.

- Admins get a push notification when market data falls two or more trading days behind, repeated daily until it catches up. It says why the last scrape failed and opens the admin panel.

### Fixed
- After a CSV upload, "Today's Briefing" could keep showing the previous briefing for up to six hours. The cached copy is now cleared once the new briefing is saved.
- A briefing generated from an uploaded CSV is dated by the newest session held, not by the day of the upload.
- A CSV upload waits for QuestDB to commit the new session before clearing caches and running the briefing, price alerts and digest, so none of them read the previous session.
- A scrape stopped by the exchange site's Cloudflare bot challenge is now reported as blocked, not as a timeout waiting for the trading table.
- The Web Push contact was sent as `mailto:mailto:…`, and as `mailto:mailto:` with no address when `SMTP_FROM` was unset. It is now the bare `SMTP_FROM` address, or `APP_BASE_URL` when mail is not configured.
- The app container runs an init process, so Chromium helpers left behind by each scrape no longer accumulate as zombies.

### Changed
- The legacy service worker no longer intercepts `/v2`, which would have answered the React client's deep links with the old offline shell.
- `go.mod` ignores both `node_modules` trees; adding `web/embed.go` had pulled an npm dependency's vendored Go package into the module.
- Quote calculation is shared between the public API and MCP tools to keep output consistent.
- QuestDB now supports bounded recent OHLC retrieval for MCP history requests.
