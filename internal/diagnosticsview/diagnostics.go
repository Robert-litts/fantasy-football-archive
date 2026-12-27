package diagnosticsview

import "github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"

type ESPNOwnerEntry struct {
	RawName        string
	NormalizedName string
	CanonicalName  string
	Seasons        []int32
}

type SleeperOwnerEntry struct {
	OwnerID       string
	DisplayNames  []string
	Usernames     []string
	CanonicalName string
	Seasons       []int32
}

type MergedOwnerEntry struct {
	CanonicalName   string
	ESPNNames       []string
	SleeperOwnerIDs []string
	SleeperDisplays []string
	Seasons         []int32
}

type OwnerIdentityReport struct {
	IdentitiesFile  string
	AliasCount      int
	MergedCount     int
	MergedOwners    []MergedOwnerEntry
	UnmergedESPN    []ESPNOwnerEntry
	UnmergedSleeper []SleeperOwnerEntry
	Warnings        []string
}

type SleeperSyncStatus struct {
	Enabled           bool
	StartupError      string
	Interval          string
	StartSeason       int
	EndSeason         int
	PlayersRefreshTTL string
	HistoryAvailable  bool
	HistoryMessage    string
	RecentRuns        []sleeperdb.SleeperSyncRun
}

type SleeperDiagnosticsPage struct {
	Reports         []sleeperdb.ListLeagueReportsRow
	SyncStatus      SleeperSyncStatus
	OwnerIdentities OwnerIdentityReport
}
