-- name: ListRosterEntriesByLeagueAndWeek :many
SELECT
    r.*,
    p.sleeper_id,
    p.espn_id,
    p.name AS player_name,
    p.first_name,
    p.last_name,
    p.position
FROM rosters r
JOIN players p ON p.id = r.player_id
WHERE r.league_id = $1
  AND r.week = $2
ORDER BY r.roster_id ASC, r.is_starter DESC, p.name ASC;

-- name: ListRosterEntriesByLeagueWeekAndRoster :many
SELECT
    r.*,
    p.sleeper_id,
    p.espn_id,
    p.name AS player_name,
    p.first_name,
    p.last_name,
    p.position,
    p.team AS nfl_team
FROM rosters r
JOIN players p ON p.id = r.player_id
WHERE r.league_id = $1
  AND r.week = $2
  AND r.roster_id = $3
ORDER BY r.is_starter DESC, p.position ASC, p.last_name ASC, p.name ASC;

-- name: UpsertRosterEntry :one
INSERT INTO rosters (
    league_id,
    week,
    roster_id,
    player_id,
    roster_slot,
    is_starter,
    points
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
ON CONFLICT (league_id, week, roster_id, player_id) DO UPDATE SET
    roster_slot = EXCLUDED.roster_slot,
    is_starter = EXCLUDED.is_starter,
    points = EXCLUDED.points
RETURNING *;

-- name: ListRosterEntriesByLeague :many
SELECT * FROM rosters
WHERE league_id = $1
ORDER BY week ASC, roster_id ASC, player_id ASC;
