package templates

import (
	"fmt"
	"math"
	"strconv"

	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
)

type luckBarChartTick struct {
	XStr  string
	Label string
}

type luckBarChartRow struct {
	Owner        string
	BarXStr      string
	BarWStr      string
	ZeroTickXStr string
	ValText      string
	IsPositive   bool
	IsNegative   bool
	IsZero       bool
	LuckSort     string
	AllPlaySort  string
	AvgSort      string
	Tooltip      string
}

type luckBarChartView struct {
	ViewBox        string
	ZeroXStr       string
	Ticks          []luckBarChartTick
	ShowBotTicks   bool
	Rows           []luckBarChartRow
	TickRowViewBox string
}

func buildLuckBarChart(rows []appstats.OwnerLuckAndStreaks) luckBarChartView {
	if len(rows) == 0 {
		return luckBarChartView{}
	}

	const (
		vw        = 720
		plotLeft  = 24.0
		plotRight = 696.0
		plotW     = plotRight - plotLeft
		rowH      = 32
		barH      = 16
		tickH     = 22
	)

	maxAbs := 1.0
	for _, r := range rows {
		if a := math.Abs(appstats.RoundLuckWins(r.LuckWins)); a > maxAbs {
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

	ticks := make([]luckBarChartTick, 0, 7)
	for v := -domain; v <= domain+0.001; v += step {
		x := zeroX + v*scale
		label := "0"
		rounded := math.Round(v*10) / 10
		if rounded > 0 {
			label = fmt.Sprintf("+%g", rounded)
		} else if rounded < 0 {
			label = fmt.Sprintf("%g", rounded)
		}
		ticks = append(ticks, luckBarChartTick{
			XStr:  fmt.Sprintf("%.1f", x),
			Label: label,
		})
	}

	chartRows := make([]luckBarChartRow, 0, len(rows))
	for _, r := range rows {
		rounded := appstats.RoundLuckWins(r.LuckWins)
		isPos := rounded > 0
		isNeg := rounded < 0
		isZero := rounded == 0

		barW := math.Abs(rounded) * scale
		if barW < 2 && !isZero {
			barW = 2
		}

		barX := zeroX
		if isNeg {
			barX = zeroX - barW
		} else if isZero {
			barX = zeroX - 1.5
			barW = 3
		}

		valText := appstats.FormatLuckWins(r.LuckWins)
		rec := appstats.FormatRecordWithTies(r.ActualWins, r.ActualLosses, r.ActualTies)
		chartRows = append(chartRows, luckBarChartRow{
			Owner:        r.Owner,
			BarXStr:      fmt.Sprintf("%.1f", barX),
			BarWStr:      fmt.Sprintf("%.1f", barW),
			ZeroTickXStr: fmt.Sprintf("%.1f", zeroX-1.5),
			ValText:      valText,
			IsPositive:   isPos,
			IsNegative:   isNeg,
			IsZero:       isZero,
			LuckSort:     fmt.Sprintf("%.4f", r.LuckWins),
			AllPlaySort:  fmt.Sprintf("%.6f", r.AllPlayWinPct),
			AvgSort:      fmt.Sprintf("%.4f", r.AvgWeeklyScore),
			Tooltip:      fmt.Sprintf("%s: %s wins vs expected (Actual %s, Exp %.1f)", r.Owner, valText, rec, r.ExpectedWins),
		})
	}

	_ = barH
	return luckBarChartView{
		ViewBox:        fmt.Sprintf("0 0 %d %d", vw, rowH),
		ZeroXStr:       fmt.Sprintf("%.1f", zeroX),
		Ticks:          ticks,
		ShowBotTicks:   len(rows) >= 10,
		Rows:           chartRows,
		TickRowViewBox: fmt.Sprintf("0 0 %d %d", vw, tickH),
	}
}

type dumbbellChartTick struct {
	XStr  string
	Label string
}

type dumbbellChartRow struct {
	Owner       string
	ActualXStr  string
	AllPlayXStr string
	LineX1Str   string
	LineX2Str   string
	IsLucky     bool
	IsNegative  bool
	IsNeutral   bool
	GapText     string
	LuckSort    string
	AllPlaySort string
	AvgSort     string
	Tooltip     string
}

type dumbbellChartView struct {
	ViewBox        string
	TickRowViewBox string
	HasFiftyLine   bool
	FiftyXStr      string
	Ticks          []dumbbellChartTick
	ShowBotTicks   bool
	Rows           []dumbbellChartRow
}

func buildAllPlayDumbbellChart(rows []appstats.OwnerLuckAndStreaks) dumbbellChartView {
	if len(rows) == 0 {
		return dumbbellChartView{}
	}

	sorted := make([]appstats.OwnerLuckAndStreaks, len(rows))
	copy(sorted, rows)
	// Preserve incoming schedule-luck order so both charts align row-for-row on load;
	// the shared sort toolbar switches both charts to All-Play win % or Avg / Wk.

	const (
		vw        = 720
		plotLeft  = 24.0
		plotRight = 696.0
		plotW     = plotRight - plotLeft
		rowH      = 32
		tickH     = 22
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

	ticks := make([]dumbbellChartTick, 0, 11)
	for p := lo; p <= hi+0.001; p += 0.1 {
		ticks = append(ticks, dumbbellChartTick{
			XStr:  fmt.Sprintf("%.1f", xFor(p)),
			Label: fmt.Sprintf("%.0f%%", math.Round(p*100)),
		})
	}

	hasFifty := lo <= 0.501 && hi >= 0.499
	fiftyX := ""
	if hasFifty {
		fiftyX = fmt.Sprintf("%.1f", xFor(0.5))
	}

	chartRows := make([]dumbbellChartRow, 0, len(sorted))
	for _, r := range sorted {
		ax := xFor(r.ActualWinPct)
		ex := xFor(r.AllPlayWinPct)
		x1, x2 := math.Min(ax, ex), math.Max(ax, ex)
		diff := math.Round((r.ActualWinPct-r.AllPlayWinPct)*1000) / 10
		if diff == 0 {
			diff = 0
		}
		isLucky := diff > 0
		isNeg := diff < 0
		isNeutral := diff == 0
		gapText := fmt.Sprintf("%+.1f pp", diff)
		if isNeutral {
			gapText = "0.0 pp"
		}
		chartRows = append(chartRows, dumbbellChartRow{
			Owner:       r.Owner,
			ActualXStr:  fmt.Sprintf("%.1f", ax),
			AllPlayXStr: fmt.Sprintf("%.1f", ex),
			LineX1Str:   fmt.Sprintf("%.1f", x1),
			LineX2Str:   fmt.Sprintf("%.1f", x2),
			IsLucky:     isLucky,
			IsNegative:  isNeg,
			IsNeutral:   isNeutral,
			GapText:     gapText,
			LuckSort:    fmt.Sprintf("%.4f", r.LuckWins),
			AllPlaySort: fmt.Sprintf("%.6f", r.AllPlayWinPct),
			AvgSort:     fmt.Sprintf("%.4f", r.AvgWeeklyScore),
			Tooltip:     fmt.Sprintf("%s: Actual %.1f%% vs All-Play %.1f%% (%s)", r.Owner, r.ActualWinPct*100, r.AllPlayWinPct*100, gapText),
		})
	}

	return dumbbellChartView{
		ViewBox:        fmt.Sprintf("0 0 %d %d", vw, rowH),
		TickRowViewBox: fmt.Sprintf("0 0 %d %d", vw, tickH),
		HasFiftyLine:   hasFifty,
		FiftyXStr:      fiftyX,
		Ticks:          ticks,
		ShowBotTicks:   len(sorted) >= 10,
		Rows:           chartRows,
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
	case maxAbs <= 50:
		return 10
	case maxAbs <= 100:
		return 20
	case maxAbs <= 250:
		return 50
	default:
		return math.Pow(10, math.Floor(math.Log10(maxAbs))-1) * 5
	}
}

func formatLuckDelta(v float64) string {
	return appstats.FormatLuckWins(v)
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
