#!/usr/bin/env bash
set -euo pipefail

is_truthy() {
  case "${1,,}" in
    1|t|true) return 0 ;;
    *) return 1 ;;
  esac
}

case "${1:-}" in
  --once)
    exec /usr/local/bin/ff-archive-backup
    ;;
  --validate-only)
    exec /usr/local/bin/ff-archive-backup --validate-only
    ;;
  "")
    ;;
  *)
    echo "usage: $0 [--once|--validate-only]" >&2
    exit 2
    ;;
esac

/usr/local/bin/ff-archive-backup --validate-only

schedule="${BACKUP_SCHEDULE_UTC:-03:30}"
if [[ ! "$schedule" =~ ^([01][0-9]|2[0-3]):[0-5][0-9]$ ]]; then
  echo "error: BACKUP_SCHEDULE_UTC must be HH:MM in 24-hour UTC format (got ${schedule})" >&2
  exit 1
fi
sched_hh="${schedule%%:*}"
sched_mm="${schedule##*:}"

STOP=0
sleep_pid=""
handle_signal() {
  STOP=1
  if [ -n "$sleep_pid" ]; then
    kill "$sleep_pid" 2>/dev/null || true
  fi
}
trap handle_signal TERM INT

interruptible_sleep() {
  local seconds="$1"
  sleep "$seconds" &
  sleep_pid=$!
  wait "$sleep_pid" || true
  sleep_pid=""
}

if is_truthy "${BACKUP_RUN_ON_STARTUP:-false}"; then
  echo "running startup backup" >&2
  if ! /usr/local/bin/ff-archive-backup; then
    echo "warning: startup backup failed; continuing schedule loop" >&2
  fi
fi

while [ "$STOP" -eq 0 ]; do
  now_sec=$(( 10#$(date -u +%H) * 3600 + 10#$(date -u +%M) * 60 + 10#$(date -u +%S) ))
  target_sec=$(( 10#${sched_hh} * 3600 + 10#${sched_mm} * 60 ))
  delay=$(( target_sec - now_sec ))
  if [ "$delay" -le 0 ]; then
    delay=$(( delay + 86400 ))
  fi

  echo "next backup scheduled in ${delay}s (at ${schedule} UTC)" >&2
  interruptible_sleep "$delay"
  if [ "$STOP" -ne 0 ]; then
    break
  fi

  if ! /usr/local/bin/ff-archive-backup; then
    echo "warning: scheduled backup failed; will retry at next scheduled window" >&2
  fi

  interruptible_sleep 1
done

echo "backup scheduler stopped cleanly" >&2
