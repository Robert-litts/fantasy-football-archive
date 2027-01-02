package sleepersync

import (
	"fmt"

	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
)

func WeekRange(minWeek, maxWeek int32) string {
	if minWeek == 0 || maxWeek == 0 {
		return "none"
	}
	if minWeek == maxWeek {
		return fmt.Sprintf("%d", minWeek)
	}
	return fmt.Sprintf("%d-%d", minWeek, maxWeek)
}

func ReportWarnings(report sleeperdb.ListLeagueReportsRow) []string {
	var warnings []string
	if report.TeamCount != int64(report.TotalRosters) {
		warnings = append(warnings, fmt.Sprintf("team count does not match Sleeper total rosters: %d/%d", report.TeamCount, report.TotalRosters))
	}
	if report.MatchupEntryCount == 0 {
		warnings = append(warnings, "no matchup entries archived")
	}
	if report.DraftPickCount == 0 {
		warnings = append(warnings, "no draft picks archived")
	}
	if report.WeeklyRosterEntryCount == 0 {
		warnings = append(warnings, "no weekly roster entries archived")
	} else if report.WeeklyRosterScoredEntryCount == 0 {
		warnings = append(warnings, "no weekly player scores archived")
	}
	if report.PlayoffBracketMatchupCount == 0 {
		warnings = append(warnings, "no playoff bracket matchups archived")
	}
	if report.ChampionTeamName == "" {
		warnings = append(warnings, "champion is missing")
	}
	if report.RunnerUpTeamName == "" {
		warnings = append(warnings, "runner-up is missing")
	}
	if report.MissingFinalStandingCount > 0 {
		warnings = append(warnings, fmt.Sprintf("%d teams have missing final standings", report.MissingFinalStandingCount))
	}
	if report.DuplicateFinalStandingCount > 0 {
		warnings = append(warnings, fmt.Sprintf("%d duplicated final standing values found", report.DuplicateFinalStandingCount))
	}
	return warnings
}
