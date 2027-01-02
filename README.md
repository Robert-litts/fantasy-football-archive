# Fantasy Football Archive

![it exists](./internal/static/images/league-does-not-exist.png)

Go-based application for accessing historical fantasy football data archived from
ESPN (2013+) and Sleeper (2022+). The browser pages combine both archives into
one canonical history; the JSON API endpoints remain ESPN-only.

This data was originally retrieved from ESPN's API using
[cwendt94's espn-api](https://github.com/cwendt94/espn-api) and wouldn't be
possible without his amazing work!

Checkout the rest of the background and motivations for this projcect [here](https://litts.me/projects/2025/first/)

## Scope

- **Browser pages**: provider-neutral (ESPN + Sleeper).
- **JSON APIs**: ESPN-only (`/api/v1/...`).
- **Sleeper ingestion**: integrated via `internal/sleeper`,
  `internal/sleepersync`, an optional background-only scheduler inside `cmd/api`
  (`SLEEPER_SYNC_ENABLED=true`), and `cmd/sleeper-sync` — all sharing
  `db/sleeper_schema/`, `db/sleeper_migrations/`, and `internal/sleeperdb/`.
  The HTTP surface stays strictly read-only (no write or manual sync endpoints).
- **Live Sleeper call**: an optional draft-time lookup against
  `https://api.sleeper.app` for the home page draft schedule, plus a bounded,
  single-flight, short-TTL-cached (`SLEEPER_LIVE_MATCHUPS_TTL`, default `60s`)
  live current-week matchup/lineup overlay for `in_season` leagues on
  `/app/matchups` (automatically disabled in `DEMO_MODE=true` or via
  `SLEEPER_LIVE_MATCHUPS_ENABLED=false`, with seamless Postgres fallback).
  Both are read-only and never block rendering.
- **Live ESPN athlete position fallback**: an optional, bounded, read-only
  lookup against `https://sports.core.api.espn.com` used only when a legacy
  draftboard pick is missing a position in both the ESPN and Sleeper databases.
  It caches hits and 404 misses with a bounded TTL/size and can be disabled with
  `ESPN_POSITION_LOOKUP_ENABLED=false`; failures never block rendering.

## Prerequisites

- Go 1.27 or higher (the build pins 1.27.5)
- Node.js 22+ for the Tailwind CSS build
- Docker and Docker Compose for the local stack
- PostgreSQL 17 with the ESPN export and the Sleeper archive databases

## Quick start

```bash
cp .env.example .env
DOCKER_UID=$(id -u) DOCKER_GID=$(id -g) docker compose config --quiet
DOCKER_UID=$(id -u) DOCKER_GID=$(id -g) docker compose up -d --build
curl -fsS http://localhost:4000/api/v1/healthcheck
```

Open the app at <http://localhost:4000>, enter `LEAGUE_PASSCODE` (from `.env`),
then visit `/app/home`, `/app/leagues`, `/app/teams`, `/app/matchups`,
`/app/drafts`, `/app/players`, `/app/stats`, and `/app/diagnostics/sleeper`.

## Configuration

### Owner identity configuration

The app creates an `owner-identities.json` starter file the first time it runs
with database access. Edit this file to group ESPN owner names and Sleeper
accounts that belong to the same person, then restart the app.

```json
{
  "schema_version": 1,
  "owners": [
    {
      "name": "Robbie",
      "espn": {
        "names": ["Robbie Litts", "Robert Litts"]
      },
      "sleeper": {
        "owner_ids": ["123456789012345678"],
        "usernames": ["robbie_sleeper"],
        "display_names": ["Robbie"]
      }
    }
  ]
}
```

Sleeper `owner_ids` are the most stable identifiers and should be kept when
possible. `OWNER_IDENTITIES_FILE` can point to a different JSON path.
`OWNER_ALIASES_JSON` is still supported as a flat override for quick fixes:

```env
OWNER_IDENTITIES_FILE=owner-identities.json
OWNER_ALIASES_JSON={"Mark Jacobs":"Bob Smith","Bigen Bulgey":"John Jones"}
```

This only affects cross-season stats rollups and owner labels derived from
those rollups. Historical season data remains unchanged.

If a configured first-run discovery fails, startup exits with a clear error so
the operator can fix the database or permissions before any partial starter is
written.

### Sleeper archive integration

The web app reads the preserved ESPN database and the externally archived
Sleeper database side by side.

```env
ESPN_DATABASE_URL=postgres://sleeper:sleeper@localhost:5434/fantasy_espn_clone?sslmode=disable
SLEEPER_DATABASE_URL=postgres://sleeper:sleeper@localhost:5434/sleeper_archive?sslmode=disable
SLEEPER_MAIN_LEAGUE_ID=1257071510313517056
SLEEPER_LEAGUE_ID=1257071510313517056
```

- `SLEEPER_MAIN_LEAGUE_ID` selects the canonical Sleeper lineage used for the
  combined history, home page, and stats. Side leagues archived from the same
  user account are hidden from user-facing pages but remain visible in
  `/app/diagnostics/sleeper`.
- `SLEEPER_LEAGUE_ID` is optional. It enables a live lookup of the next draft
  time for the home page. Empty or missing values fall back to a friendly
  "Draft time unavailable" notice.
- If multiple canonical Sleeper lineages exist and `SLEEPER_MAIN_LEAGUE_ID` is
  unset, canonical history returns a configuration error.

For Docker Compose on Linux, the API container cannot use `localhost` to reach
a Postgres instance running on the host machine. Override these defaults in
your `.env`:

```env
DOCKER_ESPN_DATABASE_URL=postgres://sleeper:sleeper@host.docker.internal:5434/fantasy_espn_clone?sslmode=disable
DOCKER_SLEEPER_DATABASE_URL=postgres://sleeper:sleeper@host.docker.internal:5434/sleeper_archive?sslmode=disable
DOCKER_OWNER_IDENTITIES_FILE=/config/owner-identities.json
DOCKER_UID=1000
DOCKER_GID=1000
```

Docker Compose mounts `./config` to `/config`, so the first-run owner identity
file is created at `./config/owner-identities.json` on your host machine.
`DOCKER_UID` and `DOCKER_GID` ensure the API container writes that file as your
host user instead of as `nobody`.

- `OWNER_IDENTITIES_FILE` and `OWNER_ALIASES_JSON` control owner identity
  canonicalization across stats and owner profiles.
- `STATS_CACHE_TTL` (optional, default `5m`) caches aggregated `/app/stats` and
  `/app/stats/owners/:owner` data in memory with single-flight coalescing. Set
  to `0` to disable caching. Results containing warnings or errors are never
  cached.
- `DB_URL` is still supported as a fallback for the ESPN database.

## Routes

| Path                              | Auth | Description                                  |
| --------------------------------- | ---- | -------------------------------------------- |
| `/api/v1/healthcheck`             | No   | JSON health status                           |
| `/api/v1/readyz`                  | No   | JSON readiness check (Postgres)              |
| `/robots.txt`                     | No   | `Disallow: /` (private) or `Allow: /` (demo) |
| `/api/v1/leagues`                 | Yes* | ESPN JSON league list                        |
| `/api/v1/leagues/:id`             | Yes* | ESPN JSON league                             |
| `/api/v1/leagues/:id/teams`       | Yes* | ESPN JSON teams                              |
| `/api/v1/leagues/:id/drafts`      | Yes* | ESPN JSON drafts                             |
| `/api/v1/leagues/:id/matchups`    | Yes* | ESPN JSON matchups                           |
| `/app/leagues`                    | Yes* | Combined ESPN + canonical Sleeper list       |
| `/app/teams`                      | Yes* | Combined ESPN + canonical Sleeper teams      |
| `/app/matchups`                   | Yes* | Combined ESPN + canonical Sleeper matchups   |
| `/app/drafts`                     | Yes* | Combined ESPN + canonical Sleeper drafts     |
| `/app/players`                    | Yes* | Cross-season player career & draft search    |
| `/app/stats`                      | Yes* | Combined ESPN + canonical Sleeper history    |
| `/app/home`                       | Yes* | Home with optional draft-time lookup         |
| `/app/diagnostics/sleeper`        | Yes  | All archived Sleeper leagues (`404` in demo) |

*Bypassed automatically when `DEMO_MODE=true`.

## Verification and release

```bash
make ci       # templ generate, go vet, staticcheck, race tests, native build
docker compose config --quiet
docker compose build --no-cache api
```

### Background archival sync & `cmd/sleeper-sync`

The Sleeper archive schema, Goose migrations (`db/sleeper_migrations/`), API
client (`internal/sleeper`), sync engine (`internal/sleepersync`), and CLI
(`cmd/sleeper-sync`) live in this repository and share `internal/sleeperdb/`
with the web app.

To enable automatic background archival inside `cmd/api` (off by default, with
zero write/sync HTTP endpoints — `/app/diagnostics/sleeper` stays strictly
read-only), add these two variables to your server `.env`:

```env
SLEEPER_SYNC_ENABLED=true
SLEEPER_USER_ID=your_sleeper_user_id
```

Optional overrides: `SLEEPER_SYNC_INTERVAL` (default `6h`),
`SLEEPER_SYNC_RUN_ON_STARTUP` (default `true`), `SLEEPER_SYNC_DATABASE_URL`
(write DSN override; falls back to `SLEEPER_DATABASE_URL`),
`SLEEPER_SYNC_START_SEASON` (default `2022`, falls back to `START_SEASON`),
`SLEEPER_SYNC_END_SEASON` (default `0`, auto-discovered from `/state/<sport>`,
falls back to `END_SEASON`), `SLEEPER_SYNC_PLAYERS_TTL` (default `24h`, falls
back to `PLAYERS_REFRESH_TTL`), `SLEEPER_SYNC_SPORT` (default `nfl`), and
`SLEEPER_API_BASE_URL`.

When enabled, startup idempotently ensures `sleeper_sync_runs` exists
(non-fatal if the DB role is read-only), runs incremental syncs under a
Postgres advisory lock, freezes completed warning-free seasons, preserves all
archived data during Sleeper outages, and invalidates in-memory caches after
each successful sync. Set `SLEEPER_SYNC_ENABLED=false` at any time to freeze
the archive indefinitely.

```bash
# Apply Goose migrations to the Sleeper archive database
make migrate/sleeper/up

# Inspect leagues, run incremental sync, inspect run history, or run a full backfill
# (uses SLEEPER_SYNC_DATABASE_URL, falling back to SLEEPER_DATABASE_URL)
MODE=inspect make run/sleeper-sync
MODE=sync make run/sleeper-sync
MODE=sync-history make run/sleeper-sync
MODE=backfill-basic make run/sleeper-sync
MODE=report make run/sleeper-sync
```

`db/sleeper_migrations/00004_sync_runs.sql` adds the idempotent
`sleeper_sync_runs` tracking table used by incremental sync and run history.
`db/sleeper_migrations/00005_matchup_player_scores.sql` adds
`matchups.starters_points`, `matchups.players_points`, and nullable
`rosters.points` for per-player weekly scores. During production deploys,
`.github/workflows/build.yml` runs the embedded `/sleeper-migrate` binary
against `SLEEPER_MIGRATE_DATABASE_URL` before starting the new `api` container
(and strips `SLEEPER_MIGRATE_DATABASE_URL` out of `api.env` and `backup.env`).
When `SLEEPER_SYNC_ENABLED=true`, startup verifies schema presence with
read-only catalog checks (safe for non-owner sync roles) and incremental sync
automatically backfills completed seasons whose weekly roster entries have no
scores yet.

If `SLEEPER_MIGRATE_DATABASE_URL` owns future migration tables while the API
and sync workers use least-privilege roles, grant default privileges once on
the Sleeper database so newly created tables/sequences remain accessible:

```sql
ALTER DEFAULT PRIVILEGES FOR ROLE <migrate_owner_role> IN SCHEMA public
  GRANT SELECT ON TABLES TO <readonly_app_role>;
ALTER DEFAULT PRIVILEGES FOR ROLE <migrate_owner_role> IN SCHEMA public
  GRANT SELECT ON SEQUENCES TO <readonly_app_role>;
ALTER DEFAULT PRIVILEGES FOR ROLE <migrate_owner_role> IN SCHEMA public
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO <sync_rw_role>;
ALTER DEFAULT PRIVILEGES FOR ROLE <migrate_owner_role> IN SCHEMA public
  GRANT USAGE, SELECT, UPDATE ON SEQUENCES TO <sync_rw_role>;
```

### PostgreSQL integration tests (CI + local live smoke check)

The repository uses a single read-only integration test suite (`//go:build live`
in `cmd/api/live_db_test.go`) across two environments:

- **GitHub Actions CI (`integration-db` job):** Starts an ephemeral
  `postgres:17-alpine` service container, loads `db/schema/schema.sql`,
  `db/sleeper_schema/schema.sql`, and anonymized seed fixtures from
  `testdata/seed_espn.sql` and `testdata/seed_sleeper.sql`, and runs the full
  suite with `LIVE_EXPECT_SEED_FIXTURES=true`. Your homelab database is never
  exposed to CI.
- **Local homelab smoke check (`make test/live`):** Skips cleanly during
  normal `go test ./...` and runs strictly read-only
  (`default_transaction_read_only=on` enforced and verified via
  `SHOW transaction_read_only`) when invoked explicitly:

```bash
LIVE_ESPN_DATABASE_URL="postgresql://readonly_user:pass@localhost:5434/fantasy_espn_clone?sslmode=disable" \
LIVE_SLEEPER_DATABASE_URL="postgresql://readonly_user:pass@localhost:5434/sleeper_archive?sslmode=disable" \
LIVE_SLEEPER_MAIN_LEAGUE_ID=1257071510313517056 \
make test/live
```

If `LIVE_*_DATABASE_URL` are unset, `make test/live` checks your local `.env`
(and falls back to `ESPN_DATABASE_URL` / `SLEEPER_DATABASE_URL`). For extra
safety, point local smoke tests at a dedicated `SELECT`-only Postgres role.

### Authentication (`LEAGUE_PASSCODE`) and public `DEMO_MODE`

Private instances use a shared league passcode (`LEAGUE_PASSCODE`) backed by a
90-day HMAC-SHA256 signed `HttpOnly` cookie (no Auth0 or Redis required):

- Rotating `LEAGUE_PASSCODE` immediately invalidates all existing session
  cookies.
- `POST /login` is protected by per-IP rate limiting (`10` failures per `15m`)
  and `http.CrossOriginProtection`; `POST /logout` clears the cookie.
- Private instances send `X-Robots-Tag: noindex, nofollow`, serve
  `Disallow: /` at `/robots.txt`, and return `401` JSON for unauthenticated
  `/api/v1/leagues*` and `/v1/leagues*` requests.
- Optional `SESSION_MAX_AGE` overrides cookie lifetime (default `2160h` / 90d).
- Legacy `AUTH0_*`, `BASE_CALLBACK_URL`, and `REDIS_*` keys are ignored safely
  during cutover so you can add `LEAGUE_PASSCODE` in 1Password before deploying
  and remove the old keys (and `redis-stack`) afterward.

To run a separate zero-login public portfolio instance against anonymized
sample databases, set `DEMO_MODE=true` (and omit `LEAGUE_PASSCODE`). Demo mode
bypasses login, displays a **Demo Mode** banner, opens `/api/v1/leagues*`,
serves `Allow: /` at `/robots.txt`, returns `404` for
`/app/diagnostics/sleeper`, and refuses `SLEEPER_SYNC_ENABLED=true`.

### Browser E2E tests (Playwright in CI)

The `e2e-browser` job in `.github/workflows/ci.yml` builds the real production
`Dockerfile` image and runs a deterministic Playwright Chromium suite
(`e2e/tests/app.spec.ts`) against ephemeral `postgres:17-alpine` (seeded with
`testdata/seed_*.sql`) using `LEAGUE_PASSCODE=e2e-league-passcode`, followed by
a `DEMO_MODE=true` container smoke check. No external auth service or Redis is
required.

- Tests fail on any `pageerror`, `console.error`, or `4xx`/`5xx` `/static/*`
  asset response, and verify passcode login, wrong-passcode alert, deep-link
  redirect, API gating, Stats tabs, Draftboard filtering/headshot fallback,
  Team Rosters, Matchups/Lineups/Brackets, Players search, Owner Identity
  Diagnostics, and styled HTML 404s.

Release tags follow `vX.Y.Z`. The CI workflow runs on every push to `main` and
on every pull request. Tagged releases additionally
rerun CI, publish an immutable Docker image, and wait for approval through the
GitHub `production` environment before deploying. Production Compose must use
the API image variable so the workflow can select the release tag exactly:

```yaml
services:
  api:
    image: ${API_IMAGE:-ghcr.io/robert-litts/fantasy-football-archive:latest}
```

The deploy job only recreates `api`, verifies the release version through the
health endpoint, and rolls back to the previous local image on failure. Create
and protect the `production` environment before publishing a release tag. Add
required reviewers and scope `HOST`, `USERNAME`, `KEY`, `PORT`, and the SSH host
key `FINGERPRINT` secret to that environment.

### 1Password Environment deployment

Runtime configuration for `api` is fetched directly from a **1Password
Environment** on each deploy using
`op environment secret list "$OP_ENVIRONMENT_ID" --reveal --format=dotenv` and
synced atomically to `chmod 600 ~/docker/api.env` (with automatic
`api.env.rollback` alongside image rollback if a deploy fails). No 1Password
credentials are ever placed on the VPS.

- **1Password setup:**
  1. In the 1Password desktop app, go to **Developer → View Environments →
     New environment** and add or import your production `api` `.env` vars:
     - *Required:* `LEAGUE_PASSCODE` (unless `DEMO_MODE=true`),
       `ESPN_DATABASE_URL` (or `DB_URL`), `PORT`, `ENV`, `DB_MAX_OPEN_CONNS`,
       `DB_MAX_IDLE_CONNS`, `DB_MAX_IDLE_TIME`.
     - *Optional / defaults in `cmd/api`:* `SESSION_MAX_AGE`, `DEMO_MODE`,
       `SLEEPER_DATABASE_URL`, `SLEEPER_MAIN_LEAGUE_ID`, `SLEEPER_LEAGUE_ID`,
       `SLEEPER_SYNC_ENABLED`, `SLEEPER_USER_ID`, `SLEEPER_SYNC_DATABASE_URL`,
       `SLEEPER_MIGRATE_DATABASE_URL` (deploy-time only; masked and stripped
       from runtime `api.env` and `backup.env`),
       `SLEEPER_SYNC_INTERVAL`, `SLEEPER_SYNC_RUN_ON_STARTUP`,
       `SLEEPER_SYNC_PLAYERS_TTL`, `SLEEPER_SYNC_START_SEASON`,
       `SLEEPER_SYNC_END_SEASON`, `SLEEPER_SYNC_SPORT`, `SLEEPER_API_BASE_URL`,
       `OWNER_ALIASES_JSON`, `OWNER_IDENTITIES_FILE`,
       `ESPN_POSITION_LOOKUP_ENABLED`, `SLEEPER_LIVE_MATCHUPS_ENABLED`,
       `SLEEPER_LIVE_MATCHUPS_TTL`, `STATS_CACHE_TTL`.
  2. On 1Password.com, create a Service Account with read-only access to that
     Environment (no vault access required).
- **GitHub `production` environment config:**
  - *Secret:* `OP_SERVICE_ACCOUNT_TOKEN` (alongside the existing SSH secrets
    `HOST`, `USERNAME`, `KEY`, `PORT`, `FINGERPRINT`).
  - *Variable (or secret):* `OP_ENVIRONMENT_ID` (the 1Password Environment ID).
- **One-time VPS `~/docker/docker-compose.yml` update:** Point the `api`
  service's `env_file` at `./api.env` (leaving Caddy/Headscale on `.env`) and
  remove any `environment:` overrides on `api` that duplicate keys from
  `api.env`.

### Off-host PostgreSQL backups (Backblaze B2)

`Dockerfile.backup` builds a scheduled `postgres:17-alpine` sidecar container
(`ops/backup/`) that dumps both databases with read-only DSNs, bundles
`owner-identities.json` when present, compresses with `zstd`, encrypts with an
`age` public key (keeping the private recovery key solely in a 1Password vault
item), and uploads to Backblaze B2 via env-configured `rclone`.

During deploy, `.github/workflows/build.yml` splits the 1Password Environment
into `~/docker/api.env` (excluding `BACKUP_*`) and `~/docker/backup.env`
(`BACKUP_*` + read-only DSNs + `OWNER_IDENTITIES_FILE`). See
[ops/backup/README.md](ops/backup/README.md) for setup, the `db-backup`
Compose snippet, and the decrypt/`pg_restore` runbook.
