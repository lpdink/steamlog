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
	AppID                uint32     `json:"app_id,omitempty"`
	Name                 string     `json:"name,omitempty"`
	Type                 string     `json:"type,omitempty"`
	At                   *time.Time `json:"at"`
	AchievementID        string     `json:"achievement_id,omitempty"`
	AchievementName      string     `json:"achievement_name,omitempty"`
	Description          string     `json:"description,omitempty"`
	DescriptionTruncated bool       `json:"description_truncated,omitempty"`
	TimeSource           string     `json:"time_source,omitempty"`
	Path                 string     `json:"path,omitempty"`
}

type detail struct {
	model.Game
	Latest          *time.Time `json:"latest_evidence_at"`
	LastUnlock      *time.Time `json:"last_unlock_at"`
	LastCapture     *time.Time `json:"last_capture_at"`
	Achievements    counts     `json:"achievements"`
	Unlocks         []event    `json:"unlocks"`
	MoreUnlocks     int        `json:"more_unlocks,omitempty"`
	Screenshots     []event    `json:"screenshots"`
	MoreScreenshots int        `json:"more_screenshots,omitempty"`
}

func activity(r result, o options, games []model.Game, shots map[uint32][]model.Screenshot, load func(uint32) model.AchievementSet) {
	var events []event
	var details []detail
	var latest *time.Time
	var undatedShots int
	for _, g := range games {
		d, undated := o.evidence(g, shots[g.AppID], load)
		undatedShots += undated
		if o.command == "brief" || o.command == "game" {
			d.Latest = later(g.LastPlayed, later(d.LastUnlock, d.LastCapture))
			if o.command == "game" {
				d.Unlocks, d.MoreUnlocks = preview(d.Unlocks, o.unlockLimit)
				d.Screenshots, d.MoreScreenshots = preview(d.Screenshots, 3)
				r["game"] = d
				return
			}
			latest = later(latest, d.Latest)
			if dated(d.Latest, o.since) {
				details = append(details, d)
			}
			continue
		}
		if o.appID != 0 && o.command != "screenshots" {
			r["achievements"] = d.Achievements
		}
		add := func(kind string, e event) {
			e.AppID, e.Name, e.Type = g.AppID, g.Name, kind
			events = append(events, e)
		}
		if o.command == "timeline" && dated(g.LastPlayed, o.since) {
			add("last_played", event{At: g.LastPlayed})
		}
		for _, e := range d.Unlocks {
			add("achievement", e)
		}
		for _, e := range d.Screenshots {
			add("screenshot", e)
		}
	}
	if undatedShots > 0 {
		r["undated_screenshots"] = undatedShots
	}
	if o.command == "brief" {
		brief(r, o, details, latest)
		return
	}
	slices.SortFunc(events, compareEvents)
	page(r, o, events)
}

func brief(r result, o options, details []detail, latest *time.Time) {
	anchor := &o.now
	if o.anchor == "latest" {
		anchor = latest
		// The final cutoff is known only after visiting every game once.
		if latest != nil {
			start := latest.Add(-o.span)
			o.since = &start
			details = slices.DeleteFunc(details, func(d detail) bool { return d.Latest.Before(start) })
		}
	}
	r["anchor"], r["anchor_at"], r["since"] = o.anchor, anchor, o.since
	slices.SortFunc(details, func(a, b detail) int {
		return cmp.Or(b.Latest.Compare(*a.Latest), cmp.Compare(a.AppID, b.AppID))
	})
	items := page(r, o, details)
	for i := range items {
		d := &items[i]
		if o.anchor == "latest" {
			before := func(e event) bool { return !dated(e.At, o.since) }
			d.Unlocks = slices.DeleteFunc(d.Unlocks, before)
			d.Screenshots = slices.DeleteFunc(d.Screenshots, before)
		}
		d.Unlocks, d.MoreUnlocks = preview(d.Unlocks, 3)
		d.Screenshots, d.MoreScreenshots = preview(d.Screenshots, 3)
	}
	if len(details) == 0 {
		r["latest_available_at"] = latest
		r["empty_reason"] = "no_dated_evidence"
		if latest != nil {
			r["empty_reason"] = "outside_window"
			r["hint"] = "Try brief --anchor latest --since 7d for the seven days ending at the last recorded activity."
		}
	}
}

func later(a, b *time.Time) *time.Time {
	if a == nil || b != nil && b.After(*a) {
		return b
	}
	return a
}

func (o options) evidence(g model.Game, shots []model.Screenshot, load func(uint32) model.AchievementSet) (detail, int) {
	d := detail{Game: g}
	var undatedShots int
	if o.command != "screenshots" {
		set := load(g.AppID)
		d.Achievements = counts{Unlocked: set.Unlocked, Total: set.Total, Complete: set.Complete}
		for _, a := range set.Items {
			d.LastUnlock = later(d.LastUnlock, a.UnlockedAt)
			if !o.include(a.UnlockedAt) {
				continue
			}
			e := event{At: a.UnlockedAt, AchievementID: a.ID, AchievementName: a.Name}
			if o.command == "achievements" || o.descriptions {
				e.Description, e.DescriptionTruncated = shortDescription(a.Description)
			}
			d.Unlocks = append(d.Unlocks, e)
		}
	}
	if o.command != "achievements" {
		for _, shot := range shots {
			d.LastCapture = later(d.LastCapture, shot.TakenAt)
			if shot.TakenAt == nil {
				undatedShots++
			}
			if o.include(shot.TakenAt) {
				e := event{At: shot.TakenAt, TimeSource: shot.TimeSource}
				if o.paths {
					e.Path = shot.Path
				}
				d.Screenshots = append(d.Screenshots, e)
			}
		}
	}
	return d, undatedShots
}

const descriptionLimit = 512

func shortDescription(text string) (string, bool) {
	remaining := descriptionLimit
	for i := range text {
		if remaining == 0 {
			return text[:i], true
		}
		remaining--
	}
	return text, false
}

func (o options) include(t *time.Time) bool {
	return dated(t, o.since) || (o.since == nil && o.command != "timeline" && o.command != "brief")
}

func preview(items []event, limit int) ([]event, int) {
	slices.SortFunc(items, compareEvents)
	n := min(limit, len(items))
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
