package sleeperdb

import (
	"context"

	"github.com/lib/pq"
)

// ListPlayersBySleeperIDs returns archived player metadata for the given
// Sleeper player IDs in a single query.
func (q *Queries) ListPlayersBySleeperIDs(ctx context.Context, sleeperIDs []string) ([]Player, error) {
	if len(sleeperIDs) == 0 {
		return nil, nil
	}

	rows, err := q.db.QueryContext(ctx, `
SELECT id, sleeper_id, espn_id, name, first_name, last_name, position, team, status, fantasy_positions, age
FROM players
WHERE sleeper_id = ANY($1)
`, pq.Array(sleeperIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	players := make([]Player, 0, len(sleeperIDs))
	for rows.Next() {
		var p Player
		if err := rows.Scan(
			&p.ID,
			&p.SleeperID,
			&p.EspnID,
			&p.Name,
			&p.FirstName,
			&p.LastName,
			&p.Position,
			&p.Team,
			&p.Status,
			&p.FantasyPositions,
			&p.Age,
		); err != nil {
			return nil, err
		}
		players = append(players, p)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return players, nil
}
