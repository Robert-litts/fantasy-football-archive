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

func EnsureSyncRunsSchema(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return fmt.Errorf("database is not configured")
	}
	if _, err := db.ExecContext(ctx, syncRunsSchemaDDL); err != nil {
		return fmt.Errorf("ensure sleeper_sync_runs schema: %w", err)
	}
	return nil
}

func EnsureMatchupPlayerScoresSchema(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return fmt.Errorf("database is not configured")
	}
	if _, err := db.ExecContext(ctx, matchupPlayerScoresSchemaDDL); err != nil {
		return fmt.Errorf("ensure matchup player scores schema: %w", err)
	}
	return nil
}

func EnsureArchiveSchema(ctx context.Context, db *sql.DB) error {
	if err := EnsureSyncRunsSchema(ctx, db); err != nil {
		return err
	}
	return EnsureMatchupPlayerScoresSchema(ctx, db)
}
