-- name: GetRosterByTeamId :many
SELECT
    r."id",
    r."team_id",
    r."player_id",
    r."rosterSlot" AS "roster_slot",
    p."espnId" AS "player_espn_id",
    p."name" AS "player_name",
    p."position" AS "player_position"
FROM "rosters" r
JOIN "players" p ON p."id" = r."player_id"
WHERE r."team_id" = $1
ORDER BY r."id" ASC;

-- name: ListAllRosterHistory :many
SELECT
    l."id" AS "league_id",
    l."year",
    t."id" AS "team_id",
    t."teamName" AS "team_name",
    t."owners",
    p."id" AS "player_id",
    p."espnId" AS "player_espn_id",
    p."name" AS "player_name",
    p."position" AS "player_position",
    r."rosterSlot" AS "roster_slot"
FROM "rosters" r
JOIN "players" p ON p."id" = r."player_id"
JOIN "teams" t ON r."team_id" = t."id"
JOIN "leagues" l ON t."league_id" = l."id"
ORDER BY l."year" DESC, r."id" ASC;
