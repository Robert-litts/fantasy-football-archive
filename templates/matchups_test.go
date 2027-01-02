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
		for _, want := range []string{"Week 4 Lineups", "Alpha vs Beta", "Alpha", "Josh Allen", "Backup WR", "Star RB", `data-close-lineup-panel="true"`, `href="/app/stats/owners/Alice"`, `href="/app/stats/owners/Bob"`} {
			assertContains(t, html, want)
		}

		var singleOut bytes.Buffer
		singleData := data
		singleData.Away.Present = false
		singleData.Away.TeamName = "BYE"
		if err := MatchupLineupsPanel(singleData).Render(context.Background(), &singleOut); err != nil {
			t.Fatalf("render single-team MatchupLineupsPanel: %v", err)
		}
		if strings.Contains(singleOut.String(), "Alpha vs BYE") {
			t.Fatalf("single-team lineup header must not pair a placeholder opponent: %s", singleOut.String())
		}

		var champOut bytes.Buffer
		champData := data
		champData.IsChampionship = true
		champData.Home.Starters[0].ESPNID = "4040715"
		if err := MatchupLineupsPanel(champData).Render(context.Background(), &champOut); err != nil {
			t.Fatalf("render champ MatchupLineupsPanel: %v", err)
		}
		champHTML := champOut.String()
		assertContains(t, champHTML, `<span class="enamel-tag is-gold">Champion</span>`)
		assertContains(t, champHTML, `href="/app/players?player=espn%3A4040715"`)

		var liveOut bytes.Buffer
		liveData := data
		liveData.IsInProgress = true
		liveData.Home.Starters = append(liveData.Home.Starters, matchupsview.LineupPlayer{Name: "Mystery Player", Position: "", RosterSlot: "FLEX", IsStarter: true})
		if err := MatchupLineupsPanel(liveData).Render(context.Background(), &liveOut); err != nil {
			t.Fatalf("render live MatchupLineupsPanel: %v", err)
		}
		liveHTML := liveOut.String()
		assertContains(t, liveHTML, `<span class="enamel-tag is-live">In Progress</span>`)
		assertContains(t, liveHTML, `In-progress snapshot`)
		assertContains(t, liveHTML, `title="Position not recorded"`)
		assertContains(t, liveHTML, `<span class="sr-only">Position not recorded</span>`)
		assertContains(t, liveHTML, `class="expand-panel-foot"`)
		if count := strings.Count(liveHTML, `data-close-lineup-panel="true"`); count != 1 {
			t.Fatalf("expected exactly 1 Hide button in lineup panel footer, got %d", count)
		}
		if strings.Contains(liveHTML, `>Win</span>`) {
			t.Fatalf("in-progress lineup panel must not render Win badge: %s", liveHTML)
		}

		var liveOverlayOut bytes.Buffer
		liveOverlayData := data
		liveOverlayData.IsInProgress = true
		liveOverlayData.IsLiveSnapshot = true
		liveOverlayData.LiveUpdatedLabel = "3:14 PM EST"
		if err := MatchupLineupsPanel(liveOverlayData).Render(context.Background(), &liveOverlayOut); err != nil {
			t.Fatalf("render live overlay MatchupLineupsPanel: %v", err)
		}
		assertContains(t, liveOverlayOut.String(), "Live snapshot via Sleeper · updated 3:14 PM EST")
		if strings.Contains(strings.ToLower(liveOverlayOut.String()), `style="`) {
			t.Fatal("live overlay lineup panel must not emit inline styles")
		}

		var liveWeekOut bytes.Buffer
		if err := WeekTableView(matchupsview.WeekViewData{
			LeagueKey:        "sleeper:5001",
			ActiveWeek:       15,
			LiveUpdatedLabel: "3:14 PM EST",
			Matchups:         []matchupsview.MatchupRow{{LeagueKey: "sleeper:5001", Week: 15, HomeTeamName: "A", HomePresent: true, AwayTeamName: "B", AwayPresent: true, IsInProgress: true, TypeLabel: "Regular Season"}},
		}).Render(context.Background(), &liveWeekOut); err != nil {
			t.Fatalf("render live WeekTableView: %v", err)
		}
		assertContains(t, liveWeekOut.String(), "Live scores via Sleeper · updated 3:14 PM EST")
		if strings.Contains(strings.ToLower(liveWeekOut.String()), `style="`) {
			t.Fatal("live WeekTableView must not emit inline styles")
		}

		var empty bytes.Buffer
		if err := MatchupLineupsPanel(matchupsview.MatchupLineupsData{Week: 4, Message: "Not archived"}).Render(context.Background(), &empty); err != nil {
			t.Fatalf("render MatchupLineupsPanel message: %v", err)
		}
		if !strings.Contains(empty.String(), "Not archived") {
			t.Fatalf("expected message banner, got %s", empty.String())
		}

		var unscoredOut bytes.Buffer
		if err := MatchupLineupsPanel(data).Render(context.Background(), &unscoredOut); err != nil {
			t.Fatalf("render unscored MatchupLineupsPanel: %v", err)
		}
		assertContains(t, unscoredOut.String(), "Per-player scores are not archived for this week yet.")

		var scoredOut bytes.Buffer
		scoredData := matchupsview.MatchupLineupsData{
			LeagueName:         "Main 2025",
			Season:             2025,
			Week:               17,
			IsChampionship:     true,
			HasAnyPlayerScores: true,
			Home: matchupsview.TeamLineup{
				TeamName:             "Alpha",
				Owner:                "Alice",
				Score:                "43.50",
				Present:              true,
				Winner:               true,
				HasStarterPoints:     true,
				StartersTotal:        "40.50",
				HasBenchPoints:       true,
				BenchTotal:           "12.00",
				HasScoreAdjustment:   true,
				ScoreAdjustmentLabel: "Commissioner adjustment",
				ScoreAdjustment:      "+3.00",
				Starters: []matchupsview.LineupPlayer{
					{Name: "Josh Allen", Position: "QB", RosterSlot: "QB", IsStarter: true, HasPoints: true, Points: "42.00", PointsVal: 42.0},
					{Name: "Flex Guy", Position: "WR", RosterSlot: "FLEX", IsStarter: true, HasPoints: true, Points: "0.00", PointsVal: 0.0},
					{Name: "Bad DEF", Position: "D/ST", RosterSlot: "D/ST", IsStarter: true, HasPoints: true, Points: "-1.50", PointsVal: -1.5},
					{Name: "Empty slot", IsStarter: true, IsEmptySlot: true},
				},
				Bench: []matchupsview.LineupPlayer{
					{Name: "Backup WR", Position: "WR", RosterSlot: "BN", IsStarter: false, HasPoints: true, Points: "12.00", PointsVal: 12.0},
					{Name: "Starter Tag Hidden", Position: "RB", RosterSlot: "STARTER", IsStarter: false},
				},
			},
			Away: matchupsview.TeamLineup{
				TeamName: "Beta",
				Owner:    "Bob",
				Score:    "30.00",
				Present:  true,
			},
		}
		if err := MatchupLineupsPanel(scoredData).Render(context.Background(), &scoredOut); err != nil {
			t.Fatalf("render scored MatchupLineupsPanel: %v", err)
		}
		scoredHTML := scoredOut.String()
		for _, want := range []string{"42.00", "0.00", "-1.50", "is-negative", "is-zero", "Starters Total", "40.50", "Bench Total", "12.00", "Commissioner adjustment", "+3.00", "FLEX", "Empty slot", "lineup-teams-grid has-two", "Score not recorded"} {
			assertContains(t, scoredHTML, want)
		}
		for _, unwanted := range []string{`lineup-slot-chip">STARTER<`, `lineup-slot-chip">BN<`, `style="`} {
			if strings.Contains(strings.ToLower(scoredHTML), strings.ToLower(unwanted)) {
				t.Fatalf("scored lineup HTML must not emit %q: %s", unwanted, scoredHTML)
			}
		}
	})

	t.Run("bye vs season complete, single-team lineup, playoff win badge, and ESPN losers caveat", func(t *testing.T) {
		var out bytes.Buffer
		rows := []matchupsview.MatchupRow{
			{
				LeagueKey: "sleeper:3", Week: 17, HomeTeamName: "Elim", HomeScore: "80.00", HomeRosterID: 5, HomePresent: true,
				AwayTeamName: "No matchup", AwayPresent: false, IsPlayoff: true, IsSeasonComplete: true, TypeLabel: "Season Complete", CanInspectLineups: true,
			},
			{
				LeagueKey: "sleeper:3", Week: 15, HomeTeamName: "TopSeed", HomeScore: "130.00", HomeRosterID: 1, HomePresent: true,
				AwayTeamName: "BYE", AwayPresent: false, IsPlayoff: true, TypeLabel: "BYE Week", CanInspectLineups: true,
			},
			{
				LeagueKey: "sleeper:3", Week: 17, HomeTeamName: "Third", HomeScore: "120.00", HomeRosterID: 3, HomePresent: true, HomeWinner: true,
				AwayTeamName: "Fourth", AwayScore: "100.00", AwayRosterID: 4, AwayPresent: true, IsPlayoff: true, TypeLabel: "3rd Place",
			},
			{
				LeagueKey: "espn:2", Week: 15, HomeTeamName: "EL1", HomeScore: "120.00", HomePresent: true,
				AwayTeamName: "EL2", AwayScore: "90.00", AwayPresent: true, IsPlayoff: true, IsESPNLosersBracket: true, TypeLabel: "Losers Bracket",
			},
		}
		if err := WeekTableView(matchupsview.WeekViewData{LeagueKey: "sleeper:3", ActiveWeek: 17, Matchups: rows}).Render(context.Background(), &out); err != nil {
			t.Fatalf("render WeekTableView: %v", err)
		}
		html := out.String()
		for _, want := range []string{"Final week pts", "Bye pts", "Season Complete", "Inspect lineup for Elim", `>Lineup<`, `>Win</span>`, "ESPN bracket rules not archived"} {
			assertContains(t, html, want)
		}
		if strings.Contains(html, "No matchup") || strings.Contains(html, ">BYE<") {
			t.Fatalf("single-team cards must not draw a placeholder opponent row: %s", html)
		}
		if count := strings.Count(html, `class="matchup-team-row"`); count != 6 {
			t.Fatalf("expected 6 team rows for 4 cards (two single-team, two paired), got %d", count)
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
		for _, want := range []string{"Playoff Bracket", "/app/fragments/matchups-bracket?id=sleeper%3A2001", "Winners Bracket", "Consolation Bracket", "Championship", "Champion", "Runner-Up", "Alpha", "130.00", "Wk 17", "Gamma", `href="/app/stats/owners/Alice"`, `/app/teams?id=sleeper%3A2001`, `/app/drafts?id=sleeper%3A2001`, `aria-controls="week-table-container"`, `role="tabpanel"`, `tabindex="0"`, `aria-labelledby="matchups-tab-bracket"`} {
			assertContains(t, html, want)
		}
		if strings.Contains(html, "Sleeper · Main 2024") {
			t.Fatalf("toolbar should not repeat full league name beside select: %s", html)
		}
	})

	t.Run("toilet bowl renders distinct warning styling and omits Advances on terminal games", func(t *testing.T) {
		var out bytes.Buffer
		err := PlayoffBrackets(matchupsview.PlayoffBracketsData{
			Available:    true,
			IsToiletBowl: true,
			Consolation: []matchupsview.BracketRound{
				{
					RoundNum: 1,
					Label:    "Round 1",
					Matchups: []matchupsview.BracketMatchupCard{
						{MatchupID: 1, LeagueKey: "sleeper:3", Week: 15, HomeRosterID: 5, AwayRosterID: 6, CanInspectLineups: true, NextMatchupNote: "Loser → Finals", IsTerminal: false, Slot1TeamName: "Low", Slot1Score: "90.00", Slot1Winner: true, Slot2TeamName: "High", Slot2Score: "130.00"},
					},
				},
				{
					RoundNum: 2,
					Label:    "Finals / Placement",
					Matchups: []matchupsview.BracketMatchupCard{
						{MatchupID: 3, Placement: 1, IsTerminal: true, PlacementLabel: "Toilet Bowl (Last Place)", Slot1TeamName: "Worst", Slot1Score: "55.00", Slot1Winner: true, Slot2TeamName: "Safe", Slot2Score: "120.00"},
						{MatchupID: 4, Placement: 3, IsTerminal: true, PlacementLabel: "3rd-to-Last", Slot1TeamName: "C", Slot1Winner: true, Slot2TeamName: "D"},
					},
				},
			},
		}).Render(context.Background(), &out)
		if err != nil {
			t.Fatalf("render PlayoffBrackets toilet bowl: %v", err)
		}
		html := out.String()
		for _, want := range []string{"Toilet Bowl (Losers Bracket)", "Lower-scoring teams advance toward last place; final round decides bottom placements.", "Finals / Placement", "Toilet Bowl (Last Place)", "3rd-to-Last", "Advances", "Safe", "Last Place", "is-toilet-advance", "Loser → Finals", `id="bracket-lineup-slot-consolation"`, `data-bracket-lineup="true"`} {
			assertContains(t, html, want)
		}
		if count := strings.Count(html, ">Advances<"); count != 1 {
			t.Fatalf("expected exactly 1 Advances badge (Round 1 only), got %d in %s", count, html)
		}
		if strings.Contains(html, "is-bracket-winner") {
			t.Fatalf("toilet bowl should not render standard bracket winner highlight: %s", html)
		}
		if strings.Contains(strings.ToLower(html), `style="`) {
			t.Fatalf("PlayoffBrackets must not emit inline style attributes")
		}
	})

	t.Run("empty league shows No weeks and out-of-range week keeps first tab focusable", func(t *testing.T) {
		var emptyOut bytes.Buffer
		if err := MatchupsContent(matchupsview.PageData{
			SelectedLeague:    archive.LeagueSummary{Provider: archive.ProviderSleeper, ID: 5, Name: "Empty Sleeper"},
			SelectedLeagueKey: "sleeper:5",
			SleeperMessage:    "Sleeper playoff bracket data is temporarily unavailable.",
			Notices:           []string{"Notice one.", "Notice two."},
		}).Render(context.Background(), &emptyOut); err != nil {
			t.Fatalf("render empty MatchupsContent: %v", err)
		}
		emptyHTML := emptyOut.String()
		for _, want := range []string{"No weeks", "No weeks are archived for this season yet.", "Retry", `hx-get="/app/fragments/matchups-table?id=sleeper%3A5"`, `<ul class="space-y-1">`, "Notice one.", "Notice two."} {
			assertContains(t, emptyHTML, want)
		}
		if strings.Contains(emptyHTML, "Week 0") || strings.Contains(emptyHTML, `id="matchups-week-tabs"`) || strings.Contains(emptyHTML, `role="tabpanel"`) {
			t.Fatalf("empty degraded season must hide tab strip, Week 0, and orphaned tabpanel: %s", emptyHTML)
		}
		if strings.Contains(emptyHTML, "Playoff Bracket") {
			t.Fatalf("empty degraded season must hide dead-end Playoff Bracket link")
		}

		var badWeekOut bytes.Buffer
		if err := MatchupWeekTabs(matchupsview.PageData{
			SelectedLeagueKey:   "espn:1",
			SelectedLeague:      archive.LeagueSummary{Provider: archive.ProviderESPN, ID: 1},
			ActiveWeek:          1,
			FallbackWeek:        17,
			HasChampionshipWeek: true,
			Weeks:               []matchupsview.WeekTab{{Week: 1, IsInProgress: true}, {Week: 17, IsChampionship: true}},
		}).Render(context.Background(), &badWeekOut); err != nil {
			t.Fatalf("render week tabs: %v", err)
		}
		tabsHTML := badWeekOut.String()
		for _, want := range []string{`id="matchups-tab-week-1"`, `In Progress`, `matchups-tabs-hint`, `Jump to Championship (Wk 17)`, `tabindex="-1" data-hscroll-step="prev"`} {
			assertContains(t, tabsHTML, want)
		}
		if strings.Contains(tabsHTML, `>Live<`) {
			t.Fatalf("tab should use In Progress instead of Live: %s", tabsHTML)
		}

		var badActiveOut bytes.Buffer
		if err := MatchupsContent(matchupsview.PageData{
			SelectedLeagueKey: "espn:1",
			SelectedLeague:    archive.LeagueSummary{Provider: archive.ProviderESPN, ID: 1, Name: "ESPN 2021"},
			ActiveWeek:        99,
			ActiveWeekInvalid: true,
			HasWeeks:          true,
			FallbackWeek:      17,
			Weeks:             []matchupsview.WeekTab{{Week: 1}, {Week: 17}},
		}).Render(context.Background(), &badActiveOut); err != nil {
			t.Fatalf("render invalid week MatchupsContent: %v", err)
		}
		badActiveHTML := badActiveOut.String()
		assertContains(t, badActiveHTML, "Week unavailable")
		assertContains(t, badActiveHTML, `hx-get="/app/fragments/matchups-week/17?id=espn%3A1"`)
		assertContains(t, badActiveHTML, `hx-target="#week-table-container"`)
		for _, want := range []string{`role="group"`, `aria-label="Matchup weeks"`, `Select a week to load its matchups.`, `role="region"`, `aria-label="Unavailable week"`} {
			assertContains(t, badActiveHTML, want)
		}
		for _, unwanted := range []string{`role="tablist"`, `role="tab"`, `aria-selected=`, `Jump to Championship`, `role="tabpanel"`} {
			if strings.Contains(badActiveHTML, unwanted) {
				t.Fatalf("invalid-week view must not emit %q: %s", unwanted, badActiveHTML)
			}
		}

		var weekViewOut bytes.Buffer
		if err := WeekTableView(matchupsview.WeekViewData{ActiveWeek: 10, IsUpcoming: true, LeagueKey: "sleeper:3", FallbackWeek: 9, HasBracket: true, BracketAvailable: true}).Render(context.Background(), &weekViewOut); err != nil {
			t.Fatalf("render upcoming WeekTableView: %v", err)
		}
		for _, want := range []string{"<h2", "Week 10 hasn't been played yet.", "Go to Week 9", "Playoff Bracket", `hx-target="#week-table-container"`} {
			assertContains(t, weekViewOut.String(), want)
		}

		var errPageOut bytes.Buffer
		if err := ErrorPage(400, "Invalid matchup link", "bad week").Render(context.Background(), &errPageOut); err != nil {
			t.Fatalf("render matchup ErrorPage: %v", err)
		}
		errHTML := errPageOut.String()
		assertContains(t, errHTML, `Open Matchups`)
		assertContains(t, errHTML, `enamel-btn-primary`)
	})

	t.Run("unavailable message rendered cleanly with Retry when temporarily unavailable", func(t *testing.T) {
		var out bytes.Buffer
		err := PlayoffBrackets(matchupsview.PlayoffBracketsData{Available: false, LeagueKey: "sleeper:3", Message: "Sleeper playoff bracket data is temporarily unavailable."}).Render(context.Background(), &out)
		if err != nil {
			t.Fatalf("render PlayoffBrackets: %v", err)
		}
		for _, want := range []string{"temporarily unavailable", "Retry", `/app/fragments/matchups-bracket?id=sleeper%3A3`} {
			assertContains(t, out.String(), want)
		}
	})
}
