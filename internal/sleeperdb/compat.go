package sleeperdb

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/lib/pq"
)

// CompatQueries wraps sqlc-generated Queries with read-only fallbacks for
// databases where migration 00005_matchup_player_scores.sql has not yet been
// applied. On migrated databases it adds no extra queries.
type CompatQueries struct {
	*Queries
	db DBTX
}

// NewCompat returns a CompatQueries backed by db.
func NewCompat(db DBTX) *CompatQueries {
	return &CompatQueries{
		Queries: New(db),
		db:      db,
	}
}

func isUndefinedColumnError(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "42703"
}

const listLeagueReportsPre00005 = `-- name: ListLeagueReportsPre00005 :many
SELECT
    l.id AS league_id,
    l.sleeper_league_id,
    coalesce(l.canonical_league_id, '')::text AS canonical_league_id,
    l.season,
    l.name,
    l.status,
    l.total_rosters,
    l.league_settings,
    (
        SELECT count(*)
        FROM teams t
        WHERE t.league_id = l.id
    ) AS team_count,
    (
        SELECT count(*)
        FROM drafts d
        WHERE d.league_id = l.id
    ) AS draft_pick_count,
    coalesce((
        SELECT min(m.week)
        FROM matchups m
        WHERE m.league_id = l.id
    ), 0)::integer AS matchup_min_week,
    coalesce((
        SELECT max(m.week)
        FROM matchups m
        WHERE m.league_id = l.id
    ), 0)::integer AS matchup_max_week,
    (
        SELECT count(*)
        FROM matchups m
        WHERE m.league_id = l.id
    ) AS matchup_entry_count,
    (
        SELECT count(*)
        FROM rosters r
        WHERE r.league_id = l.id
          AND r.week = 0
    ) AS current_roster_entry_count,
    (
        SELECT count(*)
        FROM rosters r
        WHERE r.league_id = l.id
          AND r.week > 0
    ) AS weekly_roster_entry_count,
    0::bigint AS weekly_roster_scored_entry_count,
    (
        SELECT count(*)
        FROM playoff_bracket_matchups pbm
        WHERE pbm.league_id = l.id
    ) AS playoff_bracket_matchup_count,
    coalesce((
        SELECT max(pbm.round_num)
        FROM playoff_bracket_matchups pbm
        WHERE pbm.league_id = l.id
          AND lower(pbm.bracket_type) LIKE '%winner%'
    ), 0)::integer AS winners_bracket_rounds,
    coalesce((
        SELECT t.team_name
        FROM teams t
        WHERE lower(trim(l.status)) = 'complete'
          AND t.league_id = l.id
          AND t.final_standing = 1
        ORDER BY t.roster_id ASC
        LIMIT 1
    ), '')::text AS champion_team_name,
    coalesce((
        SELECT t.team_name
        FROM teams t
        WHERE lower(trim(l.status)) = 'complete'
          AND t.league_id = l.id
          AND t.final_standing = 2
        ORDER BY t.roster_id ASC
        LIMIT 1
    ), '')::text AS runner_up_team_name,
    (
        SELECT count(*)
        FROM teams t
        WHERE t.league_id = l.id
          AND t.final_standing = 0
    ) AS missing_final_standing_count,
    (
        SELECT count(*)
        FROM (
            SELECT t.final_standing
            FROM teams t
            WHERE t.league_id = l.id
              AND t.final_standing > 0
            GROUP BY t.final_standing
            HAVING count(*) > 1
        ) duplicate_standings
    ) AS duplicate_final_standing_count
FROM leagues l
ORDER BY l.season ASC, l.name ASC
`

// ListLeagueReports delegates to Queries.ListLeagueReports and falls back to
// a pre-00005 query when rosters.points does not exist yet.
func (q *CompatQueries) ListLeagueReports(ctx context.Context) ([]ListLeagueReportsRow, error) {
	items, err := q.Queries.ListLeagueReports(ctx)
	if !isUndefinedColumnError(err) {
		return items, err
	}

	rows, err := q.db.QueryContext(ctx, listLeagueReportsPre00005)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items = nil
	for rows.Next() {
		var i ListLeagueReportsRow
		if err := rows.Scan(
			&i.LeagueID,
			&i.SleeperLeagueID,
			&i.CanonicalLeagueID,
			&i.Season,
			&i.Name,
			&i.Status,
			&i.TotalRosters,
			&i.LeagueSettings,
			&i.TeamCount,
			&i.DraftPickCount,
			&i.MatchupMinWeek,
			&i.MatchupMaxWeek,
			&i.MatchupEntryCount,
			&i.CurrentRosterEntryCount,
			&i.WeeklyRosterEntryCount,
			&i.WeeklyRosterScoredEntryCount,
			&i.PlayoffBracketMatchupCount,
			&i.WinnersBracketRounds,
			&i.ChampionTeamName,
			&i.RunnerUpTeamName,
			&i.MissingFinalStandingCount,
			&i.DuplicateFinalStandingCount,
		); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

const listMatchupsByLeaguePre00005 = `-- name: ListMatchupsByLeaguePre00005 :many
SELECT id, league_id, week, matchup_id, roster_id, opponent_roster_id, points, custom_points, is_playoff, matchup_type, starters, players FROM matchups
WHERE league_id = $1
ORDER BY week ASC, matchup_id ASC, roster_id ASC
`

// ListMatchupsByLeague delegates to Queries.ListMatchupsByLeague and falls back
// when starters_points / players_points do not exist yet.
func (q *CompatQueries) ListMatchupsByLeague(ctx context.Context, leagueID int64) ([]Matchup, error) {
	items, err := q.Queries.ListMatchupsByLeague(ctx, leagueID)
	if !isUndefinedColumnError(err) {
		return items, err
	}

	rows, err := q.db.QueryContext(ctx, listMatchupsByLeaguePre00005, leagueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items = nil
	for rows.Next() {
		var i Matchup
		if err := rows.Scan(
			&i.ID,
			&i.LeagueID,
			&i.Week,
			&i.MatchupID,
			&i.RosterID,
			&i.OpponentRosterID,
			&i.Points,
			&i.CustomPoints,
			&i.IsPlayoff,
			&i.MatchupType,
			&i.Starters,
			&i.Players,
		); err != nil {
			return nil, err
		}
		i.StartersPoints = json.RawMessage("[]")
		i.PlayersPoints = json.RawMessage("{}")
		items = append(items, i)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

const listRosterEntriesByLeaguePre00005 = `-- name: ListRosterEntriesByLeaguePre00005 :many
SELECT id, league_id, week, roster_id, player_id, roster_slot, is_starter FROM rosters
WHERE league_id = $1
ORDER BY week ASC, roster_id ASC, player_id ASC
`

// ListRosterEntriesByLeague delegates to Queries.ListRosterEntriesByLeague and
// falls back when rosters.points does not exist yet.
func (q *CompatQueries) ListRosterEntriesByLeague(ctx context.Context, leagueID int64) ([]Roster, error) {
	items, err := q.Queries.ListRosterEntriesByLeague(ctx, leagueID)
	if !isUndefinedColumnError(err) {
		return items, err
	}

	rows, err := q.db.QueryContext(ctx, listRosterEntriesByLeaguePre00005, leagueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items = nil
	for rows.Next() {
		var i Roster
		if err := rows.Scan(
			&i.ID,
			&i.LeagueID,
			&i.Week,
			&i.RosterID,
			&i.PlayerID,
			&i.RosterSlot,
			&i.IsStarter,
		); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

const listRosterEntriesByLeagueAndWeekPre00005 = `-- name: ListRosterEntriesByLeagueAndWeekPre00005 :many
SELECT
    r.id, r.league_id, r.week, r.roster_id, r.player_id, r.roster_slot, r.is_starter,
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
ORDER BY r.roster_id ASC, r.is_starter DESC, p.name ASC
`

// ListRosterEntriesByLeagueAndWeek delegates to Queries.ListRosterEntriesByLeagueAndWeek
// and falls back when rosters.points does not exist yet.
func (q *CompatQueries) ListRosterEntriesByLeagueAndWeek(ctx context.Context, arg ListRosterEntriesByLeagueAndWeekParams) ([]ListRosterEntriesByLeagueAndWeekRow, error) {
	items, err := q.Queries.ListRosterEntriesByLeagueAndWeek(ctx, arg)
	if !isUndefinedColumnError(err) {
		return items, err
	}

	rows, err := q.db.QueryContext(ctx, listRosterEntriesByLeagueAndWeekPre00005, arg.LeagueID, arg.Week)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items = nil
	for rows.Next() {
		var i ListRosterEntriesByLeagueAndWeekRow
		if err := rows.Scan(
			&i.ID,
			&i.LeagueID,
			&i.Week,
			&i.RosterID,
			&i.PlayerID,
			&i.RosterSlot,
			&i.IsStarter,
			&i.SleeperID,
			&i.EspnID,
			&i.PlayerName,
			&i.FirstName,
			&i.LastName,
			&i.Position,
		); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

const listRosterEntriesByLeagueWeekAndRosterPre00005 = `-- name: ListRosterEntriesByLeagueWeekAndRosterPre00005 :many
SELECT
    r.id, r.league_id, r.week, r.roster_id, r.player_id, r.roster_slot, r.is_starter,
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
ORDER BY r.is_starter DESC, p.position ASC, p.last_name ASC, p.name ASC
`

// ListRosterEntriesByLeagueWeekAndRoster delegates to
// Queries.ListRosterEntriesByLeagueWeekAndRoster and falls back when
// rosters.points does not exist yet.
func (q *CompatQueries) ListRosterEntriesByLeagueWeekAndRoster(ctx context.Context, arg ListRosterEntriesByLeagueWeekAndRosterParams) ([]ListRosterEntriesByLeagueWeekAndRosterRow, error) {
	items, err := q.Queries.ListRosterEntriesByLeagueWeekAndRoster(ctx, arg)
	if !isUndefinedColumnError(err) {
		return items, err
	}

	rows, err := q.db.QueryContext(ctx, listRosterEntriesByLeagueWeekAndRosterPre00005, arg.LeagueID, arg.Week, arg.RosterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items = nil
	for rows.Next() {
		var i ListRosterEntriesByLeagueWeekAndRosterRow
		if err := rows.Scan(
			&i.ID,
			&i.LeagueID,
			&i.Week,
			&i.RosterID,
			&i.PlayerID,
			&i.RosterSlot,
			&i.IsStarter,
			&i.SleeperID,
			&i.EspnID,
			&i.PlayerName,
			&i.FirstName,
			&i.LastName,
			&i.Position,
			&i.NflTeam,
		); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}
