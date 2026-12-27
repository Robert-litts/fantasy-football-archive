-- name: ListDraftPicksByLeague :many
SELECT
    d.*,
    t.roster_id,
    t.team_name,
    p.sleeper_id,
    p.espn_id,
    p.name AS player_name,
    p.first_name,
    p.last_name,
    p.position
FROM drafts d
JOIN teams t ON t.id = d.team_id
JOIN players p ON p.id = d.player_id
WHERE d.league_id = $1
ORDER BY d.overall_pick ASC;

-- name: ListDraftHistoryByLeague :many
SELECT
    d.league_id,
    d.overall_pick,
    d.round_num,
    d.round_pick,
    d.keeper_status,
    t.roster_id,
    t.team_name,
    t.owner_id,
    t.display_name,
    t.username,
    p.sleeper_id,
    p.espn_id,
    p.name AS player_name,
    p.first_name,
    p.last_name,
    p.position,
    p.team AS nfl_team
FROM drafts d
JOIN teams t ON t.id = d.team_id
JOIN players p ON p.id = d.player_id
WHERE d.league_id = $1
ORDER BY d.overall_pick ASC;
