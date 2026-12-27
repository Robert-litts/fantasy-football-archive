-- Anonymized ESPN seed data matching db/schema/schema.sql for CI Postgres integration tests.
-- Covers: multiple seasons, co-owned team, NULL player positions, playoff bye rows,
-- winners-bracket championship, and losers consolation games.

INSERT INTO leagues ("id", "leagueId", "year", "teamCount", "currentWeek", "nflWeek") VALUES
    (1, 747376, 2020, 4, 16, 16),
    (2, 747376, 2021, 4, 16, 16);

INSERT INTO "teams" (
    "id", "league_id", "teamId", "year", "teamAbbrv", "teamName", "owners",
    "divisionId", "divisionName", "wins", "losses", "ties",
    "pointsFor", "pointsAgainst", "waiverRank", "acquisitions", "acquisitionBudgetSpent",
    "drops", "trades", "streakType", "streakLength",
    "standing", "finalStanding", "draftProjRank", "playoffPct", "logoUrl"
) VALUES
    -- 2020 season (includes co-owned team)
    (1, 1, 1, 2020, 'ACDF', 'Co-Owners United', 'Alex Carter, Drew Foster', '0', 'Main', 10, 3, 0, 1620, 1410, 4, 12, 45, 10, 2, 'WIN', 3, 1, 1, 1, 100, ''),
    (2, 1, 2, 2020, 'BLDR', 'Blair Blitz', 'Blair Dawson', '0', 'Main', 8, 5, 0, 1510, 1460, 3, 9, 30, 8, 1, 'WIN', 1, 2, 2, 2, 100, ''),
    (3, 1, 3, 2020, 'CSEC', 'Casey Crushers', 'Casey Evans', '0', 'Main', 5, 8, 0, 1390, 1520, 2, 7, 20, 6, 0, 'LOSS', 2, 3, 3, 3, 0, ''),
    (4, 1, 4, 2020, 'DRWF', 'Drew Dynasty', 'Drew Foster', '0', 'Main', 3, 10, 0, 1280, 1610, 1, 5, 10, 5, 0, 'LOSS', 4, 4, 4, 4, 0, ''),
    -- 2021 season
    (5, 2, 1, 2021, 'ALXC', 'Alex All-Stars', 'Alex Carter', '0', 'Main', 9, 4, 0, 1580, 1420, 4, 10, 35, 9, 1, 'WIN', 2, 2, 2, 2, 100, ''),
    (6, 2, 2, 2021, 'BLDR', 'Blair Blitz', 'Blair Dawson', '0', 'Main', 11, 2, 0, 1690, 1380, 3, 11, 50, 7, 2, 'WIN', 5, 1, 1, 1, 100, ''),
    (7, 2, 3, 2021, 'CSEC', 'Casey Crushers', 'Casey Evans', '0', 'Main', 4, 9, 0, 1360, 1540, 2, 6, 15, 6, 0, 'LOSS', 3, 3, 3, 3, 0, ''),
    (8, 2, 4, 2021, 'DRWF', 'Drew Dynasty', 'Drew Foster', '0', 'Main', 2, 11, 0, 1240, 1630, 1, 4, 5, 4, 0, 'LOSS', 6, 4, 4, 4, 0, '');

-- Players intentionally leave position NULL to match real ESPN archive rows
-- and exercise Sleeper ESPN-ID position enrichment (3 of 4 match seed_sleeper.sql).
-- Negative espnId D/ST row mirrors real fantasy_espn_clone defense entries.
INSERT INTO players ("id", "espnId", "name", "position") VALUES
    (1, 4040715, 'Drake Maye', NULL),
    (2, 4241457, 'Chase Brown', NULL),
    (3, 4362628, 'Ja''Marr Chase', NULL),
    (4, 3117251, 'Legacy Player', NULL),
    (5, -16014, 'Rams D/ST', NULL);

INSERT INTO drafts (
    "id", "team_id", "player_id", "overallPick", "roundNum", "roundPick",
    "keeperStatus", "bidAmount", "nominating_team_id"
) VALUES
    (1, 1, 1, 1, 1, 1, FALSE, 0, NULL),
    (2, 2, 2, 2, 1, 2, FALSE, 0, NULL),
    (3, 3, 3, 3, 1, 3, FALSE, 0, NULL),
    (4, 4, 4, 4, 1, 4, FALSE, 0, NULL),
    (5, 5, 1, 1, 1, 1, FALSE, 0, NULL),
    (6, 6, 2, 2, 1, 2, FALSE, 0, NULL),
    (7, 7, 3, 3, 1, 3, FALSE, 0, NULL),
    (8, 8, 4, 4, 1, 4, FALSE, 0, NULL);

INSERT INTO matchups (
    "id", "week", "home_team_id", "away_team_id",
    "homeScore", "awayScore", "isPlayoff", "matchupType"
) VALUES
    -- 2020 regular season
    (1, 1, 1, 2, 132.5, 118.0, FALSE, 'NONE'),
    (2, 1, 3, 4, 105.0, 94.5, FALSE, 'NONE'),
    -- 2020 playoff bye, championship, consolation
    (3, 15, 1, NULL, 120.0, 0.0, TRUE, 'WINNERS_BRACKET'),
    (4, 16, 1, 2, 148.5, 131.0, TRUE, 'WINNERS_BRACKET'),
    (5, 16, 3, 4, 110.0, 98.5, TRUE, 'LOSERS_CONSOLATION_LADDER'),
    -- 2021 regular season
    (6, 1, 5, 6, 124.0, 139.5, FALSE, 'NONE'),
    (7, 1, 7, 8, 101.5, 88.0, FALSE, 'NONE'),
    -- 2021 playoff bye, championship, consolation
    (8, 15, 6, NULL, 128.0, 0.0, TRUE, 'WINNERS_BRACKET'),
    (9, 16, 6, 5, 156.0, 142.5, TRUE, 'WINNERS_BRACKET'),
    (10, 16, 7, 8, 109.5, 92.0, TRUE, 'LOSERS_CONSOLATION_LADDER');

INSERT INTO rosters ("id", "team_id", "player_id", "rosterSlot") VALUES
    (1, 1, 1, 'QB'),
    (2, 1, 2, 'RB'),
    (3, 1, 3, 'WR'),
    (4, 1, 5, 'D/ST'),
    (5, 1, 4, 'BE'),
    (6, 2, 2, 'RB/WR/TE'),
    (7, 2, 4, 'IR'),
    (8, 5, 1, 'QB'),
    (9, 5, 3, 'WR'),
    (10, 5, 4, 'BE'),
    (11, 6, 2, 'RB'),
    (12, 6, 5, 'D/ST');

SELECT setval(pg_get_serial_sequence('leagues', 'id'), (SELECT COALESCE(MAX("id"), 1) FROM leagues));
SELECT setval(pg_get_serial_sequence('drafts', 'id'), (SELECT COALESCE(MAX("id"), 1) FROM drafts));
SELECT setval(pg_get_serial_sequence('matchups', 'id'), (SELECT COALESCE(MAX("id"), 1) FROM matchups));
SELECT setval(pg_get_serial_sequence('rosters', 'id'), (SELECT COALESCE(MAX("id"), 1) FROM rosters));
