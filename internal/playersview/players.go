package playersview

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
)

const DefaultSearchLimit = 60

type DraftEntry struct {
	Provider     archive.Provider
	LeagueID     int64
	Season       int32
	TeamID       int64
	TeamName     string
	Owner        string
	ESPNID       string
	PlayerName   string
	Position     string
	NFLTeam      string
	OverallPick  int32
	RoundNum     int32
	RoundPick    int32
	KeeperStatus bool
}

type RosterEntry struct {
	Provider   archive.Provider
	LeagueID   int64
	Season     int32
	TeamID     int64
	TeamName   string
	Owner      string
	ESPNID     string
	PlayerName string
	Position   string
	NFLTeam    string
	RosterSlot string
}

type BuildInput struct {
	Drafts          []DraftEntry
	Rosters         []RosterEntry
	CanonicalLeague map[string]bool
	SeasonsCovered  []int32
	SleeperAvail    bool
	SleeperMessage  string
}

type DraftAppearance struct {
	Provider     archive.Provider
	LeagueID     int64
	Season       int32
	TeamName     string
	Owner        string
	OverallPick  int32
	RoundNum     int32
	RoundPick    int32
	KeeperStatus bool
}

type RosterAppearance struct {
	Provider   archive.Provider
	LeagueID   int64
	Season     int32
	TeamName   string
	Owner      string
	RosterSlot string
}

type PlayerCareer struct {
	Key                    string
	Name                   string
	ESPNID                 string
	Position               string
	NFLTeam                string
	Providers              []archive.Provider
	Drafts                 []DraftAppearance
	Rosters                []RosterAppearance
	TimesDrafted           int
	SeasonsActive          int
	FirstSeason            int32
	LastSeason             int32
	HighestPick            int32
	AveragePick            float64
	MostFrequentOwner      string
	MostFrequentOwnerCount int
	searchText             string
}

type Index struct {
	Players          []PlayerCareer
	byKey            map[string]*PlayerCareer
	TotalDraftPicks  int
	SeasonsCount     int
	FirstSeason      int32
	LastSeason       int32
	SleeperAvailable bool
	SleeperMessage   string
	Warnings         []string
}

type FilterOptions struct {
	Query       string
	Position    string
	SelectedKey string
	Limit       int
}

type PageData struct {
	Query            string
	Position         string
	SelectedKey      string
	SelectedPlayer   *PlayerCareer
	Results          []PlayerCareer
	TotalMatches     int
	TotalPlayers     int
	TotalDraftPicks  int
	SeasonsCount     int
	FirstSeason      int32
	LastSeason       int32
	SleeperAvailable bool
	SleeperMessage   string
}

func NormalizePosition(position string) string {
	normalized := strings.ToUpper(strings.TrimSpace(position))
	normalized = strings.ReplaceAll(normalized, "_", " ")
	normalized = strings.ReplaceAll(normalized, "-", " ")
	normalized = strings.Join(strings.Fields(normalized), " ")

	switch normalized {
	case "QB", "0", "1", "QUARTERBACK":
		return "QB"
	case "RB", "2", "RUNNING BACK":
		return "RB"
	case "WR", "3", "4", "WIDE RECEIVER":
		return "WR"
	case "TE", "5", "6", "TIGHT END":
		return "TE"
	case "K", "17", "KICKER":
		return "K"
	case "DEF", "DST", "D/ST", "16", "D ST", "DEFENSE", "DEFENSE SPECIAL TEAMS":
		return "D/ST"
	default:
		return normalized
	}
}

func PositiveESPNID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	id, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || id <= 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

func NormalizeNameKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func leagueKey(provider archive.Provider, leagueID int64) string {
	return fmt.Sprintf("%s:%d", provider, leagueID)
}

func BuildIndex(input BuildInput) Index {
	idx := Index{
		byKey:            make(map[string]*PlayerCareer),
		SleeperAvailable: input.SleeperAvail,
		SleeperMessage:   input.SleeperMessage,
	}

	seasonSet := make(map[int32]bool, len(input.SeasonsCovered))
	for _, season := range input.SeasonsCovered {
		if season > 0 {
			seasonSet[season] = true
		}
	}

	byName := make(map[string][]*PlayerCareer)
	draftSeen := make(map[string]bool)
	rosterSeen := make(map[string]bool)
	recordKeys := func(p *PlayerCareer) {
		idx.byKey[p.Key] = p
		nk := NormalizeNameKey(p.Name)
		if nk != "" {
			for _, existing := range byName[nk] {
				if existing == p {
					return
				}
			}
			byName[nk] = append(byName[nk], p)
		}
	}

	positionsCompatible := func(a, b string) bool {
		return a == "" || b == "" || a == b
	}

	mergeMetadata := func(p *PlayerCareer, name, espnID, pos, nflTeam string, provider archive.Provider) {
		if p.Name == "" || (provider == archive.ProviderSleeper && name != "") {
			if name != "" {
				p.Name = name
			}
		}
		if p.ESPNID == "" && espnID != "" {
			p.ESPNID = espnID
		}
		if p.Position == "" && pos != "" {
			p.Position = pos
		}
		if nflTeam != "" {
			p.NFLTeam = nflTeam
		}
	}

	resolvePlayer := func(name, rawESPNID, rawPos, rawNFLTeam string, provider archive.Provider) *PlayerCareer {
		name = strings.TrimSpace(name)
		espnID := PositiveESPNID(rawESPNID)
		pos := NormalizePosition(rawPos)
		nflTeam := strings.ToUpper(strings.TrimSpace(rawNFLTeam))
		nk := NormalizeNameKey(name)

		if espnID != "" {
			key := "espn:" + espnID
			if p, ok := idx.byKey[key]; ok {
				mergeMetadata(p, name, espnID, pos, nflTeam, provider)
				recordKeys(p)
				return p
			}
			// Check if an existing name-only player matches safely.
			if nk != "" {
				for _, cand := range byName[nk] {
					if cand.ESPNID == "" && positionsCompatible(cand.Position, pos) {
						oldKey := cand.Key
						cand.Key = key
						cand.ESPNID = espnID
						delete(idx.byKey, oldKey)
						mergeMetadata(cand, name, espnID, pos, nflTeam, provider)
						recordKeys(cand)
						return cand
					}
				}
			}
			p := &PlayerCareer{
				Key:      key,
				Name:     name,
				ESPNID:   espnID,
				Position: pos,
				NFLTeam:  nflTeam,
			}
			recordKeys(p)
			return p
		}

		// Secondary bridge: name + compatible position (only when one side lacks positive ESPN ID).
		if nk != "" {
			for _, cand := range byName[nk] {
				if positionsCompatible(cand.Position, pos) {
					mergeMetadata(cand, name, "", pos, nflTeam, provider)
					recordKeys(cand)
					return cand
				}
			}
		}

		key := "name:" + nk
		if pos != "" {
			key = "name:" + nk + ":" + strings.ToLower(strings.ReplaceAll(pos, "/", ""))
		}
		if nk == "" {
			key = "unknown:" + strconv.Itoa(len(idx.byKey)+1)
		}
		if p, ok := idx.byKey[key]; ok {
			mergeMetadata(p, name, "", pos, nflTeam, provider)
			recordKeys(p)
			return p
		}
		p := &PlayerCareer{
			Key:      key,
			Name:     name,
			Position: pos,
			NFLTeam:  nflTeam,
		}
		recordKeys(p)
		return p
	}

	isCanonical := func(provider archive.Provider, leagueID int64) bool {
		if len(input.CanonicalLeague) == 0 {
			return true
		}
		return input.CanonicalLeague[leagueKey(provider, leagueID)]
	}

	// Process Sleeper drafts first or sort chronologically so ESPN+Sleeper bridge cleanly.
	for _, entry := range input.Drafts {
		if !isCanonical(entry.Provider, entry.LeagueID) {
			continue
		}
		dedupKey := fmt.Sprintf("%s:%d:%d", entry.Provider, entry.LeagueID, entry.OverallPick)
		if entry.OverallPick > 0 && draftSeen[dedupKey] {
			continue
		}
		draftSeen[dedupKey] = true

		player := resolvePlayer(entry.PlayerName, entry.ESPNID, entry.Position, entry.NFLTeam, entry.Provider)
		player.Drafts = append(player.Drafts, DraftAppearance{
			Provider:     entry.Provider,
			LeagueID:     entry.LeagueID,
			Season:       entry.Season,
			TeamName:     strings.TrimSpace(entry.TeamName),
			Owner:        strings.TrimSpace(entry.Owner),
			OverallPick:  entry.OverallPick,
			RoundNum:     entry.RoundNum,
			RoundPick:    entry.RoundPick,
			KeeperStatus: entry.KeeperStatus,
		})
		idx.TotalDraftPicks++
		if entry.Season > 0 {
			seasonSet[entry.Season] = true
		}
	}

	for _, entry := range input.Rosters {
		if !isCanonical(entry.Provider, entry.LeagueID) {
			continue
		}
		player := resolvePlayer(entry.PlayerName, entry.ESPNID, entry.Position, entry.NFLTeam, entry.Provider)
		dedupKey := fmt.Sprintf("%s:%d:%d:%s", entry.Provider, entry.LeagueID, entry.TeamID, player.Key)
		if rosterSeen[dedupKey] {
			continue
		}
		rosterSeen[dedupKey] = true

		player.Rosters = append(player.Rosters, RosterAppearance{
			Provider:   entry.Provider,
			LeagueID:   entry.LeagueID,
			Season:     entry.Season,
			TeamName:   strings.TrimSpace(entry.TeamName),
			Owner:      strings.TrimSpace(entry.Owner),
			RosterSlot: strings.ToUpper(strings.TrimSpace(entry.RosterSlot)),
		})
		if entry.Season > 0 {
			seasonSet[entry.Season] = true
		}
	}

	// Deduplicate players slice & finalize aggregates.
	seenPtr := make(map[*PlayerCareer]bool, len(idx.byKey))
	players := make([]PlayerCareer, 0, len(idx.byKey))
	for _, ptr := range idx.byKey {
		if seenPtr[ptr] {
			continue
		}
		seenPtr[ptr] = true
		finalizePlayer(ptr)
		players = append(players, *ptr)
	}

	sort.SliceStable(players, func(i, j int) bool {
		if players[i].TimesDrafted != players[j].TimesDrafted {
			return players[i].TimesDrafted > players[j].TimesDrafted
		}
		if players[i].SeasonsActive != players[j].SeasonsActive {
			return players[i].SeasonsActive > players[j].SeasonsActive
		}
		hi, hj := players[i].HighestPick, players[j].HighestPick
		if (hi > 0) != (hj > 0) {
			return hi > 0
		}
		if hi != hj {
			return hi < hj
		}
		return strings.ToLower(players[i].Name) < strings.ToLower(players[j].Name)
	})

	idx.Players = players
	// Rebind byKey pointers to the sorted slice elements so Search returns stable pointers.
	idx.byKey = make(map[string]*PlayerCareer, len(idx.Players))
	for i := range idx.Players {
		idx.byKey[idx.Players[i].Key] = &idx.Players[i]
	}

	idx.SeasonsCount = len(seasonSet)
	for season := range seasonSet {
		if idx.FirstSeason == 0 || season < idx.FirstSeason {
			idx.FirstSeason = season
		}
		if season > idx.LastSeason {
			idx.LastSeason = season
		}
	}

	return idx
}

func finalizePlayer(p *PlayerCareer) {
	sort.SliceStable(p.Drafts, func(i, j int) bool {
		if p.Drafts[i].Season != p.Drafts[j].Season {
			return p.Drafts[i].Season > p.Drafts[j].Season
		}
		if p.Drafts[i].OverallPick != p.Drafts[j].OverallPick {
			return p.Drafts[i].OverallPick < p.Drafts[j].OverallPick
		}
		return string(p.Drafts[i].Provider) < string(p.Drafts[j].Provider)
	})
	sort.SliceStable(p.Rosters, func(i, j int) bool {
		if p.Rosters[i].Season != p.Rosters[j].Season {
			return p.Rosters[i].Season > p.Rosters[j].Season
		}
		return p.Rosters[i].TeamName < p.Rosters[j].TeamName
	})

	providers := make(map[archive.Provider]bool)
	seasons := make(map[int32]bool)
	ownerCounts := make(map[string]int)
	var searchParts []string
	searchParts = append(searchParts, p.Name, p.NFLTeam, p.Position)

	totalPickSum := 0
	countedPicks := 0
	for _, d := range p.Drafts {
		providers[d.Provider] = true
		if d.Season > 0 {
			seasons[d.Season] = true
		}
		if d.OverallPick > 0 {
			if p.HighestPick == 0 || d.OverallPick < p.HighestPick {
				p.HighestPick = d.OverallPick
			}
			totalPickSum += int(d.OverallPick)
			countedPicks++
		}
		if d.Owner != "" {
			seen := make(map[string]bool)
			for _, part := range strings.Split(d.Owner, ",") {
				owner := strings.Join(strings.Fields(strings.TrimSpace(part)), " ")
				if owner == "" {
					continue
				}
				key := strings.ToLower(owner)
				if seen[key] {
					continue
				}
				seen[key] = true
				ownerCounts[owner]++
				searchParts = append(searchParts, owner)
			}
		}
		if d.TeamName != "" {
			searchParts = append(searchParts, d.TeamName)
		}
	}
	for _, r := range p.Rosters {
		providers[r.Provider] = true
		if r.Season > 0 {
			seasons[r.Season] = true
		}
		if r.Owner != "" {
			for _, part := range strings.Split(r.Owner, ",") {
				if owner := strings.Join(strings.Fields(strings.TrimSpace(part)), " "); owner != "" {
					searchParts = append(searchParts, owner)
				}
			}
		}
		if r.TeamName != "" {
			searchParts = append(searchParts, r.TeamName)
		}
	}

	p.TimesDrafted = len(p.Drafts)
	p.SeasonsActive = len(seasons)
	if countedPicks > 0 {
		p.AveragePick = float64(totalPickSum) / float64(countedPicks)
	}
	for season := range seasons {
		if p.FirstSeason == 0 || season < p.FirstSeason {
			p.FirstSeason = season
		}
		if season > p.LastSeason {
			p.LastSeason = season
		}
	}
	for _, prov := range []archive.Provider{archive.ProviderESPN, archive.ProviderSleeper} {
		if providers[prov] {
			p.Providers = append(p.Providers, prov)
		}
	}
	for owner, count := range ownerCounts {
		if count > p.MostFrequentOwnerCount || (count == p.MostFrequentOwnerCount && owner < p.MostFrequentOwner) {
			p.MostFrequentOwner = owner
			p.MostFrequentOwnerCount = count
		}
	}
	p.searchText = strings.ToLower(strings.Join(searchParts, " "))
}

func (idx Index) Search(opts FilterOptions) PageData {
	query := strings.TrimSpace(opts.Query)
	pos := NormalizePosition(opts.Position)
	if pos == "ALL" {
		pos = ""
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = DefaultSearchLimit
	}
	selectedKey := strings.TrimSpace(opts.SelectedKey)
	tokens := strings.Fields(strings.ToLower(query))

	page := PageData{
		Query:            query,
		Position:         pos,
		SelectedKey:      selectedKey,
		TotalPlayers:     len(idx.Players),
		TotalDraftPicks:  idx.TotalDraftPicks,
		SeasonsCount:     idx.SeasonsCount,
		FirstSeason:      idx.FirstSeason,
		LastSeason:       idx.LastSeason,
		SleeperAvailable: idx.SleeperAvailable,
		SleeperMessage:   idx.SleeperMessage,
	}

	if selectedKey != "" {
		if found, ok := idx.byKey[selectedKey]; ok {
			copyVal := *found
			page.SelectedPlayer = &copyVal
		}
	}

	results := make([]PlayerCareer, 0, min(limit, len(idx.Players)))
	for _, p := range idx.Players {
		if pos != "" && NormalizePosition(p.Position) != pos {
			continue
		}
		if len(tokens) > 0 {
			matched := true
			for _, tok := range tokens {
				if !strings.Contains(p.searchText, tok) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}
		page.TotalMatches++
		if len(results) < limit {
			results = append(results, p)
		}
	}
	page.Results = results
	return page
}
