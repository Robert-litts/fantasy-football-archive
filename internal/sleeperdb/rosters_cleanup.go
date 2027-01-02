package sleeperdb

import (
	"context"

	"github.com/lib/pq"
)

// DeleteStaleRosterEntries removes roster entries for a league/week/roster
// that are no longer present in keepPlayerIDs. Callers should only invoke
// this after all current entries for the roster have been upserted.
func (q *Queries) DeleteStaleRosterEntries(ctx context.Context, leagueID int64, week, rosterID int32, keepPlayerIDs []int64) error {
	if len(keepPlayerIDs) == 0 {
		_, err := q.db.ExecContext(ctx, `
DELETE FROM rosters
WHERE league_id = $1
  AND week = $2
  AND roster_id = $3
`, leagueID, week, rosterID)
		return err
	}

	_, err := q.db.ExecContext(ctx, `
DELETE FROM rosters
WHERE league_id = $1
  AND week = $2
  AND roster_id = $3
  AND NOT (player_id = ANY($4))
`, leagueID, week, rosterID, pq.Array(keepPlayerIDs))
	return err
}
