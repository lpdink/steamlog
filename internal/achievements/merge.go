package achievements

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/lpdink/steamlog/internal/model"
)

func merge(lib libraryStats, stats BinaryStats) (model.AchievementSet, bool) {
	// A conflict can invalidate the exact count without erasing evidence of play.
	set := model.AchievementSet{
		Total:             lib.Total,
		Unlocked:          lib.Unlocked,
		HasUnlockEvidence: lib.Unlocked != nil && *lib.Unlocked > 0,
	}
	var conflict, countConflict bool
	if stats.Total > 0 {
		if set.Total != nil && *set.Total != stats.Total {
			set.Total = nil
			conflict = true
		} else {
			set.Total = &stats.Total
		}
	}
	if stats.HasAchievementData {
		n := len(stats.Unlocked)
		countConflict = set.Unlocked != nil && *set.Unlocked != n
		set.Unlocked = &n
	}

	byID := make(map[string]model.Achievement)
	locked := make(map[string]bool)
	badTime := make(map[string]bool)
	add := func(id, name, desc string, stamp int64) {
		set.HasUnlockEvidence = true
		item := byID[id]
		item.ID, item.Unlocked = id, true
		item.Name = cmp.Or(item.Name, name)
		item.Description = cmp.Or(item.Description, desc)
		mismatch := stamp > 0 && item.UnlockedAt != nil && item.UnlockedAt.Unix() != stamp
		if stamp < 0 || stamp > 1<<32-1 || mismatch {
			badTime[id] = true
			item.UnlockedAt = nil
			conflict = true
		} else if stamp > 0 && !badTime[id] {
			t := time.Unix(stamp, 0).UTC()
			item.UnlockedAt = &t
		}
		byID[id] = item
	}
	// Prefer client-localized text, then fill missing fields from the schema.
	for _, items := range [][]libraryItem{lib.Highlight, lib.Hidden, lib.Unachieved} {
		for _, item := range items {
			if item.ID == "" || item.Achieved == nil {
				if item.Achieved != nil && *item.Achieved && set.Unlocked != nil && *set.Unlocked == 0 {
					countConflict = true
				}
				conflict = true
				continue
			}
			if !*item.Achieved {
				locked[item.ID] = true
				continue
			}
			add(item.ID, item.Name, item.Description, item.Time)
		}
	}
	for _, item := range stats.Unlocked {
		add(item.ID, item.Name, item.Description, item.UnlockedAt)
	}
	set.Items = make([]model.Achievement, 0, len(byID))
	for _, item := range byID {
		if locked[item.ID] {
			delete(locked, item.ID)
			countConflict = true
		}
		set.Items = append(set.Items, item)
	}
	slices.SortFunc(set.Items, compareUnlocks)

	// Keep positive observations, but do not present a union of disagreeing
	// snapshots as an exact count.
	if set.Total != nil && len(byID)+len(locked) > *set.Total {
		set.Total = nil
		conflict = true
	}
	if set.Total != nil && set.Unlocked != nil && *set.Unlocked > *set.Total-len(locked) {
		countConflict = true
	}
	if countConflict || (set.Unlocked != nil && len(byID) > *set.Unlocked) {
		set.Unlocked = nil
		conflict = true
	}
	set.Complete = !conflict && set.Unlocked != nil && len(byID) == *set.Unlocked
	return set, conflict
}

func compareUnlocks(a, b model.Achievement) int {
	switch {
	case a.UnlockedAt == nil && b.UnlockedAt != nil:
		return 1
	case a.UnlockedAt != nil && b.UnlockedAt == nil:
		return -1
	case a.UnlockedAt != nil:
		if c := b.UnlockedAt.Compare(*a.UnlockedAt); c != 0 {
			return c
		}
	}
	return strings.Compare(a.ID, b.ID)
}
