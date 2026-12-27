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

-- name: UpsertDraftPick :one
INSERT INTO drafts (
    league_id,
    draft_id,
    team_id,
    player_id,
    overall_pick,
    round_num,
    round_pick,
    draft_slot,
    picked_by,
    keeper_status
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
)
ON CONFLICT (draft_id, overall_pick) DO UPDATE SET
    team_id = EXCLUDED.team_id,
    player_id = EXCLUDED.player_id,
    round_num = EXCLUDED.round_num,
    round_pick = EXCLUDED.round_pick,
    draft_slot = EXCLUDED.draft_slot,
    picked_by = EXCLUDED.picked_by,
    keeper_status = EXCLUDED.keeper_status
RETURNING *;
