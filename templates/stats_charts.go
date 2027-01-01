package templates

import (
	"fmt"
	"math"
	"sort"
	"strconv"

	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
)

type luckBarChartTick struct {
	XStr  string
	Label string
}

type luckBarChartRow struct {
	Owner      string
	ShortOwner string
	RowYStr    string
	LabelYStr  string
	BarXStr    string
	BarYStr    string
	BarWStr    string
	ValXStr    string
	ValAnchor  string
	ValText    string
	IsPositive bool
	IsZero     bool
	Tooltip    string
}

type luckBarChartView struct {
	ViewBox       string
	PlotTopStr    string
	PlotBottomStr string
	ZeroXStr      string
	TickYStr      string
	Ticks         []luckBarChartTick
	Rows          []luckBarChartRow
	RowHeight     int
}

func buildLuckBarChart(rows []appstats.OwnerLuckAndStreaks) luckBarChartView {
	if len(rows) == 0 {
		return luckBarChartView{}
	}

	const (
		vw        = 760
		labelW    = 152
		rightPad  = 54
		plotLeft  = float64(labelW)
		plotRight = float64(vw - rightPad)
		plotW     = plotRight - plotLeft
		topPad    = 28
		rowH      = 30
		barH      = 16
		botPad    = 14
	)

	maxAbs := 1.0
	for _, r := range rows {
		if a := math.Abs(r.LuckWins); a > maxAbs {
			maxAbs = a
		}
	}
	step := niceLuckStep(maxAbs)
	domain := math.Ceil(maxAbs/step) * step
	if domain < step {
		domain = step
	}
	zeroX := plotLeft + plotW/2.0
	scale := (plotW / 2.0) / domain
	plotTop := topPad
	plotBottom := topPad + len(rows)*rowH
	vh := plotBottom + botPad

	ticks := make([]luckBarChartTick, 0, 5)
	for v := -domain; v <= domain+0.001; v += step {
		x := zeroX + v*scale
		label := "0"
		if v > 0.001 {
			label = fmt.Sprintf("+%g", math.Round(v*10)/10)
		} else if v < -0.001 {
			label = fmt.Sprintf("%g", math.Round(v*10)/10)
		}
		ticks = append(ticks, luckBarChartTick{
			XStr:  fmt.Sprintf("%.1f", x),
			Label: label,
		})
	}

	chartRows := make([]luckBarChartRow, 0, len(rows))
	for i, r := range rows {
		yTop := topPad + i*rowH
		barY := yTop + (rowH-barH)/2
		labelY := yTop + rowH/2 + 4
		barW := math.Abs(r.LuckWins) * scale
		if barW < 1 && math.Abs(r.LuckWins) > 0.01 {
			barW = 1
		}
		isPos := r.LuckWins > 0.005
		isZero := math.Abs(r.LuckWins) <= 0.005

		var barX, valX float64
		var valAnchor string
		if r.LuckWins >= 0 {
			barX = zeroX
			valX = zeroX + barW + 6
			valAnchor = "start"
		} else {
			barX = zeroX - barW
			valX = barX - 6
			valAnchor = "end"
		}

		valText := formatLuckDelta(r.LuckWins)
		chartRows = append(chartRows, luckBarChartRow{
			Owner:      r.Owner,
			ShortOwner: truncateRunes(r.Owner, 18),
			RowYStr:    strconv.Itoa(yTop + rowH),
			LabelYStr:  strconv.Itoa(labelY),
			BarXStr:    fmt.Sprintf("%.1f", barX),
			BarYStr:    strconv.Itoa(barY),
			BarWStr:    fmt.Sprintf("%.1f", barW),
			ValXStr:    fmt.Sprintf("%.1f", valX),
			ValAnchor:  valAnchor,
			ValText:    valText,
			IsPositive: isPos,
			IsZero:     isZero,
			Tooltip:    fmt.Sprintf("%s: %s wins vs expected (Actual %d–%d, Exp %.1f)", r.Owner, valText, r.ActualWins, r.ActualLosses, r.ExpectedWins),
		})
	}

	return luckBarChartView{
		ViewBox:       fmt.Sprintf("0 0 %d %d", vw, vh),
		PlotTopStr:    strconv.Itoa(plotTop),
		PlotBottomStr: strconv.Itoa(plotBottom),
		ZeroXStr:      fmt.Sprintf("%.1f", zeroX),
		TickYStr:      strconv.Itoa(plotTop - 10),
		Ticks:         ticks,
		Rows:          chartRows,
		RowHeight:     rowH,
	}
}

type dumbbellChartTick struct {
	XStr  string
	Label string
}

type dumbbellChartRow struct {
	Owner      string
	ShortOwner string
	RowYStr    string
	MidYStr    string
	LabelYStr  string
	ActualXStr string
	AllPlayXStr string
	LineX1Str  string
	LineX2Str  string
	IsLucky    bool
	IsNeutral  bool
	GapText    string
	GapXStr    string
	Tooltip    string
}

type dumbbellChartView struct {
	ViewBox       string
	PlotTopStr    string
	PlotBottomStr string
	TickYStr      string
	Ticks         []dumbbellChartTick
	Rows          []dumbbellChartRow
}

func buildAllPlayDumbbellChart(rows []appstats.OwnerLuckAndStreaks) dumbbellChartView {
	if len(rows) == 0 {
		return dumbbellChartView{}
	}

	sorted := make([]appstats.OwnerLuckAndStreaks, len(rows))
	copy(sorted, rows)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].AllPlayWinPct != sorted[j].AllPlayWinPct {
			return sorted[i].AllPlayWinPct > sorted[j].AllPlayWinPct
		}
		return sorted[i].Owner < sorted[j].Owner
	})

	const (
		vw        = 760
		labelW    = 152
		rightPad  = 78
		plotLeft  = float64(labelW)
		plotRight = float64(vw - rightPad)
		plotW     = plotRight - plotLeft
		topPad    = 28
		rowH      = 30
		botPad    = 14
	)

	minPct, maxPct := 1.0, 0.0
	for _, r := range sorted {
		for _, p := range []float64{r.ActualWinPct, r.AllPlayWinPct} {
			if p < minPct {
				minPct = p
			}
			if p > maxPct {
				maxPct = p
			}
		}
	}
	lo := math.Floor((minPct-0.04)*10) / 10
	hi := math.Ceil((maxPct+0.04)*10) / 10
	if lo < 0 {
		lo = 0
	}
	if hi > 1 {
		hi = 1
	}
	if hi-lo < 0.2 {
		lo = math.Max(0, math.Floor((minPct-0.1)*10)/10)
		hi = math.Min(1, math.Ceil((maxPct+0.1)*10)/10)
	}
	if hi <= lo {
		lo, hi = 0, 1
	}
	xFor := func(pct float64) float64 {
		return plotLeft + ((pct-lo)/(hi-lo))*plotW
	}

	plotTop := topPad
	plotBottom := topPad + len(sorted)*rowH
	vh := plotBottom + botPad

	ticks := make([]dumbbellChartTick, 0, 6)
	for p := lo; p <= hi+0.001; p += 0.1 {
		ticks = append(ticks, dumbbellChartTick{
			XStr:  fmt.Sprintf("%.1f", xFor(p)),
			Label: fmt.Sprintf("%.0f%%", math.Round(p*100)),
		})
	}

	chartRows := make([]dumbbellChartRow, 0, len(sorted))
	for i, r := range sorted {
		yTop := topPad + i*rowH
		midY := yTop + rowH/2
		ax := xFor(r.ActualWinPct)
		ex := xFor(r.AllPlayWinPct)
		x1, x2 := math.Min(ax, ex), math.Max(ax, ex)
		diff := (r.ActualWinPct - r.AllPlayWinPct) * 100
		isLucky := diff > 0.05
		isNeutral := math.Abs(diff) <= 0.05
		gapText := fmt.Sprintf("%+.1f%%", diff)
		if isNeutral {
			gapText = "0.0%"
		}
		chartRows = append(chartRows, dumbbellChartRow{
			Owner:       r.Owner,
			ShortOwner:  truncateRunes(r.Owner, 18),
			RowYStr:     strconv.Itoa(yTop + rowH),
			MidYStr:     strconv.Itoa(midY),
			LabelYStr:   strconv.Itoa(midY + 4),
			ActualXStr:  fmt.Sprintf("%.1f", ax),
			AllPlayXStr: fmt.Sprintf("%.1f", ex),
			LineX1Str:   fmt.Sprintf("%.1f", x1),
			LineX2Str:   fmt.Sprintf("%.1f", x2),
			IsLucky:     isLucky,
			IsNeutral:   isNeutral,
			GapText:     gapText,
			GapXStr:     fmt.Sprintf("%.1f", plotRight+12),
			Tooltip:     fmt.Sprintf("%s: Actual %.1f%% vs All-Play %.1f%% (%s)", r.Owner, r.ActualWinPct*100, r.AllPlayWinPct*100, gapText),
		})
	}

	return dumbbellChartView{
		ViewBox:       fmt.Sprintf("0 0 %d %d", vw, vh),
		PlotTopStr:    strconv.Itoa(plotTop),
		PlotBottomStr: strconv.Itoa(plotBottom),
		TickYStr:      strconv.Itoa(plotTop - 10),
		Ticks:         ticks,
		Rows:          chartRows,
	}
}

func niceLuckStep(maxAbs float64) float64 {
	switch {
	case maxAbs <= 2:
		return 0.5
	case maxAbs <= 5:
		return 1
	case maxAbs <= 10:
		return 2
	case maxAbs <= 20:
		return 5
	default:
		return 10
	}
}

func formatLuckDelta(v float64) string {
	if math.Abs(v) < 0.05 {
		return "0.0"
	}
	return fmt.Sprintf("%+.1f", v)
}

func formatStreakShort(s appstats.StreakSpan) string {
	if s.Length <= 0 {
		return "—"
	}
	return strconv.Itoa(s.Length)
}

func formatStreakTooltip(s appstats.StreakSpan) string {
	if s.Length <= 0 {
		return ""
	}
	if s.YearStart == s.YearEnd && s.WeekStart == s.WeekEnd {
		return fmt.Sprintf("%d Wk %d", s.YearStart, s.WeekStart)
	}
	if s.YearStart == s.YearEnd {
		return fmt.Sprintf("%d Wk %d–%d", s.YearStart, s.WeekStart, s.WeekEnd)
	}
	return fmt.Sprintf("%d Wk %d – %d Wk %d", s.YearStart, s.WeekStart, s.YearEnd, s.WeekEnd)
}

func formatCurrentStreak(streakType string, length int) string {
	if streakType == "" || length <= 0 {
		return "—"
	}
	return streakType + strconv.Itoa(length)
}
