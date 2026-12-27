package achievements

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lpdink/steamlog/internal/model"
)

func testProfile(t *testing.T) model.Profile {
	return model.Profile{Root: t.TempDir(), Account: "123"}
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func writeLibrary(t *testing.T, p model.Profile, data string) {
	t.Helper()
	writeFile(t, filepath.Join(p.Root, "userdata", p.Account, "config", "librarycache", "42.json"), data)
}

func section(fields string) string {
	return `[["achievements",{"version":1,"data":{` + fields + `}}]]`
}

func writeStats(t *testing.T, p model.Profile, cache string) {
	t.Helper()
	dir := filepath.Join(p.Root, "appcache", "stats")
	bits := obj("0", str("name", "A")+obj("display", obj("name", str("english", "First"))+obj("desc", str("schinese", "第一步")))) +
		obj("1", str("name", "B")+obj("display", obj("name", str("schinese", "乙")+str("english", "Second"))+obj("desc", str("english", "Second step")))) +
		obj("2", str("name", "C"))
	writeFile(t, filepath.Join(dir, "UserGameStatsSchema_42.bin"), schema(group("1", bits)))
	writeFile(t, filepath.Join(dir, "UserGameStats_"+p.Account+"_42.bin"), cache)
}

func TestLoadMerged(t *testing.T) {
	p := testProfile(t)
	writeLibrary(t, p, section(`"nTotal":3,"nAchieved":2,
		"vecHighlight":[{"strID":"A","strName":"甲","bAchieved":true}],
		"vecAchievedHidden":[{"strID":"A","bAchieved":true,"rtUnlocked":100}],
		"vecUnachieved":[{"strID":"C","bAchieved":false}]`)+`["other",{}]]`)
	writeStats(t, p, user(obj("1", num("data", 3)+obj("AchievementTimes", num("1", 200)))))
	set, w := Load(p, 42)
	if len(w) != 0 || !set.Complete || *set.Total != 3 || *set.Unlocked != 2 || len(set.Items) != 2 {
		t.Fatalf("got %+v, %v", set, w)
	}
	b, a := set.Items[0], set.Items[1]
	if !b.Unlocked || b.ID != "B" || b.Name != "乙" || b.Description != "Second step" || *b.UnlockedAt != time.Unix(200, 0).UTC() {
		t.Fatalf("binary item: %+v", b)
	}
	if !a.Unlocked || a.ID != "A" || a.Name != "甲" || a.Description != "第一步" || *a.UnlockedAt != time.Unix(100, 0).UTC() {
		t.Fatalf("merged item: %+v", a)
	}
}

func TestLoadPartialAndSorted(t *testing.T) {
	p := testProfile(t)
	writeLibrary(t, p, `[["other",{}]]`+section(`"nTotal":8,"nAchieved":5,"vecHighlight":[
		{"strID":"D","bAchieved":true}, {"strID":"B","bAchieved":true,"rtUnlocked":10},
		{"strID":"C","bAchieved":true,"rtUnlocked":0}, {"strID":"A","bAchieved":true,"rtUnlocked":10},
		{"strID":"E","bAchieved":false}]`)[1:])
	set, w := Load(p, 42)
	if len(w) != 0 || set.Complete || *set.Unlocked != 5 || len(set.Items) != 4 {
		t.Fatalf("got %+v, %v", set, w)
	}
	for i, id := range []string{"A", "B", "C", "D"} {
		if item := set.Items[i]; item.ID != id || (item.UnlockedAt == nil) != (i >= 2) {
			t.Fatalf("unexpected order or time: %+v", set.Items)
		}
	}
}

func TestLoadZeroAndUnknown(t *testing.T) {
	for _, tc := range []struct {
		name, json, binary     string
		knownTotal, knownCount bool
	}{
		{"missing", "", "", false, false},
		{"placeholder", section(`"nTotal":0,"nAchieved":0`), "", false, false},
		{"no total", section(`"nAchieved":0`), "", false, false},
		{"no count", section(`"nTotal":3`), "", true, false},
		{"schema only", section(`"nTotal":0,"nAchieved":0`), user(""), true, false},
		{"explicit zero", section(`"nTotal":3,"nAchieved":0`), user(""), true, true},
		{"zero mask", `[["other",{}]]`, user(obj("1", num("data", 0))), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testProfile(t)
			if tc.json != "" {
				writeLibrary(t, p, tc.json)
			}
			if tc.binary != "" {
				writeStats(t, p, tc.binary)
			}
			set, w := Load(p, 42)
			if len(w) != 0 || set.HasUnlockEvidence || set.Complete != tc.knownCount ||
				(set.Total != nil) != tc.knownTotal || (set.Unlocked != nil) != tc.knownCount ||
				(set.Unlocked != nil && *set.Unlocked != 0) || set.Items == nil || len(set.Items) != 0 {
				t.Fatalf("got %+v, %v", set, w)
			}
		})
	}
}

func TestLoadConflict(t *testing.T) {
	for _, tc := range []struct {
		name, fields        string
		total, count, stamp bool
	}{
		{"totals", `"nTotal":4,"nAchieved":1`, false, true, true},
		{"counts", `"nTotal":3,"nAchieved":2`, true, false, true},
		{"different unlocks", `"nTotal":3,"nAchieved":1,"vecHighlight":[{"strID":"B","bAchieved":true}]`, true, false, true},
		{"locked", `"vecUnachieved":[{"strID":"A","bAchieved":false}]`, true, false, true},
		{"times", `"vecHighlight":[{"strID":"A","bAchieved":true,"rtUnlocked":9},{"strID":"A","bAchieved":true,"rtUnlocked":10}]`, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testProfile(t)
			writeLibrary(t, p, section(tc.fields))
			writeStats(t, p, user(obj("1", num("data", 1)+obj("AchievementTimes", num("0", 10)))))
			set, w := Load(p, 42)
			if len(w) != 1 || !set.HasUnlockEvidence || set.Complete || (set.Total != nil) != tc.total ||
				(set.Unlocked != nil) != tc.count || len(set.Items) == 0 || (set.Items[0].UnlockedAt != nil) != tc.stamp {
				t.Fatalf("got %+v, %v", set, w)
			}
		})
	}
}

func TestLoadFallbackAndPrivacy(t *testing.T) {
	p := testProfile(t)
	writeStats(t, p, user(obj("1", num("data", 1))))
	writeLibrary(t, p, section(`"nTotal":0,"nAchieved":0`))
	set, w := Load(p, 42)
	if len(w) != 0 || !set.Complete || *set.Unlocked != 1 || set.Items[0].UnlockedAt != nil {
		t.Fatalf("got %+v, %v", set, w)
	}
	other := model.Profile{Root: p.Root, Account: "456"}
	if set, w := Load(other, 42); len(w) != 0 || set.HasUnlockEvidence || set.Total != nil || len(set.Items) != 0 {
		t.Fatalf("cross-account data: %+v, %v", set, w)
	}
	for _, account := range []string{"../123", "0123", "0", ""} {
		if set, w := Load(model.Profile{Root: p.Root, Account: account}, 42); len(w) != 1 || set.Total != nil {
			t.Fatalf("invalid account: %+v, %v", set, w)
		}
	}
	var prior []string
	for _, b := range []string{`{`, section(`"nTotal":1,"nAchieved":2`), section(`"nAchieved":-1`), `[["achievements",{}]]`, `[]bad`} {
		writeLibrary(t, p, b)
		set, w := Load(p, 42)
		if !set.Complete || len(set.Items) != 1 || len(w) != 1 ||
			strings.Contains(w[0], p.Root) || strings.Contains(w[0], p.Account) || (prior != nil && !slices.Equal(w, prior)) {
			t.Fatalf("got %+v, %v", set, w)
		}
		prior = w
	}
	writeStats(t, p, "bad")
	writeLibrary(t, p, section(`"nTotal":3,"nAchieved":1,"vecHighlight":[{"strID":"A","bAchieved":true,"strDescription":"from JSON"}]`))
	set, w = Load(p, 42)
	if len(w) != 1 || !set.Complete || set.Items[0].Description != "from JSON" {
		t.Fatalf("got %+v, %v", set, w)
	}
}

func TestLoadInconsistentLibrary(t *testing.T) {
	p := testProfile(t)
	for _, fields := range []string{
		`"nTotal":3,"nAchieved":0,"vecHighlight":[{"bAchieved":true}]`,
		`"nTotal":1,"nAchieved":1,"vecUnachieved":[{"strID":"A","bAchieved":false}]`,
		`"nTotal":1,"nAchieved":1,"vecHighlight":[{"strID":"A","bAchieved":true},{"strID":"B","bAchieved":true}]`,
	} {
		writeLibrary(t, p, section(fields))
		set, w := Load(p, 42)
		if len(w) != 1 || set.Complete || set.Unlocked != nil {
			t.Fatalf("got %+v, %v", set, w)
		}
	}
}

func TestAccountLink(t *testing.T) {
	p := testProfile(t)
	writeLibrary(t, p, section(`"nTotal":1,"nAchieved":1`))
	if err := os.Symlink(p.Account, filepath.Join(p.Root, "userdata", "456")); err != nil {
		t.Skip("symlinks unavailable")
	}
	p.Account = "456"
	if set, w := Load(p, 42); set.Total != nil || set.HasUnlockEvidence || set.Complete || len(w) != 1 {
		t.Fatalf("followed account link: %+v, %v", set, w)
	}
}

func TestUnlockEvidenceSurvivesCountConflict(t *testing.T) {
	p := testProfile(t)
	other := model.Profile{Root: p.Root, Account: "456"}
	writeLibrary(t, p, section(`"nTotal":3,"nAchieved":2`))
	writeStats(t, p, user(obj("1", num("data", 0))))
	writeLibrary(t, other, section(`"nTotal":3,"nAchieved":0`))
	writeStats(t, other, user(obj("1", num("data", 0))))

	set, w := Load(p, 42)
	if !set.HasUnlockEvidence || set.Unlocked != nil || set.Complete || len(set.Items) != 0 || len(w) != 1 {
		t.Fatalf("conflicting count: %+v, %v", set, w)
	}
	set, w = Load(other, 42)
	if set.HasUnlockEvidence || set.Unlocked == nil || *set.Unlocked != 0 || !set.Complete || len(w) != 0 {
		t.Fatalf("other account: %+v, %v", set, w)
	}
}

func TestUnlockEvidenceWithoutCount(t *testing.T) {
	p := testProfile(t)
	writeLibrary(t, p, section(`"vecHighlight":[{"strID":"A","bAchieved":true}]`))
	set, w := Load(p, 42)
	if !set.HasUnlockEvidence || set.Unlocked != nil || set.Complete || len(set.Items) != 1 || len(w) != 0 {
		t.Fatalf("unlock without summary: %+v, %v", set, w)
	}
}
