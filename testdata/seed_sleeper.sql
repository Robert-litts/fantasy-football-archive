-- Anonymized Sleeper seed data matching db/sleeper_schema/schema.sql for CI Postgres integration tests.
-- Mirrors real sleeper_archive quirks:
--   * non-canonical side league (excluded from canonical views, visible in /app/diagnostics/sleeper)
--   * slugified players.name with populated first_name/last_name
--   * ALL playoff/losers/bye rows tagged WINNERS_BRACKET in matchups
--   * Toilet Bowl losers bracket where lower scorer has winner_roster_id
--   * Week 18 trailing all-bye week and Week 0/17 rosters

INSERT INTO leagues (
    id, sleeper_league_id, previous_league_id, canonical_league_id,
    season, name, status, sport, total_rosters, draft_id, league_settings
) VALUES
    (1, 'side-2024', NULL, NULL, 2024, 'Side League', 'complete', 'nfl', 4, 'draft-side-2024', '{"playoff_week_start":15,"playoff_teams":2,"playoff_type":0}'::jsonb),
    (2, 'main-2024', NULL, 'main-2025', 2024, 'Archive Dynasty', 'complete', 'nfl', 4, 'draft-2024', '{"playoff_week_start":16,"playoff_teams":4,"playoff_type":0}'::jsonb),
    (3, 'main-2025', 'main-2024', 'main-2025', 2025, 'Archive Dynasty', 'complete', 'nfl', 10, 'draft-2025', '{"playoff_week_start":15,"playoff_teams":6,"playoff_type":0}'::jsonb);

INSERT INTO teams (
    id, league_id, roster_id, owner_id, display_name, username, team_name,
    wins, losses, ties, points_for, points_against, standing, final_standing
) VALUES
    -- Side league (league_id=1, non-canonical)
    (1, 1, 1, '9001', 'SideOne', 'sideone', 'Side Alpha', 10, 4, 0, 1500.00, 1300.00, 1, 1),
    (2, 1, 2, '9002', 'SideTwo', 'sidetwo', 'Side Beta', 8, 6, 0, 1400.00, 1350.00, 2, 2),
    (3, 1, 3, '9003', 'SideThree', 'sidethree', 'Side Gamma', 6, 8, 0, 1300.00, 1420.00, 3, 3),
    (4, 1, 4, '9004', 'SideFour', 'sidefour', 'Side Delta', 4, 10, 0, 1200.00, 1530.00, 4, 4),
    -- Canonical 2024 (league_id=2, 4 teams)
    (5, 2, 1, '1001', 'AlexC', 'alexc', 'Alex Dynasty', 11, 3, 0, 1650.25, 1390.10, 1, 1),
    (6, 2, 2, '1002', 'BlairD', 'blaird', 'Blair Dynasty', 9, 5, 0, 1580.50, 1440.00, 2, 2),
    (7, 2, 3, '1003', 'CaseyE', 'caseye', 'Casey Dynasty', 6, 8, 0, 1420.00, 1510.75, 3, 3),
    (8, 2, 4, '1004', 'DrewF', 'drewf', 'Drew Dynasty', 4, 10, 0, 1310.40, 1620.30, 4, 4),
    -- Canonical 2025 (league_id=3, 10 teams)
    (9,  3, 1,  '1001', 'AlexC',    'alexc',    'Alex Dynasty',    11, 3, 0, 1710.10, 1400.20, 1, 1),
    (10, 3, 2,  '1002', 'BlairD',   'blaird',   'Blair Dynasty',   11, 3, 0, 1680.40, 1410.00, 2, 2),
    (11, 3, 3,  '1003', 'CaseyE',   'caseye',   'Casey Dynasty',    8, 6, 0, 1550.00, 1460.00, 3, 3),
    (12, 3, 4,  '1004', 'DrewF',    'drewf',    'Drew Dynasty',     8, 6, 0, 1520.00, 1480.00, 4, 4),
    (13, 3, 5,  '1005', 'EllisG',   'ellisg',   'Ellis Engines',    8, 6, 0, 1500.00, 1490.00, 5, 5),
    (14, 3, 6,  '1006', 'FrankieH', 'frankieh', 'Frankie Force',    8, 6, 0, 1490.00, 1500.00, 6, 6),
    (15, 3, 7,  '1007', 'GrayI',    'grayi',    'Gray Ghosts',      2, 12, 0, 1210.00, 1640.00, 10, 10),
    (16, 3, 8,  '1008', 'HarperJ',  'harperj',  'Harper Hawks',     5, 9, 0, 1340.00, 1540.00, 8, 8),
    (17, 3, 9,  '1009', 'IndigoK',  'indigok',  'Indigo Impact',    4, 10, 0, 1290.00, 1580.00, 9, 9),
    (18, 3, 10, '1010', 'JordanL',  'jordanl',  'Jordan Jets',      5, 9, 0, 1360.00, 1530.00, 7, 7);

INSERT INTO players (id, sleeper_id, espn_id, name, first_name, last_name, position, team) VALUES
    (1, '11564', '4040715', 'drakemaye',          'Drake',       'Maye',       'QB',  'NE'),
    (2, '9224',  '4241457', 'chasebrown',         'Chase',       'Brown',      'RB',  'CIN'),
    (3, '7564',  '4362628', 'jamarrchase',        'Ja''Marr',    'Chase',      'WR',  'CIN'),
    (4, '7002',  NULL,      'juwanjohnson',       'Juwan',       'Johnson',    'TE',  'NO'),
    (5, 'NO',    NULL,      'New Orleans Saints', 'New Orleans', 'Saints',     'DEF', 'NO'),
    (6, '10859', NULL,      'parkerwashington',   'Parker',      'Washington', 'WR',  'JAX');

INSERT INTO drafts (id, league_id, draft_id, team_id, player_id, overall_pick, round_num, round_pick, draft_slot, picked_by, keeper_status) VALUES
    (1,  2, 'draft-2024', 5,  1, 1, 1, 1, 1, '1001', FALSE),
    (2,  2, 'draft-2024', 6,  2, 2, 1, 2, 2, '1002', FALSE),
    (3,  2, 'draft-2024', 7,  3, 3, 1, 3, 3, '1003', FALSE),
    (4,  2, 'draft-2024', 8,  4, 4, 1, 4, 4, '1004', FALSE),
    (5,  3, 'draft-2025', 9,  1, 1, 1, 1, 1, '1001', FALSE),
    (6,  3, 'draft-2025', 10, 2, 2, 1, 2, 2, '1002', FALSE),
    (7,  3, 'draft-2025', 11, 3, 3, 1, 3, 3, '1003', FALSE),
    (8,  3, 'draft-2025', 12, 4, 4, 1, 4, 4, '1004', FALSE),
    (9,  3, 'draft-2025', 13, 5, 5, 1, 5, 5, '1005', FALSE),
    (10, 3, 'draft-2025', 14, 6, 6, 1, 6, 6, '1006', FALSE);

INSERT INTO matchups (league_id, week, matchup_id, roster_id, opponent_roster_id, points, is_playoff, matchup_type) VALUES
    -- Side league (league_id=1)
    (1, 1, 1, 1, 2, 110.00, FALSE, 'REGULAR'),
    (1, 1, 1, 2, 1, 100.00, FALSE, 'REGULAR'),
    (1, 1, 2, 3, 4, 95.00,  FALSE, 'REGULAR'),
    (1, 1, 2, 4, 3, 90.00,  FALSE, 'REGULAR'),
    -- Canonical 2024 (league_id=2)
    (2, 1,  1, 1, 2, 128.40, FALSE, 'REGULAR'),
    (2, 1,  1, 2, 1, 115.20, FALSE, 'REGULAR'),
    (2, 1,  2, 3, 4, 104.10, FALSE, 'REGULAR'),
    (2, 1,  2, 4, 3, 96.30,  FALSE, 'REGULAR'),
    (2, 16, 1, 1, 4, 141.00, TRUE,  'WINNERS_BRACKET'),
    (2, 16, 1, 4, 1, 102.00, TRUE,  'WINNERS_BRACKET'),
    (2, 16, 2, 2, 3, 134.50, TRUE,  'WINNERS_BRACKET'),
    (2, 16, 2, 3, 2, 118.25, TRUE,  'WINNERS_BRACKET'),
    (2, 17, 1, 1, 2, 149.80, TRUE,  'WINNERS_BRACKET'),
    (2, 17, 1, 2, 1, 130.60, TRUE,  'WINNERS_BRACKET'),
    (2, 17, 2, 3, 4, 122.40, TRUE,  'WINNERS_BRACKET'),
    (2, 17, 2, 4, 3, 99.10,  TRUE,  'WINNERS_BRACKET'),
    -- Canonical 2025 (league_id=3) regular season
    (3, 1, 1, 1,  2,  140.00, FALSE, 'REGULAR'),
    (3, 1, 1, 2,  1,  132.50, FALSE, 'REGULAR'),
    (3, 1, 2, 3,  4,  118.00, FALSE, 'REGULAR'),
    (3, 1, 2, 4,  3,  112.00, FALSE, 'REGULAR'),
    (3, 1, 3, 5,  6,  125.00, FALSE, 'REGULAR'),
    (3, 1, 3, 6,  5,  119.00, FALSE, 'REGULAR'),
    (3, 1, 4, 7,  8,  88.00,  FALSE, 'REGULAR'),
    (3, 1, 4, 8,  7,  115.00, FALSE, 'REGULAR'),
    (3, 1, 5, 9,  10, 96.00,  FALSE, 'REGULAR'),
    (3, 1, 5, 10, 9,  110.00, FALSE, 'REGULAR'),
    -- Canonical 2025 Week 15 (ALL rows tagged WINNERS_BRACKET just like real sleeper_archive)
    (3, 15, -1, 1,  NULL, 125.40, TRUE, 'WINNERS_BRACKET'),
    (3, 15, -2, 2,  NULL, 120.30, TRUE, 'WINNERS_BRACKET'),
    (3, 15, 1,  3,  6,    162.54, TRUE, 'WINNERS_BRACKET'),
    (3, 15, 1,  6,  3,    87.52,  TRUE, 'WINNERS_BRACKET'),
    (3, 15, 2,  4,  5,    101.50, TRUE, 'WINNERS_BRACKET'),
    (3, 15, 2,  5,  4,    100.56, TRUE, 'WINNERS_BRACKET'),
    (3, 15, 4,  7,  8,    98.30,  TRUE, 'WINNERS_BRACKET'),
    (3, 15, 4,  8,  7,    134.34, TRUE, 'WINNERS_BRACKET'),
    (3, 15, 5,  9,  10,   102.50, TRUE, 'WINNERS_BRACKET'),
    (3, 15, 5,  10, 9,    147.86, TRUE, 'WINNERS_BRACKET'),
    -- Canonical 2025 Week 16 (ALL rows tagged WINNERS_BRACKET)
    (3, 16, 1, 1,  4,  160.24, TRUE, 'WINNERS_BRACKET'),
    (3, 16, 1, 4,  1,  134.20, TRUE, 'WINNERS_BRACKET'),
    (3, 16, 2, 2,  3,  151.70, TRUE, 'WINNERS_BRACKET'),
    (3, 16, 2, 3,  2,  89.98,  TRUE, 'WINNERS_BRACKET'),
    (3, 16, 3, 5,  6,  125.58, TRUE, 'WINNERS_BRACKET'),
    (3, 16, 3, 6,  5,  83.10,  TRUE, 'WINNERS_BRACKET'),
    (3, 16, 4, 7,  9,  57.80,  TRUE, 'WINNERS_BRACKET'),
    (3, 16, 4, 9,  7,  128.06, TRUE, 'WINNERS_BRACKET'),
    (3, 16, 5, 8,  10, 106.90, TRUE, 'WINNERS_BRACKET'),
    (3, 16, 5, 10, 8,  139.36, TRUE, 'WINNERS_BRACKET'),
    -- Canonical 2025 Week 17 (championship, 3rd place, plus 6 idle bye rows)
    (3, 17, 1,  1,  2,    158.14, TRUE, 'WINNERS_BRACKET'),
    (3, 17, 1,  2,  1,    154.62, TRUE, 'WINNERS_BRACKET'),
    (3, 17, 2,  3,  4,    120.00, TRUE, 'WINNERS_BRACKET'),
    (3, 17, 2,  4,  3,    100.00, TRUE, 'WINNERS_BRACKET'),
    (3, 17, -5, 5,  NULL, 95.00,  TRUE, 'WINNERS_BRACKET'),
    (3, 17, -6, 6,  NULL, 90.00,  TRUE, 'WINNERS_BRACKET'),
    (3, 17, -7, 7,  NULL, 70.00,  TRUE, 'WINNERS_BRACKET'),
    (3, 17, -8, 8,  NULL, 88.00,  TRUE, 'WINNERS_BRACKET'),
    (3, 17, -9, 9,  NULL, 85.00,  TRUE, 'WINNERS_BRACKET'),
    (3, 17, -10, 10, NULL, 92.00, TRUE, 'WINNERS_BRACKET'),
    -- Canonical 2025 Week 18 (all-bye inactive week — must be filtered out)
    (3, 18, -1,  1,  NULL, 80.00, TRUE, 'WINNERS_BRACKET'),
    (3, 18, -2,  2,  NULL, 78.00, TRUE, 'WINNERS_BRACKET'),
    (3, 18, -3,  3,  NULL, 75.00, TRUE, 'WINNERS_BRACKET'),
    (3, 18, -4,  4,  NULL, 72.00, TRUE, 'WINNERS_BRACKET'),
    (3, 18, -5,  5,  NULL, 70.00, TRUE, 'WINNERS_BRACKET'),
    (3, 18, -6,  6,  NULL, 68.00, TRUE, 'WINNERS_BRACKET'),
    (3, 18, -7,  7,  NULL, 65.00, TRUE, 'WINNERS_BRACKET'),
    (3, 18, -8,  8,  NULL, 62.00, TRUE, 'WINNERS_BRACKET'),
    (3, 18, -9,  9,  NULL, 60.00, TRUE, 'WINNERS_BRACKET'),
    (3, 18, -10, 10, NULL, 58.00, TRUE, 'WINNERS_BRACKET');

UPDATE matchups
SET starters = '["11564","9224","7564","NO"]'::jsonb,
    players = '["11564","9224","7564","NO","10859"]'::jsonb,
    starters_points = '[42.54,36.40,68.20,11.00]'::jsonb,
    players_points = '{"11564":42.54,"9224":36.40,"7564":68.20,"NO":11.00,"10859":14.80}'::jsonb
WHERE league_id = 3 AND week = 17 AND matchup_id = 1 AND roster_id = 1;

UPDATE matchups
SET starters = '["7002","9224"]'::jsonb,
    players = '["7002","9224"]'::jsonb,
    starters_points = '[54.62,100.00]'::jsonb,
    players_points = '{"7002":54.62,"9224":100.00}'::jsonb
WHERE league_id = 3 AND week = 17 AND matchup_id = 1 AND roster_id = 2;

INSERT INTO playoff_bracket_matchups (
    league_id, bracket_type, round_num, matchup_id, placement,
    slot1_roster_id, slot2_roster_id, winner_roster_id, loser_roster_id
) VALUES
    -- Canonical 2024 (league_id=2): 4 winners bracket matchups
    (2, 'WINNERS_BRACKET', 1, 1, NULL, 1, 4, 1, 4),
    (2, 'WINNERS_BRACKET', 1, 2, NULL, 2, 3, 2, 3),
    (2, 'WINNERS_BRACKET', 2, 3, 1,    1, 2, 1, 2),
    (2, 'WINNERS_BRACKET', 2, 4, 3,    3, 4, 3, 4),
    -- Canonical 2025 (league_id=3): 7 winners bracket matchups (M5 placement=5 inserted before M3/M4 to test ordering)
    (3, 'WINNERS_BRACKET', 1, 1, NULL, 3, 6, 3, 6),
    (3, 'WINNERS_BRACKET', 1, 2, NULL, 4, 5, 4, 5),
    (3, 'WINNERS_BRACKET', 2, 5, 5,    5, 6, 5, 6),
    (3, 'WINNERS_BRACKET', 2, 3, NULL, 1, 4, 1, 4),
    (3, 'WINNERS_BRACKET', 2, 4, NULL, 2, 3, 2, 3),
    (3, 'WINNERS_BRACKET', 3, 6, 1,    1, 2, 1, 2),
    (3, 'WINNERS_BRACKET', 3, 7, 3,    3, 4, 3, 4),
    -- Canonical 2025 (league_id=3): 4 losers bracket matchups (Toilet Bowl: lower scorer advances!)
    (3, 'LOSERS_BRACKET', 1, 1, NULL, 7, 8,  7, 8),
    (3, 'LOSERS_BRACKET', 1, 2, NULL, 9, 10, 9, 10),
    (3, 'LOSERS_BRACKET', 2, 3, 1,    7, 9,  7, 9),
    (3, 'LOSERS_BRACKET', 2, 4, 3,    8, 10, 8, 10);

INSERT INTO rosters (league_id, week, roster_id, player_id, roster_slot, is_starter, points) VALUES
    -- Week 0 season rosters
    (2, 0, 1, 1, 'starter', TRUE,  NULL),
    (2, 0, 1, 2, 'starter', TRUE,  NULL),
    (2, 0, 1, 6, 'bench',   FALSE, NULL),
    (3, 0, 1, 1, 'starter', TRUE,  NULL),
    (3, 0, 1, 2, 'starter', TRUE,  NULL),
    (3, 0, 1, 3, 'starter', TRUE,  NULL),
    (3, 0, 1, 5, 'starter', TRUE,  NULL),
    (3, 0, 1, 6, 'bench',   FALSE, NULL),
    (3, 0, 2, 2, 'starter', TRUE,  NULL),
    -- Week 17 starters and bench for championship matchup (R1 vs R2)
    (3, 17, 1, 1, 'QB',    TRUE,  42.54),
    (3, 17, 1, 2, 'RB',    TRUE,  36.40),
    (3, 17, 1, 3, 'WR',    TRUE,  68.20),
    (3, 17, 1, 5, 'DEF',   TRUE,  11.00),
    (3, 17, 1, 6, 'bench', FALSE, 14.80),
    (3, 17, 2, 4, 'TE',    TRUE,  54.62),
    (3, 17, 2, 2, 'RB',    TRUE,  100.00);

SELECT setval(pg_get_serial_sequence('leagues', 'id'), (SELECT COALESCE(MAX(id), 1) FROM leagues));
SELECT setval(pg_get_serial_sequence('teams', 'id'), (SELECT COALESCE(MAX(id), 1) FROM teams));
SELECT setval(pg_get_serial_sequence('players', 'id'), (SELECT COALESCE(MAX(id), 1) FROM players));
SELECT setval(pg_get_serial_sequence('drafts', 'id'), (SELECT COALESCE(MAX(id), 1) FROM drafts));
SELECT setval(pg_get_serial_sequence('matchups', 'id'), (SELECT COALESCE(MAX(id), 1) FROM matchups));
SELECT setval(pg_get_serial_sequence('playoff_bracket_matchups', 'id'), (SELECT COALESCE(MAX(id), 1) FROM playoff_bracket_matchups));
SELECT setval(pg_get_serial_sequence('rosters', 'id'), (SELECT COALESCE(MAX(id), 1) FROM rosters));
