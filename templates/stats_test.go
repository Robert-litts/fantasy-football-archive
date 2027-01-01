package templates

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
)

func TestStatsTemplateRendersTabbedSectionsAndFixtureData(t *testing.T) {
	pageData := appstats.PageData{
		SeasonCount:      2,
		OwnerCount:       4,
		MatchupCount:     18,
		SleeperAvailable: false,
		SleeperMessage:   "Sleeper archive is temporarily unavailable",
		HighlightCards: []appstats.HighlightCard{
			{Label: "Highest weekly score", Value: 160, ValueText: "points", Owner: "Alice", TeamName: "Alice Alpha", Opponent: "Dave Delta", Year: 2023, Week: 3, Detail: "Regular season"},
		},
		OwnerTotals: []appstats.OwnerTotal{
			{Rank: 1, Owner: "Alice", Seasons: 2, Wins: 20, Losses: 8, Ties: 0, Titles: 1, PlayoffAppearances: 2, PointsFor: mustTemplatePoints(t, "3200.01"), PointsAgainst: mustTemplatePoints(t, "2900.1"), AveragePointsFor: 1600.005, WinPct: 0.714},
		},
		RegularSeasonOwnerTotals: []appstats.OwnerTotal{
			{Rank: 1, Owner: "Alice", Seasons: 2, Wins: 20, Losses: 8, Ties: 0, PointsFor: mustTemplatePoints(t, "3200.01"), PointsAgainst: mustTemplatePoints(t, "2900.1"), AveragePointsFor: 1600.005, WinPct: 0.714},
		},
		BestRegularSeasons: []appstats.SeasonRecord{
			{Rank: 1, Owner: "Alice", Year: 2023, Wins: 10, Losses: 4, Ties: 0, FinalStanding: 1, PointsFor: mustTemplatePoints(t, "1600.01"), PointsAgainst: mustTemplatePoints(t, "1450.5"), WinPct: 0.714},
		},
		PlayoffHighlightCards: []appstats.HighlightCard{
			{Label: "Highest playoff score", Value: 130, ValueText: "points", Owner: "Alice", TeamName: "Alice Alpha", Opponent: "Bob Brigade", Year: 2023, Week: 15, Detail: "Playoffs win"},
		},
		PlayoffOwnerTotals: []appstats.PlayoffOwnerTotal{
			{Rank: 1, Owner: "Alice", Appearances: 2, FinalsAppearances: 1, Wins: 3, Losses: 1, Titles: 1, TitleConversion: 1, WinPct: 0.75},
		},
		ChampionshipHighlightCards: []appstats.HighlightCard{
			{Label: "Closest championship win", Value: 5, ValueText: "point margin", Owner: "Alice", TeamName: "Alice Alpha", Opponent: "Bob Brigade", Year: 2023, Week: 15, Detail: "Playoffs win"},
		},
		Champions: []appstats.ChampionRecord{
			{Year: 2023, Owner: "Alice", TeamName: "Alice Alpha", Opponent: "Bob Brigade", WinningScore: mustTemplatePoints(t, "130.25"), LosingScore: mustTemplatePoints(t, "125.1")},
		},
		HeadToHeadOwners: []string{"Alice", "Bob"},
		HeadToHeadRows: []appstats.HeadToHeadRow{
			{Owner: "Alice", Cells: []appstats.HeadToHeadCell{{Opponent: "Alice", IsSelf: true}, {Opponent: "Bob", Wins: 2, Losses: 1, PlayoffWins: 1, Games: 3}}},
			{Owner: "Bob", Cells: []appstats.HeadToHeadCell{{Opponent: "Alice", Wins: 1, Losses: 2, PlayoffLosses: 1, Games: 3}, {Opponent: "Bob", IsSelf: true}}},
		},
		RivalryHighlights: []appstats.RivalryHighlight{
			{Label: "Most played rivalry", OwnerA: "Alice", OwnerB: "Bob", Summary: "3 games", Detail: "Alice leads 2-1"},
		},
	}

	var output bytes.Buffer
	if err := Stats(pageData).Render(context.Background(), &output); err != nil {
		t.Fatalf("render Stats: %v", err)
	}

	html := output.String()
	assertContains(t, html, "Overview")
	assertContains(t, html, "Regular Season")
	assertContains(t, html, "Playoffs")
	assertContains(t, html, "League superlatives")
	assertContains(t, html, "Playoff owner totals")
	assertContains(t, html, "Championship game records")
	assertContains(t, html, "Avg PF/Season")
	assertContains(t, html, "Conversion")
	assertContains(t, html, "Alice")
	assertContains(t, html, "2023")
	assertContains(t, html, "160")
	assertContains(t, html, "3200.01")
	assertContains(t, html, "2900.1")
	assertContains(t, html, "1600.01")
	assertContains(t, html, "130.25 - 125.1")
	assertContains(t, html, "Sleeper archive unavailable")
	assertContains(t, html, "Sleeper archive is temporarily unavailable")
	assertContains(t, html, "Winners-bracket appearances, finals trips")
	assertContains(t, html, "Title-game performances")
	assertContains(t, html, "Head-to-Head")
	assertContains(t, html, "Head-to-head matrix")
	assertContains(t, html, "Most played rivalry")
	assertContains(t, html, "PO 1–0")
	assertContains(t, html, `href="/app/stats/owners/Alice"`)
}

func TestOwnerProfileTemplateRendersCareerAndH2H(t *testing.T) {
	pageData := appstats.BuildPageDataFromSeasons([]appstats.SeasonInput{
		{
			Year: 2024,
			Teams: []appstats.TeamInput{
				{Owner: "Alice", Wins: 10, Losses: 4, FinalStanding: 1, PointsFor: mustTemplatePoints(t, "1500.25"), PointsAgainst: mustTemplatePoints(t, "1300.5")},
				{Owner: "Bob", Wins: 8, Losses: 6, FinalStanding: 2, PointsFor: mustTemplatePoints(t, "1400"), PointsAgainst: mustTemplatePoints(t, "1450")},
			},
			Matchups: []appstats.MatchupInput{
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: mustTemplatePoints(t, "135.5"), AwayOwner: "Bob", AwayScore: mustTemplatePoints(t, "110.25")},
			},
		},
	}, nil)

	profile, ok := pageData.FindOwnerProfile("Alice")
	if !ok {
		t.Fatal("missing Alice profile")
	}
	pageData.SeasonLeagueKeys = map[int]string{2024: "sleeper:9"}

	var output bytes.Buffer
	if err := OwnerProfile(profile, pageData).Render(context.Background(), &output); err != nil {
		t.Fatalf("render OwnerProfile: %v", err)
	}
	html := output.String()
	for _, want := range []string{"Owner career profile", "Alice", "Back to stats", "Favorite opponent:", "Head-to-head vs all opponents", "Season-by-season history", "Champion", `href="/app/stats/owners/Bob"`, `/app/teams?id=sleeper%3A9`, `/app/matchups?id=sleeper%3A9`, `/app/drafts?id=sleeper%3A9`, "All-Play win %", "Schedule luck", "Longest streaks", "Weekly scoring"} {
		assertContains(t, html, want)
	}
}

func TestStatsTemplateRendersLuckAndStreaksChartsWithoutInlineStyles(t *testing.T) {
	pageData := appstats.BuildPageDataFromSeasons([]appstats.SeasonInput{
		{
			Year: 2025,
			Teams: []appstats.TeamInput{
				{Owner: "Alice", FinalStanding: 1},
				{Owner: "Bob", FinalStanding: 2},
				{Owner: "Carol", FinalStanding: 3},
				{Owner: "Dave", FinalStanding: 4},
			},
			Matchups: []appstats.MatchupInput{
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: mustTemplatePoints(t, "140"), AwayOwner: "Bob", AwayScore: mustTemplatePoints(t, "130")},
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Carol", HomeScore: mustTemplatePoints(t, "90"), AwayOwner: "Dave", AwayScore: mustTemplatePoints(t, "80")},
				{Week: 2, HomePresent: true, AwayPresent: true, HomeOwner: "Bob", HomeScore: mustTemplatePoints(t, "150"), AwayOwner: "Alice", AwayScore: mustTemplatePoints(t, "100")},
				{Week: 2, HomePresent: true, AwayPresent: true, HomeOwner: "Carol", HomeScore: mustTemplatePoints(t, "95"), AwayOwner: "Dave", AwayScore: mustTemplatePoints(t, "85")},
			},
		},
	}, nil)

	var output bytes.Buffer
	if err := Stats(pageData).Render(context.Background(), &output); err != nil {
		t.Fatalf("render Stats: %v", err)
	}
	html := output.String()
	for _, want := range []string{
		`data-stats-tab-button="luck-streaks"`,
		`id="stats-tab-luck-streaks"`,
		`id="stats-panel-luck-streaks"`,
		`aria-labelledby="stats-tab-luck-streaks"`,
		`data-luck-sort-btn="luck"`,
		`data-sortable-table`,
		`enamel-chart-grid`,
		`enamel-chart-owner-cell`,
		`enamel-chart-svg`,
		`chart-bar-pos`,
		`chart-bar-neg`,
		`chart-dot-actual`,
		`chart-dot-allplay`,
		`Schedule luck (wins vs. expected)`,
		`Actual vs. All-Play win %`,
		`Δ pp`,
		`Win Strk`,
		`Loss Strk`,
		`Luck &amp; streak superlatives`,
		`Trophy case &amp; playoff lore`,
		`Finish distribution`,
		`trophy-bar-svg`,
		`trophy-bar-track`,
		`trophy-seg-gold`,
		`Compare rivalry`,
		`enamel-btn-primary`,
	} {
		assertContains(t, html, want)
	}
	if strings.Contains(html, `robbed schedules`) {
		t.Fatalf("rendered Stats output must not contain robbed schedules slang")
	}
	if strings.Contains(html, `is-primary`) {
		t.Fatalf("rendered Stats output must not reference undefined is-primary class")
	}
	if playoffsStart := strings.Index(html, `id="stats-panel-playoffs"`); playoffsStart >= 0 {
		playoffsPanel := html[playoffsStart:]
		if nextPanel := strings.Index(playoffsPanel, `id="stats-panel-head-to-head"`); nextPanel >= 0 {
			playoffsPanel = playoffsPanel[:nextPanel]
		}
		if strings.Contains(playoffsPanel, "Championship timeline") {
			t.Fatalf("Playoffs panel must not duplicate Championship timeline")
		}
	}
	if strings.Contains(html, `style="`) {
		t.Fatalf("rendered Stats output must not contain inline style attributes")
	}
}

func TestOwnerCompareTemplateRendersChartsAndMeetingLogWithoutInlineStyles(t *testing.T) {
	pageData := appstats.BuildPageDataFromSeasons([]appstats.SeasonInput{
		{
			Year: 2025,
			Teams: []appstats.TeamInput{
				{Owner: "Alice", Wins: 10, Losses: 4},
				{Owner: "Bob", Wins: 8, Losses: 6},
			},
			Matchups: []appstats.MatchupInput{
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeTeamName: "Aces", HomeScore: mustTemplatePoints(t, "130"), AwayOwner: "Bob", AwayTeamName: "Bears", AwayScore: mustTemplatePoints(t, "105")},
				{Week: 16, HomePresent: true, AwayPresent: true, HomeOwner: "Bob", HomeTeamName: "Bears", HomeScore: mustTemplatePoints(t, "122"), AwayOwner: "Alice", AwayTeamName: "Aces", AwayScore: mustTemplatePoints(t, "120"), IsPlayoff: true, IsChampionship: true, ChampionshipWinner: appstats.MatchupWinnerHome, MatchupType: "WINNERS_BRACKET"},
			},
		},
	}, nil)

	comp, ok := pageData.BuildRivalryComparison("Alice", "Bob")
	if !ok {
		t.Fatal("missing comparison")
	}
	var output bytes.Buffer
	if err := OwnerCompare(comp, true, "Alice", "Bob", pageData).Render(context.Background(), &output); err != nil {
		t.Fatalf("render OwnerCompare: %v", err)
	}
	html := output.String()
	for _, want := range []string{
		"Alice vs. Bob",
		"data-copy-url=",
		"Copy link",
		"compare-tug-svg",
		"tug-seg-po",
		"tug-center-split",
		"tug-crown-mark",
		"tug-label-on-",
		"enamel-btn-primary",
		`data-compare-form="true"`,
		`data-compare-swap="true"`,
		`data-copy-fallback="true"`,
		"Playoff wins (Alice 0–1 Bob)",
		"Championship (Alice 0–1 Bob)",
		"stem-playoff-ring",
		"Tale of the tape",
		"All meetings (2)",
		"Aces",
		"Bears",
	} {
		assertContains(t, html, want)
	}
	for _, forbidden := range []string{"♛", "tug-crown-icon", "is-primary", "font-mono", `style="`} {
		if strings.Contains(html, forbidden) {
			t.Fatalf("rendered OwnerCompare output must not contain %q", forbidden)
		}
	}
}

func TestCompiledCSSContainsChartAndCompareClasses(t *testing.T) {
	cssBytes, err := os.ReadFile("../internal/static/css/styles.css")
	if err != nil {
		t.Fatalf("read compiled CSS (run `make css/build` first): %v", err)
	}
	css := string(cssBytes)
	for _, selector := range []string{
		".trophy-bar-svg",
		".trophy-bar-track",
		".trophy-seg-gold",
		".trophy-seg-silver",
		".trophy-seg-bronze",
		".compare-tug-svg",
		".tug-seg-a",
		".tug-seg-b",
		".tug-seg-po",
		".tug-seg-tie",
		".tug-label-on-dark",
		".tug-label-on-light",
		".tug-crown-mark",
		".tug-crown-count",
		".tug-crown-legend",
		".tug-center-split",
		".tug-accent-a",
		".tug-accent-b",
		".stem-line",
		".stem-dot",
		".stem-playoff-ring",
		".tape-owner",
		".compare-copy-wrap",
		".compare-copy-fallback",
		".enamel-btn-primary",
		".back-link",
		".enamel-chart-panel",
		".enamel-chart-grid",
		".enamel-chart-owner-cell",
		".enamel-chart-val-cell",
		".chart-sort-btn",
		".table-sort-btn",
		".streak-span-sub",
		".split-spread",
		".chart-owner-link",
		".timeline-row",
	} {
		if !strings.Contains(css, selector) {
			t.Fatalf("compiled styles.css missing %q (check tailwind.config.js content globs)", selector)
		}
	}
}

func TestStatsTemplateSSRActiveTabAndInvalidNotice(t *testing.T) {
	var luckOut bytes.Buffer
	if err := Stats(appstats.PageData{ActiveTab: "luck-streaks"}).Render(context.Background(), &luckOut); err != nil {
		t.Fatalf("render Stats luck-streaks: %v", err)
	}
	luckHTML := luckOut.String()
	assertContains(t, luckHTML, `id="stats-tab-luck-streaks" class="underline-tab" data-stats-tab-button="luck-streaks" role="tab" aria-controls="stats-panel-luck-streaks" aria-selected="true"`)
	assertContains(t, luckHTML, `id="stats-panel-luck-streaks" data-stats-tab-panel="luck-streaks" role="tabpanel" aria-labelledby="stats-tab-luck-streaks" class="space-y-8"`)

	var invalidOut bytes.Buffer
	if err := Stats(appstats.PageData{ActiveTab: "overview", InvalidTab: "bogus"}).Render(context.Background(), &invalidOut); err != nil {
		t.Fatalf("render Stats invalid tab: %v", err)
	}
	assertContains(t, invalidOut.String(), `Unknown tab "bogus"`)
}

func TestOwnerProfileShowsWorstAndCurrentStreaks(t *testing.T) {
	pageData := appstats.BuildPageDataFromSeasons([]appstats.SeasonInput{
		{
			Year: 2025,
			Teams: []appstats.TeamInput{
				{Owner: "Alice", FinalStanding: 1},
				{Owner: "Bob", FinalStanding: 2},
			},
			Matchups: []appstats.MatchupInput{
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: mustTemplatePoints(t, "120"), AwayOwner: "Bob", AwayScore: mustTemplatePoints(t, "100")},
				{Week: 2, HomePresent: true, AwayPresent: true, HomeOwner: "Bob", HomeScore: mustTemplatePoints(t, "130"), AwayOwner: "Alice", AwayScore: mustTemplatePoints(t, "90")},
			},
		},
	}, nil)
	profile, ok := pageData.FindOwnerProfile("Alice")
	if !ok {
		t.Fatal("missing Alice profile")
	}
	var out bytes.Buffer
	if err := OwnerProfile(profile, pageData).Render(context.Background(), &out); err != nil {
		t.Fatalf("render OwnerProfile: %v", err)
	}
	html := out.String()
	for _, want := range []string{"Best: 2025 Wk 1", "Worst: 2025 Wk 2", "Current: L1"} {
		assertContains(t, html, want)
	}
}

func assertContains(t *testing.T, body string, want string) {
	t.Helper()
	if !strings.Contains(body, want) {
		t.Fatalf("rendered output missing %q", want)
	}
}

func mustTemplatePoints(t *testing.T, value string) appstats.Points {
	t.Helper()
	points, err := appstats.ParsePoints(value)
	if err != nil {
		t.Fatalf("ParsePoints(%q): %v", value, err)
	}
	return points
}
