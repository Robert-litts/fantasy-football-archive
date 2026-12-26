package templates

import (
	"bytes"
	"context"
	"strings"
	"testing"

	matchupsview "github.com/Robert-litts/fantasy-football-archive/internal/matchupsview"
)

func TestWeekTableAndMatchupLineupsPanel(t *testing.T) {
	t.Run("empty uses colspan 6", func(t *testing.T) {
		var out bytes.Buffer
		if err := WeekTable(nil).Render(context.Background(), &out); err != nil {
			t.Fatalf("render WeekTable: %v", err)
		}
		assertContains(t, out.String(), `colspan="6"`)
	})

	t.Run("sleeper row renders lineups button and container", func(t *testing.T) {
		var out bytes.Buffer
		rows := []matchupsview.MatchupRow{
			{
				LeagueKey:         "sleeper:2001",
				Week:              4,
				HomeTeamName:      "Alpha",
				HomeScore:         "120.00",
				HomeRosterID:      1,
				HomePresent:       true,
				HomeWinner:        true,
				AwayTeamName:      "Beta",
				AwayScore:         "99.00",
				AwayRosterID:      2,
				AwayPresent:       true,
				TypeLabel:         "Regular Season",
				CanInspectLineups: true,
			},
		}
		if err := WeekTable(rows).Render(context.Background(), &out); err != nil {
			t.Fatalf("render WeekTable: %v", err)
		}
		html := out.String()
		assertContains(t, html, "Lineups")
		assertContains(t, html, `/app/fragments/matchups-lineups?id=sleeper%3A2001&amp;week=4&amp;home=1&amp;away=2`)
		assertContains(t, html, `data-lineup-slot="true"`)
	})

	t.Run("lineups panel renders starters bench and message states", func(t *testing.T) {
		var out bytes.Buffer
		data := matchupsview.MatchupLineupsData{
			LeagueName: "Main 2024",
			Season:     2024,
			Week:       4,
			Home: matchupsview.TeamLineup{
				TeamName: "Alpha",
				Owner:    "Alice",
				Score:    "120.00",
				Present:  true,
				Winner:   true,
				Starters: []matchupsview.LineupPlayer{{Name: "Josh Allen", Position: "QB", RosterSlot: "QB", IsStarter: true}},
				Bench:    []matchupsview.LineupPlayer{{Name: "Backup WR", Position: "WR", RosterSlot: "BN", IsStarter: false}},
			},
			Away: matchupsview.TeamLineup{
				TeamName: "Beta",
				Owner:    "Bob",
				Score:    "99.00",
				Present:  true,
				Starters: []matchupsview.LineupPlayer{{Name: "Star RB", Position: "RB", RosterSlot: "RB", IsStarter: true}},
			},
		}
		if err := MatchupLineupsPanel(data).Render(context.Background(), &out); err != nil {
			t.Fatalf("render MatchupLineupsPanel: %v", err)
		}
		html := out.String()
		for _, want := range []string{"Week 4 Lineups", "Alpha", "Josh Allen", "Backup WR", "Star RB", `data-close-lineup-panel="true"`} {
			assertContains(t, html, want)
		}

		var empty bytes.Buffer
		if err := MatchupLineupsPanel(matchupsview.MatchupLineupsData{Week: 4, Message: "Not archived"}).Render(context.Background(), &empty); err != nil {
			t.Fatalf("render MatchupLineupsPanel message: %v", err)
		}
		if !strings.Contains(empty.String(), "Not archived") {
			t.Fatalf("expected message banner, got %s", empty.String())
		}
	})
}
