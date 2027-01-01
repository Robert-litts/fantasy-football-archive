package matchupsview

import "github.com/Robert-litts/fantasy-football-archive/internal/archive"

type PageData struct {
	Leagues            []archive.LeagueSummary
	SelectedLeague     archive.LeagueSummary
	SelectedLeagueKey  string
	ActiveWeek         int32
	ActiveView         string
	Weeks              []WeekTab
	Matchups           []MatchupRow
	Brackets           PlayoffBracketsData
	SleeperAvailable   bool
	SleeperMessage     string
	SelectedWeekRows   []MatchupRow
	SelectedWeekLoaded bool
}

type PlayoffBracketsData struct {
	Available    bool
	Message      string
	IsToiletBowl bool
	Winners      []BracketRound
	Consolation  []BracketRound
}

type BracketRound struct {
	RoundNum int32
	Label    string
	Matchups []BracketMatchupCard
}

type BracketMatchupCard struct {
	MatchupID      int32
	Placement      int32
	PlacementLabel string
	IsChampionship bool
	Slot1TeamName  string
	Slot1Owner     string
	Slot1Score     string
	Slot1Winner    bool
	Slot2TeamName  string
	Slot2Owner     string
	Slot2Score     string
	Slot2Winner    bool
	Week           int32
}

type WeekTab struct {
	Week           int32
	IsPlayoff      bool
	IsChampionship bool
	IsInProgress   bool
	IsUpcoming     bool
}

type MatchupRow struct {
	LeagueKey         string
	Week              int32
	HomeTeamName      string
	HomeOwner         string
	HomeScore         string
	HomeRosterID      int32
	HomePresent       bool
	HomeWinner        bool
	AwayTeamName      string
	AwayOwner         string
	AwayScore         string
	AwayRosterID      int32
	AwayPresent       bool
	AwayWinner        bool
	IsPlayoff         bool
	IsChampionship    bool
	IsInProgress      bool
	MatchupType       string
	TypeLabel         string
	CanInspectLineups bool
}

type LineupPlayer struct {
	Name       string
	Position   string
	RosterSlot string
	IsStarter  bool
}

type TeamLineup struct {
	TeamName string
	Owner    string
	Score    string
	RosterID int32
	Present  bool
	Winner   bool
	Starters []LineupPlayer
	Bench    []LineupPlayer
}

type MatchupLineupsData struct {
	LeagueKey  string
	LeagueName string
	Season     int32
	Week       int32
	Home       TeamLineup
	Away       TeamLineup
	Message    string
}
