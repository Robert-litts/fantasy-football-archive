package templates

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
)

type subwayStopView struct {
	Season             int32
	SeasonStr          string
	Provider           archive.Provider
	X                  float64
	Y                  int
	XStr               string
	YStr               string
	StemY2Str          string
	NameYStr           string
	YearYStr           string
	HitXStr            string
	HitYStr            string
	HitWidth           int
	HitWidthStr        string
	HitHeightStr       string
	OwnerLabel         string
	AriaLabel          string
	TabIndexStr        string
	DefaultSelected    bool
	DefaultSelectedStr string
	IsInProgress       bool
	IsInProgressStr    string
}

type jumpOptionView struct {
	SeasonStr string
	Label     string
	Selected  bool
}

type trophyLeaderView struct {
	RankLabel    string
	Label        string
	Owner        string
	Wins         int
	Years        []int32
	YearsLabel   string
	LatestSeason int32
	Linkable     bool
}

type homeTimelineView struct {
	Stops             []subwayStopView
	DefaultSeason     int32
	DefaultSeasonAttr string
	DefaultPos        int
	IsDefaultLast     bool
	FirstSeason       int32
	LastSeason        int32
	TotalSeasons      int
	ViewBox           string
	ViewBoxWidth      int
	ViewBoxHeight     int
	IsCompact         bool
	HasESPN           bool
	HasSleeper        bool
	HasTransition     bool
	HasGapMarker      bool
	ESPNSpan          string
	SleeperSpan       string
	ESPNTrackPath     string
	SleeperTrackPath  string
	GapLine1X1        string
	GapLine1Y1        string
	GapLine1X2        string
	GapLine1Y2        string
	GapLine2X1        string
	GapLine2Y1        string
	GapLine2X2        string
	GapLine2Y2        string
	AriaLabel         string
	SleeperOptions    []jumpOptionView
	ESPNOptions       []jumpOptionView
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}

func sortSeasonsDesc(seasons []archive.SeasonResult) []archive.SeasonResult {
	out := make([]archive.SeasonResult, len(seasons))
	copy(out, seasons)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Season != out[j].Season {
			return out[i].Season > out[j].Season
		}
		if out[i].Provider != out[j].Provider {
			return out[i].Provider > out[j].Provider
		}
		return out[i].LeagueID > out[j].LeagueID
	})
	return out
}

func buildHomeTimelineView(page archive.SeasonResultList) homeTimelineView {
	if len(page.Seasons) == 0 {
		return homeTimelineView{}
	}

	sorted := make([]archive.SeasonResult, len(page.Seasons))
	copy(sorted, page.Seasons)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Season != sorted[j].Season {
			return sorted[i].Season < sorted[j].Season
		}
		if sorted[i].Provider != sorted[j].Provider {
			return sorted[i].Provider < sorted[j].Provider
		}
		return sorted[i].LeagueID < sorted[j].LeagueID
	})

	var espn, sleeper []archive.SeasonResult
	for _, s := range sorted {
		if s.Provider == archive.ProviderSleeper {
			sleeper = append(sleeper, s)
		} else {
			espn = append(espn, s)
		}
	}

	hasESPN := len(espn) > 0
	hasSleeper := len(sleeper) > 0
	hasTransition := hasESPN && hasSleeper
	isCompact := len(sorted) <= 6

	const (
		yHi     = 68
		yLo     = 104
		ySingle = 86
		vh      = 166
	)

	stride := 60
	gap := 104
	if isCompact {
		stride = 112
		gap = 116
	}
	hitW := stride - 2

	firstSeason := sorted[0].Season
	lastSeason := sorted[len(sorted)-1].Season
	defaultSeason := latestCompletedSeason(sorted)
	if defaultSeason == 0 {
		defaultSeason = lastSeason
	}
	defaultPos := len(sorted)
	for i, s := range sorted {
		if s.Season == defaultSeason {
			defaultPos = i + 1
			break
		}
	}
	view := homeTimelineView{
		Stops:             make([]subwayStopView, 0, len(sorted)),
		DefaultSeason:     defaultSeason,
		DefaultSeasonAttr: strconv.Itoa(int(defaultSeason)),
		DefaultPos:        defaultPos,
		IsDefaultLast:     defaultSeason == lastSeason,
		FirstSeason:       firstSeason,
		LastSeason:        lastSeason,
		TotalSeasons:      len(sorted),
		ViewBoxHeight:     vh,
		IsCompact:         isCompact,
		HasESPN:           hasESPN,
		HasSleeper:        hasSleeper,
		HasTransition:     hasTransition,
		AriaLabel:         fmt.Sprintf("Championship timeline from %d to %d", firstSeason, lastSeason),
	}

	if hasESPN {
		if len(espn) > 1 {
			view.ESPNSpan = fmt.Sprintf("%d–%d", espn[0].Season, espn[len(espn)-1].Season)
		} else {
			view.ESPNSpan = strconv.Itoa(int(espn[0].Season))
		}
	}
	if hasSleeper {
		view.SleeperSpan = fmt.Sprintf("%d–present", sleeper[0].Season)
	}

	if hasTransition {
		span := (len(espn)-1)*stride + gap + (len(sleeper)-1)*stride
		fe := 72.0
		vw := int(fe) + span + 72
		if isCompact {
			vw = max(720, span+144)
			fe = float64(vw-span) / 2.0
		}
		le := fe + float64((len(espn)-1)*stride)
		fs := le + float64(gap)
		ls := fs + float64((len(sleeper)-1)*stride)

		if len(espn) == 1 {
			view.ESPNTrackPath = fmt.Sprintf("M%.1f,%d L%.1f,%d", fe-12, yLo, le, yLo)
		} else {
			view.ESPNTrackPath = fmt.Sprintf("M%.1f,%d L%.1f,%d", fe, yLo, le, yLo)
		}

		// Start blue curve cleanly past the last ESPN dot so no blue stub peeks behind it.
		x1, y1 := le+18.0, float64(yLo)
		x2, y2 := fs-18.0, float64(yHi)
		vx, vy := x2-x1, y2-y1
		length := math.Hypot(vx, vy)
		ux, uy := vx/length, vy/length
		d := 12.0
		view.SleeperTrackPath = fmt.Sprintf(
			"M%.2f,%d L%.2f,%.0f Q%.2f,%.0f %.2f,%.2f L%.2f,%.2f Q%.2f,%.0f %.2f,%.0f L%.2f,%d",
			le+6.0, yLo,
			x1-d, y1,
			x1, y1, x1+d*ux, y1+d*uy,
			x2-d*ux, y2-d*uy,
			x2, y2, x2+d, y2,
			ls, yHi,
		)

		if sleeper[0].Season-espn[len(espn)-1].Season > 1 {
			mx := (x1 + x2) / 2.0
			my := (y1 + y2) / 2.0
			view.HasGapMarker = true
			view.GapLine1X1 = fmt.Sprintf("%.2f", mx-5)
			view.GapLine1Y1 = fmt.Sprintf("%.2f", my+7)
			view.GapLine1X2 = fmt.Sprintf("%.2f", mx+1)
			view.GapLine1Y2 = fmt.Sprintf("%.2f", my-7)
			view.GapLine2X1 = fmt.Sprintf("%.2f", mx+2)
			view.GapLine2Y1 = fmt.Sprintf("%.2f", my+7)
			view.GapLine2X2 = fmt.Sprintf("%.2f", mx+8)
			view.GapLine2Y2 = fmt.Sprintf("%.2f", my-7)
		}

		for i, s := range espn {
			x := fe + float64(i*stride)
			above := (len(espn)-1-i)%2 == 1
			view.Stops = append(view.Stops, newSubwayStopView(s, x, yLo, above, hitW, defaultSeason))
		}
		for i, s := range sleeper {
			x := fs + float64(i*stride)
			above := i%2 == 0
			view.Stops = append(view.Stops, newSubwayStopView(s, x, yHi, above, hitW, defaultSeason))
		}
		view.ViewBoxWidth = vw
	} else {
		span := (len(sorted) - 1) * stride
		firstX := 72.0
		vw := int(firstX) + span + 72
		if isCompact {
			vw = max(720, span+144)
			firstX = float64(vw-span) / 2.0
		}
		lastX := firstX + float64(span)
		trackPath := fmt.Sprintf("M%.1f,%d L%.1f,%d", firstX, ySingle, lastX, ySingle)
		if len(sorted) == 1 {
			trackPath = fmt.Sprintf("M%.1f,%d L%.1f,%d", firstX-18, ySingle, lastX+18, ySingle)
		}
		if hasSleeper {
			view.SleeperTrackPath = trackPath
		} else {
			view.ESPNTrackPath = trackPath
		}
		for i, s := range sorted {
			x := firstX + float64(i*stride)
			above := i%2 == 0
			view.Stops = append(view.Stops, newSubwayStopView(s, x, ySingle, above, hitW, defaultSeason))
		}
		view.ViewBoxWidth = vw
	}

	view.ViewBox = fmt.Sprintf("0 0 %d %d", view.ViewBoxWidth, view.ViewBoxHeight)

	for i := len(sleeper) - 1; i >= 0; i-- {
		s := sleeper[i]
		view.SleeperOptions = append(view.SleeperOptions, jumpOptionView{
			SeasonStr: strconv.Itoa(int(s.Season)),
			Label:     fmt.Sprintf("%d · %s", s.Season, stopDisplayLabel(s, 14)),
			Selected:  s.Season == defaultSeason,
		})
	}
	for i := len(espn) - 1; i >= 0; i-- {
		s := espn[i]
		view.ESPNOptions = append(view.ESPNOptions, jumpOptionView{
			SeasonStr: strconv.Itoa(int(s.Season)),
			Label:     fmt.Sprintf("%d · %s", s.Season, stopDisplayLabel(s, 14)),
			Selected:  s.Season == defaultSeason,
		})
	}

	return view
}

func latestCompletedSeason(seasons []archive.SeasonResult) int32 {
	var best int32
	for _, s := range seasons {
		if s.InProgress {
			continue
		}
		if s.Season > best {
			best = s.Season
		}
	}
	return best
}

func inProgressStatusLabel(s archive.SeasonResult) string {
	switch strings.ToLower(strings.TrimSpace(s.Status)) {
	case "pre_draft":
		return "Pre-Draft"
	case "drafting":
		return "Drafting"
	}
	if s.CurrentWeek > 0 {
		return fmt.Sprintf("Week %d · In Progress", s.CurrentWeek)
	}
	if s.TotalWeeks > 0 && s.LastCompletedWeek >= s.TotalWeeks {
		return "Awaiting Finalization"
	}
	return "In Progress"
}

func completedWeeksLinkLabel(s archive.SeasonResult) string {
	if s.LastCompletedWeek == 1 {
		return "Week 1 completed"
	}
	if s.LastCompletedWeek > 1 {
		return fmt.Sprintf("Weeks 1–%d completed", s.LastCompletedWeek)
	}
	return ""
}

func upcomingWeeksRangeLabel(s archive.SeasonResult) string {
	if s.TotalWeeks <= 0 {
		return ""
	}
	start := s.LastCompletedWeek + 1
	if s.CurrentWeek >= start {
		start = s.CurrentWeek + 1
	}
	if start < 1 {
		start = 1
	}
	if start > s.TotalWeeks {
		return ""
	}
	if start == s.TotalWeeks {
		return fmt.Sprintf("Week %d · TBD", start)
	}
	return fmt.Sprintf("Weeks %d–%d · TBD", start, s.TotalWeeks)
}

func stopDisplayLabel(s archive.SeasonResult, maxRunes int) string {
	if s.InProgress {
		switch strings.ToLower(strings.TrimSpace(s.Status)) {
		case "pre_draft", "drafting":
			return "TBD"
		}
		return "Live"
	}
	owner := strings.TrimSpace(s.ChampionOwner)
	if owner != "" {
		if strings.Contains(owner, ",") {
			parts := strings.Split(owner, ",")
			shortParts := make([]string, 0, len(parts))
			for _, part := range parts {
				fields := strings.Fields(strings.TrimSpace(part))
				if len(fields) > 0 {
					shortParts = append(shortParts, fields[0])
				}
			}
			if len(shortParts) > 0 {
				return truncateRunes(strings.Join(shortParts, " & "), maxRunes)
			}
		}
		return truncateRunes(owner, maxRunes)
	}
	champ := strings.TrimSpace(s.Champion)
	if champ != "" {
		return truncateRunes(champ, maxRunes)
	}
	return "TBD"
}

func newSubwayStopView(s archive.SeasonResult, x float64, y int, above bool, hitW int, defaultSeason int32) subwayStopView {
	labelText := stopDisplayLabel(s, 12)
	var ariaLabel string
	if s.InProgress {
		ariaLabel = fmt.Sprintf("%d %s season: %s", s.Season, providerTitleLabel(s.Provider), inProgressStatusLabel(s))
	} else {
		fullOwner := strings.TrimSpace(s.ChampionOwner)
		if fullOwner == "" {
			fullOwner = strings.TrimSpace(s.Champion)
		}
		if fullOwner == "" {
			fullOwner = "Champion not recorded"
		}
		ariaLabel = fmt.Sprintf("%d %s champion: %s", s.Season, providerTitleLabel(s.Provider), fullOwner)
	}

	var stemY2, nameY, yrY, hitY, hitH int
	if above {
		stemY2 = y - 19
		nameY = y - 25
		yrY = y - 38
		hitY = y - 48
		hitH = 60
	} else {
		stemY2 = y + 19
		nameY = y + 32
		yrY = y + 45
		hitY = y - 12
		hitH = 64
	}

	seasonStr := strconv.Itoa(int(s.Season))
	isDefault := s.Season == defaultSeason
	tabIdx := "-1"
	if isDefault {
		tabIdx = "0"
	}

	return subwayStopView{
		Season:             s.Season,
		SeasonStr:          seasonStr,
		Provider:           s.Provider,
		X:                  x,
		Y:                  y,
		XStr:               fmt.Sprintf("%.1f", x),
		YStr:               strconv.Itoa(y),
		StemY2Str:          strconv.Itoa(stemY2),
		NameYStr:           strconv.Itoa(nameY),
		YearYStr:           strconv.Itoa(yrY),
		HitXStr:            fmt.Sprintf("%.1f", x-float64(hitW)/2.0),
		HitYStr:            strconv.Itoa(hitY),
		HitWidth:           hitW,
		HitWidthStr:        strconv.Itoa(hitW),
		HitHeightStr:       strconv.Itoa(hitH),
		OwnerLabel:         labelText,
		AriaLabel:          ariaLabel,
		TabIndexStr:        tabIdx,
		DefaultSelected:    isDefault,
		DefaultSelectedStr: boolAttr(isDefault),
		IsInProgress:       s.InProgress,
		IsInProgressStr:    boolAttr(s.InProgress),
	}
}

func buildTrophyLeaders(seasons []archive.SeasonResult) []trophyLeaderView {
	counts := make(map[string]*trophyLeaderView)

	addLeader := func(key, label, owner string, season int32, linkable bool) {
		entry, ok := counts[key]
		if !ok {
			counts[key] = &trophyLeaderView{
				Label:        label,
				Owner:        owner,
				Wins:         1,
				Years:        []int32{season},
				LatestSeason: season,
				Linkable:     linkable,
			}
			return
		}
		for _, yr := range entry.Years {
			if yr == season {
				return
			}
		}
		entry.Wins++
		entry.Years = append(entry.Years, season)
		if season > entry.LatestSeason {
			entry.LatestSeason = season
			entry.Label = label
			entry.Owner = owner
		}
	}

	for _, s := range seasons {
		if s.InProgress {
			continue
		}
		owner := strings.TrimSpace(s.ChampionOwner)
		champ := strings.TrimSpace(s.Champion)
		if owner == "" && champ == "" {
			continue
		}

		if owner != "" {
			for _, part := range splitOwnerNames(owner) {
				addLeader("owner:"+strings.ToLower(part), part, part, s.Season, true)
			}
			continue
		}
		addLeader("team:"+strings.ToLower(champ), champ, "", s.Season, false)
	}

	leaders := make([]trophyLeaderView, 0, len(counts))
	for _, entry := range counts {
		sort.Slice(entry.Years, func(i, j int) bool { return entry.Years[i] < entry.Years[j] })
		shortYears := make([]string, len(entry.Years))
		for i, y := range entry.Years {
			shortYears[i] = shortYear(y)
		}
		entry.YearsLabel = strings.Join(shortYears, ", ")
		leaders = append(leaders, *entry)
	}
	sort.Slice(leaders, func(i, j int) bool {
		if leaders[i].Wins != leaders[j].Wins {
			return leaders[i].Wins > leaders[j].Wins
		}
		if leaders[i].LatestSeason != leaders[j].LatestSeason {
			return leaders[i].LatestSeason > leaders[j].LatestSeason
		}
		return strings.ToLower(leaders[i].Label) < strings.ToLower(leaders[j].Label)
	})

	for i := range leaders {
		firstIdx := i
		for firstIdx > 0 && leaders[firstIdx-1].Wins == leaders[i].Wins {
			firstIdx--
		}
		isTie := (i > 0 && leaders[i-1].Wins == leaders[i].Wins) ||
			(i+1 < len(leaders) && leaders[i+1].Wins == leaders[i].Wins)
		if isTie {
			leaders[i].RankLabel = fmt.Sprintf("T-%d", firstIdx+1)
		} else {
			leaders[i].RankLabel = strconv.Itoa(firstIdx + 1)
		}
	}

	return leaders
}

func shortYear(y int32) string {
	return fmt.Sprintf("'%02d", y%100)
}

func providerTitleLabel(p archive.Provider) string {
	if p == archive.ProviderSleeper {
		return "Sleeper"
	}
	return "ESPN"
}

func formatRecord(wins, losses, ties int32) string {
	if ties > 0 {
		return fmt.Sprintf("%d–%d–%d", wins, losses, ties)
	}
	return fmt.Sprintf("%d–%d", wins, losses)
}

func formatSeasonSummary(s archive.SeasonResult) string {
	prov := providerTitleLabel(s.Provider)
	if s.InProgress {
		return fmt.Sprintf("%d %s season: %s.", s.Season, prov, inProgressStatusLabel(s))
	}
	champ := strings.TrimSpace(s.ChampionOwner)
	if champ == "" {
		champ = strings.TrimSpace(s.Champion)
	}
	if champ == "" {
		return fmt.Sprintf("%d %s season record unavailable.", s.Season, prov)
	}
	if s.HasChampionshipScore && strings.TrimSpace(s.RunnerUp) != "" {
		return fmt.Sprintf("%d %s champion %s defeated %s %s to %s.", s.Season, prov, champ, s.RunnerUp, s.ChampionScore, s.RunnerUpScore)
	}
	if strings.TrimSpace(s.RunnerUp) != "" {
		return fmt.Sprintf("%d %s champion %s defeated %s.", s.Season, prov, champ, s.RunnerUp)
	}
	return fmt.Sprintf("%d %s champion %s.", s.Season, prov, champ)
}

func pluralize(n int, singular, plural string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, singular)
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func boolAttr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func finalPanelClass(isDefault bool) string {
	if isDefault {
		return "final-panel"
	}
	return "final-panel hidden"
}

func emptyArchiveClass(isEmpty bool) string {
	if isEmpty {
		return "empty-archive"
	}
	return "empty-archive hidden"
}
