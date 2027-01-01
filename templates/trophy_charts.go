package templates

import (
	"fmt"
	"strconv"

	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
)

type trophyChartSeg struct {
	XStr      string
	WStr      string
	RectClass string
	Tooltip   string
	ShowCount bool
	CountText string
	CountXStr string
	TextClass string
}

type trophyChartRow struct {
	Owner      string
	ShortOwner string
	RowYStr    string
	LabelYStr  string
	TotalText  string
	Segments   []trophyChartSeg
}

type trophyCaseChartView struct {
	ViewBox   string
	RightXStr string
	Rows      []trophyChartRow
}

func buildTrophyCaseChart(rows []appstats.TrophyCaseRow) trophyCaseChartView {
	if len(rows) == 0 {
		return trophyCaseChartView{}
	}

	const (
		vw       = 700.0
		labelW   = 152.0
		rightPad = 48.0
		plotW    = vw - labelW - rightPad
		topPad   = 12
		rowH     = 30
		barH     = 16
		botPad   = 12
	)

	maxTotal := 1
	for _, r := range rows {
		if r.Total > maxTotal {
			maxTotal = r.Total
		}
	}
	scale := plotW / float64(maxTotal)

	chartRows := make([]trophyChartRow, 0, len(rows))
	for i, r := range rows {
		yTop := topPad + i*rowH
		barY := yTop + (rowH-barH)/2
		labelY := yTop + rowH/2 + 4

		type raw struct {
			count     int
			rectClass string
			textClass string
			label     string
		}
		parts := []raw{
			{r.Titles, "trophy-seg-gold", "tug-label-po", "title"},
			{r.RunnerUps, "trophy-seg-silver", "tug-label-po", "runner-up"},
			{r.ThirdPlaces, "trophy-seg-bronze", "tug-label-dark", "3rd place"},
			{r.LastPlaces, "trophy-seg-last", "tug-label-dark", "last place"},
		}

		segs := make([]trophyChartSeg, 0, 4)
		x := labelW
		for _, p := range parts {
			if p.count <= 0 {
				continue
			}
			w := float64(p.count) * scale
			gap := 0.0
			if len(segs) > 0 && w > 3 {
				gap = 2.0
			}
			segs = append(segs, trophyChartSeg{
				XStr:      fmt.Sprintf("%.1f", x+gap),
				WStr:      fmt.Sprintf("%.1f", w-gap),
				RectClass: p.rectClass,
				Tooltip:   fmt.Sprintf("%s: %d %s", r.Owner, p.count, p.label),
				ShowCount: (w - gap) >= 18,
				CountText: strconv.Itoa(p.count),
				CountXStr: fmt.Sprintf("%.1f", x+gap+(w-gap)/2),
				TextClass: p.textClass,
			})
			x += w
		}
		_ = barY
		chartRows = append(chartRows, trophyChartRow{
			Owner:      r.Owner,
			ShortOwner: truncateRunes(r.Owner, 18),
			RowYStr:    strconv.Itoa(yTop + rowH),
			LabelYStr:  strconv.Itoa(labelY),
			TotalText:  fmt.Sprintf("%d", r.Total),
			Segments:   segs,
		})
	}

	vh := topPad + len(rows)*rowH + botPad
	return trophyCaseChartView{
		ViewBox:   fmt.Sprintf("0 0 %.0f %d", vw, vh),
		RightXStr: fmt.Sprintf("%.0f", vw-10),
		Rows:      chartRows,
	}
}

func ordinalFinish(rank int) string {
	if rank <= 0 {
		return "—"
	}
	if rank%100 >= 11 && rank%100 <= 13 {
		return strconv.Itoa(rank) + "th"
	}
	switch rank % 10 {
	case 1:
		return strconv.Itoa(rank) + "st"
	case 2:
		return strconv.Itoa(rank) + "nd"
	case 3:
		return strconv.Itoa(rank) + "rd"
	default:
		return strconv.Itoa(rank) + "th"
	}
}
