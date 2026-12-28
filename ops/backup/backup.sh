#!/usr/bin/env bash
set -euo pipefail
umask 077

is_truthy() {
  case "${1,,}" in
    1|t|true) return 0 ;;
    *) return 1 ;;
  esac
}

validate_config() {
  espn_dsn="${ESPN_DATABASE_URL:-${DB_URL:-}}"
  if [ -z "$espn_dsn" ]; then
    echo "error: ESPN_DATABASE_URL (or DB_URL) must be set" >&2
    exit 1
  fi

  skip_sleeper="${BACKUP_SKIP_SLEEPER:-false}"
  sleeper_dsn="${SLEEPER_DATABASE_URL:-}"
  if ! is_truthy "$skip_sleeper" && [ -z "$sleeper_dsn" ]; then
    echo "error: SLEEPER_DATABASE_URL must be set (or set BACKUP_SKIP_SLEEPER=true)" >&2
    exit 1
  fi

  age_recipient="${BACKUP_AGE_RECIPIENT:-}"
  if [ -z "$age_recipient" ]; then
    echo "error: BACKUP_AGE_RECIPIENT must be set (refusing unencrypted backup)" >&2
    exit 1
  fi
  if [[ ! "$age_recipient" =~ ^age1[0-9a-z]+$ ]]; then
    echo "error: BACKUP_AGE_RECIPIENT must be a valid age public key (age1...)" >&2
    exit 1
  fi

  retention_days="${BACKUP_RETENTION_DAYS:-0}"
  if [[ ! "$retention_days" =~ ^[0-9]+$ ]]; then
    echo "error: BACKUP_RETENTION_DAYS must be a non-negative integer" >&2
    exit 1
  fi

  if [ -z "${BACKUP_LOCAL_DEST:-}" ]; then
    if [ -z "${BACKUP_B2_ACCOUNT_ID:-}" ] || [ -z "${BACKUP_B2_APPLICATION_KEY:-}" ] || [ -z "${BACKUP_B2_BUCKET:-}" ]; then
      echo "error: BACKUP_B2_ACCOUNT_ID, BACKUP_B2_APPLICATION_KEY, and BACKUP_B2_BUCKET must be set (or set BACKUP_LOCAL_DEST)" >&2
      exit 1
    fi
  fi
}

case "${1:-}" in
  --validate-only)
    validate_config
    echo "backup configuration valid" >&2
    exit 0
    ;;
  "")
    ;;
  *)
    echo "usage: $0 [--validate-only]" >&2
    exit 2
    ;;
esac

validate_config

work_dir="$(mktemp -d "${BACKUP_TMP_DIR:-/tmp}/ff-archive-backup.XXXXXX")"
cleanup() {
  rm -rf "$work_dir"
}
trap cleanup EXIT

backup_ts="$(date -u +%Y%m%dT%H%M%SZ)"
backup_name="ff-archive-${backup_ts}"
start_epoch="$(date -u +%s)"

echo "starting backup ${backup_name}" >&2

pg_dump --format=custom --no-owner --no-privileges --file="${work_dir}/espn.dump" "$espn_dsn"
pg_restore --list "${work_dir}/espn.dump" >/dev/null
payload_files=("espn.dump")

if ! is_truthy "$skip_sleeper"; then
  pg_dump --format=custom --no-owner --no-privileges --file="${work_dir}/sleeper.dump" "$sleeper_dsn"
  pg_restore --list "${work_dir}/sleeper.dump" >/dev/null
  payload_files+=("sleeper.dump")
fi

if [ -n "${OWNER_IDENTITIES_FILE:-}" ] && [ -r "${OWNER_IDENTITIES_FILE}" ]; then
  cp "${OWNER_IDENTITIES_FILE}" "${work_dir}/owner-identities.json"
  payload_files+=("owner-identities.json")
fi

{
  printf 'created_at_utc=%s\n' "$backup_ts"
  printf 'pg_dump_version=%s\n' "$(pg_dump --version)"
  printf 'files=%s\n' "${payload_files[*]}"
} > "${work_dir}/metadata.txt"
payload_files+=("metadata.txt")

(cd "$work_dir" && sha256sum "${payload_files[@]}" > SHA256SUMS)

archive_plain="${work_dir}/${backup_name}.tar.zst"
archive_enc="${archive_plain}.age"
archive_sha="${archive_enc}.sha256"

tar -C "$work_dir" -cf - "${payload_files[@]}" SHA256SUMS | zstd -q -o "$archive_plain"
age --recipient "$age_recipient" --output "$archive_enc" "$archive_plain"
rm -f "$archive_plain"

(cd "$work_dir" && sha256sum "${backup_name}.tar.zst.age" > "${backup_name}.tar.zst.age.sha256")

if [ -n "${BACKUP_LOCAL_DEST:-}" ]; then
  mkdir -p "$BACKUP_LOCAL_DEST"
  cp "$archive_enc" "$archive_sha" "$BACKUP_LOCAL_DEST/"
else
  prefix="${BACKUP_B2_PREFIX:-fantasy-football-archive}"
  prefix="${prefix#"${prefix%%[!/]*}"}"
  prefix="${prefix%"${prefix##*[!/]}"}"
  remote_path="b2:${BACKUP_B2_BUCKET}${prefix:+/${prefix}}"

  RCLONE_CONFIG_B2_TYPE=b2 \
  RCLONE_CONFIG_B2_ACCOUNT="$BACKUP_B2_ACCOUNT_ID" \
  RCLONE_CONFIG_B2_KEY="$BACKUP_B2_APPLICATION_KEY" \
  rclone --config /dev/null copy --no-traverse "$archive_enc" "$remote_path"

  RCLONE_CONFIG_B2_TYPE=b2 \
  RCLONE_CONFIG_B2_ACCOUNT="$BACKUP_B2_ACCOUNT_ID" \
  RCLONE_CONFIG_B2_KEY="$BACKUP_B2_APPLICATION_KEY" \
  rclone --config /dev/null copy --no-traverse "$archive_sha" "$remote_path"

  if [ "$retention_days" -gt 0 ]; then
    RCLONE_CONFIG_B2_TYPE=b2 \
    RCLONE_CONFIG_B2_ACCOUNT="$BACKUP_B2_ACCOUNT_ID" \
    RCLONE_CONFIG_B2_KEY="$BACKUP_B2_APPLICATION_KEY" \
    rclone --config /dev/null delete "$remote_path" --min-age "${retention_days}d"
  fi
fi

bytes="$(wc -c < "$archive_enc" | tr -d '[:space:]')"
end_epoch="$(date -u +%s)"
elapsed="$(( end_epoch - start_epoch ))"
echo "backup succeeded: file=${backup_name}.tar.zst.age bytes=${bytes} elapsed=${elapsed}s" >&2
