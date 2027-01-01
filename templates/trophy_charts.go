package templates

import (
	"fmt"
	"sort"
	"strconv"

	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
)

type trophyBarSeg struct {
	XStr      string
	WStr      string
	RectClass string
	Tooltip   string
}

type trophyLedgerRow struct {
	Owner       string
	Titles      int
	RunnerUps   int
	ThirdPlaces int
	Podiums     int
	LastPlaces  int
	BarSegments []trophyBarSeg
}

func buildTrophyLedgerRows(rows []appstats.TrophyCaseRow) []trophyLedgerRow {
	if len(rows) == 0 {
		return nil
	}

	sorted := make([]appstats.TrophyCaseRow, len(rows))
	copy(sorted, rows)
	sort.Slice(sorted, func(i, j int) bool {
		pi := sorted[i].Titles + sorted[i].RunnerUps + sorted[i].ThirdPlaces
		pj := sorted[j].Titles + sorted[j].RunnerUps + sorted[j].ThirdPlaces
		if sorted[i].Titles != sorted[j].Titles {
			return sorted[i].Titles > sorted[j].Titles
		}
		if pi != pj {
			return pi > pj
		}
		if sorted[i].RunnerUps != sorted[j].RunnerUps {
			return sorted[i].RunnerUps > sorted[j].RunnerUps
		}
		if sorted[i].ThirdPlaces != sorted[j].ThirdPlaces {
			return sorted[i].ThirdPlaces > sorted[j].ThirdPlaces
		}
		if sorted[i].LastPlaces != sorted[j].LastPlaces {
			return sorted[i].LastPlaces < sorted[j].LastPlaces
		}
		return sorted[i].Owner < sorted[j].Owner
	})

	maxPodiums := 1
	for _, r := range sorted {
		if p := r.Titles + r.RunnerUps + r.ThirdPlaces; p > maxPodiums {
			maxPodiums = p
		}
	}

	const (
		barW = 240.0
		gap  = 2.0
	)
	scale := barW / float64(maxPodiums)

	out := make([]trophyLedgerRow, 0, len(sorted))
	for _, r := range sorted {
		podiums := r.Titles + r.RunnerUps + r.ThirdPlaces
		parts := []struct {
			count     int
			rectClass string
			label     string
		}{
			{r.Titles, "trophy-seg-gold", "title"},
			{r.RunnerUps, "trophy-seg-silver", "2nd place"},
			{r.ThirdPlaces, "trophy-seg-bronze", "3rd place"},
		}
		segs := make([]trophyBarSeg, 0, 3)
		x := 0.0
		for _, p := range parts {
			if p.count <= 0 {
				continue
			}
			w := float64(p.count) * scale
			segGap := 0.0
			if len(segs) > 0 && w > 4 {
				segGap = gap
			}
			segs = append(segs, trophyBarSeg{
				XStr:      fmt.Sprintf("%.1f", x+segGap),
				WStr:      fmt.Sprintf("%.1f", w-segGap),
				RectClass: p.rectClass,
				Tooltip:   fmt.Sprintf("%s: %d %s", r.Owner, p.count, pluralUnit(p.count, p.label, p.label+"s")),
			})
			x += w
		}
		out = append(out, trophyLedgerRow{
			Owner:       r.Owner,
			Titles:      r.Titles,
			RunnerUps:   r.RunnerUps,
			ThirdPlaces: r.ThirdPlaces,
			Podiums:     podiums,
			LastPlaces:  r.LastPlaces,
			BarSegments: segs,
		})
	}
	return out
}

func pluralUnit(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

func formatDefenseSpan(titleYear, defenseYear int) string {
	return fmt.Sprintf("%d → %d", titleYear, defenseYear)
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
