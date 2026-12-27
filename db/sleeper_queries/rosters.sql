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
