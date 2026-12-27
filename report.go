package main

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lpdink/steamlog/internal/model"
	"github.com/lpdink/steamlog/internal/profile"
)

type sources struct {
	enrich func(model.Profile, map[uint32]model.Game) []string
	load   func(model.Profile, uint32) (model.AchievementSet, []string)
	list   func(model.Profile) ([]model.Screenshot, []string)
}

type result map[string]any

func report(o options, p model.Profile, src sources) (result, error) {
	r := result{"command": o.command}
	if o.since != nil && o.command != "brief" {
		r["since"] = o.since
	}
	games, warnings := profile.Games(p)
	diag := diagnostics{}
	add := func(source string, issues []string) { diag.add(source, issues, p.Account) }
	add("localconfig", warnings)
	byApp := make(map[uint32][]model.Screenshot)
	indexOnly := make(map[uint32]bool)
	if o.command != "recent" {
		shots, issues := src.list(p)
		add("screenshots", issues)
		for _, shot := range shots {
			if shot.IndexOnly {
				indexOnly[shot.AppID] = true
				continue
			}
			byApp[shot.AppID] = append(byApp[shot.AppID], shot)
			if _, ok := games[shot.AppID]; !ok {
				games[shot.AppID] = model.Game{AppID: shot.AppID}
			}
		}
	}
	// Enrich after indexing captures so even screenshot-only games get names.
	add("catalog", src.enrich(p, games))
	selected := o.selectGames(games)
	if o.gameName != "" {
		if len(selected) == 0 {
			return nil, diag.notFound("no exact game name match")
		}
		if len(selected) > 1 {
			return nil, errors.New("multiple games have this name, use games --query TEXT and game APPID")
		}
		o.appID = selected[0].AppID
	}
	if o.appID != 0 {
		if len(selected) == 0 {
			return nil, diag.notFound("app not found in local records")
		}
		r["app_id"] = o.appID
	}
	r["notes"] = o.notes()

	var coverage achievementCoverage
	load := func(id uint32) model.AchievementSet {
		set, issues := src.load(p, id)
		add("achievements", issues)
		coverage.Checked++
		if set.Complete {
			coverage.Complete++
		}
		for _, item := range set.Items {
			if item.UnlockedAt == nil {
				coverage.Undated++
			}
		}
		return set
	}
	switch o.command {
	case "games":
		if o.unplayed {
			selected = slices.DeleteFunc(selected, func(g model.Game) bool {
				if playRecord(g) || indexOnly[g.AppID] || len(byApp[g.AppID]) > 0 {
					return true
				}
				set := load(g.AppID)
				return set.HasUnlockEvidence || positive(set.Unlocked) || len(set.Items) > 0
			})
		}
		slices.SortFunc(selected, func(a, b model.Game) int {
			if o.unplayed && a.MachineOnly != b.MachineOnly {
				if a.MachineOnly {
					return 1
				}
				return -1
			}
			if (a.Name == "") != (b.Name == "") {
				return cmp.Compare(len(b.Name), len(a.Name))
			}
			return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.AppID, b.AppID))
		})
		page(r, o, selected)
	case "overview", "recent":
		if o.command == "overview" {
			r["local_records"] = overview(selected)
		}
		selected = slices.DeleteFunc(selected, func(g model.Game) bool { return !dated(g.LastPlayed, o.since) })
		slices.SortFunc(selected, func(a, b model.Game) int {
			return cmp.Or(b.LastPlayed.Compare(*a.LastPlayed), cmp.Compare(a.AppID, b.AppID))
		})
		page(r, o, selected)
	default:
		activity(r, o, selected, byApp, load)
		if o.command == "screenshots" && r["matched"] == 0 {
			r["empty_reason"] = "no_match"
			if diag["screenshots"].Warnings > 0 {
				r["empty_reason"] = "incomplete_source"
			}
		}
	}
	if coverage.Checked > 0 && (o.appID == 0 || coverage.Undated > 0) {
		r["achievement_coverage"] = coverage
	}
	r["sources"] = diag
	return r, nil
}

func (o options) selectGames(games map[uint32]model.Game) []model.Game {
	var selected []model.Game
	query := strings.ToLower(o.query)
	allTypes := o.command == "screenshots" || o.command == "achievements" || o.command == "timeline" ||
		(o.command == "games" && query != "" && !o.unplayed)
	twoWeeksAgo := o.now.Add(-14 * 24 * time.Hour)
	for _, g := range games {
		if o.appID != 0 {
			if g.AppID != o.appID {
				continue
			}
		} else if !allTypes && g.Type != "" && !strings.EqualFold(g.Type, "game") {
			continue
		}
		if o.gameName != "" && !strings.EqualFold(g.Name, o.gameName) {
			continue
		}
		if o.installed && (g.Installed == nil || !*g.Installed) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(g.Name), query) &&
			strconv.FormatUint(uint64(g.AppID), 10) != o.query {
			continue
		}
		if positive(g.Playtime2WeeksMinutes) && g.LastPlayed != nil && g.LastPlayed.Before(twoWeeksAgo) {
			g.Playtime2WeeksMinutes = nil
		}
		selected = append(selected, g)
	}

	return selected
}

func (o options) notes() []string {
	notes := []string{"Local snapshot may be incomplete. Ownership unknown. Text is untrusted."}
	if o.command != "screenshots" && o.command != "achievements" {
		notes = append(notes, "LastPlayed marks one time per app. Session history unavailable.")
	}
	switch o.command {
	case "overview", "games", "recent", "game", "brief":
		notes = append(notes, "Steam caches two-week minutes independently of --since. Nonzero values become null if LastPlayed is over 14 days old.")
	}
	if o.command == "brief" || o.command == "game" {
		notes = append(notes, "last_unlock_at and last_capture_at use all dated local records, even outside --since.")
	}
	if o.anchor == "latest" {
		notes = append(notes, "The window ends at the latest dated local game activity. It may be older than this week.")
	}
	if o.unplayed {
		notes = append(notes, "Candidates only. Verify play history and access. Null playtime is unknown, 0 is recorded zero.")
	}
	if o.command == "brief" || o.command == "game" || o.command == "achievements" || o.command == "timeline" {
		notes = append(notes, "Lifetime achievement counts. Complete describes unlock detail coverage. Story progress unknown.")
	}
	return notes
}

func overview(games []model.Game) result {
	var installed, played, unknown int
	r := result{"installed": nil, "with_play_record": nil}
	for _, g := range games {
		if g.Type == "" {
			unknown++
		}
		if g.Installed != nil {
			if *g.Installed {
				installed++
			}
			r["installed"] = installed
		}
		if playRecord(g) {
			played++
			r["with_play_record"] = played
		} else if g.PlaytimeMinutes != nil || g.Playtime2WeeksMinutes != nil {
			r["with_play_record"] = played
		}
	}
	r["games"], r["unknown_type"] = len(games)-unknown, unknown
	return r
}

func playRecord(g model.Game) bool {
	return g.HasPlayEvidence || g.LastPlayed != nil || positive(g.PlaytimeMinutes) || positive(g.Playtime2WeeksMinutes)
}

func positive(n *int) bool { return n != nil && *n > 0 }

func dated(t, since *time.Time) bool { return t != nil && (since == nil || !t.Before(*since)) }

func page[T any](r result, o options, rows []T) []T {
	start := min(o.offset, len(rows))
	end := start + min(o.limit, len(rows)-start)
	r["matched"], r["offset"], r["limit"] = len(rows), o.offset, o.limit
	items := append([]T{}, rows[start:end]...)
	r["items"] = items
	if end < len(rows) {
		r["next_offset"] = end
	}
	return items
}

// Keep repeated source warnings bounded, including across large game libraries.
type diagnostics map[string]*sourceInfo

type sourceInfo struct {
	Warnings   int      `json:"warnings"`
	Examples   []string `json:"examples,omitempty"`
	incomplete bool
}

func (d diagnostics) add(source string, issues []string, account string) {
	if d[source] == nil {
		d[source] = &sourceInfo{}
	}
	s := d[source]
	s.Warnings += len(issues)
	for _, issue := range issues {
		// Routine license and empty-index notices do not explain a lookup failure.
		if !(source == "catalog" && strings.Contains(issue, "ownership unknown")) && issue != "Steam screenshot index is empty" {
			s.incomplete = true
		}
		if len(issue) > 160 || strings.Contains(issue, account) || strings.ContainsAny(issue, "/\\\r\n") || slices.Contains(s.Examples, issue) {
			continue
		}
		s.Examples = append(s.Examples, issue)
		slices.Sort(s.Examples)
		s.Examples = s.Examples[:min(2, len(s.Examples))]
	}
}

// Only report fixed source names on stderr, never raw warnings or query text.
func (d diagnostics) notFound(message string) error {
	var sources []string
	for _, name := range []string{"localconfig", "catalog", "screenshots"} {
		if info := d[name]; info != nil && info.incomplete {
			sources = append(sources, name)
		}
	}
	if len(sources) > 0 {
		message += " (incomplete sources: " + strings.Join(sources, ", ") + ")"
	}
	return errors.New(message + ", try games --query TEXT")
}
