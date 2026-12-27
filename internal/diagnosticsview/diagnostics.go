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

type SleeperDiagnosticsPage struct {
	Reports         []sleeperdb.ListLeagueReportsRow
	OwnerIdentities OwnerIdentityReport
}
