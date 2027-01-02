package matchupsview

import "github.com/Robert-litts/fantasy-football-archive/internal/archive"

type PageData struct {
	Leagues                 []archive.LeagueSummary
	SelectedLeague          archive.LeagueSummary
	SelectedLeagueKey       string
	ActiveWeek              int32
	ActiveView              string
	ActiveWeekIsUpcoming    bool
	ActiveWeekInProgress    bool
	ActiveWeekInvalid       bool
	ActiveWeekGameCount     int
	ActiveWeekByeCount      int
	ActiveWeekFinishedCount int
	HasWeeks                bool
	HasChampionshipWeek     bool
	BracketGameCount        int
	FallbackWeek            int32
	LiveUpdatedLabel        string
	Weeks                   []WeekTab
	Matchups                []MatchupRow
	Brackets                PlayoffBracketsData
	SleeperAvailable        bool
	SleeperMessage          string
	NoticeMessage           string
	Notices                 []string
	SelectedWeekRows        []MatchupRow
	SelectedWeekLoaded      bool
}

type PlayoffBracketsData struct {
	LeagueKey    string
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
	LeagueKey                string
	MatchupID                int32
	Placement                int32
	PlacementLabel           string
	IsChampionship           bool
	IsTerminal               bool
	IsPlacementSubgroupStart bool
	HomeRosterID             int32
	AwayRosterID             int32
	CanInspectLineups        bool
	NextMatchupNote          string
	Slot1TeamName            string
	Slot1Owner               string
	Slot1Score               string
	Slot1Winner              bool
	Slot1Note                string
	Slot2TeamName            string
	Slot2Owner               string
	Slot2Score               string
	Slot2Winner              bool
	Slot2Note                string
	Week                     int32
}

type WeekTab struct {
	Week           int32
	IsPlayoff      bool
	IsChampionship bool
	IsInProgress   bool
	IsUpcoming     bool
	GameCount      int
	ByeCount       int
	FinishedCount  int
	StartsPlayoffs bool
}

type MatchupRow struct {
	LeagueKey           string
	Week                int32
	HomeTeamName        string
	HomeOwner           string
	HomeScore           string
	HomeRosterID        int32
	HomePresent         bool
	HomeWinner          bool
	HomeToiletAdvance   bool
	AwayTeamName        string
	AwayOwner           string
	AwayScore           string
	AwayRosterID        int32
	AwayPresent         bool
	AwayWinner          bool
	AwayToiletAdvance   bool
	IsPlayoff           bool
	IsChampionship      bool
	IsToiletBowl        bool
	IsSeasonComplete    bool
	IsESPNLosersBracket bool
	Placement           int32
	IsTerminalPlacement bool
	IsInProgress        bool
	MatchupType         string
	TypeLabel           string
	CanInspectLineups   bool
}

type WeekViewData struct {
	LeagueKey         string
	ActiveWeek        int32
	IsUpcoming        bool
	NoWeeks           bool
	ActiveWeekInvalid bool
	HasBracket        bool
	BracketAvailable  bool
	FallbackWeek      int32
	LiveUpdatedLabel  string
	Matchups          []MatchupRow
}

type LineupPlayer struct {
	Name         string
	ESPNID       string
	Position     string
	RosterSlot   string
	IsStarter    bool
	IsEmptySlot  bool
	StarterOrder int
	HasPoints    bool
	Points       string
	PointsVal    float64
}

type TeamLineup struct {
	TeamName             string
	Owner                string
	Score                string
	RosterID             int32
	Present              bool
	Winner               bool
	Starters             []LineupPlayer
	Bench                []LineupPlayer
	HasStarterPoints     bool
	StartersTotal        string
	HasBenchPoints       bool
	BenchTotal           string
	HasScoreAdjustment   bool
	ScoreAdjustmentLabel string
	ScoreAdjustment      string
}

type MatchupLineupsData struct {
	LeagueKey          string
	LeagueName         string
	Season             int32
	Week               int32
	IsChampionship     bool
	IsInProgress       bool
	IsLiveSnapshot     bool
	LiveUpdatedLabel   string
	HasAnyPlayerScores bool
	Home               TeamLineup
	Away               TeamLineup
	Message            string
}
