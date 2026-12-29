package templates

import (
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
		if got.HasTransition || got.HasSleeper || !got.HasESPN {
			t.Fatalf("unexpected flags: %+v", got)
		}
		if got.ESPNSpurPath != "" {
			t.Fatalf("expected no ESPNSpurPath for ESPN-only, got %q", got.ESPNSpurPath)
		}
		if got.ESPNTrackPath == "" || got.SleeperTrackPath != "" {
			t.Fatalf("unexpected track paths: espn=%q sleeper=%q", got.ESPNTrackPath, got.SleeperTrackPath)
		}
		if got.LeftBulletLabel != "E" || got.RightBulletLabel != "E" {
			t.Fatalf("unexpected bullets: left=%q right=%q", got.LeftBulletLabel, got.RightBulletLabel)
		}
		if got.DefaultSeason != 2021 || got.Stops[0].Season != 2020 || got.Stops[1].Season != 2021 {
			t.Fatalf("unexpected ordering/default: default=%d stops=%+v", got.DefaultSeason, got.Stops)
		}
		if got.ViewBoxWidth < 640 {
			t.Fatalf("ViewBoxWidth = %d; want >= 640", got.ViewBoxWidth)
		}
		if got.ViewBoxHeight != 184 {
			t.Fatalf("ViewBoxHeight = %d; want 184", got.ViewBoxHeight)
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
		if got.ESPNSpurPath != "" || got.ESPNTrackPath != "" || got.SleeperTrackPath == "" {
			t.Fatalf("unexpected track paths: %+v", got)
		}
		if got.LeftBulletLabel != "S" || got.RightBulletLabel != "S" || !got.LeftBulletIsSleeper || !got.RightBulletIsSleeper {
			t.Fatalf("unexpected bullets: %+v", got)
		}
		if got.Stops[0].OwnerLabel != "Only Team" {
			t.Fatalf("OwnerLabel = %q; want fallback to Champion", got.Stops[0].OwnerLabel)
		}
	})

	t.Run("4-season mixed E2E shape", func(t *testing.T) {
		got := buildHomeTimelineView(archive.SeasonResultList{
			Seasons: []archive.SeasonResult{
				{Provider: archive.ProviderSleeper, LeagueID: 3, Season: 2025, Champion: "S25", ChampionOwner: "Mike"},
				{Provider: archive.ProviderSleeper, LeagueID: 2, Season: 2024, Champion: "S24", ChampionOwner: "Rob"},
				{Provider: archive.ProviderESPN, LeagueID: 9, Season: 2021, Champion: "E21", ChampionOwner: "Chris"},
				{Provider: archive.ProviderESPN, LeagueID: 8, Season: 2020, Champion: "E20", ChampionOwner: ""},
			},
		})
		if !got.HasTransition || !got.HasESPN || !got.HasSleeper {
			t.Fatalf("expected transition flags, got %+v", got)
		}
		if got.ESPNTrackPath == "" || got.SleeperTrackPath == "" || got.ESPNSpurPath == "" || got.TransferAccentPath == "" {
			t.Fatalf("expected all transition SVG paths to be populated: %+v", got)
		}
		if got.DefaultSeason != 2025 || got.DefaultSeasonAttr != "2025" {
			t.Fatalf("unexpected default season: %d (%q)", got.DefaultSeason, got.DefaultSeasonAttr)
		}
		if got.Stops[0].Season != 2020 || got.Stops[1].Season != 2021 || got.Stops[2].Season != 2024 || got.Stops[3].Season != 2025 {
			t.Fatalf("expected chronological stops, got %+v", got.Stops)
		}
		if !got.Stops[1].IsTransferHub {
			t.Fatalf("expected 2021 stop to be marked IsTransferHub")
		}
		if got.Stops[0].IsTransferHub || got.Stops[2].IsTransferHub || got.Stops[3].IsTransferHub {
			t.Fatalf("only last ESPN stop should be IsTransferHub: %+v", got.Stops)
		}
		if !got.Stops[3].DefaultSelected || got.Stops[3].DefaultSelectedStr != "true" {
			t.Fatalf("expected 2025 stop to be default selected")
		}
		if got.Stops[0].OwnerLabel != "E20" {
			t.Fatalf("expected fallback OwnerLabel=E20, got %q", got.Stops[0].OwnerLabel)
		}
		if got.ViewBoxWidth < 640 {
			t.Fatalf("ViewBoxWidth = %d; want >= 640", got.ViewBoxWidth)
		}
		if got.ViewBoxHeight != 184 {
			t.Fatalf("ViewBoxHeight = %d; want 184", got.ViewBoxHeight)
		}
	})

	t.Run("13-season mixed production shape with truncation and TBD fallback", func(t *testing.T) {
		longOwner := "SuperLongOwnerNameExceedingTwenty"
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
		if got.Stops[0].OwnerLabel != "TBD" {
			t.Fatalf("empty champion+owner OwnerLabel = %q; want TBD", got.Stops[0].OwnerLabel)
		}
		lastLabel := got.Stops[12].OwnerLabel
		if len([]rune(lastLabel)) != 20 || !strings.HasSuffix(lastLabel, "…") {
			t.Fatalf("expected 20-rune truncated label with ellipsis, got %q (%d runes)", lastLabel, len([]rune(lastLabel)))
		}
		if !got.Stops[8].IsTransferHub || got.Stops[8].Season != 2021 {
			t.Fatalf("expected 2021 at index 8 to be transfer hub, got %+v", got.Stops[8])
		}
		if got.ViewBoxWidth <= 700 {
			t.Fatalf("expected expanded ViewBoxWidth for 13 seasons, got %d", got.ViewBoxWidth)
		}
		if got.LeftBulletLabel != "E" || got.RightBulletLabel != "S" {
			t.Fatalf("unexpected terminal bullets: %q -> %q", got.LeftBulletLabel, got.RightBulletLabel)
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
	// Mike: 2 (latest 2025), Rob: 2 (latest 2024), Alice: 2 (latest 2023),
	// Bob: 1 (2021), Mystery Team: 1 (2020, not linkable), Zed: 1 (2018), Aaron: 1 (2017)
	want := []struct {
		label    string
		wins     int
		linkable bool
	}{
		{label: "Mike", wins: 2, linkable: true},
		{label: "Rob", wins: 2, linkable: true},
		{label: "Alice", wins: 2, linkable: true},
		{label: "Bob", wins: 1, linkable: true},
		{label: "Mystery Team", wins: 1, linkable: false},
		{label: "Zed", wins: 1, linkable: true},
		{label: "Aaron", wins: 1, linkable: true},
	}

	if len(got) != len(want) {
		t.Fatalf("len(leaders) = %d; want %d (%+v)", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Label != w.label || got[i].Wins != w.wins || got[i].Linkable != w.linkable {
			t.Fatalf("leader[%d] = %+v; want label=%q wins=%d linkable=%v", i, got[i], w.label, w.wins, w.linkable)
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
