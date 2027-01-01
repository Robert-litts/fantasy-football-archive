package templates

import (
	"fmt"
	"math"
	"net/url"
	"strconv"

	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
)

func compareOwnersURL(ownerA, ownerB string) string {
	v := url.Values{}
	if ownerA != "" {
		v.Set("a", ownerA)
	}
	if ownerB != "" {
		v.Set("b", ownerB)
	}
	if encoded := v.Encode(); encoded != "" {
		return "/app/stats/compare?" + encoded
	}
	return "/app/stats/compare"
}

type tugBarSegment struct {
	XStr       string
	WStr       string
	Label      string
	LabelXStr  string
	ShowLabel  bool
	RectClass  string
	LabelClass string
	Tooltip    string
	ShowCrown  bool
	CrownCount int
	CrownXStr  string
}

type tugBarView struct {
	ViewBox      string
	AriaLabel    string
	Segments     []tugBarSegment
	Dividers     []string
	CenterLines  []string
	SideAXStr    string
	SideAWStr    string
	SideBXStr    string
	SideBWStr    string
	HasPlayoffs  bool
	HasChamps    bool
	PlayoffLabel string
	ChampLabel   string
}

func buildSeriesTugBar(ownerA, ownerB string, winsA, playoffWinsA, champWinsA, ties, winsB, playoffWinsB, champWinsB int) tugBarView {
	const (
		vw      = 640.0
		sideGap = 6.0
	)
	if playoffWinsA > winsA {
		playoffWinsA = winsA
	}
	if playoffWinsB > winsB {
		playoffWinsB = winsB
	}
	if champWinsA > playoffWinsA {
		champWinsA = playoffWinsA
	}
	if champWinsB > playoffWinsB {
		champWinsB = playoffWinsB
	}
	regA := winsA - playoffWinsA
	regB := winsB - playoffWinsB
	total := winsA + ties + winsB

	ariaLabel := fmt.Sprintf(
		"%s %s (%s, %s), %s %s (%s, %s)",
		ownerA, pluralize(winsA, "win", "wins"),
		pluralize(playoffWinsA, "playoff win", "playoff wins"),
		pluralize(champWinsA, "championship", "championships"),
		ownerB, pluralize(winsB, "win", "wins"),
		pluralize(playoffWinsB, "playoff win", "playoff wins"),
		pluralize(champWinsB, "championship", "championships"),
	)

	if total <= 0 {
		return tugBarView{
			ViewBox:   "0 0 640 50",
			AriaLabel: "No meetings recorded",
			Segments: []tugBarSegment{{
				XStr:      "0",
				WStr:      "640",
				RectClass: "tug-seg-tie",
				Tooltip:   "No meetings recorded",
			}},
		}
	}

	numGaps := 0
	if winsA > 0 && (ties > 0 || winsB > 0) {
		numGaps++
	}
	if ties > 0 && winsB > 0 {
		numGaps++
	}
	availW := vw - float64(numGaps)*sideGap

	type rawSeg struct {
		count      int
		fullSuffix string
		rectClass  string
		labelClass string
		tooltip    string
		champCount int
		group      int // 0=A, 1=tie, 2=B
	}
	specs := []rawSeg{
		{regA, " reg", "tug-seg-a", "tug-label-on-light", fmt.Sprintf("%s: %s", ownerA, pluralize(regA, "regular-season win", "regular-season wins")), 0, 0},
		{playoffWinsA, " PO", "tug-seg-po", "tug-label-on-light", fmt.Sprintf("%s: %s (%s)", ownerA, pluralize(playoffWinsA, "playoff win", "playoff wins"), pluralize(champWinsA, "championship", "championships")), champWinsA, 0},
		{ties, " tie", "tug-seg-tie", "tug-label-on-dark", pluralize(ties, "tied meeting", "tied meetings"), 0, 1},
		{playoffWinsB, " PO", "tug-seg-po", "tug-label-on-light", fmt.Sprintf("%s: %s (%s)", ownerB, pluralize(playoffWinsB, "playoff win", "playoff wins"), pluralize(champWinsB, "championship", "championships")), champWinsB, 2},
		{regB, " reg", "tug-seg-b", "tug-label-on-light", fmt.Sprintf("%s: %s", ownerB, pluralize(regB, "regular-season win", "regular-season wins")), 0, 2},
	}

	segs := make([]tugBarSegment, 0, len(specs))
	dividers := make([]string, 0, 4)
	centerLines := make([]string, 0, 2)
	var (
		x          float64
		prevGroup  = -1
		sideAEnd   float64
		sideBStart = -1.0
	)
	for _, s := range specs {
		if s.count <= 0 {
			continue
		}
		if prevGroup != -1 {
			if s.group != prevGroup {
				centerLines = append(centerLines, fmt.Sprintf("%.1f", x+sideGap/2))
				x += sideGap
			} else {
				dividers = append(dividers, fmt.Sprintf("%.1f", x))
			}
		}
		w := (float64(s.count) / float64(total)) * availW
		if x+w > vw {
			w = vw - x
		}
		if s.group == 0 {
			sideAEnd = x + w
		}
		if s.group == 2 && sideBStart < 0 {
			sideBStart = x
		}
		label := ""
		show := false
		if w >= 48 {
			label = strconv.Itoa(s.count) + s.fullSuffix
			show = true
		} else if w >= 18 {
			label = strconv.Itoa(s.count)
			show = true
		}
		segs = append(segs, tugBarSegment{
			XStr:       fmt.Sprintf("%.1f", x),
			WStr:       fmt.Sprintf("%.1f", w),
			Label:      label,
			LabelXStr:  fmt.Sprintf("%.1f", x+w/2),
			ShowLabel:  show,
			RectClass:  s.rectClass,
			LabelClass: s.labelClass,
			Tooltip:    s.tooltip,
			ShowCrown:  s.champCount > 0,
			CrownCount: s.champCount,
			CrownXStr:  fmt.Sprintf("%.1f", x+w/2),
		})
		x += w
		prevGroup = s.group
	}

	hasPO := playoffWinsA > 0 || playoffWinsB > 0
	hasChamps := champWinsA > 0 || champWinsB > 0
	poLabel := ""
	if hasPO {
		poLabel = fmt.Sprintf("Playoff wins (%s %d–%d %s)", ownerA, playoffWinsA, playoffWinsB, ownerB)
	}
	champLabel := ""
	if hasChamps {
		word := "Championship"
		if champWinsA+champWinsB > 1 {
			word = "Championships"
		}
		champLabel = fmt.Sprintf("%s (%s %d–%d %s)", word, ownerA, champWinsA, champWinsB, ownerB)
	}

	sideBW := 0.0
	if sideBStart >= 0 {
		sideBW = vw - sideBStart
	}

	return tugBarView{
		ViewBox:      "0 0 640 50",
		AriaLabel:    ariaLabel,
		Segments:     segs,
		Dividers:     dividers,
		CenterLines:  centerLines,
		SideAXStr:    "0",
		SideAWStr:    fmt.Sprintf("%.1f", sideAEnd),
		SideBXStr:    fmt.Sprintf("%.1f", math.Max(0, sideBStart)),
		SideBWStr:    fmt.Sprintf("%.1f", math.Max(0, sideBW)),
		HasPlayoffs:  hasPO,
		HasChamps:    hasChamps,
		PlayoffLabel: poLabel,
		ChampLabel:   champLabel,
	}
}

type marginStemTick struct {
	YStr  string
	Label string
}

type marginStemNode struct {
	XStr      string
	DotYStr   string
	StemY2Str string
	LabelYStr string
	YearLabel string
	ShowYear  bool
	IsWinA    bool
	IsWinB    bool
	IsPlayoff bool
	Tooltip   string
}

type marginStemChartView struct {
	ViewBox string
	MidYStr string
	LeftPad string
	RightX  string
	Ticks   []marginStemTick
	Nodes   []marginStemNode
}

func buildMarginStemChart(comp appstats.RivalryComparison) marginStemChartView {
	if len(comp.Meetings) == 0 {
		return marginStemChartView{}
	}

	const (
		leftPad    = 44.0
		rightPad   = 24.0
		topPad     = 26.0
		halfH      = 78.0
		botPad     = 30.0
		minYearGap = 44.0
	)
	n := len(comp.Meetings)
	minPlotW := 620.0
	stepX := 44.0
	if n > 1 && float64(n)*stepX > minPlotW {
		minPlotW = float64(n) * stepX
	} else if n > 0 {
		stepX = minPlotW / float64(n)
	}
	vw := leftPad + minPlotW + rightPad
	midY := topPad + halfH
	vh := midY + halfH + botPad

	maxAbs := 15.0
	for _, m := range comp.Meetings {
		a := math.Abs(m.Margin.Float64())
		if a > maxAbs {
			maxAbs = a
		}
	}
	tickStep := 20.0
	if maxAbs <= 30 {
		tickStep = 10
	} else if maxAbs <= 60 {
		tickStep = 20
	} else {
		tickStep = 30
	}
	domain := math.Ceil(maxAbs/tickStep) * tickStep
	scale := (halfH - 8) / domain

	ticks := []marginStemTick{
		{YStr: fmt.Sprintf("%.1f", midY-domain*scale), Label: fmt.Sprintf("%g", domain)},
		{YStr: fmt.Sprintf("%.1f", midY), Label: "0"},
		{YStr: fmt.Sprintf("%.1f", midY+domain*scale), Label: fmt.Sprintf("%g", domain)},
	}

	nodes := make([]marginStemNode, 0, n)
	lastYear := -1
	lastYearX := -1e9
	for i, m := range comp.Meetings {
		x := leftPad + (float64(i)+0.5)*stepX
		if n <= 4 {
			groupW := float64(n) * 90.0
			groupStart := leftPad + (minPlotW-groupW)/2.0
			x = groupStart + (float64(i)+0.5)*90.0
		}
		margin := m.Margin.Float64()
		dotY := midY - margin*scale
		showYear := m.Year != lastYear && (x-lastYearX) >= minYearGap
		if showYear {
			lastYear = m.Year
			lastYearX = x
		} else if m.Year != lastYear {
			lastYear = m.Year
		}
		tag := "Reg"
		if m.IsPlayoff {
			tag = "Playoffs"
		}
		winnerText := "Tie"
		if m.Winner != "" {
			winnerText = fmt.Sprintf("%s won by %.2f", m.Winner, math.Abs(margin))
		}
		nodes = append(nodes, marginStemNode{
			XStr:      fmt.Sprintf("%.1f", x),
			DotYStr:   fmt.Sprintf("%.1f", dotY),
			StemY2Str: fmt.Sprintf("%.1f", dotY),
			LabelYStr: fmt.Sprintf("%.1f", midY+halfH+18),
			YearLabel: strconv.Itoa(m.Year),
			ShowYear:  showYear,
			IsWinA:    m.Winner == comp.OwnerA,
			IsWinB:    m.Winner == comp.OwnerB,
			IsPlayoff: m.IsPlayoff,
			Tooltip:   fmt.Sprintf("%d Wk %d (%s): %s %s – %s %s (%s)", m.Year, m.Week, tag, comp.OwnerA, m.ScoreA.String(), m.ScoreB.String(), comp.OwnerB, winnerText),
		})
	}

	return marginStemChartView{
		ViewBox: fmt.Sprintf("0 0 %.0f %.0f", vw, vh),
		MidYStr: fmt.Sprintf("%.1f", midY),
		LeftPad: fmt.Sprintf("%.1f", leftPad),
		RightX:  fmt.Sprintf("%.1f", vw-rightPad),
		Ticks:   ticks,
		Nodes:   nodes,
	}
}

type taleOfTapeRow struct {
	Label   string
	TextA   string
	TextB   string
	LeadA   bool
	LeadB   bool
	BarAX   string
	BarAW   string
	BarBW   string
	ViewBox string
}

func buildTaleOfTapeRows(comp appstats.RivalryComparison) []taleOfTapeRow {
	makeRow := func(label string, valA, valB float64, textA, textB string) taleOfTapeRow {
		const trackW = 116.0
		maxVal := math.Max(math.Abs(valA), math.Abs(valB))
		wA, wB := 0.0, 0.0
		if maxVal > 0 {
			wA = (math.Max(0, valA) / maxVal) * trackW
			wB = (math.Max(0, valB) / maxVal) * trackW
		}
		return taleOfTapeRow{
			Label:   label,
			TextA:   textA,
			TextB:   textB,
			LeadA:   valA > valB+1e-6,
			LeadB:   valB > valA+1e-6,
			BarAX:   fmt.Sprintf("%.1f", trackW-wA),
			BarAW:   fmt.Sprintf("%.1f", wA),
			BarBW:   fmt.Sprintf("%.1f", wB),
			ViewBox: "0 0 240 12",
		}
	}

	rows := []taleOfTapeRow{
		makeRow("Series Avg Pts", comp.AvgScoreA, comp.AvgScoreB, statsNumFmt(comp.AvgScoreA), statsNumFmt(comp.AvgScoreB)),
		makeRow("All-Time Win %", comp.ProfileA.Summary.WinPct*100, comp.ProfileB.Summary.WinPct*100, fmt.Sprintf("%.1f%%", comp.ProfileA.Summary.WinPct*100), fmt.Sprintf("%.1f%%", comp.ProfileB.Summary.WinPct*100)),
		makeRow("Championships", float64(comp.ProfileA.Summary.Titles), float64(comp.ProfileB.Summary.Titles), strconv.Itoa(comp.ProfileA.Summary.Titles), strconv.Itoa(comp.ProfileB.Summary.Titles)),
		makeRow("Playoff Trips", float64(comp.ProfileA.Summary.PlayoffAppearances), float64(comp.ProfileB.Summary.PlayoffAppearances), strconv.Itoa(comp.ProfileA.Summary.PlayoffAppearances), strconv.Itoa(comp.ProfileB.Summary.PlayoffAppearances)),
	}
	if comp.ProfileA.LuckAndStreaks != nil && comp.ProfileB.LuckAndStreaks != nil {
		la, lb := comp.ProfileA.LuckAndStreaks, comp.ProfileB.LuckAndStreaks
		rows = append(rows,
			makeRow("All-Play Win %", la.AllPlayWinPct*100, lb.AllPlayWinPct*100, fmt.Sprintf("%.1f%%", la.AllPlayWinPct*100), fmt.Sprintf("%.1f%%", lb.AllPlayWinPct*100)),
			makeRow("Career Avg / Wk", la.AvgWeeklyScore, lb.AvgWeeklyScore, statsNumFmt(la.AvgWeeklyScore), statsNumFmt(lb.AvgWeeklyScore)),
		)
	}
	return rows
}

func statsNumFmt(v float64) string {
	return strconv.FormatFloat(v, 'f', 1, 64)
}

func reverseMeetings(in []appstats.HeadToHeadGame) []appstats.HeadToHeadGame {
	out := make([]appstats.HeadToHeadGame, len(in))
	for i := range in {
		out[len(in)-1-i] = in[i]
	}
	return out
}

func formatMeetingMargin(m appstats.HeadToHeadGame) string {
	if m.Winner == "" {
		return "Tie"
	}
	diff := m.Margin.Float64()
	if diff < 0 {
		diff = -diff
	}
	return fmt.Sprintf("%.2f", diff)
}
