package stats

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/Robert-litts/fantasy-football-archive/internal/db"
)

type PageData struct {
	SeasonCount                int
	OwnerCount                 int
	MatchupCount               int
	HasCoOwnedSeasons          bool
	SleeperAvailable           bool
	SleeperMessage             string
	Warnings                   []error
	HighlightCards             []HighlightCard
	OwnerTotals                []OwnerTotal
	RegularSeasonOwnerTotals   []OwnerTotal
	BestRegularSeasons         []SeasonRecord
	PlayoffHighlightCards      []HighlightCard
	PlayoffOwnerTotals         []PlayoffOwnerTotal
	ChampionshipHighlightCards []HighlightCard
	Champions                  []ChampionRecord
	HeadToHeadOwners           []string
	HeadToHeadRows             []HeadToHeadRow
	HeadToHeadGames            []HeadToHeadGame
	RivalryHighlights          []RivalryHighlight
	LuckAndStreaks             []OwnerLuckAndStreaks
	LuckHighlightCards         []HighlightCard
	PlayoffLore                PlayoffLore
	OwnerProfiles              map[string]OwnerProfile
	OwnerLookup                map[string]string
	SeasonLeagueKeys           map[int]string
	ActiveTab                  string
	InvalidTab                 string
}

type TrophyCaseRow struct {
	Owner       string
	Titles      int
	RunnerUps   int
	ThirdPlaces int
	LastPlaces  int
	Total       int
}

type DefendingChampionResult struct {
	Owner         string
	TitleYear     int
	DefenseYear   int
	DefenseFinish int
	TeamCount     int
	MadePlayoffs  bool
	Repeated      bool
}

type PlayoffLore struct {
	TopSeedSeasons  int
	TopSeedTitles   int
	TopSeedWinRate  float64
	Cards           []HighlightCard
	TrophyCase      []TrophyCaseRow
	DefendingChamps []DefendingChampionResult
}

type StreakSpan struct {
	Length    int
	YearStart int
	WeekStart int
	YearEnd   int
	WeekEnd   int
}

type OwnerLuckAndStreaks struct {
	Rank              int
	Owner             string
	Games             int
	ActualWins        int
	ActualLosses      int
	ActualTies        int
	ActualWinPct      float64
	AllPlayWins       int
	AllPlayLosses     int
	AllPlayTies       int
	AllPlayWinPct     float64
	ExpectedWins      float64
	LuckWins          float64
	AvgWeeklyScore    float64
	ScoreStdDev       float64
	LongestWinStreak  StreakSpan
	LongestLossStreak StreakSpan
	CurrentStreakType string
	CurrentStreakLen  int
}

type HeadToHeadCell struct {
	Opponent      string
	Wins          int
	Losses        int
	Ties          int
	PlayoffWins   int
	PlayoffLosses int
	PointsFor     Points
	PointsAgainst Points
	WinPct        float64
	Games         int
	IsSelf        bool
}

type HeadToHeadRow struct {
	Owner string
	Cells []HeadToHeadCell
}

type RivalryHighlight struct {
	Label   string
	OwnerA  string
	OwnerB  string
	Summary string
	Detail  string
}

type HeadToHeadGame struct {
	Year           int
	Week           int
	IsPlayoff      bool
	IsChampionship bool
	MatchupType    string
	OwnerA         string
	OwnerB         string
	TeamA          string
	TeamB          string
	ScoreA         Points
	ScoreB         Points
	Margin         Points
	Winner         string
}

type RivalryComparison struct {
	OwnerA        string
	OwnerB        string
	Games         int
	WinsA         int
	WinsB         int
	Ties          int
	PlayoffWinsA  int
	PlayoffWinsB  int
	ChampWinsA    int
	ChampWinsB    int
	PointsForA    Points
	PointsForB    Points
	AvgScoreA     float64
	AvgScoreB     float64
	BiggestWinA   *HeadToHeadGame
	BiggestWinB   *HeadToHeadGame
	ClosestGame   *HeadToHeadGame
	CurrentStreak string
	Meetings      []HeadToHeadGame // chronological ASC
	ProfileA      OwnerProfile
	ProfileB      OwnerProfile
}

func (p PageData) BuildRivalryComparison(rawA, rawB string) (RivalryComparison, bool) {
	profA, okA := p.FindOwnerProfile(rawA)
	profB, okB := p.FindOwnerProfile(rawB)
	if !okA || !okB || profA.Owner == profB.Owner {
		return RivalryComparison{}, false
	}

	comp := RivalryComparison{
		OwnerA:   profA.Owner,
		OwnerB:   profB.Owner,
		ProfileA: profA,
		ProfileB: profB,
	}

	meetings := make([]HeadToHeadGame, 0)
	for _, g := range p.HeadToHeadGames {
		var m HeadToHeadGame
		switch {
		case g.OwnerA == profA.Owner && g.OwnerB == profB.Owner:
			m = g
		case g.OwnerA == profB.Owner && g.OwnerB == profA.Owner:
			m = HeadToHeadGame{
				Year:           g.Year,
				Week:           g.Week,
				IsPlayoff:      g.IsPlayoff,
				IsChampionship: g.IsChampionship,
				MatchupType:    g.MatchupType,
				OwnerA:         profA.Owner,
				OwnerB:      profB.Owner,
				TeamA:       g.TeamB,
				TeamB:       g.TeamA,
				ScoreA:      g.ScoreB,
				ScoreB:      g.ScoreA,
				Margin:      g.ScoreB - g.ScoreA,
				Winner:      g.Winner,
			}
		default:
			continue
		}
		meetings = append(meetings, m)
	}

	sort.SliceStable(meetings, func(i, j int) bool {
		if meetings[i].Year != meetings[j].Year {
			return meetings[i].Year < meetings[j].Year
		}
		return meetings[i].Week < meetings[j].Week
	})

	var (
		sumA, sumB  float64
		streakOwner string
		streakLen   int
	)
	for i := range meetings {
		m := &meetings[i]
		comp.Games++
		comp.PointsForA += m.ScoreA
		comp.PointsForB += m.ScoreB
		sumA += m.ScoreA.Float64()
		sumB += m.ScoreB.Float64()

		switch m.Winner {
		case profA.Owner:
			comp.WinsA++
			if m.IsPlayoff {
				comp.PlayoffWinsA++
			}
			if m.IsChampionship {
				comp.ChampWinsA++
			}
			if comp.BiggestWinA == nil || m.Margin > comp.BiggestWinA.Margin {
				c := *m
				comp.BiggestWinA = &c
			}
			if streakOwner == profA.Owner {
				streakLen++
			} else {
				streakOwner = profA.Owner
				streakLen = 1
			}
		case profB.Owner:
			comp.WinsB++
			if m.IsPlayoff {
				comp.PlayoffWinsB++
			}
			if m.IsChampionship {
				comp.ChampWinsB++
			}
			if comp.BiggestWinB == nil || (-m.Margin) > (-comp.BiggestWinB.Margin) {
				c := *m
				comp.BiggestWinB = &c
			}
			if streakOwner == profB.Owner {
				streakLen++
			} else {
				streakOwner = profB.Owner
				streakLen = 1
			}
		default:
			comp.Ties++
			streakOwner = ""
			streakLen = 0
		}

		if m.Winner != "" {
			absMargin := m.Margin
			if absMargin < 0 {
				absMargin = -absMargin
			}
			bestAbs := Points(0)
			if comp.ClosestGame != nil {
				bestAbs = comp.ClosestGame.Margin
				if bestAbs < 0 {
					bestAbs = -bestAbs
				}
			}
			if comp.ClosestGame == nil || absMargin < bestAbs {
				c := *m
				comp.ClosestGame = &c
			}
		}
	}

	if comp.Games > 0 {
		comp.AvgScoreA = sumA / float64(comp.Games)
		comp.AvgScoreB = sumB / float64(comp.Games)
	}
	if streakOwner != "" && streakLen > 0 {
		comp.CurrentStreak = fmt.Sprintf("%s W%d", streakOwner, streakLen)
	} else if comp.Games > 0 {
		comp.CurrentStreak = "Even"
	}
	comp.Meetings = meetings
	return comp, true
}

type OwnerProfile struct {
	Owner            string
	Summary          OwnerTotal
	Playoffs         PlayoffOwnerTotal
	HasPlayoffs      bool
	Seasons          []SeasonRecord
	Champions        []ChampionRecord
	HeadToHead       []HeadToHeadCell
	BestWeek         *HighlightCard
	WorstWeek        *HighlightCard
	BiggestWin       *HighlightCard
	ClosestWin       *HighlightCard
	Nemesis          *HeadToHeadCell
	FavoriteOpponent *HeadToHeadCell
	LuckAndStreaks   *OwnerLuckAndStreaks
}

func (p PageData) FindOwnerProfile(name string) (OwnerProfile, bool) {
	query := normalizeWhitespace(name)
	if query == "" || len(p.OwnerProfiles) == 0 {
		return OwnerProfile{}, false
	}
	if profile, ok := p.OwnerProfiles[query]; ok {
		return profile, true
	}
	for owner, profile := range p.OwnerProfiles {
		if strings.EqualFold(normalizeWhitespace(owner), query) {
			return profile, true
		}
	}
	if len(p.OwnerLookup) > 0 {
		if canonical, ok := p.OwnerLookup[strings.ToLower(query)]; ok {
			if profile, ok := p.OwnerProfiles[canonical]; ok {
				return profile, true
			}
		}
	}
	return OwnerProfile{}, false
}

type HighlightCard struct {
	Label        string
	Value        float64
	ValueDisplay string
	ValueText    string
	Owner        string
	TeamName     string
	Opponent     string
	Year         int
	Week         int
	Detail       string
}

type OwnerTotal struct {
	Rank               int
	Owner              string
	Seasons            int
	Wins               int
	Losses             int
	Ties               int
	Titles             int
	PlayoffAppearances int
	PointsFor          Points
	PointsAgainst      Points
	AveragePointsFor   float64
	WinPct             float64
}

type PlayoffOwnerTotal struct {
	Rank              int
	Owner             string
	Appearances       int
	FinalsAppearances int
	Wins              int
	Losses            int
	Titles            int
	TitleConversion   float64
	WinPct            float64
}

type SeasonRecord struct {
	Rank          int
	Owner         string
	CoOwners      []string
	Year          int
	Wins          int
	Losses        int
	Ties          int
	FinalStanding int
	InProgress    bool
	PointsFor     Points
	PointsAgainst Points
	WinPct        float64
}

type ChampionRecord struct {
	Year         int
	Owner        string
	TeamName     string
	Opponent     string
	WinningScore Points
	LosingScore  Points
}

// Points stores a fantasy score in hundredths of a point.
type Points int64

func ParsePoints(value string) (Points, error) {
	if value == "" {
		return 0, fmt.Errorf("points cannot be blank")
	}

	negative := false
	digits := value
	if digits[0] == '+' || digits[0] == '-' {
		negative = digits[0] == '-'
		digits = digits[1:]
		if digits == "" {
			return 0, fmt.Errorf("invalid points %q", value)
		}
	}

	whole, fraction, hasDecimal := strings.Cut(digits, ".")
	if whole == "" || (hasDecimal && (len(fraction) == 0 || len(fraction) > 2)) || strings.Contains(fraction, ".") {
		return 0, fmt.Errorf("invalid points %q", value)
	}
	for _, digit := range whole + fraction {
		if digit < '0' || digit > '9' {
			return 0, fmt.Errorf("invalid points %q", value)
		}
	}

	if !hasDecimal {
		fraction = "00"
	} else if len(fraction) == 1 {
		fraction += "0"
	}
	magnitude, err := strconv.ParseUint(whole+fraction, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("points %q overflow: %w", value, err)
	}

	if negative {
		const minMagnitude = uint64(^uint64(0)>>1) + 1
		if magnitude > minMagnitude {
			return 0, fmt.Errorf("points %q overflow", value)
		}
		if magnitude == minMagnitude {
			return Points(-1 << 63), nil
		}
		return -Points(magnitude), nil
	}
	if magnitude > uint64(^uint64(0)>>1) {
		return 0, fmt.Errorf("points %q overflow", value)
	}
	return Points(magnitude), nil
}

func PointsFromFloat64(value float64) (Points, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("invalid points value %v", value)
	}
	return ParsePoints(strconv.FormatFloat(value, 'f', -1, 64))
}

func PointsFromWhole(value int64) Points {
	const maxWhole = int64(^uint64(0)>>1) / 100
	const minWhole = (-1 << 63) / 100
	if value > maxWhole || value < minWhole {
		panic("whole points overflow")
	}
	return Points(value * 100)
}

func (points Points) Float64() float64 {
	return float64(points) / 100
}

func (points Points) String() string {
	raw := int64(points)
	negative := raw < 0
	magnitude := uint64(raw)
	if negative {
		magnitude = uint64(-(raw + 1)) + 1
	}

	value := strconv.FormatUint(magnitude/100, 10)
	fraction := magnitude % 100
	if fraction != 0 {
		value += "."
		if fraction < 10 {
			value += "0"
		}
		value += strconv.FormatUint(fraction, 10)
		value = strings.TrimSuffix(value, "0")
	}
	if negative && magnitude != 0 {
		return "-" + value
	}
	return value
}

type MatchupWinner uint8

const (
	MatchupWinnerUnknown MatchupWinner = iota
	MatchupWinnerHome
	MatchupWinnerAway
)

type SeasonInput struct {
	Year       int
	InProgress bool
	Teams      []TeamInput
	Matchups   []MatchupInput
}

type TeamInput struct {
	Owner          string
	Owners         []string
	FallbackOwner  string
	AlternateNames []string
	Wins           int
	Losses         int
	Ties           int
	FinalStanding  int
	PointsFor      Points
	PointsAgainst  Points
}

type MatchupInput struct {
	Week               int
	HomePresent        bool
	AwayPresent        bool
	HomeOwner          string
	HomeOwners         []string
	HomeFallbackOwner  string
	HomeTeamName       string
	HomeScore          Points
	AwayOwner          string
	AwayOwners         []string
	AwayFallbackOwner  string
	AwayTeamName       string
	AwayScore          Points
	IsPlayoff          bool
	IsChampionship     bool
	ChampionshipWinner MatchupWinner
	MatchupType        string
	Incomplete         bool
}

type singleGameRecord struct {
	Score    Points
	Margin   Points
	Owner    string
	TeamName string
	Opponent string
	Year     int
	Week     int
	Detail   string
}

type recordBook struct {
	highestScore   *singleGameRecord
	lowestScore    *singleGameRecord
	biggestBlowout *singleGameRecord
	closestWin     *singleGameRecord
}

func BuildPageData(leagues []db.GetAllLeaguesRow, teamsByLeague map[int32][]db.GetTeamsByLeagueYearRow, matchupsByLeague map[int32][]db.GetMatchupsByLeagueIdRow, ownerAliases map[string]string) (PageData, error) {
	seasons := make([]SeasonInput, 0, len(leagues))
	for _, league := range leagues {
		season := SeasonInput{
			Year:     int(league.Year),
			Teams:    make([]TeamInput, 0, len(teamsByLeague[league.ID])),
			Matchups: make([]MatchupInput, 0, len(matchupsByLeague[league.ID])),
		}
		for _, team := range teamsByLeague[league.ID] {
			season.Teams = append(season.Teams, TeamInput{
				Owner:         team.Owners,
				Wins:          int(team.Wins),
				Losses:        int(team.Losses),
				Ties:          int(team.Ties),
				FinalStanding: int(team.FinalStanding),
				PointsFor:     PointsFromWhole(int64(team.PointsFor)),
				PointsAgainst: PointsFromWhole(int64(team.PointsAgainst)),
			})
		}
		for _, matchup := range matchupsByLeague[league.ID] {
			homeScore, err := PointsFromFloat64(matchup.HomeScore)
			if err != nil {
				return PageData{}, fmt.Errorf("league %d week %d home score: %w", league.ID, matchup.Week, err)
			}
			awayScore, err := PointsFromFloat64(matchup.AwayScore)
			if err != nil {
				return PageData{}, fmt.Errorf("league %d week %d away score: %w", league.ID, matchup.Week, err)
			}
			season.Matchups = append(season.Matchups, MatchupInput{
				Week:         int(matchup.Week),
				HomePresent:  matchup.HomeTeamID.Valid,
				AwayPresent:  matchup.AwayTeamID.Valid,
				HomeOwner:    matchup.HomeTeamOwners,
				HomeTeamName: matchup.HomeTeamName,
				HomeScore:    homeScore,
				AwayOwner:    matchup.AwayTeamOwners,
				AwayTeamName: matchup.AwayTeamName,
				AwayScore:    awayScore,
				IsPlayoff:    matchup.IsPlayoff,
				MatchupType:  matchup.MatchupType,
			})
		}
		seasons = append(seasons, season)
	}

	return BuildPageDataFromSeasons(seasons, ownerAliases), nil
}

func BuildPageDataFromSeasons(seasons []SeasonInput, ownerAliases map[string]string) PageData {
	ownerTotalsByName := make(map[string]*OwnerTotal)
	playoffTotalsByName := make(map[string]*PlayoffOwnerTotal)
	seasonsByOwner := make(map[string][]SeasonRecord)
	championsByOwner := make(map[string][]ChampionRecord)
	ownerRecordsByName := make(map[string]*recordBook)
	h2hByOwner := make(map[string]map[string]*HeadToHeadCell)
	h2hGames := make([]HeadToHeadGame, 0)
	ownerLookup := make(map[string]string)
	registerLookup := func(alias, canonical string) {
		norm := normalizeWhitespace(alias)
		if norm == "" || canonical == "" {
			return
		}
		key := strings.ToLower(norm)
		if _, exists := ownerLookup[key]; !exists {
			ownerLookup[key] = canonical
		}
	}
	bestRegularSeasons := make([]SeasonRecord, 0)
	champions := make([]ChampionRecord, 0)
	allRecords := &recordBook{}
	playoffRecords := &recordBook{}
	championshipRecords := &recordBook{}
	matchupCount := 0

	canonicalOwnerKey := func(owner string) string {
		if owner == "" {
			return "Unknown"
		}
		return owner
	}

	getOwnerRecordBook := func(owner string) *recordBook {
		owner = canonicalOwnerKey(owner)
		if book, ok := ownerRecordsByName[owner]; ok {
			return book
		}
		book := &recordBook{}
		ownerRecordsByName[owner] = book
		return book
	}

	getH2HCell := func(owner, opponent string) *HeadToHeadCell {
		owner = canonicalOwnerKey(owner)
		opponent = canonicalOwnerKey(opponent)
		byOpponent, ok := h2hByOwner[owner]
		if !ok {
			byOpponent = make(map[string]*HeadToHeadCell)
			h2hByOwner[owner] = byOpponent
		}
		if cell, ok := byOpponent[opponent]; ok {
			return cell
		}
		cell := &HeadToHeadCell{Opponent: opponent}
		byOpponent[opponent] = cell
		return cell
	}

	getOwnerTotal := func(owner string) *OwnerTotal {
		if owner == "" {
			owner = "Unknown"
		}
		if total, ok := ownerTotalsByName[owner]; ok {
			return total
		}
		total := &OwnerTotal{Owner: owner}
		ownerTotalsByName[owner] = total
		return total
	}

	getPlayoffOwnerTotal := func(owner string) *PlayoffOwnerTotal {
		if owner == "" {
			owner = "Unknown"
		}
		if total, ok := playoffTotalsByName[owner]; ok {
			return total
		}
		total := &PlayoffOwnerTotal{Owner: owner}
		playoffTotalsByName[owner] = total
		return total
	}

	resolvedByRawOwner, latestFallbackByOwner := buildCrossSeasonOwnerFallbacks(seasons, ownerAliases)
	hasCoOwnedSeasons := false
	canonicalSeasons := make([]SeasonInput, 0, len(seasons))
	type weeklyScoreEntry struct {
		owners []string
		score  Points
	}
	type ownerGameOutcome struct {
		year   int
		week   int
		score  Points
		result string
	}
	ownerOutcomes := make(map[string][]ownerGameOutcome)
	allPlayByOwner := make(map[string]*[3]int) // [0]=wins, [1]=losses, [2]=ties
	addAllPlay := func(owner string, idx int) {
		rec, ok := allPlayByOwner[owner]
		if !ok {
			rec = &[3]int{}
			allPlayByOwner[owner] = rec
		}
		rec[idx]++
	}

	for _, inputSeason := range seasons {
		season := canonicalizeSeason(inputSeason, ownerAliases, resolvedByRawOwner, latestFallbackByOwner)
		canonicalSeasons = append(canonicalSeasons, season)
		seasonWeekEntries := make(map[int][]weeklyScoreEntry)
		for i, team := range season.Teams {
			owners := team.Owners
			if len(owners) == 0 {
				owners = []string{"Unknown"}
			}
			if len(owners) > 1 {
				hasCoOwnedSeasons = true
			}
			displayOwner := strings.Join(owners, ", ")
			bestRegularSeasons = append(bestRegularSeasons, SeasonRecord{
				Owner:         displayOwner,
				Year:          season.Year,
				Wins:          team.Wins,
				Losses:        team.Losses,
				Ties:          team.Ties,
				FinalStanding: team.FinalStanding,
				InProgress:    season.InProgress,
				PointsFor:     team.PointsFor,
				PointsAgainst: team.PointsAgainst,
				WinPct:        calculateWinPct(team.Wins, team.Losses, team.Ties),
			})

			if len(owners) == 1 {
				owner := owners[0]
				registerLookup(owner, owner)
				registerLookup(inputSeason.Teams[i].Owner, owner)
				for _, alt := range inputSeason.Teams[i].AlternateNames {
					registerLookup(alt, owner)
				}
			} else {
				for _, rawPart := range splitOwnerList(inputSeason.Teams[i].Owner) {
					resolvedPart := resolveOwnerName(rawPart, "", nil, ownerAliases, resolvedByRawOwner, latestFallbackByOwner)
					if resolvedPart != "" {
						registerLookup(rawPart, resolvedPart)
					}
				}
			}

			for idx, owner := range owners {
				total := getOwnerTotal(owner)
				registerLookup(total.Owner, total.Owner)
				total.Seasons++
				total.Wins += team.Wins
				total.Losses += team.Losses
				total.Ties += team.Ties
				total.PointsFor += team.PointsFor
				total.PointsAgainst += team.PointsAgainst

				var coOwners []string
				if len(owners) > 1 {
					coOwners = make([]string, 0, len(owners)-1)
					for j, other := range owners {
						if j != idx {
							coOwners = append(coOwners, other)
						}
					}
				}

				seasonsByOwner[total.Owner] = append(seasonsByOwner[total.Owner], SeasonRecord{
					Owner:         total.Owner,
					CoOwners:      coOwners,
					Year:          season.Year,
					Wins:          team.Wins,
					Losses:        team.Losses,
					Ties:          team.Ties,
					FinalStanding: team.FinalStanding,
					InProgress:    season.InProgress,
					PointsFor:     team.PointsFor,
					PointsAgainst: team.PointsAgainst,
					WinPct:        calculateWinPct(team.Wins, team.Losses, team.Ties),
				})
			}
		}

		for owner := range collectPlayoffOwners(season.Matchups) {
			getOwnerTotal(owner).PlayoffAppearances++
			getPlayoffOwnerTotal(owner).Appearances++
		}

		if championship := findChampionshipMatch(season.Matchups); championship != nil {
			winnerOwners, winnerTeam, loserTeam, winnerScore, loserScore := championshipWinner(*championship)
			if len(winnerOwners) > 0 {
				champions = append(champions, ChampionRecord{
					Year:         season.Year,
					Owner:        strings.Join(winnerOwners, ", "),
					TeamName:     winnerTeam,
					Opponent:     loserTeam,
					WinningScore: winnerScore,
					LosingScore:  loserScore,
				})
				for _, winnerOwner := range winnerOwners {
					getOwnerTotal(winnerOwner).Titles++
					getPlayoffOwnerTotal(winnerOwner).Titles++
					championsByOwner[winnerOwner] = append(championsByOwner[winnerOwner], ChampionRecord{
						Year:         season.Year,
						Owner:        winnerOwner,
						TeamName:     winnerTeam,
						Opponent:     loserTeam,
						WinningScore: winnerScore,
						LosingScore:  loserScore,
					})
				}
			}

			championHomeGame, championAwayGame := buildSingleGameRecords(*championship)
			championHomeGame.Year = season.Year
			championAwayGame.Year = season.Year
			updateRecordBook(championshipRecords, *championship, championHomeGame, championAwayGame)
			finalists := make(map[string]struct{})
			for _, owner := range championship.HomeOwners {
				if owner != "" {
					finalists[owner] = struct{}{}
				}
			}
			for _, owner := range championship.AwayOwners {
				if owner != "" {
					finalists[owner] = struct{}{}
				}
			}
			for owner := range finalists {
				getPlayoffOwnerTotal(owner).FinalsAppearances++
			}
		}

		for _, matchup := range season.Matchups {
			if !matchup.HomePresent || !matchup.AwayPresent {
				continue
			}

			matchupCount++
			homeGame, awayGame := buildSingleGameRecords(matchup)
			homeGame.Year = season.Year
			awayGame.Year = season.Year
			updateRecordBook(allRecords, matchup, homeGame, awayGame)

			homeOwners := effectiveOwners(matchup.HomeOwners)
			awayOwners := effectiveOwners(matchup.AwayOwners)
			winnerSide := matchupResultWinner(matchup)
			margin := homeGame.Score - awayGame.Score
			if margin < 0 {
				margin = -margin
			}
			awaySet := make(map[string]struct{}, len(awayOwners))
			for _, owner := range awayOwners {
				awaySet[owner] = struct{}{}
			}
			homeSet := make(map[string]struct{}, len(homeOwners))
			for _, owner := range homeOwners {
				homeSet[owner] = struct{}{}
			}
			for _, h := range homeOwners {
				_, sharedSide := awaySet[h]
				g := homeGame
				g.Owner = h
				updateSideOwnerRecordBook(getOwnerRecordBook(h), g, MatchupWinnerHome, winnerSide, margin, !sharedSide, awayGame.TeamName)
			}
			for _, a := range awayOwners {
				_, sharedSide := homeSet[a]
				g := awayGame
				g.Owner = a
				updateSideOwnerRecordBook(getOwnerRecordBook(a), g, MatchupWinnerAway, winnerSide, margin, !sharedSide, homeGame.TeamName)
			}

			if !matchup.IsPlayoff && !matchup.Incomplete {
				seasonWeekEntries[matchup.Week] = append(seasonWeekEntries[matchup.Week],
					weeklyScoreEntry{owners: homeOwners, score: matchup.HomeScore},
					weeklyScoreEntry{owners: awayOwners, score: matchup.AwayScore},
				)
				homeRes, awayRes := "T", "T"
				switch winnerSide {
				case MatchupWinnerHome:
					homeRes, awayRes = "W", "L"
				case MatchupWinnerAway:
					homeRes, awayRes = "L", "W"
				}
				for _, h := range homeOwners {
					if _, shared := awaySet[h]; !shared {
						ownerOutcomes[canonicalOwnerKey(h)] = append(ownerOutcomes[canonicalOwnerKey(h)], ownerGameOutcome{
							year:   season.Year,
							week:   matchup.Week,
							score:  matchup.HomeScore,
							result: homeRes,
						})
					}
				}
				for _, a := range awayOwners {
					if _, shared := homeSet[a]; !shared {
						ownerOutcomes[canonicalOwnerKey(a)] = append(ownerOutcomes[canonicalOwnerKey(a)], ownerGameOutcome{
							year:   season.Year,
							week:   matchup.Week,
							score:  matchup.AwayScore,
							result: awayRes,
						})
					}
				}
			}

			if countsTowardHeadToHead(matchup) {
				for _, h := range homeOwners {
					for _, a := range awayOwners {
						homeOwnerKey := canonicalOwnerKey(h)
						awayOwnerKey := canonicalOwnerKey(a)
						if homeOwnerKey == awayOwnerKey {
							continue
						}
						homeCell := getH2HCell(homeOwnerKey, awayOwnerKey)
						awayCell := getH2HCell(awayOwnerKey, homeOwnerKey)
						homeCell.Games++
						awayCell.Games++
						homeCell.PointsFor += matchup.HomeScore
						homeCell.PointsAgainst += matchup.AwayScore
						awayCell.PointsFor += matchup.AwayScore
						awayCell.PointsAgainst += matchup.HomeScore

						switch winnerSide {
						case MatchupWinnerHome:
							homeCell.Wins++
							awayCell.Losses++
							if matchup.IsPlayoff {
								homeCell.PlayoffWins++
								awayCell.PlayoffLosses++
							}
						case MatchupWinnerAway:
							awayCell.Wins++
							homeCell.Losses++
							if matchup.IsPlayoff {
								awayCell.PlayoffWins++
								homeCell.PlayoffLosses++
							}
						default:
							homeCell.Ties++
							awayCell.Ties++
						}

						winner := ""
						switch winnerSide {
						case MatchupWinnerHome:
							winner = homeOwnerKey
						case MatchupWinnerAway:
							winner = awayOwnerKey
						}
						h2hGames = append(h2hGames, HeadToHeadGame{
							Year:           season.Year,
							Week:           matchup.Week,
							IsPlayoff:      matchup.IsPlayoff,
							IsChampionship: matchup.IsChampionship,
							MatchupType:    matchup.MatchupType,
							OwnerA:      homeOwnerKey,
							OwnerB:      awayOwnerKey,
							TeamA:       matchup.HomeTeamName,
							TeamB:       matchup.AwayTeamName,
							ScoreA:      matchup.HomeScore,
							ScoreB:      matchup.AwayScore,
							Margin:      matchup.HomeScore - matchup.AwayScore,
							Winner:      winner,
						})
					}
				}
			}

			if matchup.IsPlayoff && matchup.MatchupType == "WINNERS_BRACKET" {
				updateRecordBook(playoffRecords, matchup, homeGame, awayGame)
				applyPlayoffResult(getPlayoffOwnerTotal, matchup, homeOwners, awayOwners)
			}
		}

		for _, entries := range seasonWeekEntries {
			for i := range entries {
				for j := range entries {
					if i == j {
						continue
					}
					otherSet := make(map[string]struct{}, len(entries[j].owners))
					for _, o := range entries[j].owners {
						otherSet[canonicalOwnerKey(o)] = struct{}{}
					}
					for _, o := range entries[i].owners {
						ok := canonicalOwnerKey(o)
						if _, shared := otherSet[ok]; shared {
							continue
						}
						switch {
						case entries[i].score > entries[j].score:
							addAllPlay(ok, 0)
						case entries[i].score < entries[j].score:
							addAllPlay(ok, 1)
						default:
							addAllPlay(ok, 2)
						}
					}
				}
			}
		}
	}

	ownerTotals := make([]OwnerTotal, 0, len(ownerTotalsByName))
	for _, total := range ownerTotalsByName {
		total.WinPct = calculateWinPct(total.Wins, total.Losses, total.Ties)
		total.AveragePointsFor = calculateAverage(total.PointsFor, total.Seasons)
		ownerTotals = append(ownerTotals, *total)
	}

	regularSeasonOwnerTotals := make([]OwnerTotal, len(ownerTotals))
	copy(regularSeasonOwnerTotals, ownerTotals)
	sort.Slice(regularSeasonOwnerTotals, func(i, j int) bool {
		if regularSeasonOwnerTotals[i].Wins != regularSeasonOwnerTotals[j].Wins {
			return regularSeasonOwnerTotals[i].Wins > regularSeasonOwnerTotals[j].Wins
		}
		if regularSeasonOwnerTotals[i].WinPct != regularSeasonOwnerTotals[j].WinPct {
			return regularSeasonOwnerTotals[i].WinPct > regularSeasonOwnerTotals[j].WinPct
		}
		if regularSeasonOwnerTotals[i].PointsFor != regularSeasonOwnerTotals[j].PointsFor {
			return regularSeasonOwnerTotals[i].PointsFor > regularSeasonOwnerTotals[j].PointsFor
		}
		return regularSeasonOwnerTotals[i].Owner < regularSeasonOwnerTotals[j].Owner
	})
	for i := range regularSeasonOwnerTotals {
		regularSeasonOwnerTotals[i].Rank = i + 1
	}

	sort.Slice(ownerTotals, func(i, j int) bool {
		if ownerTotals[i].Wins != ownerTotals[j].Wins {
			return ownerTotals[i].Wins > ownerTotals[j].Wins
		}
		if ownerTotals[i].Titles != ownerTotals[j].Titles {
			return ownerTotals[i].Titles > ownerTotals[j].Titles
		}
		if ownerTotals[i].WinPct != ownerTotals[j].WinPct {
			return ownerTotals[i].WinPct > ownerTotals[j].WinPct
		}
		return ownerTotals[i].Owner < ownerTotals[j].Owner
	})
	for i := range ownerTotals {
		ownerTotals[i].Rank = i + 1
	}

	playoffOwnerTotals := make([]PlayoffOwnerTotal, 0, len(playoffTotalsByName))
	for _, total := range playoffTotalsByName {
		total.WinPct = calculateWinPct(total.Wins, total.Losses, 0)
		total.TitleConversion = calculateRatio(total.Titles, total.FinalsAppearances)
		playoffOwnerTotals = append(playoffOwnerTotals, *total)
	}
	sort.Slice(playoffOwnerTotals, func(i, j int) bool {
		if playoffOwnerTotals[i].Titles != playoffOwnerTotals[j].Titles {
			return playoffOwnerTotals[i].Titles > playoffOwnerTotals[j].Titles
		}
		if playoffOwnerTotals[i].Wins != playoffOwnerTotals[j].Wins {
			return playoffOwnerTotals[i].Wins > playoffOwnerTotals[j].Wins
		}
		if playoffOwnerTotals[i].Appearances != playoffOwnerTotals[j].Appearances {
			return playoffOwnerTotals[i].Appearances > playoffOwnerTotals[j].Appearances
		}
		if playoffOwnerTotals[i].WinPct != playoffOwnerTotals[j].WinPct {
			return playoffOwnerTotals[i].WinPct > playoffOwnerTotals[j].WinPct
		}
		return playoffOwnerTotals[i].Owner < playoffOwnerTotals[j].Owner
	})
	for i := range playoffOwnerTotals {
		playoffOwnerTotals[i].Rank = i + 1
	}

	sort.Slice(bestRegularSeasons, func(i, j int) bool {
		if bestRegularSeasons[i].WinPct != bestRegularSeasons[j].WinPct {
			return bestRegularSeasons[i].WinPct > bestRegularSeasons[j].WinPct
		}
		if bestRegularSeasons[i].Wins != bestRegularSeasons[j].Wins {
			return bestRegularSeasons[i].Wins > bestRegularSeasons[j].Wins
		}
		if bestRegularSeasons[i].PointsFor != bestRegularSeasons[j].PointsFor {
			return bestRegularSeasons[i].PointsFor > bestRegularSeasons[j].PointsFor
		}
		if bestRegularSeasons[i].FinalStanding != bestRegularSeasons[j].FinalStanding {
			leftFinish := bestRegularSeasons[i].FinalStanding
			if leftFinish <= 0 {
				leftFinish = 1 << 30
			}
			rightFinish := bestRegularSeasons[j].FinalStanding
			if rightFinish <= 0 {
				rightFinish = 1 << 30
			}
			return leftFinish < rightFinish
		}
		return bestRegularSeasons[i].Year > bestRegularSeasons[j].Year
	})
	if len(bestRegularSeasons) > 10 {
		bestRegularSeasons = bestRegularSeasons[:10]
	}
	for i := range bestRegularSeasons {
		bestRegularSeasons[i].Rank = i + 1
	}

	sort.Slice(champions, func(i, j int) bool {
		return champions[i].Year > champions[j].Year
	})

	playoffTotalsByOwner := make(map[string]PlayoffOwnerTotal, len(playoffOwnerTotals))
	for _, total := range playoffOwnerTotals {
		playoffTotalsByOwner[total.Owner] = total
	}

	luckRows := make([]OwnerLuckAndStreaks, 0, len(ownerOutcomes))
	for owner, outcomes := range ownerOutcomes {
		if len(outcomes) == 0 {
			continue
		}
		sort.SliceStable(outcomes, func(i, j int) bool {
			if outcomes[i].year != outcomes[j].year {
				return outcomes[i].year < outcomes[j].year
			}
			return outcomes[i].week < outcomes[j].week
		})
		row := OwnerLuckAndStreaks{
			Owner: owner,
			Games: len(outcomes),
		}
		var (
			sumScore float64
			curWin   StreakSpan
			curLoss  StreakSpan
			curType  string
			curLen   int
		)
		for _, g := range outcomes {
			sumScore += g.score.Float64()
			switch g.result {
			case "W":
				row.ActualWins++
				if curWin.Length == 0 {
					curWin = StreakSpan{Length: 1, YearStart: g.year, WeekStart: g.week, YearEnd: g.year, WeekEnd: g.week}
				} else {
					curWin.Length++
					curWin.YearEnd = g.year
					curWin.WeekEnd = g.week
				}
				if curWin.Length > row.LongestWinStreak.Length {
					row.LongestWinStreak = curWin
				}
				curLoss = StreakSpan{}
			case "L":
				row.ActualLosses++
				if curLoss.Length == 0 {
					curLoss = StreakSpan{Length: 1, YearStart: g.year, WeekStart: g.week, YearEnd: g.year, WeekEnd: g.week}
				} else {
					curLoss.Length++
					curLoss.YearEnd = g.year
					curLoss.WeekEnd = g.week
				}
				if curLoss.Length > row.LongestLossStreak.Length {
					row.LongestLossStreak = curLoss
				}
				curWin = StreakSpan{}
			default:
				row.ActualTies++
				curWin = StreakSpan{}
				curLoss = StreakSpan{}
			}
			if g.result == curType {
				curLen++
			} else {
				curType = g.result
				curLen = 1
			}
		}
		row.CurrentStreakType = curType
		row.CurrentStreakLen = curLen
		row.AvgWeeklyScore = sumScore / float64(len(outcomes))
		if len(outcomes) >= 2 {
			var variance float64
			for _, g := range outcomes {
				diff := g.score.Float64() - row.AvgWeeklyScore
				variance += diff * diff
			}
			row.ScoreStdDev = math.Sqrt(variance / float64(len(outcomes)))
		}
		if ap, ok := allPlayByOwner[owner]; ok {
			row.AllPlayWins = ap[0]
			row.AllPlayLosses = ap[1]
			row.AllPlayTies = ap[2]
		}
		row.ActualWinPct = calculateWinPct(row.ActualWins, row.ActualLosses, row.ActualTies)
		row.AllPlayWinPct = calculateWinPct(row.AllPlayWins, row.AllPlayLosses, row.AllPlayTies)
		row.ExpectedWins = float64(row.Games) * row.AllPlayWinPct
		row.LuckWins = (float64(row.ActualWins) + float64(row.ActualTies)*0.5) - row.ExpectedWins
		luckRows = append(luckRows, row)
	}
	sort.Slice(luckRows, func(i, j int) bool {
		if math.Abs(luckRows[i].LuckWins-luckRows[j].LuckWins) > 1e-9 {
			return luckRows[i].LuckWins > luckRows[j].LuckWins
		}
		if luckRows[i].AllPlayWinPct != luckRows[j].AllPlayWinPct {
			return luckRows[i].AllPlayWinPct > luckRows[j].AllPlayWinPct
		}
		return luckRows[i].Owner < luckRows[j].Owner
	})
	for i := range luckRows {
		luckRows[i].Rank = i + 1
	}

	h2hOwners, h2hRows := buildHeadToHeadMatrix(ownerTotals, h2hByOwner)
	rivalryHighlights := buildRivalryHighlights(h2hOwners, h2hByOwner)
	ownerProfiles := buildOwnerProfiles(ownerTotals, playoffTotalsByOwner, seasonsByOwner, championsByOwner, ownerRecordsByName, h2hByOwner)
	for i := range luckRows {
		if prof, ok := ownerProfiles[luckRows[i].Owner]; ok {
			rowCopy := luckRows[i]
			prof.LuckAndStreaks = &rowCopy
			ownerProfiles[luckRows[i].Owner] = prof
		}
	}
	luckHighlights := buildLuckHighlightCards(luckRows)
	playoffLore := buildPlayoffLore(canonicalSeasons, ownerTotals)
	for canonical := range ownerProfiles {
		registerLookup(canonical, canonical)
	}
	for alias, target := range ownerAliases {
		normTarget := normalizeWhitespace(target)
		if _, ok := ownerProfiles[normTarget]; ok {
			registerLookup(alias, normTarget)
		}
	}

	return PageData{
		SeasonCount:                len(seasons),
		OwnerCount:                 len(ownerTotals),
		MatchupCount:               matchupCount,
		HasCoOwnedSeasons:          hasCoOwnedSeasons,
		HighlightCards:             buildOverviewHighlightCards(allRecords, ownerTotals),
		OwnerTotals:                ownerTotals,
		RegularSeasonOwnerTotals:   regularSeasonOwnerTotals,
		BestRegularSeasons:         bestRegularSeasons,
		PlayoffHighlightCards:      buildPlayoffHighlightCards(playoffRecords, playoffOwnerTotals),
		PlayoffOwnerTotals:         playoffOwnerTotals,
		ChampionshipHighlightCards: buildChampionshipHighlightCards(championshipRecords),
		Champions:                  champions,
		HeadToHeadOwners:           h2hOwners,
		HeadToHeadRows:             h2hRows,
		HeadToHeadGames:            h2hGames,
		RivalryHighlights:          rivalryHighlights,
		LuckAndStreaks:             luckRows,
		LuckHighlightCards:         luckHighlights,
		PlayoffLore:                playoffLore,
		OwnerProfiles:              ownerProfiles,
		OwnerLookup:                ownerLookup,
	}
}

func normalizeWhitespace(value string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
}

func splitOwnerList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		cleaned := normalizeWhitespace(part)
		if cleaned == "" {
			continue
		}
		key := strings.ToLower(cleaned)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cleaned)
	}
	return out
}

func dedupeOwnerNames(names []string) []string {
	out := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		cleaned := normalizeWhitespace(name)
		if cleaned == "" {
			continue
		}
		key := strings.ToLower(cleaned)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cleaned)
	}
	return out
}

func effectiveOwners(owners []string) []string {
	if len(owners) == 0 {
		return []string{"Unknown"}
	}
	return owners
}

func buildCrossSeasonOwnerFallbacks(seasons []SeasonInput, ownerAliases map[string]string) (map[string]string, map[string]string) {
	resolvedByRawOwner := make(map[string]string)
	latestFallbackByOwner := make(map[string]string)
	latestYearByOwner := make(map[string]int)

	recordFallback := func(rawOwner, fallback string, year int) {
		if strings.Contains(rawOwner, ",") {
			return
		}
		normOwner := normalizeWhitespace(rawOwner)
		normFallback := normalizeWhitespace(fallback)
		if normOwner == "" || normFallback == "" {
			return
		}
		if prevYear, ok := latestYearByOwner[normOwner]; !ok || year >= prevYear {
			latestYearByOwner[normOwner] = year
			latestFallbackByOwner[normOwner] = normFallback
		}
	}

	for _, season := range seasons {
		for _, team := range season.Teams {
			if strings.Contains(team.Owner, ",") {
				continue
			}
			normOwner := normalizeWhitespace(team.Owner)
			recordFallback(team.Owner, team.FallbackOwner, season.Year)
			if normOwner == "" {
				continue
			}
			if _, ok := resolvedByRawOwner[normOwner]; ok {
				continue
			}
			if canonical, ok := ownerAliases[normOwner]; ok {
				resolvedByRawOwner[normOwner] = normalizeWhitespace(canonical)
				continue
			}
			matched := false
			for _, alt := range team.AlternateNames {
				if canonical, ok := ownerAliases[normalizeWhitespace(alt)]; ok {
					resolvedByRawOwner[normOwner] = normalizeWhitespace(canonical)
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			if normFallback := normalizeWhitespace(team.FallbackOwner); normFallback != "" {
				if canonical, ok := ownerAliases[normFallback]; ok {
					resolvedByRawOwner[normOwner] = normalizeWhitespace(canonical)
				}
			}
		}
		for _, matchup := range season.Matchups {
			if matchup.HomePresent {
				recordFallback(matchup.HomeOwner, matchup.HomeFallbackOwner, season.Year)
			}
			if matchup.AwayPresent {
				recordFallback(matchup.AwayOwner, matchup.AwayFallbackOwner, season.Year)
			}
		}
	}

	return resolvedByRawOwner, latestFallbackByOwner
}

func resolveOwnerList(rawOwner, fallback string, altNames []string, ownerAliases, resolvedByRawOwner, latestFallbackByOwner map[string]string) []string {
	if strings.Contains(rawOwner, ",") {
		parts := splitOwnerList(rawOwner)
		resolved := make([]string, 0, len(parts))
		for _, part := range parts {
			name := resolveOwnerName(part, "", nil, ownerAliases, resolvedByRawOwner, latestFallbackByOwner)
			if name != "" {
				resolved = append(resolved, name)
			}
		}
		return dedupeOwnerNames(resolved)
	}
	name := resolveOwnerName(rawOwner, fallback, altNames, ownerAliases, resolvedByRawOwner, latestFallbackByOwner)
	if name == "" {
		return nil
	}
	return []string{name}
}

func resolveOwnerName(rawOwner, fallback string, altNames []string, ownerAliases, resolvedByRawOwner, latestFallbackByOwner map[string]string) string {
	normOwner := normalizeWhitespace(rawOwner)
	if canonical, ok := ownerAliases[normOwner]; ok {
		return normalizeWhitespace(canonical)
	}
	for _, alt := range altNames {
		if canonical, ok := ownerAliases[normalizeWhitespace(alt)]; ok {
			return normalizeWhitespace(canonical)
		}
	}
	normFallback := normalizeWhitespace(fallback)
	if normFallback != "" {
		if canonical, ok := ownerAliases[normFallback]; ok {
			return normalizeWhitespace(canonical)
		}
	}
	if canonical, ok := resolvedByRawOwner[normOwner]; ok {
		return canonical
	}
	if latest, ok := latestFallbackByOwner[normOwner]; ok {
		return latest
	}
	if normFallback != "" {
		return normFallback
	}
	return normOwner
}

func canonicalizeSeason(season SeasonInput, ownerAliases, resolvedByRawOwner, latestFallbackByOwner map[string]string) SeasonInput {
	canonical := season
	canonical.Teams = append([]TeamInput(nil), season.Teams...)
	seasonTeamResolvedOwners := make(map[string][]string, len(canonical.Teams))
	for i := range canonical.Teams {
		rawOwner := normalizeWhitespace(canonical.Teams[i].Owner)
		var owners []string
		if len(canonical.Teams[i].Owners) > 0 {
			resolved := make([]string, 0, len(canonical.Teams[i].Owners))
			for _, entry := range canonical.Teams[i].Owners {
				if name := resolveOwnerName(entry, "", nil, ownerAliases, resolvedByRawOwner, latestFallbackByOwner); name != "" {
					resolved = append(resolved, name)
				}
			}
			owners = dedupeOwnerNames(resolved)
		} else {
			owners = resolveOwnerList(canonical.Teams[i].Owner, canonical.Teams[i].FallbackOwner, canonical.Teams[i].AlternateNames, ownerAliases, resolvedByRawOwner, latestFallbackByOwner)
		}
		canonical.Teams[i].Owners = owners
		canonical.Teams[i].Owner = strings.Join(owners, ", ")
		if rawOwner != "" && len(owners) > 0 {
			seasonTeamResolvedOwners[rawOwner] = owners
		}
	}
	canonical.Matchups = append([]MatchupInput(nil), season.Matchups...)
	for i := range canonical.Matchups {
		var homeOwners []string
		if len(canonical.Matchups[i].HomeOwners) > 0 {
			resolved := make([]string, 0, len(canonical.Matchups[i].HomeOwners))
			for _, entry := range canonical.Matchups[i].HomeOwners {
				if name := resolveOwnerName(entry, "", nil, ownerAliases, resolvedByRawOwner, latestFallbackByOwner); name != "" {
					resolved = append(resolved, name)
				}
			}
			homeOwners = dedupeOwnerNames(resolved)
		} else {
			homeRaw := normalizeWhitespace(canonical.Matchups[i].HomeOwner)
			if owners, ok := seasonTeamResolvedOwners[homeRaw]; ok {
				homeOwners = append([]string(nil), owners...)
			} else {
				homeOwners = resolveOwnerList(canonical.Matchups[i].HomeOwner, canonical.Matchups[i].HomeFallbackOwner, nil, ownerAliases, resolvedByRawOwner, latestFallbackByOwner)
			}
		}
		canonical.Matchups[i].HomeOwners = homeOwners
		canonical.Matchups[i].HomeOwner = strings.Join(homeOwners, ", ")

		var awayOwners []string
		if len(canonical.Matchups[i].AwayOwners) > 0 {
			resolved := make([]string, 0, len(canonical.Matchups[i].AwayOwners))
			for _, entry := range canonical.Matchups[i].AwayOwners {
				if name := resolveOwnerName(entry, "", nil, ownerAliases, resolvedByRawOwner, latestFallbackByOwner); name != "" {
					resolved = append(resolved, name)
				}
			}
			awayOwners = dedupeOwnerNames(resolved)
		} else {
			awayRaw := normalizeWhitespace(canonical.Matchups[i].AwayOwner)
			if owners, ok := seasonTeamResolvedOwners[awayRaw]; ok {
				awayOwners = append([]string(nil), owners...)
			} else {
				awayOwners = resolveOwnerList(canonical.Matchups[i].AwayOwner, canonical.Matchups[i].AwayFallbackOwner, nil, ownerAliases, resolvedByRawOwner, latestFallbackByOwner)
			}
		}
		canonical.Matchups[i].AwayOwners = awayOwners
		canonical.Matchups[i].AwayOwner = strings.Join(awayOwners, ", ")
	}
	return canonical
}

func calculateWinPct(wins, losses, ties int) float64 {
	totalGames := wins + losses + ties
	if totalGames == 0 {
		return 0
	}
	return (float64(wins) + float64(ties)*0.5) / float64(totalGames)
}

func calculateAverage(total Points, count int) float64 {
	if count == 0 {
		return 0
	}
	return total.Float64() / float64(count)
}

func calculateRatio(numerator, denominator int) float64 {
	if denominator == 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}

func buildSingleGameRecords(matchup MatchupInput) (singleGameRecord, singleGameRecord) {
	homeGame := singleGameRecord{
		Score:    matchup.HomeScore,
		Owner:    matchup.HomeOwner,
		TeamName: matchup.HomeTeamName,
		Opponent: matchup.AwayTeamName,
		Week:     matchup.Week,
		Detail:   formatGameType(matchup.IsPlayoff, matchup.MatchupType),
	}
	awayGame := singleGameRecord{
		Score:    matchup.AwayScore,
		Owner:    matchup.AwayOwner,
		TeamName: matchup.AwayTeamName,
		Opponent: matchup.HomeTeamName,
		Week:     matchup.Week,
		Detail:   formatGameType(matchup.IsPlayoff, matchup.MatchupType),
	}
	return homeGame, awayGame
}

func updateRecordBook(records *recordBook, matchup MatchupInput, homeGame, awayGame singleGameRecord) {
	if records.highestScore == nil || homeGame.Score > records.highestScore.Score {
		copyHome := homeGame
		records.highestScore = &copyHome
	}
	if records.highestScore == nil || awayGame.Score > records.highestScore.Score {
		copyAway := awayGame
		records.highestScore = &copyAway
	}
	if records.lowestScore == nil || homeGame.Score < records.lowestScore.Score {
		copyHome := homeGame
		records.lowestScore = &copyHome
	}
	if records.lowestScore == nil || awayGame.Score < records.lowestScore.Score {
		copyAway := awayGame
		records.lowestScore = &copyAway
	}
	winnerSide := matchupResultWinner(matchup)
	if winnerSide == MatchupWinnerUnknown {
		return
	}

	margin := homeGame.Score - awayGame.Score
	if margin < 0 {
		margin = -margin
	}
	winner := homeGame
	loser := awayGame
	if winnerSide == MatchupWinnerAway {
		winner = awayGame
		loser = homeGame
	}
	winner.Margin = margin
	winner.Opponent = loser.TeamName
	winner.Detail = winner.Detail + " win"

	if records.biggestBlowout == nil || margin > records.biggestBlowout.Margin {
		copyWinner := winner
		records.biggestBlowout = &copyWinner
	}
	if records.closestWin == nil || margin < records.closestWin.Margin {
		copyWinner := winner
		records.closestWin = &copyWinner
	}
}

func countsTowardHeadToHead(matchup MatchupInput) bool {
	if !matchup.HomePresent || !matchup.AwayPresent {
		return false
	}
	return !matchup.IsPlayoff || matchup.MatchupType == "WINNERS_BRACKET"
}

func updateSideOwnerRecordBook(book *recordBook, game singleGameRecord, side, winnerSide MatchupWinner, margin Points, recordWinLoss bool, opponentTeam string) {
	if book.highestScore == nil || game.Score > book.highestScore.Score {
		copyGame := game
		book.highestScore = &copyGame
	}
	if book.lowestScore == nil || game.Score < book.lowestScore.Score {
		copyGame := game
		book.lowestScore = &copyGame
	}
	if !recordWinLoss || winnerSide != side {
		return
	}
	winGame := game
	winGame.Margin = margin
	winGame.Opponent = opponentTeam
	winGame.Detail = winGame.Detail + " win"
	if book.biggestBlowout == nil || margin > book.biggestBlowout.Margin {
		copyWin := winGame
		book.biggestBlowout = &copyWin
	}
	if book.closestWin == nil || margin < book.closestWin.Margin {
		copyWin := winGame
		book.closestWin = &copyWin
	}
}

func buildHeadToHeadMatrix(ownerTotals []OwnerTotal, h2hByOwner map[string]map[string]*HeadToHeadCell) ([]string, []HeadToHeadRow) {
	owners := make([]string, 0, len(ownerTotals))
	for _, total := range ownerTotals {
		owners = append(owners, total.Owner)
	}

	rows := make([]HeadToHeadRow, 0, len(owners))
	for _, owner := range owners {
		cells := make([]HeadToHeadCell, 0, len(owners))
		for _, opponent := range owners {
			if owner == opponent {
				cells = append(cells, HeadToHeadCell{Opponent: opponent, IsSelf: true})
				continue
			}
			cell := HeadToHeadCell{Opponent: opponent}
			if existing, ok := h2hByOwner[owner][opponent]; ok {
				cell = *existing
				cell.WinPct = calculateWinPct(cell.Wins, cell.Losses, cell.Ties)
			}
			cells = append(cells, cell)
		}
		rows = append(rows, HeadToHeadRow{Owner: owner, Cells: cells})
	}
	return owners, rows
}

func formatH2HRecord(cell HeadToHeadCell) string {
	if cell.Ties > 0 {
		return fmt.Sprintf("%d-%d-%d", cell.Wins, cell.Losses, cell.Ties)
	}
	return fmt.Sprintf("%d-%d", cell.Wins, cell.Losses)
}

func buildRivalryHighlights(owners []string, h2hByOwner map[string]map[string]*HeadToHeadCell) []RivalryHighlight {
	type pair struct {
		ownerA string
		ownerB string
		cell   HeadToHeadCell
	}
	pairs := make([]pair, 0)
	for i := 0; i < len(owners); i++ {
		for j := i + 1; j < len(owners); j++ {
			a, b := owners[i], owners[j]
			raw, ok := h2hByOwner[a][b]
			if !ok || raw.Games == 0 {
				continue
			}
			cell := *raw
			cell.WinPct = calculateWinPct(cell.Wins, cell.Losses, cell.Ties)
			pairs = append(pairs, pair{ownerA: a, ownerB: b, cell: cell})
		}
	}
	if len(pairs) == 0 {
		return nil
	}

	orderedPairKey := func(p pair) string {
		if p.ownerA < p.ownerB {
			return p.ownerA + "\x00" + p.ownerB
		}
		return p.ownerB + "\x00" + p.ownerA
	}

	highlights := make([]RivalryHighlight, 0, 3)

	// Most played rivalry.
	mostPlayed := pairs[0]
	for _, candidate := range pairs[1:] {
		if candidate.cell.Games > mostPlayed.cell.Games ||
			(candidate.cell.Games == mostPlayed.cell.Games && orderedPairKey(candidate) < orderedPairKey(mostPlayed)) {
			mostPlayed = candidate
		}
	}
	highlights = append(highlights, RivalryHighlight{
		Label:   "Most played rivalry",
		OwnerA:  mostPlayed.ownerA,
		OwnerB:  mostPlayed.ownerB,
		Summary: fmt.Sprintf("%d games", mostPlayed.cell.Games),
		Detail:  fmt.Sprintf("%s leads %s", mostPlayed.ownerA, formatH2HRecord(mostPlayed.cell)),
	})
	if mostPlayed.cell.Losses > mostPlayed.cell.Wins {
		highlights[len(highlights)-1].Detail = fmt.Sprintf("%s leads %d-%d", mostPlayed.ownerB, mostPlayed.cell.Losses, mostPlayed.cell.Wins)
		if mostPlayed.cell.Ties > 0 {
			highlights[len(highlights)-1].Detail = fmt.Sprintf("%s leads %d-%d-%d", mostPlayed.ownerB, mostPlayed.cell.Losses, mostPlayed.cell.Wins, mostPlayed.cell.Ties)
		}
	} else if mostPlayed.cell.Wins == mostPlayed.cell.Losses {
		highlights[len(highlights)-1].Detail = fmt.Sprintf("Series tied %s", formatH2HRecord(mostPlayed.cell))
	}

	// Filter pairs with at least 3 meetings for lopsided & closest highlights.
	var mostLopsided *pair
	var closest *pair
	for i := range pairs {
		p := &pairs[i]
		if p.cell.Games < 3 {
			continue
		}
		dominance := math.Abs(p.cell.WinPct - 0.5)
		if mostLopsided == nil {
			mostLopsided = p
		} else {
			cur := math.Abs(mostLopsided.cell.WinPct - 0.5)
			if dominance > cur ||
				(dominance == cur && p.cell.Games > mostLopsided.cell.Games) ||
				(dominance == cur && p.cell.Games == mostLopsided.cell.Games && orderedPairKey(*p) < orderedPairKey(*mostLopsided)) {
				mostLopsided = p
			}
		}

		if closest == nil {
			closest = p
		} else {
			cur := math.Abs(closest.cell.WinPct - 0.5)
			if dominance < cur ||
				(dominance == cur && p.cell.Games > closest.cell.Games) ||
				(dominance == cur && p.cell.Games == closest.cell.Games && orderedPairKey(*p) < orderedPairKey(*closest)) {
				closest = p
			}
		}
	}

	if mostLopsided != nil {
		leader, trailer := mostLopsided.ownerA, mostLopsided.ownerB
		wins, losses := mostLopsided.cell.Wins, mostLopsided.cell.Losses
		if losses > wins {
			leader, trailer = trailer, leader
			wins, losses = losses, wins
		}
		pct := calculateWinPct(wins, losses, mostLopsided.cell.Ties) * 100
		record := fmt.Sprintf("%d-%d", wins, losses)
		if mostLopsided.cell.Ties > 0 {
			record = fmt.Sprintf("%d-%d-%d", wins, losses, mostLopsided.cell.Ties)
		}
		highlights = append(highlights, RivalryHighlight{
			Label:   "Most lopsided rivalry",
			OwnerA:  leader,
			OwnerB:  trailer,
			Summary: fmt.Sprintf("%.1f%%", pct),
			Detail:  fmt.Sprintf("%s leads %s (%d games)", leader, record, mostLopsided.cell.Games),
		})
	}

	if closest != nil {
		diff := closest.cell.PointsFor - closest.cell.PointsAgainst
		if diff < 0 {
			diff = -diff
		}
		highlights = append(highlights, RivalryHighlight{
			Label:   "Closest rivalry",
			OwnerA:  closest.ownerA,
			OwnerB:  closest.ownerB,
			Summary: formatH2HRecord(closest.cell),
			Detail:  fmt.Sprintf("%d games · %s pt total margin", closest.cell.Games, diff.String()),
		})
	}

	return highlights
}

func buildOwnerProfiles(
	ownerTotals []OwnerTotal,
	playoffTotalsByOwner map[string]PlayoffOwnerTotal,
	seasonsByOwner map[string][]SeasonRecord,
	championsByOwner map[string][]ChampionRecord,
	ownerRecordsByName map[string]*recordBook,
	h2hByOwner map[string]map[string]*HeadToHeadCell,
) map[string]OwnerProfile {
	profiles := make(map[string]OwnerProfile, len(ownerTotals))
	for _, total := range ownerTotals {
		seasons := append([]SeasonRecord(nil), seasonsByOwner[total.Owner]...)
		sort.Slice(seasons, func(i, j int) bool {
			if seasons[i].Year != seasons[j].Year {
				return seasons[i].Year > seasons[j].Year
			}
			if seasons[i].FinalStanding != seasons[j].FinalStanding {
				return seasons[i].FinalStanding < seasons[j].FinalStanding
			}
			return seasons[i].PointsFor > seasons[j].PointsFor
		})

		ownerChamps := append([]ChampionRecord(nil), championsByOwner[total.Owner]...)
		sort.Slice(ownerChamps, func(i, j int) bool {
			return ownerChamps[i].Year > ownerChamps[j].Year
		})

		h2hList := make([]HeadToHeadCell, 0, len(h2hByOwner[total.Owner]))
		for _, raw := range h2hByOwner[total.Owner] {
			cell := *raw
			cell.WinPct = calculateWinPct(cell.Wins, cell.Losses, cell.Ties)
			h2hList = append(h2hList, cell)
		}
		sort.Slice(h2hList, func(i, j int) bool {
			if h2hList[i].Games != h2hList[j].Games {
				return h2hList[i].Games > h2hList[j].Games
			}
			if h2hList[i].WinPct != h2hList[j].WinPct {
				return h2hList[i].WinPct > h2hList[j].WinPct
			}
			return h2hList[i].Opponent < h2hList[j].Opponent
		})

		playoffs, hasPlayoffs := playoffTotalsByOwner[total.Owner]
		profile := OwnerProfile{
			Owner:            total.Owner,
			Summary:          total,
			Playoffs:         playoffs,
			HasPlayoffs:      hasPlayoffs,
			Seasons:          seasons,
			Champions:        ownerChamps,
			HeadToHead:       h2hList,
			FavoriteOpponent: pickFavoriteOpponent(h2hList),
			Nemesis:          pickNemesisOpponent(h2hList),
		}

		if book, ok := ownerRecordsByName[total.Owner]; ok {
			profile.BestWeek = recordCardPtr("Best week", book.highestScore, "points")
			profile.WorstWeek = recordCardPtr("Worst week", book.lowestScore, "points")
			profile.BiggestWin = recordCardPtr("Biggest win", book.biggestBlowout, "point margin")
			profile.ClosestWin = recordCardPtr("Closest win", book.closestWin, "point margin")
		}

		profiles[total.Owner] = profile
	}
	return profiles
}

func recordCardPtr(label string, record *singleGameRecord, valueText string) *HighlightCard {
	if record == nil {
		return nil
	}
	value := record.Score.Float64()
	if valueText == "point margin" {
		value = record.Margin.Float64()
	}
	return &HighlightCard{
		Label:     label,
		Value:     value,
		ValueText: valueText,
		Owner:     record.Owner,
		TeamName:  record.TeamName,
		Opponent:  record.Opponent,
		Year:      record.Year,
		Week:      record.Week,
		Detail:    record.Detail,
	}
}

func pickFavoriteOpponent(cells []HeadToHeadCell) *HeadToHeadCell {
	pick := func(minGames int) *HeadToHeadCell {
		var best *HeadToHeadCell
		for i := range cells {
			c := &cells[i]
			if c.Games < minGames || c.Wins <= c.Losses {
				continue
			}
			if best == nil ||
				c.WinPct > best.WinPct ||
				(c.WinPct == best.WinPct && c.Games > best.Games) ||
				(c.WinPct == best.WinPct && c.Games == best.Games && c.Opponent < best.Opponent) {
				copyCell := *c
				best = &copyCell
			}
		}
		return best
	}
	if best := pick(2); best != nil {
		return best
	}
	return pick(1)
}

func pickNemesisOpponent(cells []HeadToHeadCell) *HeadToHeadCell {
	pick := func(minGames int) *HeadToHeadCell {
		var worst *HeadToHeadCell
		for i := range cells {
			c := &cells[i]
			if c.Games < minGames || c.Losses <= c.Wins {
				continue
			}
			if worst == nil ||
				c.WinPct < worst.WinPct ||
				(c.WinPct == worst.WinPct && c.Games > worst.Games) ||
				(c.WinPct == worst.WinPct && c.Games == worst.Games && c.Opponent < worst.Opponent) {
				copyCell := *c
				worst = &copyCell
			}
		}
		return worst
	}
	if worst := pick(2); worst != nil {
		return worst
	}
	return pick(1)
}

func applyPlayoffResult(getPlayoffOwnerTotal func(string) *PlayoffOwnerTotal, matchup MatchupInput, homeOwners, awayOwners []string) {
	homeSet := make(map[string]struct{}, len(homeOwners))
	for _, owner := range homeOwners {
		homeSet[owner] = struct{}{}
	}
	awaySet := make(map[string]struct{}, len(awayOwners))
	for _, owner := range awayOwners {
		awaySet[owner] = struct{}{}
	}
	switch matchupResultWinner(matchup) {
	case MatchupWinnerHome:
		for _, owner := range homeOwners {
			if _, shared := awaySet[owner]; !shared {
				getPlayoffOwnerTotal(owner).Wins++
			}
		}
		for _, owner := range awayOwners {
			if _, shared := homeSet[owner]; !shared {
				getPlayoffOwnerTotal(owner).Losses++
			}
		}
	case MatchupWinnerAway:
		for _, owner := range awayOwners {
			if _, shared := homeSet[owner]; !shared {
				getPlayoffOwnerTotal(owner).Wins++
			}
		}
		for _, owner := range homeOwners {
			if _, shared := awaySet[owner]; !shared {
				getPlayoffOwnerTotal(owner).Losses++
			}
		}
	}
}

func buildPlayoffLore(seasons []SeasonInput, ownerTotals []OwnerTotal) PlayoffLore {
	completed := make([]SeasonInput, 0, len(seasons))
	for _, s := range seasons {
		if !s.InProgress && len(s.Teams) > 0 {
			completed = append(completed, s)
		}
	}
	sort.Slice(completed, func(i, j int) bool {
		return completed[i].Year < completed[j].Year
	})

	canonicalOwnerKey := func(owner string) string {
		if owner == "" {
			return "Unknown"
		}
		return owner
	}
	trophyByOwner := make(map[string]*TrophyCaseRow)
	getTrophy := func(owner string) *TrophyCaseRow {
		owner = canonicalOwnerKey(owner)
		if row, ok := trophyByOwner[owner]; ok {
			return row
		}
		row := &TrophyCaseRow{Owner: owner}
		trophyByOwner[owner] = row
		return row
	}

	var topSeedSeasons, topSeedTitles int
	defending := make([]DefendingChampionResult, 0)

	for i, s := range completed {
		maxFinish := 0
		hasStandings := false
		for _, t := range s.Teams {
			if t.FinalStanding > 0 {
				hasStandings = true
				if t.FinalStanding > maxFinish {
					maxFinish = t.FinalStanding
				}
			}
		}
		if hasStandings {
			for _, t := range s.Teams {
				if t.FinalStanding <= 0 {
					continue
				}
				for _, owner := range effectiveOwners(t.Owners) {
					row := getTrophy(owner)
					switch t.FinalStanding {
					case 1:
						row.Titles++
					case 2:
						row.RunnerUps++
					case 3:
						row.ThirdPlaces++
					}
					if len(s.Teams) >= 4 && maxFinish >= 4 && t.FinalStanding == maxFinish {
						row.LastPlaces++
					}
				}
			}

			// Determine regular-season #1 seed among teams with finalized standing.
			topIdx := -1
			topPct := -1.0
			for ti, t := range s.Teams {
				if t.FinalStanding <= 0 {
					continue
				}
				pct := calculateWinPct(t.Wins, t.Losses, t.Ties)
				if topIdx == -1 ||
					pct > topPct+1e-9 ||
					(math.Abs(pct-topPct) <= 1e-9 && t.Wins > s.Teams[topIdx].Wins) ||
					(math.Abs(pct-topPct) <= 1e-9 && t.Wins == s.Teams[topIdx].Wins && t.PointsFor > s.Teams[topIdx].PointsFor) {
					topIdx = ti
					topPct = pct
				}
			}
			if topIdx >= 0 && (s.Teams[topIdx].Wins+s.Teams[topIdx].Losses+s.Teams[topIdx].Ties) > 0 {
				topSeedSeasons++
				if s.Teams[topIdx].FinalStanding == 1 {
					topSeedTitles++
				}
			}
		}

		// Defending champion check against immediately preceding completed season.
		if i > 0 && hasStandings {
			prev := completed[i-1]
			playoffOwners := collectPlayoffOwners(s.Matchups)
			finishByOwner := make(map[string]int)
			for _, t := range s.Teams {
				if t.FinalStanding <= 0 {
					continue
				}
				for _, owner := range effectiveOwners(t.Owners) {
					key := canonicalOwnerKey(owner)
					if prevFinish, ok := finishByOwner[key]; !ok || t.FinalStanding < prevFinish {
						finishByOwner[key] = t.FinalStanding
					}
				}
			}
			for _, pt := range prev.Teams {
				if pt.FinalStanding != 1 {
					continue
				}
				for _, owner := range effectiveOwners(pt.Owners) {
					key := canonicalOwnerKey(owner)
					finish, ok := finishByOwner[key]
					if !ok {
						continue
					}
					_, madePO := playoffOwners[key]
					defending = append(defending, DefendingChampionResult{
						Owner:         key,
						TitleYear:     prev.Year,
						DefenseYear:   s.Year,
						DefenseFinish: finish,
						TeamCount:     len(s.Teams),
						MadePlayoffs:  madePO || finish <= 2,
						Repeated:      finish == 1,
					})
				}
			}
		}
	}

	trophyRows := make([]TrophyCaseRow, 0, len(trophyByOwner))
	for _, r := range trophyByOwner {
		r.Total = r.Titles + r.RunnerUps + r.ThirdPlaces + r.LastPlaces
		if r.Total > 0 {
			trophyRows = append(trophyRows, *r)
		}
	}
	sort.Slice(trophyRows, func(i, j int) bool {
		if trophyRows[i].Titles != trophyRows[j].Titles {
			return trophyRows[i].Titles > trophyRows[j].Titles
		}
		if trophyRows[i].RunnerUps != trophyRows[j].RunnerUps {
			return trophyRows[i].RunnerUps > trophyRows[j].RunnerUps
		}
		if trophyRows[i].ThirdPlaces != trophyRows[j].ThirdPlaces {
			return trophyRows[i].ThirdPlaces > trophyRows[j].ThirdPlaces
		}
		if trophyRows[i].LastPlaces != trophyRows[j].LastPlaces {
			return trophyRows[i].LastPlaces < trophyRows[j].LastPlaces
		}
		return trophyRows[i].Owner < trophyRows[j].Owner
	})

	sort.Slice(defending, func(i, j int) bool {
		if defending[i].DefenseYear != defending[j].DefenseYear {
			return defending[i].DefenseYear > defending[j].DefenseYear
		}
		return defending[i].Owner < defending[j].Owner
	})

	lore := PlayoffLore{
		TopSeedSeasons:  topSeedSeasons,
		TopSeedTitles:   topSeedTitles,
		TopSeedWinRate:  calculateRatio(topSeedTitles, topSeedSeasons),
		TrophyCase:      trophyRows,
		DefendingChamps: defending,
	}

	cards := make([]HighlightCard, 0, 6)
	var bestNoTitle *OwnerTotal
	for i := range ownerTotals {
		t := &ownerTotals[i]
		if t.Titles == 0 && (bestNoTitle == nil || t.PointsFor > bestNoTitle.PointsFor) {
			bestNoTitle = t
		}
	}
	if bestNoTitle != nil {
		cards = append(cards, HighlightCard{
			Label:     "Most points, no title",
			Value:     bestNoTitle.PointsFor.Float64(),
			ValueText: "points",
			Owner:     bestNoTitle.Owner,
			Detail:    fmt.Sprintf("%d seasons without a ring", bestNoTitle.Seasons),
		})
	}
	if topSeedSeasons > 0 {
		cards = append(cards, HighlightCard{
			Label:     "#1 seed title rate",
			Value:     lore.TopSeedWinRate * 100,
			ValueText: "%",
			Detail:    fmt.Sprintf("%d of %d regular-season #1 seeds won it", topSeedTitles, topSeedSeasons),
		})
	}

	var mostRunner, mostThird, mostLast *TrophyCaseRow
	for i := range trophyRows {
		r := &trophyRows[i]
		if r.RunnerUps > 0 && (mostRunner == nil || r.RunnerUps > mostRunner.RunnerUps || (r.RunnerUps == mostRunner.RunnerUps && r.Owner < mostRunner.Owner)) {
			mostRunner = r
		}
		if r.ThirdPlaces > 0 && (mostThird == nil || r.ThirdPlaces > mostThird.ThirdPlaces || (r.ThirdPlaces == mostThird.ThirdPlaces && r.Owner < mostThird.Owner)) {
			mostThird = r
		}
		if r.LastPlaces > 0 && (mostLast == nil || r.LastPlaces > mostLast.LastPlaces || (r.LastPlaces == mostLast.LastPlaces && r.Owner < mostLast.Owner)) {
			mostLast = r
		}
	}
	if mostRunner != nil {
		cards = append(cards, HighlightCard{
			Label:     "Most runner-ups",
			Value:     float64(mostRunner.RunnerUps),
			ValueText: "finals losses",
			Owner:     mostRunner.Owner,
			Detail:    "2nd-place finishes",
		})
	}
	if mostThird != nil {
		cards = append(cards, HighlightCard{
			Label:     "Most 3rd-place finishes",
			Value:     float64(mostThird.ThirdPlaces),
			ValueText: "bronzes",
			Owner:     mostThird.Owner,
			Detail:    "3rd-place finishes",
		})
	}
	if mostLast != nil {
		cards = append(cards, HighlightCard{
			Label:     "Most last-place finishes",
			Value:     float64(mostLast.LastPlaces),
			ValueText: "last places",
			Owner:     mostLast.Owner,
			Detail:    "Cellar finishes in completed seasons",
		})
	}

	var worstDefense *DefendingChampionResult
	for i := range defending {
		d := &defending[i]
		if worstDefense == nil ||
			d.DefenseFinish > worstDefense.DefenseFinish ||
			(d.DefenseFinish == worstDefense.DefenseFinish && d.DefenseYear > worstDefense.DefenseYear) {
			worstDefense = d
		}
	}
	if worstDefense != nil {
		cards = append(cards, HighlightCard{
			Label:     "Worst title defense",
			Value:     float64(worstDefense.DefenseFinish),
			ValueText: fmt.Sprintf("of %d", worstDefense.TeamCount),
			Owner:     worstDefense.Owner,
			Detail:    fmt.Sprintf("After winning %d, finished #%d in %d", worstDefense.TitleYear, worstDefense.DefenseFinish, worstDefense.DefenseYear),
		})
	}

	lore.Cards = cards
	return lore
}

// RoundLuckWins rounds a luck-wins delta once to one decimal place and normalizes -0.0 to 0.
func RoundLuckWins(v float64) float64 {
	r := math.Round(v*10) / 10
	if r == 0 {
		return 0
	}
	return r
}

// FormatLuckWins formats a luck-wins delta consistently from RoundLuckWins.
func FormatLuckWins(v float64) string {
	r := RoundLuckWins(v)
	if r == 0 {
		return "0.0"
	}
	return fmt.Sprintf("%+.1f", r)
}

// FormatRecordWithTies formats W–L–T when ties > 0, or W–L otherwise.
func FormatRecordWithTies(wins, losses, ties int) string {
	if ties > 0 {
		return fmt.Sprintf("%d–%d–%d", wins, losses, ties)
	}
	return fmt.Sprintf("%d–%d", wins, losses)
}

func buildLuckHighlightCards(rows []OwnerLuckAndStreaks) []HighlightCard {
	if len(rows) == 0 {
		return nil
	}
	cards := make([]HighlightCard, 0, 6)

	luckiest := rows[0]
	unluckiest := rows[len(rows)-1]
	cards = append(cards, HighlightCard{
		Label:        "Luckiest schedule",
		Value:        RoundLuckWins(luckiest.LuckWins),
		ValueDisplay: FormatLuckWins(luckiest.LuckWins),
		ValueText:    "wins vs. expected",
		Owner:        luckiest.Owner,
		Detail:       fmt.Sprintf("Actual %s vs %.1f exp. wins", FormatRecordWithTies(luckiest.ActualWins, luckiest.ActualLosses, luckiest.ActualTies), luckiest.ExpectedWins),
	})
	if len(rows) > 1 {
		cards = append(cards, HighlightCard{
			Label:        "Unluckiest schedule",
			Value:        RoundLuckWins(unluckiest.LuckWins),
			ValueDisplay: FormatLuckWins(unluckiest.LuckWins),
			ValueText:    "wins vs. expected",
			Owner:        unluckiest.Owner,
			Detail:       fmt.Sprintf("Actual %s vs %.1f exp. wins", FormatRecordWithTies(unluckiest.ActualWins, unluckiest.ActualLosses, unluckiest.ActualTies), unluckiest.ExpectedWins),
		})
	}

	bestAP := rows[0]
	for _, r := range rows[1:] {
		if r.AllPlayWinPct > bestAP.AllPlayWinPct ||
			(r.AllPlayWinPct == bestAP.AllPlayWinPct && r.AllPlayWins > bestAP.AllPlayWins) ||
			(r.AllPlayWinPct == bestAP.AllPlayWinPct && r.AllPlayWins == bestAP.AllPlayWins && r.AllPlayTies > bestAP.AllPlayTies) ||
			(r.AllPlayWinPct == bestAP.AllPlayWinPct && r.AllPlayWins == bestAP.AllPlayWins && r.AllPlayTies == bestAP.AllPlayTies && r.Owner < bestAP.Owner) {
			bestAP = r
		}
	}
	cards = append(cards, HighlightCard{
		Label:        "Best All-Play win %",
		Value:        bestAP.AllPlayWinPct * 100,
		ValueDisplay: fmt.Sprintf("%.1f", bestAP.AllPlayWinPct*100),
		ValueText:    "%",
		Owner:        bestAP.Owner,
		Detail:       fmt.Sprintf("%s vs entire league weekly", FormatRecordWithTies(bestAP.AllPlayWins, bestAP.AllPlayLosses, bestAP.AllPlayTies)),
	})

	var bestWinLen, bestLossLen int
	var winLeaders, lossLeaders []OwnerLuckAndStreaks
	var mostVolatile *OwnerLuckAndStreaks
	for i := range rows {
		r := rows[i]
		if r.LongestWinStreak.Length > 0 {
			if r.LongestWinStreak.Length > bestWinLen {
				bestWinLen = r.LongestWinStreak.Length
				winLeaders = []OwnerLuckAndStreaks{r}
			} else if r.LongestWinStreak.Length == bestWinLen {
				winLeaders = append(winLeaders, r)
			}
		}
		if r.LongestLossStreak.Length > 0 {
			if r.LongestLossStreak.Length > bestLossLen {
				bestLossLen = r.LongestLossStreak.Length
				lossLeaders = []OwnerLuckAndStreaks{r}
			} else if r.LongestLossStreak.Length == bestLossLen {
				lossLeaders = append(lossLeaders, r)
			}
		}
		if r.Games >= 2 {
			if mostVolatile == nil ||
				(r.Games >= 5 && mostVolatile.Games < 5) ||
				((r.Games >= 5) == (mostVolatile.Games >= 5) && r.ScoreStdDev > mostVolatile.ScoreStdDev) ||
				((r.Games >= 5) == (mostVolatile.Games >= 5) && r.ScoreStdDev == mostVolatile.ScoreStdDev && r.AvgWeeklyScore > mostVolatile.AvgWeeklyScore) ||
				((r.Games >= 5) == (mostVolatile.Games >= 5) && r.ScoreStdDev == mostVolatile.ScoreStdDev && r.AvgWeeklyScore == mostVolatile.AvgWeeklyScore && r.Owner < mostVolatile.Owner) {
				v := rows[i]
				mostVolatile = &v
			}
		}
	}
	if len(winLeaders) > 0 {
		sort.Slice(winLeaders, func(i, j int) bool { return winLeaders[i].Owner < winLeaders[j].Owner })
		detail := formatStreakSpan(winLeaders[0].LongestWinStreak)
		if len(winLeaders) > 1 {
			others := make([]string, 0, len(winLeaders)-1)
			for _, o := range winLeaders[1:] {
				others = append(others, o.Owner)
			}
			detail = fmt.Sprintf("%s (tied with %s)", detail, strings.Join(others, ", "))
		}
		cards = append(cards, HighlightCard{
			Label:        "Longest win streak",
			Value:        float64(bestWinLen),
			ValueDisplay: strconv.Itoa(bestWinLen),
			ValueText:    "wins",
			Owner:        winLeaders[0].Owner,
			Detail:       detail,
		})
	}
	if len(lossLeaders) > 0 {
		sort.Slice(lossLeaders, func(i, j int) bool { return lossLeaders[i].Owner < lossLeaders[j].Owner })
		detail := formatStreakSpan(lossLeaders[0].LongestLossStreak)
		if len(lossLeaders) > 1 {
			others := make([]string, 0, len(lossLeaders)-1)
			for _, o := range lossLeaders[1:] {
				others = append(others, o.Owner)
			}
			detail = fmt.Sprintf("%s (tied with %s)", detail, strings.Join(others, ", "))
		}
		cards = append(cards, HighlightCard{
			Label:        "Longest losing streak",
			Value:        float64(bestLossLen),
			ValueDisplay: strconv.Itoa(bestLossLen),
			ValueText:    "losses",
			Owner:        lossLeaders[0].Owner,
			Detail:       detail,
		})
	}
	if mostVolatile != nil {
		cards = append(cards, HighlightCard{
			Label:        "Most boom-or-bust",
			Value:        mostVolatile.ScoreStdDev,
			ValueDisplay: fmt.Sprintf("%.1f", mostVolatile.ScoreStdDev),
			ValueText:    "pt std dev",
			Owner:        mostVolatile.Owner,
			Detail:       fmt.Sprintf("%.1f avg pts/week (%d games)", mostVolatile.AvgWeeklyScore, mostVolatile.Games),
		})
	}

	return cards
}

func formatStreakSpan(span StreakSpan) string {
	if span.Length <= 0 {
		return "—"
	}
	if span.YearStart == span.YearEnd && span.WeekStart == span.WeekEnd {
		return fmt.Sprintf("%d Wk %d", span.YearStart, span.WeekStart)
	}
	if span.YearStart == span.YearEnd {
		return fmt.Sprintf("%d Wk %d–%d", span.YearStart, span.WeekStart, span.WeekEnd)
	}
	return fmt.Sprintf("%d Wk %d – %d Wk %d", span.YearStart, span.WeekStart, span.YearEnd, span.WeekEnd)
}

func buildOverviewHighlightCards(records *recordBook, ownerTotals []OwnerTotal) []HighlightCard {
	highlightCards := buildRecordCards(records, map[string]string{
		"highest": "Highest weekly score",
		"lowest":  "Lowest weekly score",
		"blowout": "Biggest blowout",
		"closest": "Closest win",
	})

	if mostWins := findMostWinsLeader(ownerTotals); mostWins != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: "All-time wins leader", Value: float64(mostWins.Wins), ValueText: "wins", Owner: mostWins.Owner, Detail: "All seasons combined"})
	}
	if mostPlayoffs := findMostPlayoffAppearancesLeader(ownerTotals); mostPlayoffs != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: "Most playoff trips", Value: float64(mostPlayoffs.PlayoffAppearances), ValueText: "appearances", Owner: mostPlayoffs.Owner, Detail: "Any winners-bracket participation"})
	}
	if mostPointsFor := findMostPointsForLeader(ownerTotals); mostPointsFor != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: "Most points scored", Value: mostPointsFor.PointsFor.Float64(), ValueText: "points", Owner: mostPointsFor.Owner, Detail: "All seasons combined"})
	}
	if bestAverage := findBestAveragePointsLeader(ownerTotals); bestAverage != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: "Best avg season scoring", Value: bestAverage.AveragePointsFor, ValueText: "points per season", Owner: bestAverage.Owner, Detail: "Average points scored per season played"})
	}
	if mostPointsAgainst := findMostPointsAgainstLeader(ownerTotals); mostPointsAgainst != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: "Most points allowed", Value: mostPointsAgainst.PointsAgainst.Float64(), ValueText: "points", Owner: mostPointsAgainst.Owner, Detail: "All seasons combined"})
	}
	if mostTitles := findMostTitlesLeader(ownerTotals); mostTitles != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: "Most championships", Value: float64(mostTitles.Titles), ValueText: "titles", Owner: mostTitles.Owner, Detail: "Verified championship winners"})
	}

	return highlightCards
}

func buildPlayoffHighlightCards(records *recordBook, playoffOwnerTotals []PlayoffOwnerTotal) []HighlightCard {
	highlightCards := buildRecordCards(records, map[string]string{
		"highest": "Highest playoff score",
		"lowest":  "Lowest playoff score",
		"blowout": "Biggest playoff blowout",
		"closest": "Closest playoff win",
	})

	if mostWins := findMostPlayoffWinsLeader(playoffOwnerTotals); mostWins != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: "Most playoff wins", Value: float64(mostWins.Wins), ValueText: "wins", Owner: mostWins.Owner, Detail: "Winners-bracket games only"})
	}
	if mostTitles := findMostPlayoffTitlesLeader(playoffOwnerTotals); mostTitles != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: "Most postseason titles", Value: float64(mostTitles.Titles), ValueText: "titles", Owner: mostTitles.Owner, Detail: "Verified championship winners"})
	}
	if mostFinals := findMostFinalsAppearancesLeader(playoffOwnerTotals); mostFinals != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: "Most finals appearances", Value: float64(mostFinals.FinalsAppearances), ValueText: "finals", Owner: mostFinals.Owner, Detail: "Championship game appearances"})
	}
	if bestConversion := findBestTitleConversionLeader(playoffOwnerTotals); bestConversion != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: "Best title conversion", Value: bestConversion.TitleConversion * 100, ValueText: "% titles per finals", Owner: bestConversion.Owner, Detail: "Among owners with at least one finals appearance"})
	}

	return highlightCards
}

func buildChampionshipHighlightCards(records *recordBook) []HighlightCard {
	return buildRecordCards(records, map[string]string{
		"highest": "Highest championship score",
		"lowest":  "Lowest championship score",
		"blowout": "Biggest championship blowout",
		"closest": "Closest championship win",
	})
}

func buildRecordCards(records *recordBook, labels map[string]string) []HighlightCard {
	highlightCards := make([]HighlightCard, 0, 6)
	if records.highestScore != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: labels["highest"], Value: records.highestScore.Score.Float64(), ValueText: "points", Owner: records.highestScore.Owner, TeamName: records.highestScore.TeamName, Opponent: records.highestScore.Opponent, Year: records.highestScore.Year, Week: records.highestScore.Week, Detail: records.highestScore.Detail})
	}
	if records.lowestScore != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: labels["lowest"], Value: records.lowestScore.Score.Float64(), ValueText: "points", Owner: records.lowestScore.Owner, TeamName: records.lowestScore.TeamName, Opponent: records.lowestScore.Opponent, Year: records.lowestScore.Year, Week: records.lowestScore.Week, Detail: records.lowestScore.Detail})
	}
	if records.biggestBlowout != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: labels["blowout"], Value: records.biggestBlowout.Margin.Float64(), ValueText: "point margin", Owner: records.biggestBlowout.Owner, TeamName: records.biggestBlowout.TeamName, Opponent: records.biggestBlowout.Opponent, Year: records.biggestBlowout.Year, Week: records.biggestBlowout.Week, Detail: records.biggestBlowout.Detail})
	}
	if records.closestWin != nil {
		highlightCards = append(highlightCards, HighlightCard{Label: labels["closest"], Value: records.closestWin.Margin.Float64(), ValueText: "point margin", Owner: records.closestWin.Owner, TeamName: records.closestWin.TeamName, Opponent: records.closestWin.Opponent, Year: records.closestWin.Year, Week: records.closestWin.Week, Detail: records.closestWin.Detail})
	}
	return highlightCards
}

func findChampionshipMatch(matchups []MatchupInput) *MatchupInput {
	var championship *MatchupInput
	for i := range matchups {
		matchup := &matchups[i]
		if matchup.HomePresent && matchup.AwayPresent && matchup.IsChampionship {
			if championship == nil || matchup.Week > championship.Week {
				championship = matchup
			}
		}
	}
	return championship
}

func collectPlayoffOwners(matchups []MatchupInput) map[string]struct{} {
	playoffOwners := make(map[string]struct{})
	for _, matchup := range matchups {
		if !matchup.IsPlayoff || matchup.MatchupType != "WINNERS_BRACKET" {
			continue
		}
		if matchup.HomePresent {
			for _, owner := range matchup.HomeOwners {
				if owner != "" {
					playoffOwners[owner] = struct{}{}
				}
			}
		}
		if matchup.AwayPresent {
			for _, owner := range matchup.AwayOwners {
				if owner != "" {
					playoffOwners[owner] = struct{}{}
				}
			}
		}
	}

	return playoffOwners
}

func championshipWinner(matchup MatchupInput) (winnerOwners []string, winnerTeam, loserTeam string, winnerScore, loserScore Points) {
	switch matchupResultWinner(matchup) {
	case MatchupWinnerHome:
		return matchup.HomeOwners, matchup.HomeTeamName, matchup.AwayTeamName, matchup.HomeScore, matchup.AwayScore
	case MatchupWinnerAway:
		return matchup.AwayOwners, matchup.AwayTeamName, matchup.HomeTeamName, matchup.AwayScore, matchup.HomeScore
	}
	return nil, "", "", 0, 0
}

func matchupResultWinner(matchup MatchupInput) MatchupWinner {
	if matchup.IsChampionship {
		switch matchup.ChampionshipWinner {
		case MatchupWinnerHome, MatchupWinnerAway:
			return matchup.ChampionshipWinner
		case MatchupWinnerUnknown:
		default:
			return MatchupWinnerUnknown
		}
	}
	if matchup.HomeScore > matchup.AwayScore {
		return MatchupWinnerHome
	}
	if matchup.AwayScore > matchup.HomeScore {
		return MatchupWinnerAway
	}
	return MatchupWinnerUnknown
}

func formatGameType(isPlayoff bool, matchupType string) string {
	if !isPlayoff {
		return "Regular season"
	}
	if matchupType == "WINNERS_BRACKET" {
		return "Playoffs"
	}
	return strings.ReplaceAll(strings.ToLower(matchupType), "_", " ")
}

func findMostWinsLeader(ownerTotals []OwnerTotal) *OwnerTotal {
	if len(ownerTotals) == 0 {
		return nil
	}
	leader := ownerTotals[0]
	return &leader
}

func findMostTitlesLeader(ownerTotals []OwnerTotal) *OwnerTotal {
	if len(ownerTotals) == 0 {
		return nil
	}
	leader := ownerTotals[0]
	for _, total := range ownerTotals[1:] {
		if total.Titles > leader.Titles || (total.Titles == leader.Titles && total.Wins > leader.Wins) {
			leader = total
		}
	}
	return &leader
}

func findMostPlayoffAppearancesLeader(ownerTotals []OwnerTotal) *OwnerTotal {
	if len(ownerTotals) == 0 {
		return nil
	}
	leader := ownerTotals[0]
	for _, total := range ownerTotals[1:] {
		if total.PlayoffAppearances > leader.PlayoffAppearances || (total.PlayoffAppearances == leader.PlayoffAppearances && total.Wins > leader.Wins) {
			leader = total
		}
	}
	return &leader
}

func findMostPointsForLeader(ownerTotals []OwnerTotal) *OwnerTotal {
	if len(ownerTotals) == 0 {
		return nil
	}
	leader := ownerTotals[0]
	for _, total := range ownerTotals[1:] {
		if total.PointsFor > leader.PointsFor || (total.PointsFor == leader.PointsFor && total.WinPct > leader.WinPct) {
			leader = total
		}
	}
	return &leader
}

func findMostPointsAgainstLeader(ownerTotals []OwnerTotal) *OwnerTotal {
	if len(ownerTotals) == 0 {
		return nil
	}
	leader := ownerTotals[0]
	for _, total := range ownerTotals[1:] {
		if total.PointsAgainst > leader.PointsAgainst || (total.PointsAgainst == leader.PointsAgainst && total.Wins < leader.Wins) {
			leader = total
		}
	}
	return &leader
}

func findBestAveragePointsLeader(ownerTotals []OwnerTotal) *OwnerTotal {
	if len(ownerTotals) == 0 {
		return nil
	}
	var leader *OwnerTotal
	for i := range ownerTotals {
		total := ownerTotals[i]
		if total.Seasons == 0 {
			continue
		}
		if leader == nil || total.AveragePointsFor > leader.AveragePointsFor || (total.AveragePointsFor == leader.AveragePointsFor && total.Seasons > leader.Seasons) {
			copyTotal := total
			leader = &copyTotal
		}
	}
	return leader
}

func findMostPlayoffWinsLeader(playoffOwnerTotals []PlayoffOwnerTotal) *PlayoffOwnerTotal {
	if len(playoffOwnerTotals) == 0 {
		return nil
	}
	leader := playoffOwnerTotals[0]
	for _, total := range playoffOwnerTotals[1:] {
		if total.Wins > leader.Wins || (total.Wins == leader.Wins && total.Titles > leader.Titles) {
			leader = total
		}
	}
	return &leader
}

func findMostPlayoffTitlesLeader(playoffOwnerTotals []PlayoffOwnerTotal) *PlayoffOwnerTotal {
	if len(playoffOwnerTotals) == 0 {
		return nil
	}
	leader := playoffOwnerTotals[0]
	for _, total := range playoffOwnerTotals[1:] {
		if total.Titles > leader.Titles || (total.Titles == leader.Titles && total.Wins > leader.Wins) {
			leader = total
		}
	}
	return &leader
}

func findMostFinalsAppearancesLeader(playoffOwnerTotals []PlayoffOwnerTotal) *PlayoffOwnerTotal {
	if len(playoffOwnerTotals) == 0 {
		return nil
	}
	leader := playoffOwnerTotals[0]
	for _, total := range playoffOwnerTotals[1:] {
		if total.FinalsAppearances > leader.FinalsAppearances || (total.FinalsAppearances == leader.FinalsAppearances && total.Titles > leader.Titles) {
			leader = total
		}
	}
	return &leader
}

func findBestTitleConversionLeader(playoffOwnerTotals []PlayoffOwnerTotal) *PlayoffOwnerTotal {
	var leader *PlayoffOwnerTotal
	for i := range playoffOwnerTotals {
		total := playoffOwnerTotals[i]
		if total.FinalsAppearances == 0 {
			continue
		}
		if leader == nil || total.TitleConversion > leader.TitleConversion || (total.TitleConversion == leader.TitleConversion && total.Titles > leader.Titles) {
			copyTotal := total
			leader = &copyTotal
		}
	}
	return leader
}
