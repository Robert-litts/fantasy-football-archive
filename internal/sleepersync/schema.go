package sleepersync

import (
	"context"
	"database/sql"
	"fmt"
)

const syncRunsSchemaDDL = `
CREATE TABLE IF NOT EXISTS sleeper_sync_runs (
    id bigserial PRIMARY KEY,
    mode text NOT NULL,
    status text NOT NULL,
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    players_synced integer NOT NULL DEFAULT 0,
    leagues_synced integer NOT NULL DEFAULT 0,
    teams_synced integer NOT NULL DEFAULT 0,
    current_roster_entries_synced integer NOT NULL DEFAULT 0,
    draft_picks_synced integer NOT NULL DEFAULT 0,
    matchup_entries_synced integer NOT NULL DEFAULT 0,
    weekly_roster_entries_synced integer NOT NULL DEFAULT 0,
    playoff_bracket_matchups_synced integer NOT NULL DEFAULT 0,
    skipped_complete_leagues integer NOT NULL DEFAULT 0,
    players_refreshed boolean NOT NULL DEFAULT false,
    error_message text NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_sleeper_sync_runs_started_at
ON sleeper_sync_runs(started_at DESC);

CREATE INDEX IF NOT EXISTS idx_sleeper_sync_runs_players_refreshed
ON sleeper_sync_runs(finished_at DESC)
WHERE status = 'succeeded' AND players_refreshed = true;
`

const matchupPlayerScoresSchemaDDL = `
ALTER TABLE matchups
    ADD COLUMN IF NOT EXISTS starters_points jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS players_points jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE rosters
    ADD COLUMN IF NOT EXISTS points numeric(12,2);
`

// HasSyncRunsSchema reports whether sleeper_sync_runs exists in the current search_path.
// It uses read-only catalog inspection so non-owner roles can safely verify schema presence.
func HasSyncRunsSchema(ctx context.Context, db *sql.DB) (bool, error) {
	if db == nil {
		return false, fmt.Errorf("database is not configured")
	}
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('sleeper_sync_runs') IS NOT NULL`).Scan(&exists); err != nil {
		return false, fmt.Errorf("check sleeper_sync_runs schema: %w", err)
	}
	return exists, nil
}

// HasMatchupPlayerScoresSchema reports whether all migration 00005 columns exist on
// matchups and rosters in the current search_path.
func HasMatchupPlayerScoresSchema(ctx context.Context, db *sql.DB) (bool, error) {
	if db == nil {
		return false, fmt.Errorf("database is not configured")
	}
	var count int
	err := db.QueryRowContext(ctx, `
SELECT count(*)
FROM pg_catalog.pg_attribute a
WHERE a.attnum > 0
  AND NOT a.attisdropped
  AND (
      (a.attrelid = to_regclass('matchups') AND a.attname IN ('starters_points', 'players_points'))
      OR (a.attrelid = to_regclass('rosters') AND a.attname = 'points')
  )
`).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check matchup player scores schema: %w", err)
	}
	return count == 3, nil
}

func EnsureSyncRunsSchema(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return fmt.Errorf("database is not configured")
	}
	exists, err := HasSyncRunsSchema(ctx, db)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	if _, err := db.ExecContext(ctx, syncRunsSchemaDDL); err != nil {
		return fmt.Errorf("ensure sleeper_sync_runs schema (run sleeper-migrate with SLEEPER_MIGRATE_DATABASE_URL or apply db/sleeper_migrations/00004_sync_runs.sql as database owner): %w", err)
	}
	return nil
}

func EnsureMatchupPlayerScoresSchema(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return fmt.Errorf("database is not configured")
	}
	ready, err := HasMatchupPlayerScoresSchema(ctx, db)
	if err != nil {
		return err
	}
	if ready {
		return nil
	}
	if _, err := db.ExecContext(ctx, matchupPlayerScoresSchemaDDL); err != nil {
		return fmt.Errorf("ensure matchup player scores schema (run sleeper-migrate with SLEEPER_MIGRATE_DATABASE_URL or apply db/sleeper_migrations/00005_matchup_player_scores.sql as table owner): %w", err)
	}
	return nil
}

func EnsureArchiveSchema(ctx context.Context, db *sql.DB) error {
	if err := EnsureSyncRunsSchema(ctx, db); err != nil {
		return err
	}
	return EnsureMatchupPlayerScoresSchema(ctx, db)
}
