# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Primary users are members of the Dem Boys Fantasy Football League (lifelong friends from Long Island, NY) looking up historical champions, rosters, drafts, matchups, and head-to-head records on phones and desktop during drafts, NFL Sundays, and group-chat debates.

Secondary users are public visitors browsing a separate `DEMO_MODE=true` portfolio instance using the exact same UI without separate onboarding or marketing chrome.

## Product Purpose

Self-hosted historical archive preserving the league's full canon across ESPN (2013–2021, since deleted by ESPN) and Sleeper (2022–present) in PostgreSQL so league history survives platform changes and API shutdowns. Success means any member can find a season's champion, draft board, matchup, roster, or owner record in seconds on mobile or desktop.

## Positioning

A unified, permanent league record book spanning both the deleted ESPN era and the live Sleeper era, with cross-platform owner identity mapping, read-only web serving, and automated off-host archival backups independent of third-party fantasy hosts.

## Operating Context

Private production site (`https://demboys.litts.xyz`) gated by a shared 90-day league passcode cookie (no per-user accounts, `X-Robots-Tag: noindex, nofollow`), alongside an optional `DEMO_MODE=true` mode for a public portfolio instance. The HTTP surface stays strictly read-only; background Sleeper sync and scheduled encrypted Backblaze B2 backups run out-of-band.

## Capabilities and Constraints

- Go (`1.27.5`) + `templ` + HTMX partial navigation (`#app-main`) + Tailwind CSS (`assets/css/input.css` → `internal/static/css/styles.css`).
- Strict CSP (`script-src 'self'`; zero inline `<script>`, zero inline `on*=` attributes, no inline `<style>` or `style=""`). Client interactivity lives in `internal/static/js/app.js` using `data-*` attributes and re-initializes on `htmx:afterSwap`.
- Strictly read-only HTTP surface: no write/sync buttons or mutation endpoints; `/app/diagnostics/sleeper` stays read-only and returns `404` in `DEMO_MODE`.
- Canonical lineage filtering: side Sleeper leagues are excluded from user-facing archive views and appear only in `/app/diagnostics/sleeper`.
- Terminology boundary: use standard football and league words everywhere (`seasons`, `Champion`, `Runner-Up`, `Platform`, `ESPN`, `Sleeper`, `Championships`, `Links`, `Seasons`, `Records`). Keep the Long Island / NYC subway timeline strictly as a visual motif without the retired `ESPN DELETED ✕` spur or `(E)`/`(S)` circles (preserve the factual ESPN deletion note in the signboard intro); avoid gimmicky transit puns (`stops`, `ESPN Branch`, `Sleeper Express`, `Jamaica Transfer`, `Station Stop`, `Line`).
- Self-hosted fonts: `Archivo` (`400–800`) and `Barlow Condensed` (`700`, `800`) served locally from `internal/static/fonts/` (`/static/fonts/*.woff2`) with zero third-party font network calls.

## Brand Commitments

- Name: **Dem Boys Fantasy Football League** / **Fantasy Football Archive**.
- Voice: Straightforward sports record book with genuine league lore (keep real inside jokes like the `internal/static/images/league-does-not-exist.png` login banner and the factual ESPN deletion note; skip cutesy filler or forced theme puns).
- Existing brand assets: `internal/static/images/league-does-not-exist.png` (preserved uncropped on the login page), Long Island NY league identity (Est. 2013).

## Evidence on Hand

- Live ESPN (2013–2021) and Sleeper (2022–present) league databases with matchups, end-of-season rosters, draft picks, playoff/Toilet Bowl brackets, and cross-season owner identities (`owner-identities.json`).
- Anonymized CI/E2E seed fixtures in `testdata/seed_espn.sql` and `testdata/seed_sleeper.sql`.
- Existing login banner image at `internal/static/images/league-does-not-exist.png`.
- Do not fabricate stats, testimonials, or unrecorded champions/runner-ups; render honest fallbacks (`Champion not recorded`, `Runner-up not recorded`, `Not recorded`).

## Product Principles

- Scannable at a glance on phone and desktop — avoid long repetitive vertical stacks when a concise visual paired with a compact ledger communicates the same data.
- Preserve factual history faithfully — never invent missing records, never leak side leagues into canonical views, and keep owner, season, and player cross-links working over HTMX.
- Authentic voice over gimmick — let visual craft carry the Long Island/NYC personality while keeping labels crisp, direct, and grounded in football.
- Zero-friction private access — stay fast, self-contained, and strictly read-only over HTTP with no third-party tracker, font, or script dependencies.

## Accessibility & Inclusion

- Keyboard-accessible interactive controls (`tabindex="0"`, `Enter`/`Space`, visible focus rings), accurate `aria-label` and `aria-pressed` states, decorative elements marked `aria-hidden="true"`, and mobile-friendly horizontal scroll containers for wide data tables and timelines.
