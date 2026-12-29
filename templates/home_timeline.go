package templates

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
)

type subwayStopView struct {
	Season             int32
	SeasonStr          string
	Provider           archive.Provider
	X                  int
	Y                  int
	XStr               string
	YStr               string
	YearYStr           string
	OwnerLabel         string
	LabelTransform     string
	AriaLabel          string
	IsTransferHub      bool
	DefaultSelected    bool
	DefaultSelectedStr string
}

type trophyLeaderView struct {
	Label        string
	Owner        string
	Wins         int
	LatestSeason int32
	Linkable     bool
}

type homeTimelineView struct {
	Stops                []subwayStopView
	DefaultSeason        int32
	DefaultSeasonAttr    string
	ViewBox              string
	ViewBoxWidth         int
	ViewBoxHeight        int
	HasESPN              bool
	HasSleeper           bool
	HasTransition        bool
	ESPNTrackPath        string
	SleeperTrackPath     string
	TransferAccentPath   string
	ESPNSpurPath         string
	ESPNSpurBumperX      string
	ESPNSpurY1           string
	ESPNSpurY2           string
	ESPNSpurLabelX       string
	ESPNSpurLabelY       string
	TransferBadgeX       string
	TransferBadgeY       string
	TransferBadgeTextX   string
	TransferBadgeTextY   string
	LeftBulletX          string
	LeftBulletY          string
	LeftBulletTextY      string
	LeftBulletLabel      string
	LeftBulletIsSleeper  bool
	RightBulletX         string
	RightBulletY         string
	RightBulletTextY     string
	RightBulletLabel     string
	RightBulletIsSleeper bool
	GridY1               string
	GridY2               string
	GridY3               string
	GridMaxX             string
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
	defaultSeason := sorted[len(sorted)-1].Season

	espnCount := 0
	sleeperCount := 0
	for _, s := range sorted {
		if s.Provider == archive.ProviderSleeper {
			sleeperCount++
		} else {
			espnCount++
		}
	}

	hasESPN := espnCount > 0
	hasSleeper := sleeperCount > 0
	hasTransition := hasESPN && hasSleeper

	const (
		leftPad       = 44
		stride        = 52
		transferGap   = 84
		yLower        = 148
		yUpper        = 112
		ySingle       = 134
		viewBoxHeight = 200
	)

	view := homeTimelineView{
		Stops:             make([]subwayStopView, 0, len(sorted)),
		DefaultSeason:     defaultSeason,
		DefaultSeasonAttr: strconv.Itoa(int(defaultSeason)),
		ViewBoxHeight:     viewBoxHeight,
		HasESPN:           hasESPN,
		HasSleeper:        hasSleeper,
		HasTransition:     hasTransition,
		GridY1:            "48",
		GridY2:            "100",
		GridY3:            strconv.Itoa(yLower),
	}

	var (
		firstESPNX        int
		lastESPNX         int
		firstSleeperX     int
		lastSleeperX      int
		lastESPNStopIndex = -1
		maxRightX         int
	)

	if hasTransition {
		espnIdx := 0
		sleeperIdx := 0
		firstESPNX = leftPad
		lastESPNX = leftPad + (espnCount-1)*stride
		firstSleeperX = lastESPNX + transferGap

		for i, s := range sorted {
			var x, y int
			if s.Provider == archive.ProviderSleeper {
				x = firstSleeperX + sleeperIdx*stride
				y = yUpper
				lastSleeperX = x
				sleeperIdx++
			} else {
				x = leftPad + espnIdx*stride
				y = yLower
				lastESPNStopIndex = i
				espnIdx++
			}
			view.Stops = append(view.Stops, newSubwayStopView(s, x, y, defaultSeason, false))
		}
		if lastESPNStopIndex >= 0 {
			view.Stops[lastESPNStopIndex].IsTransferHub = true
		}

		if espnCount == 1 {
			view.ESPNTrackPath = fmt.Sprintf("M%d,%d L%d,%d", firstESPNX-12, yLower, lastESPNX, yLower)
		} else {
			view.ESPNTrackPath = fmt.Sprintf("M%d,%d L%d,%d", firstESPNX, yLower, lastESPNX, yLower)
		}

		view.ESPNSpurPath = fmt.Sprintf("M%d,%d L%d,%d", lastESPNX+8, yLower, lastESPNX+112, yLower)
		view.ESPNSpurBumperX = strconv.Itoa(lastESPNX + 114)
		view.ESPNSpurY1 = strconv.Itoa(yLower - 7)
		view.ESPNSpurY2 = strconv.Itoa(yLower + 7)
		view.ESPNSpurLabelX = strconv.Itoa(lastESPNX + 122)
		view.ESPNSpurLabelY = fmt.Sprintf("%.1f", float64(yLower)+3.5)

		bendPath := fmt.Sprintf(
			"M%d,%d L%d,%d Q%d,%d %d,%d L%d,%d Q%d,%d %d,%d",
			lastESPNX, yLower,
			lastESPNX+18, yLower,
			lastESPNX+28, yLower, lastESPNX+35, yLower-7,
			firstSleeperX-22, yUpper+7,
			firstSleeperX-15, yUpper, firstSleeperX-5, yUpper,
		)
		view.TransferAccentPath = bendPath
		view.SleeperTrackPath = fmt.Sprintf("%s L%d,%d", bendPath, lastSleeperX, yUpper)

		view.TransferBadgeX = strconv.Itoa(lastESPNX - 52)
		view.TransferBadgeY = strconv.Itoa(yLower + 28)
		view.TransferBadgeTextX = strconv.Itoa(lastESPNX)
		view.TransferBadgeTextY = fmt.Sprintf("%.1f", float64(yLower)+38.5)

		view.LeftBulletX = strconv.Itoa(firstESPNX - 24)
		view.LeftBulletY = strconv.Itoa(yLower)
		view.LeftBulletTextY = fmt.Sprintf("%.1f", float64(yLower)+3.5)
		view.LeftBulletLabel = "E"
		view.LeftBulletIsSleeper = false

		view.RightBulletX = strconv.Itoa(lastSleeperX + 26)
		view.RightBulletY = strconv.Itoa(yUpper)
		view.RightBulletTextY = fmt.Sprintf("%.1f", float64(yUpper)+3.5)
		view.RightBulletLabel = "S"
		view.RightBulletIsSleeper = true

		maxRightX = max(lastSleeperX+130, lastESPNX+230)
	} else {
		firstX := leftPad
		lastX := leftPad + (len(sorted)-1)*stride
		for i, s := range sorted {
			x := leftPad + i*stride
			view.Stops = append(view.Stops, newSubwayStopView(s, x, ySingle, defaultSeason, false))
		}

		var trackPath string
		if len(sorted) == 1 {
			trackPath = fmt.Sprintf("M%d,%d L%d,%d", firstX-12, ySingle, lastX+12, ySingle)
		} else {
			trackPath = fmt.Sprintf("M%d,%d L%d,%d", firstX, ySingle, lastX, ySingle)
		}

		if hasSleeper {
			view.SleeperTrackPath = trackPath
			view.LeftBulletLabel = "S"
			view.LeftBulletIsSleeper = true
			view.RightBulletLabel = "S"
			view.RightBulletIsSleeper = true
		} else {
			view.ESPNTrackPath = trackPath
			view.LeftBulletLabel = "E"
			view.LeftBulletIsSleeper = false
			view.RightBulletLabel = "E"
			view.RightBulletIsSleeper = false
		}

		view.LeftBulletX = strconv.Itoa(firstX - 24)
		view.LeftBulletY = strconv.Itoa(ySingle)
		view.LeftBulletTextY = fmt.Sprintf("%.1f", float64(ySingle)+3.5)

		view.RightBulletX = strconv.Itoa(lastX + 26)
		view.RightBulletY = strconv.Itoa(ySingle)
		view.RightBulletTextY = fmt.Sprintf("%.1f", float64(ySingle)+3.5)

		maxRightX = lastX + 130
	}

	view.ViewBoxWidth = max(640, maxRightX)
	view.ViewBox = fmt.Sprintf("0 0 %d %d", view.ViewBoxWidth, viewBoxHeight)
	view.GridMaxX = strconv.Itoa(view.ViewBoxWidth)

	return view
}

func newSubwayStopView(s archive.SeasonResult, x, y int, defaultSeason int32, isTransferHub bool) subwayStopView {
	ownerLabel := strings.TrimSpace(s.ChampionOwner)
	if ownerLabel == "" {
		ownerLabel = strings.TrimSpace(s.Champion)
	}
	if ownerLabel == "" {
		ownerLabel = "TBD"
	}
	ownerLabel = truncateRunes(ownerLabel, 20)

	seasonStr := strconv.Itoa(int(s.Season))
	isDefault := s.Season == defaultSeason

	return subwayStopView{
		Season:             s.Season,
		SeasonStr:          seasonStr,
		Provider:           s.Provider,
		X:                  x,
		Y:                  y,
		XStr:               strconv.Itoa(x),
		YStr:               strconv.Itoa(y),
		YearYStr:           strconv.Itoa(y + 21),
		OwnerLabel:         ownerLabel,
		LabelTransform:     fmt.Sprintf("translate(%d, %d) rotate(-45)", x+2, y-14),
		AriaLabel:          fmt.Sprintf("%d season champion: %s", s.Season, ownerLabel),
		IsTransferHub:      isTransferHub,
		DefaultSelected:    isDefault,
		DefaultSelectedStr: boolAttr(isDefault),
	}
}

func buildTrophyLeaders(seasons []archive.SeasonResult) []trophyLeaderView {
	type tally struct {
		view trophyLeaderView
	}
	counts := make(map[string]*tally)

	for _, s := range seasons {
		owner := strings.TrimSpace(s.ChampionOwner)
		champ := strings.TrimSpace(s.Champion)
		if owner == "" && champ == "" {
			continue
		}

		label := owner
		linkable := true
		if label == "" {
			label = champ
			linkable = false
		}

		key := strings.ToLower(label)
		if linkable {
			key = "owner:" + key
		} else {
			key = "team:" + key
		}

		entry, ok := counts[key]
		if !ok {
			counts[key] = &tally{
				view: trophyLeaderView{
					Label:        label,
					Owner:        owner,
					Wins:         1,
					LatestSeason: s.Season,
					Linkable:     linkable,
				},
			}
			continue
		}
		entry.view.Wins++
		if s.Season > entry.view.LatestSeason {
			entry.view.LatestSeason = s.Season
			entry.view.Label = label
			entry.view.Owner = owner
		}
	}

	leaders := make([]trophyLeaderView, 0, len(counts))
	for _, entry := range counts {
		leaders = append(leaders, entry.view)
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
	return leaders
}

func providerUpperLabel(p archive.Provider) string {
	if p == archive.ProviderSleeper {
		return "SLEEPER"
	}
	return "ESPN"
}

func boolAttr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func homeReadoutClass(isDefault bool) string {
	base := "subway-readout-bar flex flex-col gap-3 px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-5"
	if !isDefault {
		return base + " hidden"
	}
	return base
}
