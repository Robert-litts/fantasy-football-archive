# Off-host PostgreSQL Backups (Backblaze B2)

`Dockerfile.backup` packages a small scheduled sidecar container based on
`postgres:17-alpine` with `age`, `rclone`, and `zstd`. On a daily UTC schedule
it dumps both PostgreSQL databases (`espn` and `sleeper`) using the existing
read-only DSNs, copies `owner-identities.json` when readable, writes inner
SHA-256 checksums, compresses with `zstd`, encrypts with your `age` **public**
key, writes an outer `.sha256` file, and uploads both files directly to
Backblaze B2 via env-configured `rclone` (no `rclone.conf` on disk).

Plaintext dumps and intermediate `.tar.zst` archives are deleted immediately
after encryption and never leave the container's temp directory.

## 1. Generate an `age` keypair (store the private key ONLY in 1Password)

Generate the keypair once on your workstation (or using the container image):

```bash
# On a workstation with age installed:
age-keygen -o ff-archive-backup.agekey

# Or via the published image:
docker run --rm --entrypoint age-keygen \
  ghcr.io/robert-litts/fantasy-football-archive/backup:vX.Y.Z
```

- Save the **private key** (`AGE-SECRET-KEY-1...`) inside a regular **1Password
  vault item** (for example, `Fantasy Football Archive Backup Recovery Key`).
  **Do NOT** put the private key in your 1Password Environment or on the VPS.
- Copy only the **public key** (`age1...`) to add as `BACKUP_AGE_RECIPIENT` in
  your 1Password Environment.
- Delete the local `ff-archive-backup.agekey` file once stored safely in
  1Password.

## 2. Create a Backblaze B2 bucket and append-only key

1. Create a dedicated **private** Backblaze B2 bucket (for example,
   `ff-archive-pg-backups`).
2. Create an Application Key scoped **only** to that bucket with append-only
   capabilities:
   - `listBuckets`
   - `listFiles`
   - `writeFiles`
   - *(Omit `deleteFiles` so even a compromised VPS cannot wipe existing
     backups.)*
3. In **Lifecycle Settings**, select the built-in preset **Keep prior
   versions for this number of days: `30`**. Each daily run uploads to the
   fixed name `ff-archive-latest.tar.zst.age` (+ `.sha256`), so Backblaze
   creates a new version every day: the latest version is **never** hidden or
   deleted even if backups stop, while 30 days of prior versions remain
   recoverable under an append-only key.

## 3. Add backup variables to your 1Password Environment

Add these keys to the same 1Password Environment used by `build.yml`:

- *Required:*
  - `BACKUP_AGE_RECIPIENT` — your `age1...` public key
  - `BACKUP_B2_ACCOUNT_ID` — Backblaze B2 `keyID`
  - `BACKUP_B2_APPLICATION_KEY` — Backblaze B2 `applicationKey`
  - `BACKUP_B2_BUCKET` — Backblaze B2 bucket name
- *Optional:*
  - `BACKUP_B2_PREFIX` — object prefix inside the bucket (default:
    `fantasy-football-archive`)
  - `BACKUP_SCHEDULE_UTC` — daily run time in 24-hour `HH:MM` UTC (default:
    `03:30`)
  - `BACKUP_RUN_ON_STARTUP` — run one backup immediately when the container
    starts (default: `false`; set `true` temporarily if you want an immediate
    initial snapshot on boot)

During deployment, `.github/workflows/build.yml` splits the environment into
two `chmod 600` files:
- `~/docker/api.env` — excludes all `BACKUP_*` keys so the web container
  never receives Backblaze credentials.
- `~/docker/backup.env` — contains only `BACKUP_*`, `ESPN_DATABASE_URL`,
  `DB_URL`, `SLEEPER_DATABASE_URL`, and `OWNER_IDENTITIES_FILE` (no Auth0,
  Redis, or `SLEEPER_SYNC_DATABASE_URL` credentials).

## 4. Grant read-only sequence access on the VPS (one-time)

`pg_dump` requires `SELECT` on sequences in addition to tables. On the VPS,
grant `SELECT` on sequences to `fantasy_archive_app` in **both** the ESPN and
Sleeper databases:

```bash
docker exec -i postgres-db psql -U <PG_SUPERUSER> -d <ESPN_DB> -c \
  "GRANT SELECT ON ALL SEQUENCES IN SCHEMA public TO fantasy_archive_app;"

docker exec -i postgres-db psql -U <PG_SUPERUSER> -d <SLEEPER_DB> -c \
  "GRANT SELECT ON ALL SEQUENCES IN SCHEMA public TO fantasy_archive_app;"
```

## 5. Add `db-backup` to `~/docker/docker-compose.yml` on the VPS

```yaml
  db-backup:
    image: ${BACKUP_IMAGE:-ghcr.io/robert-litts/fantasy-football-archive/backup:latest}
    user: "1000:1000"
    env_file:
      - "./backup.env"
    volumes:
      - ./config:/config:ro
    restart: unless-stopped
    networks:
      - caddy_network
```

`build.yml` automatically detects `db-backup` in `docker compose config
--services`, pulls the release-pinned `${BACKUP_IMAGE}`, validates it is
running, and rolls back `backup.env` + the previous container image on failure.

## 6. Manual backup trigger

```bash
docker compose -f ~/docker/docker-compose.yml exec db-backup /usr/local/bin/ff-archive-backup
```

To inspect logs:

```bash
docker compose -f ~/docker/docker-compose.yml logs --tail=50 db-backup
```

## 7. Decrypt and restore runbook

1. Download `ff-archive-latest.tar.zst.age` and
   `ff-archive-latest.tar.zst.age.sha256` from Backblaze B2. *(To restore an
   older daily snapshot, open the file's version history in Backblaze B2 and
   download the matching timestamped versions of both files.)*
2. Verify the outer checksum:

   ```bash
   sha256sum -c ff-archive-latest.tar.zst.age.sha256
   ```

3. Retrieve your `AGE-SECRET-KEY-1...` private key from 1Password into a
   temporary file (`chmod 600 recovery.agekey`), decrypt, extract, and verify
   inner checksums (check `restore/metadata.txt` for the exact UTC backup
   timestamp):

   ```bash
   age --decrypt --identity recovery.agekey \
     --output ff-archive.tar.zst \
     ff-archive-latest.tar.zst.age

   mkdir -p restore && zstd -dc ff-archive.tar.zst | tar -C restore -xf -
   (cd restore && sha256sum -c SHA256SUMS)
   ```

4. Restore into fresh PostgreSQL 17 databases (enable `citext` on the ESPN
   database first):

   ```bash
   psql "$ADMIN_DSN" -c "CREATE DATABASE fantasy_espn_restore;"
   psql "$ESPN_RESTORE_DSN" -c "CREATE EXTENSION IF NOT EXISTS citext;"
   pg_restore --no-owner --no-privileges -d "$ESPN_RESTORE_DSN" restore/espn.dump

   psql "$ADMIN_DSN" -c "CREATE DATABASE sleeper_archive_restore;"
   pg_restore --no-owner --no-privileges -d "$SLEEPER_RESTORE_DSN" restore/sleeper.dump
   ```

5. Delete `recovery.agekey`, `ff-archive.tar.zst`, and the `restore/`
   directory once recovery is verified.
