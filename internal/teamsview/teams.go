package teamsview

import "github.com/Robert-litts/fantasy-football-archive/internal/archive"

type TeamRow struct {
	LeagueKey        string
	TeamID           int64
	CanInspectRoster bool
	OwnerLabel       string
	TeamLabel        string
	Wins             int32
	Losses           int32
	Ties             int32
	Standing         int32
	FinalStanding    int32
	InProgress       bool
	PointsFor        string
	PointsAgainst    string
}

type RosterPlayer struct {
	Name      string
	Position  string
	Slot      string
	NFLTeam   string
	ESPNID    string
	IsStarter bool
	IsIR      bool
}

type TeamRosterData struct {
	LeagueKey  string
	LeagueName string
	Season     int32
	Provider   archive.Provider
	TeamName   string
	OwnerLabel string
	Starters   []RosterPlayer
	Bench      []RosterPlayer
	IR         []RosterPlayer
	Message    string
}

type PageData struct {
	Leagues           []archive.LeagueSummary
	SelectedLeague    archive.LeagueSummary
	SelectedLeagueKey string
	Teams             []TeamRow
	SleeperAvailable  bool
	SleeperMessage    string
}
