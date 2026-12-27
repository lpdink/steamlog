package main

import (
	"cmp"
	"slices"
	"time"

	"github.com/lpdink/steamlog/internal/model"
)

type achievementCoverage struct {
	Checked  int `json:"games_checked"`
	Complete int `json:"complete_lists"`
	Undated  int `json:"undated_unlocks"`
}

type counts struct {
	Unlocked *int `json:"unlocked"`
	Total    *int `json:"total"`
	Complete bool `json:"complete"`
}

type event struct {
	AppID           uint32     `json:"app_id,omitempty"`
	Name            string     `json:"name,omitempty"`
	Type            string     `json:"type,omitempty"`
	At              *time.Time `json:"at"`
	AchievementID   string     `json:"achievement_id,omitempty"`
	AchievementName string     `json:"achievement_name,omitempty"`
	Description     string     `json:"description,omitempty"`
	TimeSource      string     `json:"time_source,omitempty"`
	Path            string     `json:"path,omitempty"`
}

type detail struct {
	model.Game
	Latest          *time.Time `json:"latest_evidence_at"`
	Achievements    counts     `json:"achievements"`
	Unlocks         []event    `json:"unlocks"`
	MoreUnlocks     int        `json:"more_unlocks,omitempty"`
	Screenshots     []event    `json:"screenshots"`
	MoreScreenshots int        `json:"more_screenshots,omitempty"`
}

func activity(r result, o options, games []model.Game, shots map[uint32][]model.Screenshot, load func(uint32) model.AchievementSet) {
	var events []event
	var details []detail
	var undatedShots int
	for _, g := range games {
		totals, unlocks, captures, undated := o.evidence(g.AppID, shots[g.AppID], load)
		undatedShots += undated
		if o.command == "brief" || o.command == "game" {
			d := detail{Game: g, Achievements: totals}
			if dated(g.LastPlayed, o.since) {
				d.Latest = g.LastPlayed
			}
			d.Unlocks, d.MoreUnlocks = d.preview(unlocks)
			d.Screenshots, d.MoreScreenshots = d.preview(captures)
			if o.command == "game" {
				r["game"] = d
				return
			}
			if d.Latest != nil {
				details = append(details, d)
			}
			continue
		}
		if o.appID != 0 && o.command != "screenshots" {
			r["achievements"] = totals
		}
		add := func(kind string, e event) {
			e.AppID, e.Name, e.Type = g.AppID, g.Name, kind
			events = append(events, e)
		}
		if o.command == "timeline" && dated(g.LastPlayed, o.since) {
			add("last_played", event{At: g.LastPlayed})
		}
		for _, e := range unlocks {
			add("achievement", e)
		}
		for _, e := range captures {
			add("screenshot", e)
		}
	}
	if undatedShots > 0 {
		r["undated_screenshots"] = undatedShots
	}
	if o.command == "brief" {
		slices.SortFunc(details, func(a, b detail) int {
			return cmp.Or(b.Latest.Compare(*a.Latest), cmp.Compare(a.AppID, b.AppID))
		})
		page(r, o, details)
		return
	}
	slices.SortFunc(events, compareEvents)
	page(r, o, events)
}

func (o options) evidence(id uint32, shots []model.Screenshot, load func(uint32) model.AchievementSet) (totals counts, unlocks, captures []event, undatedShots int) {
	if o.command != "screenshots" {
		set := load(id)
		totals = counts{Unlocked: set.Unlocked, Total: set.Total, Complete: set.Complete}
		for _, a := range set.Items {
			if !o.include(a.UnlockedAt) {
				continue
			}
			e := event{At: a.UnlockedAt, AchievementID: a.ID, AchievementName: a.Name}
			if o.command == "achievements" {
				e.Description = a.Description
			}
			unlocks = append(unlocks, e)
		}
	}
	if o.command != "achievements" {
		for _, shot := range shots {
			if shot.TakenAt == nil {
				undatedShots++
			}
			if o.include(shot.TakenAt) {
				e := event{At: shot.TakenAt, TimeSource: shot.TimeSource}
				if o.paths {
					e.Path = shot.Path
				}
				captures = append(captures, e)
			}
		}
	}
	return totals, unlocks, captures, undatedShots
}

func (o options) include(t *time.Time) bool {
	return dated(t, o.since) || (o.since == nil && o.command != "timeline")
}

func (d *detail) preview(items []event) ([]event, int) {
	slices.SortFunc(items, compareEvents)
	if len(items) > 0 {
		if t := items[0].At; t != nil && (d.Latest == nil || t.After(*d.Latest)) {
			d.Latest = t
		}
	}
	n := min(3, len(items))
	return append([]event{}, items[:n]...), len(items) - n
}

func compareEvents(a, b event) int {
	switch {
	case a.At == nil && b.At != nil:
		return 1
	case a.At != nil && b.At == nil:
		return -1
	case a.At != nil && !a.At.Equal(*b.At):
		return b.At.Compare(*a.At)
	}
	return cmp.Or(cmp.Compare(a.AppID, b.AppID), cmp.Compare(a.Type, b.Type),
		cmp.Compare(a.AchievementID, b.AchievementID), cmp.Compare(a.TimeSource, b.TimeSource), cmp.Compare(a.Path, b.Path))
}
