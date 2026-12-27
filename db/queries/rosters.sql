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
