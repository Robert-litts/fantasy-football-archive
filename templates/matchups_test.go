package templates

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	matchupsview "github.com/Robert-litts/fantasy-football-archive/internal/matchupsview"
)

func TestWeekTableAndMatchupLineupsPanel(t *testing.T) {
	t.Run("empty shows notice without inline style", func(t *testing.T) {
		var out bytes.Buffer
		if err := WeekTable(nil).Render(context.Background(), &out); err != nil {
			t.Fatalf("render WeekTable: %v", err)
		}
		assertContains(t, out.String(), "No matchups found for this week.")
		if strings.Contains(strings.ToLower(out.String()), `style="`) {
			t.Fatalf("WeekTable must not emit inline style")
		}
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
		for _, want := range []string{"Week 4 Lineups", "Alpha", "Josh Allen", "Backup WR", "Star RB", `data-close-lineup-panel="true"`, `href="/app/stats/owners/Alice"`, `href="/app/stats/owners/Bob"`} {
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

func TestPlayoffBracketsTemplateAndTab(t *testing.T) {
	t.Run("sleeper matchups content includes playoff bracket tab", func(t *testing.T) {
		var out bytes.Buffer
		page := matchupsview.PageData{
			SelectedLeague:    archive.LeagueSummary{Provider: archive.ProviderSleeper, ID: 2001, Season: 2024, Name: "Main 2024"},
			SelectedLeagueKey: "sleeper:2001",
			ActiveView:        "bracket",
			Weeks:             []matchupsview.WeekTab{{Week: 15, IsPlayoff: true}},
			Brackets: matchupsview.PlayoffBracketsData{
				Available: true,
				Winners: []matchupsview.BracketRound{
					{
						RoundNum: 1,
						Label:    "Finals",
						Matchups: []matchupsview.BracketMatchupCard{
							{
								MatchupID:      1,
								Placement:      1,
								PlacementLabel: "Championship",
								IsChampionship: true,
								Slot1TeamName:  "Alpha",
								Slot1Owner:     "Alice",
								Slot1Score:     "130.00",
								Slot1Winner:    true,
								Slot2TeamName:  "Beta",
								Slot2Owner:     "Bob",
								Slot2Score:     "110.00",
								Week:           17,
							},
						},
					},
				},
				Consolation: []matchupsview.BracketRound{
					{
						RoundNum: 1,
						Label:    "Round 1",
						Matchups: []matchupsview.BracketMatchupCard{
							{MatchupID: 2, Slot1TeamName: "Gamma", Slot2TeamName: "Delta"},
						},
					},
				},
			},
		}
		if err := MatchupsContent(page).Render(context.Background(), &out); err != nil {
			t.Fatalf("render MatchupsContent: %v", err)
		}
		html := out.String()
		for _, want := range []string{"Playoff Bracket", "/app/fragments/matchups-bracket?id=sleeper%3A2001", "Winners Bracket", "Consolation Bracket", "Championship", "Alpha", "130.00", "Wk 17", "Gamma", `href="/app/stats/owners/Alice"`, `/app/teams?id=sleeper%3A2001`, `/app/drafts?id=sleeper%3A2001`} {
			assertContains(t, html, want)
		}
	})

	t.Run("toilet bowl renders distinct warning styling instead of winner highlight", func(t *testing.T) {
		var out bytes.Buffer
		err := PlayoffBrackets(matchupsview.PlayoffBracketsData{
			Available:    true,
			IsToiletBowl: true,
			Consolation: []matchupsview.BracketRound{
				{
					RoundNum: 1,
					Label:    "Round 1",
					Matchups: []matchupsview.BracketMatchupCard{
						{MatchupID: 1, Slot1TeamName: "Low", Slot1Score: "90.00", Slot1Winner: true, Slot2TeamName: "High", Slot2Score: "130.00"},
					},
				},
				{
					RoundNum: 2,
					Label:    "Round 2",
					Matchups: []matchupsview.BracketMatchupCard{
						{MatchupID: 3, Placement: 1, PlacementLabel: "Toilet Bowl (Last Place)", Slot1TeamName: "Worst", Slot1Score: "55.00", Slot1Winner: true, Slot2TeamName: "Safe", Slot2Score: "120.00"},
						{MatchupID: 4, Placement: 3, PlacementLabel: "3rd-to-Last", Slot1TeamName: "C", Slot2TeamName: "D"},
					},
				},
			},
		}).Render(context.Background(), &out)
		if err != nil {
			t.Fatalf("render PlayoffBrackets toilet bowl: %v", err)
		}
		html := out.String()
		for _, want := range []string{"Toilet Bowl (Losers Bracket)", "Lower-scoring teams advance toward last place.", "Toilet Bowl (Last Place)", "3rd-to-Last", "Advances", "Last Place", "is-toilet-advance"} {
			assertContains(t, html, want)
		}
		if strings.Contains(html, "is-bracket-winner") {
			t.Fatalf("toilet bowl should not render standard bracket winner highlight: %s", html)
		}
		if strings.Contains(strings.ToLower(html), `style="`) {
			t.Fatalf("PlayoffBrackets must not emit inline style attributes")
		}
	})

	t.Run("unavailable message rendered cleanly", func(t *testing.T) {
		var out bytes.Buffer
		err := PlayoffBrackets(matchupsview.PlayoffBracketsData{Available: false, Message: "No bracket archived"}).Render(context.Background(), &out)
		if err != nil {
			t.Fatalf("render PlayoffBrackets: %v", err)
		}
		assertContains(t, out.String(), "No bracket archived")
	})
}
