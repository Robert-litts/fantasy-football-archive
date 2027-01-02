package templates

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
)

func TestBuildHomeTimelineView(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		got := buildHomeTimelineView(archive.SeasonResultList{})
		if len(got.Stops) != 0 {
			t.Fatalf("len(Stops) = %d; want 0", len(got.Stops))
		}
		if got.HasTransition || got.HasESPN || got.HasSleeper {
			t.Fatalf("expected empty flags, got %+v", got)
		}
		if got.DefaultSeasonAttr != "" {
			t.Fatalf("DefaultSeasonAttr = %q; want empty", got.DefaultSeasonAttr)
		}
	})

	t.Run("espn only", func(t *testing.T) {
		got := buildHomeTimelineView(archive.SeasonResultList{
			Seasons: []archive.SeasonResult{
				{Provider: archive.ProviderESPN, LeagueID: 2, Season: 2021, Champion: "Team 21", ChampionOwner: "Chris"},
				{Provider: archive.ProviderESPN, LeagueID: 1, Season: 2020, Champion: "Team 20", ChampionOwner: "Matt"},
			},
		})
		if got.HasTransition || got.HasSleeper || !got.HasESPN || got.HasGapMarker {
			t.Fatalf("unexpected flags: %+v", got)
		}
		if got.ESPNTrackPath == "" || got.SleeperTrackPath != "" {
			t.Fatalf("unexpected track paths: espn=%q sleeper=%q", got.ESPNTrackPath, got.SleeperTrackPath)
		}
		if got.DefaultSeason != 2021 || got.Stops[0].Season != 2020 || got.Stops[1].Season != 2021 {
			t.Fatalf("unexpected ordering/default: default=%d stops=%+v", got.DefaultSeason, got.Stops)
		}
		if !got.IsCompact {
			t.Fatalf("expected IsCompact=true for 2 seasons")
		}
		if got.ViewBoxWidth != 720 || got.ViewBoxHeight != 166 {
			t.Fatalf("ViewBox = %dx%d; want 720x166", got.ViewBoxWidth, got.ViewBoxHeight)
		}
		if got.Stops[0].TabIndexStr != "-1" || got.Stops[1].TabIndexStr != "0" {
			t.Fatalf("unexpected roving tabindex: %q, %q", got.Stops[0].TabIndexStr, got.Stops[1].TabIndexStr)
		}
	})

	t.Run("sleeper only", func(t *testing.T) {
		got := buildHomeTimelineView(archive.SeasonResultList{
			Seasons: []archive.SeasonResult{
				{Provider: archive.ProviderSleeper, LeagueID: 10, Season: 2025, Champion: "Only Team"},
			},
		})
		if got.HasTransition || got.HasESPN || !got.HasSleeper {
			t.Fatalf("unexpected flags: %+v", got)
		}
		if got.ESPNTrackPath != "" || got.SleeperTrackPath == "" {
			t.Fatalf("unexpected track paths: %+v", got)
		}
		if got.Stops[0].OwnerLabel != "Only Team" {
			t.Fatalf("OwnerLabel = %q; want fallback to Champion", got.Stops[0].OwnerLabel)
		}
	})

	t.Run("4-season mixed compact shape with gap marker", func(t *testing.T) {
		got := buildHomeTimelineView(archive.SeasonResultList{
			Seasons: []archive.SeasonResult{
				{Provider: archive.ProviderSleeper, LeagueID: 3, Season: 2025, Champion: "S25", ChampionOwner: "AlexC"},
				{Provider: archive.ProviderSleeper, LeagueID: 2, Season: 2024, Champion: "S24", ChampionOwner: "AlexC"},
				{Provider: archive.ProviderESPN, LeagueID: 9, Season: 2021, Champion: "E21", ChampionOwner: "Blair Dawson"},
				{Provider: archive.ProviderESPN, LeagueID: 8, Season: 2020, Champion: "E20", ChampionOwner: "Alex Carter, Drew Foster"},
			},
		})
		if !got.HasTransition || !got.HasESPN || !got.HasSleeper || !got.HasGapMarker || !got.IsCompact {
			t.Fatalf("expected transition+gap+compact flags, got %+v", got)
		}
		if got.ESPNTrackPath == "" || got.SleeperTrackPath == "" {
			t.Fatalf("expected both track paths populated: %+v", got)
		}
		if got.DefaultSeason != 2025 || got.DefaultSeasonAttr != "2025" {
			t.Fatalf("unexpected default season: %d (%q)", got.DefaultSeason, got.DefaultSeasonAttr)
		}
		if got.Stops[0].Season != 2020 || got.Stops[1].Season != 2021 || got.Stops[2].Season != 2024 || got.Stops[3].Season != 2025 {
			t.Fatalf("expected chronological stops, got %+v", got.Stops)
		}
		if got.Stops[0].OwnerLabel != "Alex & Drew" {
			t.Fatalf("co-owner compact stop label = %q; want Alex & Drew", got.Stops[0].OwnerLabel)
		}
		if !strings.Contains(got.Stops[0].AriaLabel, "Alex Carter, Drew Foster") {
			t.Fatalf("expected full co-owner names in AriaLabel, got %q", got.Stops[0].AriaLabel)
		}
		if !got.Stops[3].DefaultSelected || got.Stops[3].DefaultSelectedStr != "true" || got.Stops[3].TabIndexStr != "0" {
			t.Fatalf("expected 2025 stop default selected with tabindex=0")
		}
		if got.Stops[0].HitWidth != 110 {
			t.Fatalf("compact HitWidth = %d; want 110 (stride 112 - 2)", got.Stops[0].HitWidth)
		}
		if got.ViewBoxWidth != 720 || got.ViewBoxHeight != 166 {
			t.Fatalf("ViewBox = %dx%d; want 720x166", got.ViewBoxWidth, got.ViewBoxHeight)
		}
		if len(got.SleeperOptions) != 2 || len(got.ESPNOptions) != 2 {
			t.Fatalf("expected grouped jump options 2+2, got %d+%d", len(got.SleeperOptions), len(got.ESPNOptions))
		}
	})

	t.Run("13-season mixed full shape with truncation, TBD fallback, and zero-overlap hitboxes", func(t *testing.T) {
		longOwner := "SuperLongOwnerNameExceedingTwelve"
		seasons := []archive.SeasonResult{
			{Provider: archive.ProviderSleeper, LeagueID: 13, Season: 2025, ChampionOwner: longOwner},
			{Provider: archive.ProviderSleeper, LeagueID: 12, Season: 2024, ChampionOwner: "Rob"},
			{Provider: archive.ProviderSleeper, LeagueID: 11, Season: 2023, ChampionOwner: "Dave"},
			{Provider: archive.ProviderSleeper, LeagueID: 10, Season: 2022, ChampionOwner: "Mike"},
			{Provider: archive.ProviderESPN, LeagueID: 9, Season: 2021, ChampionOwner: "Chris"},
			{Provider: archive.ProviderESPN, LeagueID: 8, Season: 2020, ChampionOwner: "Matt"},
			{Provider: archive.ProviderESPN, LeagueID: 7, Season: 2019, ChampionOwner: "Rob"},
			{Provider: archive.ProviderESPN, LeagueID: 6, Season: 2018, ChampionOwner: "Mike"},
			{Provider: archive.ProviderESPN, LeagueID: 5, Season: 2017, ChampionOwner: "Dave"},
			{Provider: archive.ProviderESPN, LeagueID: 4, Season: 2016, ChampionOwner: "Chris"},
			{Provider: archive.ProviderESPN, LeagueID: 3, Season: 2015, ChampionOwner: "Matt"},
			{Provider: archive.ProviderESPN, LeagueID: 2, Season: 2014, ChampionOwner: "Dan"},
			{Provider: archive.ProviderESPN, LeagueID: 1, Season: 2013},
		}
		got := buildHomeTimelineView(archive.SeasonResultList{Seasons: seasons})
		if len(got.Stops) != 13 {
			t.Fatalf("len(Stops) = %d; want 13", len(got.Stops))
		}
		if got.IsCompact || got.HasGapMarker {
			t.Fatalf("expected IsCompact=false and HasGapMarker=false, got %+v", got)
		}
		if got.Stops[0].OwnerLabel != "TBD" {
			t.Fatalf("empty champion+owner OwnerLabel = %q; want TBD", got.Stops[0].OwnerLabel)
		}
		lastLabel := got.Stops[12].OwnerLabel
		if len([]rune(lastLabel)) != 12 || !strings.HasSuffix(lastLabel, "…") {
			t.Fatalf("expected 12-rune truncated label with ellipsis, got %q (%d runes)", lastLabel, len([]rune(lastLabel)))
		}
		if got.Stops[0].HitWidth != 58 {
			t.Fatalf("full HitWidth = %d; want 58 (stride 60 - 2)", got.Stops[0].HitWidth)
		}
		// Verify zero horizontal overlap between neighboring hit boxes.
		for i := 0; i < len(got.Stops)-1; i++ {
			rightEdge := got.Stops[i].X + float64(got.Stops[i].HitWidth)/2.0
			nextLeftEdge := got.Stops[i+1].X - float64(got.Stops[i+1].HitWidth)/2.0
			if rightEdge > nextLeftEdge {
				t.Fatalf("hit boxes overlap between %d (right=%.1f) and %d (left=%.1f)", got.Stops[i].Season, rightEdge, got.Stops[i+1].Season, nextLeftEdge)
			}
		}
		if got.ViewBoxWidth != 908 || got.ViewBoxHeight != 166 {
			t.Fatalf("ViewBox = %dx%d; want 908x166", got.ViewBoxWidth, got.ViewBoxHeight)
		}
		if got.ESPNSpan != "2013–2021" || got.SleeperSpan != "2022–present" {
			t.Fatalf("unexpected spans: espn=%q sleeper=%q", got.ESPNSpan, got.SleeperSpan)
		}
	})
}

func TestBuildTrophyLeaders(t *testing.T) {
	seasons := []archive.SeasonResult{
		{Season: 2025, ChampionOwner: "Mike", Champion: "M25"},
		{Season: 2024, ChampionOwner: "Rob", Champion: "R24"},
		{Season: 2023, ChampionOwner: "Alice", Champion: "A23"},
		{Season: 2022, ChampionOwner: "mike", Champion: "M22"},
		{Season: 2021, ChampionOwner: "Bob", Champion: "B21"},
		{Season: 2020, ChampionOwner: "", Champion: "Mystery Team"},
		{Season: 2019, ChampionOwner: "", Champion: ""},
		{Season: 2018, ChampionOwner: "Zed", Champion: "Z18"},
		{Season: 2017, ChampionOwner: "Aaron", Champion: "A17"},
		{Season: 2016, ChampionOwner: "Rob", Champion: "R16"},
		{Season: 2015, ChampionOwner: "Alice", Champion: "A15"},
	}

	got := buildTrophyLeaders(seasons)
	want := []struct {
		rank     string
		label    string
		wins     int
		years    string
		linkable bool
	}{
		{rank: "T-1", label: "Mike", wins: 2, years: "'22, '25", linkable: true},
		{rank: "T-1", label: "Rob", wins: 2, years: "'16, '24", linkable: true},
		{rank: "T-1", label: "Alice", wins: 2, years: "'15, '23", linkable: true},
		{rank: "T-4", label: "Bob", wins: 1, years: "'21", linkable: true},
		{rank: "T-4", label: "Mystery Team", wins: 1, years: "'20", linkable: false},
		{rank: "T-4", label: "Zed", wins: 1, years: "'18", linkable: true},
		{rank: "T-4", label: "Aaron", wins: 1, years: "'17", linkable: true},
	}

	if len(got) != len(want) {
		t.Fatalf("len(leaders) = %d; want %d (%+v)", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].RankLabel != w.rank || got[i].Label != w.label || got[i].Wins != w.wins || got[i].YearsLabel != w.years || got[i].Linkable != w.linkable {
			t.Fatalf("leader[%d] = %+v; want %+v", i, got[i], w)
		}
	}
}

func TestBuildTrophyLeadersSameSeasonAlphabeticalTieBreak(t *testing.T) {
	got := buildTrophyLeaders([]archive.SeasonResult{
		{Season: 2025, ChampionOwner: "zeta"},
		{Season: 2025, ChampionOwner: "Alpha"},
	})
	if len(got) != 2 || got[0].Label != "Alpha" || got[1].Label != "zeta" {
		t.Fatalf("expected alphabetical tie-break, got %+v", got)
	}
}

func TestBuildTrophyLeadersCreditsBothCoOwnersIndividually(t *testing.T) {
	got := buildTrophyLeaders([]archive.SeasonResult{
		{Season: 2019, ChampionOwner: "Robert Litts, Nathanael Geraci", Champion: "The Lord Is My Shepard"},
		{Season: 2020, ChampionOwner: "Robert Litts", Champion: "Rob Squad"},
	})
	if len(got) != 2 {
		t.Fatalf("len(leaders) = %d; want 2 (%+v)", len(got), got)
	}
	if got[0].Label != "Robert Litts" || got[0].Wins != 2 || got[0].YearsLabel != "'19, '20" || !got[0].Linkable {
		t.Fatalf("leader[0] = %+v; want Robert Litts 2 ('19, '20)", got[0])
	}
	if got[1].Label != "Nathanael Geraci" || got[1].Wins != 1 || got[1].YearsLabel != "'19" || !got[1].Linkable {
		t.Fatalf("leader[1] = %+v; want Nathanael Geraci 1 ('19)", got[1])
	}
}

func TestBuildHomeTimelineViewAscendingInputSelectsNewest(t *testing.T) {
	asc := []archive.SeasonResult{
		{Provider: archive.ProviderESPN, LeagueID: 8, Season: 2020, Champion: "E20"},
		{Provider: archive.ProviderESPN, LeagueID: 9, Season: 2021, Champion: "E21"},
		{Provider: archive.ProviderSleeper, LeagueID: 2, Season: 2024, Champion: "S24"},
		{Provider: archive.ProviderSleeper, LeagueID: 3, Season: 2025, Champion: "S25"},
	}

	got := buildHomeTimelineView(archive.SeasonResultList{Seasons: asc})
	if got.DefaultSeason != 2025 || got.DefaultSeasonAttr != "2025" {
		t.Fatalf("DefaultSeason = %d (%q); want 2025", got.DefaultSeason, got.DefaultSeasonAttr)
	}
	if !got.Stops[3].DefaultSelected || got.Stops[0].DefaultSelected {
		t.Fatalf("expected 2025 stop selected and 2020 unselected: %+v", got.Stops)
	}

	desc := sortSeasonsDesc(asc)
	if desc[0].Season != 2025 || desc[1].Season != 2024 || desc[2].Season != 2021 || desc[3].Season != 2020 {
		t.Fatalf("sortSeasonsDesc returned wrong order: %+v", desc)
	}
}

func TestPluralize(t *testing.T) {
	cases := []struct {
		n        int
		singular string
		plural   string
		want     string
	}{
		{0, "year", "years", "0 years"},
		{1, "year", "years", "1 year"},
		{13, "year", "years", "13 years"},
		{0, "season", "seasons", "0 seasons"},
		{1, "season", "seasons", "1 season"},
		{13, "season", "seasons", "13 seasons"},
	}
	for _, tc := range cases {
		if got := pluralize(tc.n, tc.singular, tc.plural); got != tc.want {
			t.Fatalf("pluralize(%d, %q, %q) = %q; want %q", tc.n, tc.singular, tc.plural, got, tc.want)
		}
	}
}

func TestBuildHomeTimelineViewDefaultsToLatestCompletedAndRendersLiveStop(t *testing.T) {
	seasons := []archive.SeasonResult{
		{Provider: archive.ProviderSleeper, LeagueID: 3, Season: 2025, Champion: "S25", ChampionOwner: "Alice"},
		{
			Provider:          archive.ProviderSleeper,
			LeagueID:          4,
			Season:            2026,
			Status:            "in_season",
			InProgress:        true,
			LastCompletedWeek: 16,
			CurrentWeek:       17,
			TotalWeeks:        17,
			Champion:          "Should Not Count",
			ChampionOwner:     "FakeWinner",
		},
	}

	view := buildHomeTimelineView(archive.SeasonResultList{Seasons: seasons})
	if view.DefaultSeason != 2025 || view.DefaultPos != 1 || view.IsDefaultLast {
		t.Fatalf("DefaultSeason=%d DefaultPos=%d IsDefaultLast=%t; want 2025, 1, false", view.DefaultSeason, view.DefaultPos, view.IsDefaultLast)
	}
	if !view.Stops[0].DefaultSelected || view.Stops[1].DefaultSelected {
		t.Fatalf("expected 2025 selected and 2026 unselected: %+v", view.Stops)
	}
	if !view.Stops[1].IsInProgress || view.Stops[1].OwnerLabel != "Live" {
		t.Fatalf("expected 2026 live stop label, got %+v", view.Stops[1])
	}
	if !strings.Contains(view.Stops[1].AriaLabel, "Week 17") {
		t.Fatalf("expected Week 17 in aria-label, got %q", view.Stops[1].AriaLabel)
	}

	leaders := buildTrophyLeaders(seasons)
	if len(leaders) != 1 || leaders[0].Label != "Alice" || leaders[0].Wins != 1 {
		t.Fatalf("in-progress 2026 leaked into trophy leaders: %+v", leaders)
	}

	if got := completedWeeksLinkLabel(seasons[1]); got != "Weeks 1–16 completed" {
		t.Fatalf("completedWeeksLinkLabel = %q; want Weeks 1–16 completed", got)
	}
	if got := upcomingWeeksRangeLabel(archive.SeasonResult{InProgress: true, LastCompletedWeek: 14, CurrentWeek: 15, TotalWeeks: 17}); got != "Weeks 16–17 · TBD" {
		t.Fatalf("upcomingWeeksRangeLabel = %q; want Weeks 16–17 · TBD", got)
	}
}

func TestSeasonResultsChampionshipLineupsButtonGating(t *testing.T) {
	var out bytes.Buffer
	err := SeasonResults(archive.SeasonResultList{
		Seasons: []archive.SeasonResult{
			{
				Provider:             archive.ProviderSleeper,
				LeagueID:             3,
				Season:               2025,
				Champion:             "Champ 25",
				RunnerUp:             "Runner 25",
				HasChampionshipScore: true,
				ChampionScore:        "158.14",
				RunnerUpScore:        "154.62",
				FinalWeek:            17,
				ChampionTeamID:       1,
				RunnerUpTeamID:       2,
			},
			{
				Provider:             archive.ProviderESPN,
				LeagueID:             1,
				Season:               2021,
				Champion:             "Champ 21",
				RunnerUp:             "Runner 21",
				HasChampionshipScore: true,
				ChampionScore:        "140.00",
				RunnerUpScore:        "130.00",
				FinalWeek:            17,
				ChampionTeamID:       1,
				RunnerUpTeamID:       2,
			},
			{
				Provider:             archive.ProviderSleeper,
				LeagueID:             4,
				Season:               2026,
				Status:               "in_season",
				InProgress:           true,
				CurrentWeek:          15,
				HasChampionshipScore: true,
				FinalWeek:            17,
				ChampionTeamID:       1,
				RunnerUpTeamID:       2,
			},
		},
	}).Render(context.Background(), &out)
	if err != nil {
		t.Fatalf("render SeasonResults: %v", err)
	}
	html := out.String()
	for _, want := range []string{
		`class="final-bar"`,
		`/app/fragments/matchups-lineups?id=sleeper%3A3&amp;week=17&amp;home=1&amp;away=2`,
		`id="home-lineup-sleeper-3-17"`,
		`aria-label="Inspect 2025 Championship lineups"`,
		`data-lineup-slot="true"`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("SeasonResults missing %q", want)
		}
	}
	for _, unwanted := range []string{
		`Inspect 2021 Championship lineups`,
		`Inspect 2026 Championship lineups`,
		`style="`,
		`<script`,
	} {
		if strings.Contains(strings.ToLower(html), strings.ToLower(unwanted)) {
			t.Fatalf("SeasonResults must not contain %q", unwanted)
		}
	}
}
