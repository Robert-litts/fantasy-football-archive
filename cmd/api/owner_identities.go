package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/diagnosticsview"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
)

const (
	defaultOwnerIdentitiesFile       = "owner-identities.json"
	ownerIdentitiesSchemaVersion int = 1
)

type ownerIdentitiesESPNLister interface {
	GetAllLeagues(context.Context) ([]db.GetAllLeaguesRow, error)
	GetTeamsByLeagueYear(context.Context, int32) ([]db.GetTeamsByLeagueYearRow, error)
}

type ownerIdentitiesSleeperLister interface {
	ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error)
	ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error)
}

type ownerIdentitiesFile struct {
	SchemaVersion int              `json:"schema_version"`
	GeneratedAt   string           `json:"generated_at,omitempty"`
	Instructions  []string         `json:"instructions,omitempty"`
	Owners        *[]ownerIdentity `json:"owners"`
}

type ownerIdentity struct {
	Name    string               `json:"name"`
	ESPN    ownerIdentityESPN    `json:"espn,omitempty"`
	Sleeper ownerIdentitySleeper `json:"sleeper,omitempty"`
}

type ownerIdentityESPN struct {
	Names []string `json:"names,omitempty"`
}

type ownerIdentitySleeper struct {
	OwnerIDs     []string `json:"owner_ids,omitempty"`
	Usernames    []string `json:"usernames,omitempty"`
	DisplayNames []string `json:"display_names,omitempty"`
}

func ownerIdentitiesPathFromEnv(getenv func(string) string) string {
	if path := strings.TrimSpace(getenv("OWNER_IDENTITIES_FILE")); path != "" {
		return path
	}
	return defaultOwnerIdentitiesFile
}

func ensureOwnerIdentitiesFile(ctx context.Context, path string, espn ownerIdentitiesESPNLister, sleeper ownerIdentitiesSleeperLister, logger *slog.Logger) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect owner identities file: %w", err)
	}

	file, err := buildStarterOwnerIdentities(ctx, espn, sleeper)
	if err != nil {
		return fmt.Errorf("discover owner identities: %w", err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create owner identities directory: %w", err)
	}

	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("encode owner identities starter file: %w", err)
	}
	data = append(data, '\n')

	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create owner identities temporary file: %w", err)
	}
	tempPath := temp.Name()
	tempClosed := false
	defer func() {
		if !tempClosed {
			_ = temp.Close()
		}
		if tempPath != "" {
			_ = os.Remove(tempPath)
		}
	}()

	n, err := temp.Write(data)
	if err != nil {
		return fmt.Errorf("write owner identities temporary file: %w", err)
	}
	if n != len(data) {
		return fmt.Errorf("write owner identities temporary file: %w", io.ErrShortWrite)
	}
	if err := temp.Chmod(0o644); err != nil {
		return fmt.Errorf("set owner identities file permissions: %w", err)
	}
	if err := temp.Sync(); err != nil {
		return fmt.Errorf("sync owner identities temporary file: %w", err)
	}
	if err := temp.Close(); err != nil {
		tempClosed = true
		return fmt.Errorf("close owner identities temporary file: %w", err)
	}
	tempClosed = true

	if err := os.Link(tempPath, path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		return fmt.Errorf("publish owner identities file: %w", err)
	}
	if err := os.Remove(tempPath); err != nil {
		return fmt.Errorf("remove owner identities temporary file: %w", err)
	}
	tempPath = ""

	dirFile, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open owner identities directory for sync: %w", err)
	}
	if err := dirFile.Sync(); err != nil {
		_ = dirFile.Close()
		return fmt.Errorf("sync owner identities directory: %w", err)
	}
	if err := dirFile.Close(); err != nil {
		return fmt.Errorf("close owner identities directory: %w", err)
	}

	if logger != nil {
		logger.Info("owner identities starter file created", "path", path)
	}
	return nil
}

func buildStarterOwnerIdentities(ctx context.Context, espn ownerIdentitiesESPNLister, sleeper ownerIdentitiesSleeperLister) (ownerIdentitiesFile, error) {
	identitiesByName := make(map[string]*ownerIdentity)

	if espn != nil {
		leagues, err := espn.GetAllLeagues(ctx)
		if err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				return ownerIdentitiesFile{}, fmt.Errorf("list ESPN leagues: %w", err)
			}
			leagues = nil
		}
		for _, league := range leagues {
			teams, err := espn.GetTeamsByLeagueYear(ctx, league.ID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				return ownerIdentitiesFile{}, fmt.Errorf("list ESPN teams for league %d: %w", league.ID, err)
			}
			for _, team := range teams {
				for _, name := range splitESPNOwnerNames(team.Owners) {
					identity := identityForName(identitiesByName, name)
					identity.ESPN.Names = appendUniqueSorted(identity.ESPN.Names, name)
				}
			}
		}
	}

	if sleeper != nil {
		reports, err := sleeper.ListLeagueReports(ctx)
		if err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				return ownerIdentitiesFile{}, fmt.Errorf("list Sleeper leagues: %w", err)
			}
			reports = nil
		}
		sleeperOwnersByID := make(map[string]*ownerIdentitySleeper)
		for _, report := range reports {
			teams, err := sleeper.ListTeamsByLeague(ctx, report.LeagueID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				return ownerIdentitiesFile{}, fmt.Errorf("list Sleeper teams for league %d: %w", report.LeagueID, err)
			}
			for _, team := range teams {
				ownerID := cleanOwnerIdentityValue(team.OwnerID)
				if ownerID == "" {
					continue
				}
				record := sleeperOwnersByID[ownerID]
				if record == nil {
					record = &ownerIdentitySleeper{}
					sleeperOwnersByID[ownerID] = record
				}
				record.OwnerIDs = appendUniqueSorted(record.OwnerIDs, ownerID)
				if displayName := cleanOwnerIdentityValue(team.DisplayName.String); displayName != "" {
					record.DisplayNames = appendUniqueSorted(record.DisplayNames, displayName)
				}
				if username := cleanOwnerIdentityValue(team.Username.String); username != "" {
					record.Usernames = appendUniqueSorted(record.Usernames, username)
				}
			}
		}

		ownerIDs := make([]string, 0, len(sleeperOwnersByID))
		for ownerID := range sleeperOwnersByID {
			ownerIDs = append(ownerIDs, ownerID)
		}
		sort.Strings(ownerIDs)
		for _, ownerID := range ownerIDs {
			sleeperIdentity := sleeperOwnersByID[ownerID]
			name := starterSleeperOwnerName(*sleeperIdentity)
			identity := identityForName(identitiesByName, name)
			identity.Sleeper.OwnerIDs = appendUniqueSorted(identity.Sleeper.OwnerIDs, sleeperIdentity.OwnerIDs...)
			identity.Sleeper.DisplayNames = appendUniqueSorted(identity.Sleeper.DisplayNames, sleeperIdentity.DisplayNames...)
			identity.Sleeper.Usernames = appendUniqueSorted(identity.Sleeper.Usernames, sleeperIdentity.Usernames...)
		}
	}

	owners := make([]ownerIdentity, 0, len(identitiesByName))
	for _, identity := range identitiesByName {
		owners = append(owners, *identity)
	}
	sort.Slice(owners, func(i, j int) bool {
		return owners[i].Name < owners[j].Name
	})

	return ownerIdentitiesFile{
		SchemaVersion: ownerIdentitiesSchemaVersion,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		Instructions: []string{
			"Group identifiers that belong to the same person into one owner object.",
			"Set name to the canonical owner name you want displayed in stats.",
			"Sleeper owner_ids are the most stable identifiers; keep them when possible.",
			"After editing this file, restart the app so combined stats use the updated mapping.",
		},
		Owners: &owners,
	}, nil
}

func parseOwnerIdentitiesFile(path string) (map[string]string, error) {
	if strings.TrimSpace(path) == "" {
		return map[string]string{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, err
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var file ownerIdentitiesFile
	if err := decoder.Decode(&file); err != nil {
		return nil, fmt.Errorf("invalid OWNER_IDENTITIES_FILE: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("invalid OWNER_IDENTITIES_FILE: file must contain exactly one JSON value")
	}
	if file.SchemaVersion != ownerIdentitiesSchemaVersion {
		return nil, fmt.Errorf("invalid OWNER_IDENTITIES_FILE: schema_version must be %d", ownerIdentitiesSchemaVersion)
	}
	if file.Owners == nil {
		return nil, errors.New("invalid OWNER_IDENTITIES_FILE: owners must be present and non-null")
	}

	aliases := make(map[string]string)
	for _, owner := range *file.Owners {
		canonical := cleanOwnerIdentityValue(owner.Name)
		if canonical == "" {
			return nil, errors.New("invalid OWNER_IDENTITIES_FILE: owner names must be non-empty")
		}
		for _, alias := range ownerAliasesForIdentity(owner) {
			if err := addOwnerIdentityAlias(aliases, alias, canonical); err != nil {
				return nil, err
			}
		}
	}

	return aliases, nil
}

func ownerAliasesForIdentity(owner ownerIdentity) []string {
	aliases := []string{owner.Name}
	aliases = append(aliases, owner.ESPN.Names...)
	aliases = append(aliases, owner.Sleeper.OwnerIDs...)
	aliases = append(aliases, owner.Sleeper.Usernames...)
	aliases = append(aliases, owner.Sleeper.DisplayNames...)
	return aliases
}

func addOwnerIdentityAlias(aliases map[string]string, alias, canonical string) error {
	alias = cleanOwnerIdentityValue(alias)
	canonical = cleanOwnerIdentityValue(canonical)
	if alias == "" {
		return errors.New("invalid OWNER_IDENTITIES_FILE: owner identifiers must be non-empty")
	}
	if canonical == "" {
		return errors.New("invalid OWNER_IDENTITIES_FILE: owner names must be non-empty")
	}
	if existing, ok := aliases[alias]; ok && existing != canonical {
		return fmt.Errorf("invalid OWNER_IDENTITIES_FILE: alias %q maps to both %q and %q", alias, existing, canonical)
	}
	aliases[alias] = canonical
	return nil
}

func mergeOwnerAliases(base, overrides map[string]string) (map[string]string, error) {
	normalizedBase, err := normalizeOwnerAliasMap(base, "owner identity aliases")
	if err != nil {
		return nil, err
	}
	normalizedOverrides, err := normalizeOwnerAliasMap(overrides, "OWNER_ALIASES_JSON")
	if err != nil {
		return nil, err
	}

	merged := make(map[string]string, len(normalizedBase)+len(normalizedOverrides))
	for alias, canonical := range normalizedBase {
		merged[alias] = canonical
	}
	for alias, canonical := range normalizedOverrides {
		merged[alias] = canonical
	}

	keys := make([]string, 0, len(merged))
	for alias := range merged {
		keys = append(keys, alias)
	}
	sort.Strings(keys)

	flattened := make(map[string]string, len(merged))
	for _, alias := range keys {
		canonical, err := resolveOwnerAlias(alias, merged)
		if err != nil {
			return nil, err
		}
		flattened[alias] = canonical
	}
	return flattened, nil
}

func normalizeOwnerAliasMap(aliases map[string]string, source string) (map[string]string, error) {
	keys := make([]string, 0, len(aliases))
	for alias := range aliases {
		keys = append(keys, alias)
	}
	sort.Strings(keys)

	normalized := make(map[string]string, len(aliases))
	for _, alias := range keys {
		normalizedAlias := cleanOwnerIdentityValue(alias)
		normalizedCanonical := cleanOwnerIdentityValue(aliases[alias])
		if normalizedAlias == "" || normalizedCanonical == "" {
			return nil, fmt.Errorf("invalid %s: aliases and canonical names must be non-empty", source)
		}
		if existing, ok := normalized[normalizedAlias]; ok && existing != normalizedCanonical {
			return nil, fmt.Errorf("invalid %s: normalized alias %q maps to both %q and %q", source, normalizedAlias, existing, normalizedCanonical)
		}
		normalized[normalizedAlias] = normalizedCanonical
	}
	return normalized, nil
}

func resolveOwnerAlias(alias string, aliases map[string]string) (string, error) {
	path := make([]string, 0)
	positions := make(map[string]int)
	current := alias
	for {
		positions[current] = len(path)
		path = append(path, current)

		next, ok := aliases[current]
		if !ok {
			return current, nil
		}
		if next == current {
			return current, nil
		}
		if start, ok := positions[next]; ok {
			cycle := append([]string(nil), path[start:]...)
			first := 0
			for i := 1; i < len(cycle); i++ {
				if cycle[i] < cycle[first] {
					first = i
				}
			}
			rotated := append(append([]string(nil), cycle[first:]...), cycle[:first]...)
			cycle = append(rotated, rotated[0])
			for i := range cycle {
				cycle[i] = fmt.Sprintf("%q", cycle[i])
			}
			return "", fmt.Errorf("owner alias cycle detected: %s", strings.Join(cycle, " -> "))
		}
		current = next
	}
}

func identityForName(identities map[string]*ownerIdentity, name string) *ownerIdentity {
	name = cleanOwnerIdentityValue(name)
	identity := identities[name]
	if identity == nil {
		identity = &ownerIdentity{Name: name}
		identities[name] = identity
	}
	return identity
}

func starterSleeperOwnerName(owner ownerIdentitySleeper) string {
	if len(owner.DisplayNames) > 0 {
		return owner.DisplayNames[0]
	}
	if len(owner.Usernames) > 0 {
		return owner.Usernames[0]
	}
	if len(owner.OwnerIDs) > 0 {
		return owner.OwnerIDs[0]
	}
	return "Unknown"
}

func appendUniqueSorted(values []string, additions ...string) []string {
	seen := make(map[string]bool, len(values)+len(additions))
	result := make([]string, 0, len(values)+len(additions))
	for _, value := range append(values, additions...) {
		cleaned := cleanOwnerIdentityValue(value)
		if cleaned == "" || seen[cleaned] {
			continue
		}
		seen[cleaned] = true
		result = append(result, cleaned)
	}
	sort.Strings(result)
	return result
}

func cleanOwnerIdentityValue(value string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
}

func splitESPNOwnerNames(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		cleaned := cleanOwnerIdentityValue(part)
		if cleaned == "" {
			continue
		}
		key := strings.ToLower(cleaned)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cleaned)
	}
	return out
}

func buildOwnerIdentityDiagnostics(
	ctx context.Context,
	espn ownerIdentitiesESPNLister,
	sleeper ownerIdentitiesSleeperLister,
	mainSleeperLeagueID string,
	ownerAliases map[string]string,
	identitiesFile string,
) diagnosticsview.OwnerIdentityReport {
	report := diagnosticsview.OwnerIdentityReport{
		IdentitiesFile: strings.TrimSpace(identitiesFile),
		AliasCount:     len(ownerAliases),
	}

	resolveCanonical := func(raw string) string {
		cleaned := cleanOwnerIdentityValue(raw)
		if cleaned == "" {
			return ""
		}
		if ownerAliases != nil {
			if canonical, ok := ownerAliases[cleaned]; ok && cleanOwnerIdentityValue(canonical) != "" {
				return cleanOwnerIdentityValue(canonical)
			}
		}
		return cleaned
	}

	type espnAcc struct {
		rawName        string
		normalizedName string
		canonicalName  string
		seasons        map[int32]bool
	}
	espnByRaw := make(map[string]*espnAcc)

	if espn == nil {
		report.Warnings = append(report.Warnings, "ESPN database is not configured; showing Sleeper owners only.")
	} else {
		leagues, err := espn.GetAllLeagues(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			report.Warnings = append(report.Warnings, "Unable to list ESPN leagues for identity diagnostics: "+err.Error())
		} else {
			for _, league := range leagues {
				teams, err := espn.GetTeamsByLeagueYear(ctx, league.ID)
				if err != nil {
					if !errors.Is(err, sql.ErrNoRows) {
						report.Warnings = append(report.Warnings, fmt.Sprintf("Unable to load ESPN teams for season %d.", league.Year))
					}
					continue
				}
				for _, team := range teams {
					for _, rawPart := range splitESPNOwnerNames(team.Owners) {
						acc := espnByRaw[rawPart]
						if acc == nil {
							acc = &espnAcc{
								rawName:        rawPart,
								normalizedName: rawPart,
								canonicalName:  resolveCanonical(rawPart),
								seasons:        make(map[int32]bool),
							}
							espnByRaw[rawPart] = acc
						}
						if league.Year > 0 {
							acc.seasons[league.Year] = true
						}
					}
				}
			}
		}
	}

	type sleeperAcc struct {
		ownerID       string
		displayNames  []string
		usernames     []string
		canonicalName string
		seasons       map[int32]bool
	}
	sleeperByID := make(map[string]*sleeperAcc)

	if sleeper != nil {
		reports, err := sleeper.ListLeagueReports(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			report.Warnings = append(report.Warnings, "Unable to list Sleeper leagues for identity diagnostics: "+err.Error())
		} else {
			selectedReports := selectCanonicalDiagnosticReports(reports, mainSleeperLeagueID)
			for _, league := range selectedReports {
				teams, err := sleeper.ListTeamsByLeague(ctx, league.LeagueID)
				if err != nil {
					if !errors.Is(err, sql.ErrNoRows) {
						report.Warnings = append(report.Warnings, fmt.Sprintf("Unable to load Sleeper teams for season %d.", league.Season))
					}
					continue
				}
				for _, team := range teams {
					ownerID := cleanOwnerIdentityValue(team.OwnerID)
					if ownerID == "" {
						continue
					}
					acc := sleeperByID[ownerID]
					if acc == nil {
						acc = &sleeperAcc{
							ownerID: ownerID,
							seasons: make(map[int32]bool),
						}
						sleeperByID[ownerID] = acc
					}
					if dn := cleanOwnerIdentityValue(team.DisplayName.String); dn != "" {
						acc.displayNames = appendUniqueSorted(acc.displayNames, dn)
					}
					if un := cleanOwnerIdentityValue(team.Username.String); un != "" {
						acc.usernames = appendUniqueSorted(acc.usernames, un)
					}
					if league.Season > 0 {
						acc.seasons[league.Season] = true
					}
				}
			}
		}
	}

	for _, acc := range sleeperByID {
		canonical := ""
		if ownerAliases != nil {
			if mapped, ok := ownerAliases[acc.ownerID]; ok && cleanOwnerIdentityValue(mapped) != "" {
				canonical = cleanOwnerIdentityValue(mapped)
			}
		}
		if canonical == "" && len(acc.displayNames) > 0 {
			canonical = resolveCanonical(acc.displayNames[0])
		}
		if canonical == "" && len(acc.usernames) > 0 {
			canonical = resolveCanonical(acc.usernames[0])
		}
		if canonical == "" {
			canonical = acc.ownerID
		}
		acc.canonicalName = canonical
	}

	espnByCanonical := make(map[string][]*espnAcc)
	for _, acc := range espnByRaw {
		espnByCanonical[acc.canonicalName] = append(espnByCanonical[acc.canonicalName], acc)
	}
	sleeperByCanonical := make(map[string][]*sleeperAcc)
	for _, acc := range sleeperByID {
		sleeperByCanonical[acc.canonicalName] = append(sleeperByCanonical[acc.canonicalName], acc)
	}

	for canonical, eList := range espnByCanonical {
		sList := sleeperByCanonical[canonical]
		if len(sList) == 0 {
			continue
		}
		merged := diagnosticsview.MergedOwnerEntry{CanonicalName: canonical}
		seasons := make(map[int32]bool)
		for _, e := range eList {
			merged.ESPNNames = appendUniqueSorted(merged.ESPNNames, e.normalizedName)
			for season := range e.seasons {
				seasons[season] = true
			}
		}
		for _, s := range sList {
			merged.SleeperOwnerIDs = appendUniqueSorted(merged.SleeperOwnerIDs, s.ownerID)
			merged.SleeperDisplays = appendUniqueSorted(merged.SleeperDisplays, s.displayNames...)
			for season := range s.seasons {
				seasons[season] = true
			}
		}
		merged.Seasons = sortedSeasons(seasons)
		report.MergedOwners = append(report.MergedOwners, merged)
	}
	sort.Slice(report.MergedOwners, func(i, j int) bool {
		return report.MergedOwners[i].CanonicalName < report.MergedOwners[j].CanonicalName
	})
	report.MergedCount = len(report.MergedOwners)

	for _, e := range espnByRaw {
		if len(sleeperByCanonical[e.canonicalName]) > 0 {
			continue
		}
		report.UnmergedESPN = append(report.UnmergedESPN, diagnosticsview.ESPNOwnerEntry{
			RawName:        e.rawName,
			NormalizedName: e.normalizedName,
			CanonicalName:  e.canonicalName,
			Seasons:        sortedSeasons(e.seasons),
		})
	}
	sort.Slice(report.UnmergedESPN, func(i, j int) bool {
		return report.UnmergedESPN[i].RawName < report.UnmergedESPN[j].RawName
	})

	for _, s := range sleeperByID {
		if len(espnByCanonical[s.canonicalName]) > 0 {
			continue
		}
		report.UnmergedSleeper = append(report.UnmergedSleeper, diagnosticsview.SleeperOwnerEntry{
			OwnerID:       s.ownerID,
			DisplayNames:  s.displayNames,
			Usernames:     s.usernames,
			CanonicalName: s.canonicalName,
			Seasons:       sortedSeasons(s.seasons),
		})
	}
	sort.Slice(report.UnmergedSleeper, func(i, j int) bool {
		li := sDisplaySortKey(report.UnmergedSleeper[i])
		lj := sDisplaySortKey(report.UnmergedSleeper[j])
		if li != lj {
			return li < lj
		}
		return report.UnmergedSleeper[i].OwnerID < report.UnmergedSleeper[j].OwnerID
	})

	return report
}

func selectCanonicalDiagnosticReports(reports []sleeperdb.ListLeagueReportsRow, mainSleeperLeagueID string) []sleeperdb.ListLeagueReportsRow {
	canonicalID := strings.TrimSpace(mainSleeperLeagueID)
	if canonicalID == "" {
		found := make(map[string]bool)
		for _, r := range reports {
			if cid := strings.TrimSpace(r.CanonicalLeagueID); cid != "" {
				found[cid] = true
			}
		}
		if len(found) == 1 {
			for cid := range found {
				canonicalID = cid
			}
		}
	}
	if canonicalID == "" {
		return reports
	}
	selected := make([]sleeperdb.ListLeagueReportsRow, 0, len(reports))
	for _, r := range reports {
		if strings.TrimSpace(r.CanonicalLeagueID) == canonicalID {
			selected = append(selected, r)
		}
	}
	if len(selected) == 0 {
		return reports
	}
	return selected
}

func sDisplaySortKey(entry diagnosticsview.SleeperOwnerEntry) string {
	if len(entry.DisplayNames) > 0 {
		return strings.ToLower(entry.DisplayNames[0])
	}
	if len(entry.Usernames) > 0 {
		return strings.ToLower(entry.Usernames[0])
	}
	return strings.ToLower(entry.OwnerID)
}

func sortedSeasons(seasons map[int32]bool) []int32 {
	out := make([]int32, 0, len(seasons))
	for season := range seasons {
		out = append(out, season)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
