-- name: CreateSyncRun :one
INSERT INTO sleeper_sync_runs (mode, status)
VALUES ($1, $2)
RETURNING *;

-- name: FinishSyncRun :one
UPDATE sleeper_sync_runs
SET status = $2,
    finished_at = now(),
    players_synced = $3,
    leagues_synced = $4,
    teams_synced = $5,
    current_roster_entries_synced = $6,
    draft_picks_synced = $7,
    matchup_entries_synced = $8,
    weekly_roster_entries_synced = $9,
    playoff_bracket_matchups_synced = $10,
    skipped_complete_leagues = $11,
    players_refreshed = $12,
    error_message = $13
WHERE id = $1
RETURNING *;

-- name: GetLatestSuccessfulPlayersSync :one
SELECT * FROM sleeper_sync_runs
WHERE status = 'succeeded'
  AND players_refreshed = true
  AND finished_at IS NOT NULL
ORDER BY finished_at DESC, id DESC
LIMIT 1;

-- name: ListRecentSyncRuns :many
SELECT * FROM sleeper_sync_runs
ORDER BY started_at DESC, id DESC
LIMIT $1;
