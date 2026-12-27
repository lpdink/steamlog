package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lpdink/steamlog/internal/model"
)

var now = time.Unix(1700000000, 0).UTC()

func ptr[T any](x T) *T { return &x }

const account = "42424242"

func fixture(t *testing.T) (string, sources) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "userdata", account, "config")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const local = `"UserLocalConfigStore" { "Software" { "Valve" { "Steam" { "apps" {
		"1" { "LastPlayed" "1699996400" "Playtime" "250" "Playtime2wks" "45" }
		"2" { "LastPlayed" "1700000000" }
		"3" { "Playtime" "0" }
		"4" {}
		"5" { "Playtime2wks" "1" }
		"6" { "LastPlayed" "1690000000" "Playtime2wks" "15" }
		"7" { "Playtime" "1" }
	} } } } }`
	if err := os.WriteFile(filepath.Join(dir, "localconfig.vdf"), []byte(local), 0600); err != nil {
		t.Fatal(err)
	}
	src := sources{
		list: func(p model.Profile) ([]model.Screenshot, []string) {
			if p.Root != root || p.Account != account {
				t.Fatal("wrong profile")
			}
			return []model.Screenshot{
				{AppID: 8, TakenAt: &now, Path: "private.png", TimeSource: "index"},
				{AppID: 1, TakenAt: ptr(now.Add(-time.Minute)), Path: "private.jpg", TimeSource: "mtime"},
				{AppID: 1, Path: "private2.jpg"},
			}, nil
		},
		enrich: func(_ model.Profile, games map[uint32]model.Game) []string {
			for id, name := range map[uint32]string{1: "Fox", 2: "Tool", 3: "Alpha", 4: "Beta", 5: "New", 6: "Old", 7: "One", 8: "Shot", 9: "Unlock"} {
				g, known := games[id]
				if id == 8 && !known {
					continue
				}
				g.AppID, g.Name, g.Type = id, name, "Game"
				if id == 2 {
					g.Type = "Tool"
				}
				if id == 4 {
					g.Type = ""
				}
				g.Installed = ptr(id == 3)
				games[id] = g
			}
			return []string{"ownership unknown"}
		},
		load: func(_ model.Profile, id uint32) (model.AchievementSet, []string) {
			switch id {
			case 1:
				return model.AchievementSet{Total: ptr(10), Unlocked: ptr(5), Items: []model.Achievement{
					{ID: "unknown", Unlocked: true},
					{ID: "first", Unlocked: true, UnlockedAt: ptr(now.Add(-8 * 24 * time.Hour))},
					{ID: "new", Name: "森\n<text>", Description: "hint", Unlocked: true, UnlockedAt: ptr(now.Add(-2 * time.Hour))},
				}}, nil
			case 9:
				return model.AchievementSet{Total: ptr(1), Unlocked: ptr(1), Complete: true, Items: []model.Achievement{
					{ID: "edge", Unlocked: true, UnlockedAt: ptr(now.Add(-7 * 24 * time.Hour))},
				}}, nil
			}
			return model.AchievementSet{}, []string{"no stats"}
		},
	}
	return root, src
}

func execute(t *testing.T, args string) map[string]any {
	t.Helper()
	root, src := fixture(t)
	return executeWith(t, root, src, args)
}

func executeWith(t *testing.T, root string, src sources, args string) map[string]any {
	t.Helper()
	argv := append([]string{"--root", root}, strings.Fields(args)...)
	argv = append(argv, "--account", account)
	var out, stderr bytes.Buffer
	code := run(argv, &out, &stderr, src, now)
	text := out.String()
	var got map[string]any
	if code != 0 || stderr.Len() > 0 || strings.Count(text, "\n") != 1 || json.Unmarshal(out.Bytes(), &got) != nil {
		t.Fatalf("%s: exit %d, stdout %q, stderr %q", args, code, text, stderr.String())
	}
	if strings.Contains(text, account) || strings.Contains(text, root) || strings.Contains(text, "private") && !strings.Contains(args, "--paths") {
		t.Fatalf("unexpected privacy result: %s", text)
	}
	return got
}

func rows(t *testing.T, r map[string]any, ids ...float64) []map[string]any {
	t.Helper()
	items := r["items"].([]any)
	var got []float64
	var data []map[string]any
	for _, raw := range items {
		item := raw.(map[string]any)
		got = append(got, item["app_id"].(float64))
		data = append(data, item)
	}
	if !slices.Equal(got, ids) {
		t.Fatalf("app IDs %v, want %v", got, ids)
	}
	return data
}

func TestBrief(t *testing.T) {
	r := execute(t, "brief")
	items := rows(t, r, 8, 1, 9)
	g := items[1]
	if items[0]["name"] != "Shot" || g["name"] != "Fox" || g["playtime_minutes"] != 250.0 || g["playtime_2_weeks_minutes"] != 45.0 || g["last_played"] == nil {
		t.Fatal(items)
	}
	counts := g["achievements"].(map[string]any)
	unlocks := g["unlocks"].([]any)
	shots := g["screenshots"].([]any)
	if counts["total"] != 10.0 || counts["unlocked"] != 5.0 || counts["complete"] != false || len(unlocks) != 1 || len(shots) != 1 {
		t.Fatal(g)
	}
	u, s := unlocks[0].(map[string]any), shots[0].(map[string]any)
	if u["achievement_name"] != "森\n<text>" || u["at"] != now.Add(-2*time.Hour).Format(time.RFC3339) || s["time_source"] != "mtime" || s["at"] != g["latest_evidence_at"] {
		t.Fatal(g)
	}
	if items[0]["achievements"].(map[string]any)["total"] != nil || r["undated_screenshots"] != 1.0 {
		t.Fatal(r)
	}
	narrow := rows(t, execute(t, "brief --since 30m"), 8, 1)[1]
	if narrow["last_unlock_at"] != u["at"] || len(narrow["unlocks"].([]any)) != 0 || narrow["last_capture_at"] != s["at"] {
		t.Fatal(narrow)
	}
}

func TestGames(t *testing.T) {
	items := rows(t, execute(t, "games --unplayed"), 3, 4)
	if items[0]["playtime_minutes"] != 0.0 || items[1]["playtime_minutes"] != nil || items[0]["owned"] != nil {
		t.Fatal(items)
	}
	rows(t, execute(t, "games --installed --unplayed"), 3)
	rows(t, execute(t, "games --query fOX"), 1)
	rows(t, execute(t, "games --query 8"), 8)
	rows(t, execute(t, "games --query Tool"), 2)
	g := execute(t, "game 1")["game"].(map[string]any)
	if g["last_unlock_at"] == nil || g["last_capture_at"] == nil || len(g["unlocks"].([]any)) != 3 || len(g["screenshots"].([]any)) != 2 {
		t.Fatal(g)
	}
}

func TestOverviewAndRecent(t *testing.T) {
	r := execute(t, "overview --limit 1")
	rows(t, r, 1)
	counts := r["local_records"].(map[string]any)
	if r["matched"] != 2.0 || r["next_offset"] != 1.0 || counts["games"] != 7.0 || counts["unknown_type"] != 1.0 {
		t.Fatal(r)
	}
	old := rows(t, execute(t, "recent --offset 1"), 6)[0]
	if old["playtime_2_weeks_minutes"] != nil {
		t.Fatal("stale two-week minutes", old)
	}
	rows(t, execute(t, "recent --since 1h"), 1)
	rows(t, execute(t, "recent --offset 1000"))
}

func TestEventStreams(t *testing.T) {
	rows(t, execute(t, "timeline --since 7d"), 2, 8, 1, 1, 1, 9)
	events := rows(t, execute(t, "timeline --game 1"), 1, 1, 1, 1)
	for i, kind := range []string{"screenshot", "last_played", "achievement", "achievement"} {
		if events[i]["type"] != kind || events[i]["at"] == nil {
			t.Fatal(events)
		}
	}
	r := execute(t, "achievements --game 1 --since 7d")
	items := rows(t, r, 1)
	if r["achievements"].(map[string]any)["unlocked"] != 5.0 || items[0]["description"] != "hint" {
		t.Fatal(r)
	}
	rows(t, execute(t, "achievements"), 1, 9, 1, 1)
	rows(t, execute(t, "screenshots --game 1 --since 1h"), 1)
	shots := rows(t, execute(t, "screenshots --paths"), 8, 1, 1)
	if shots[0]["path"] != "private.png" || shots[2]["at"] != nil {
		t.Fatal(shots)
	}
}

func TestHelpAndErrors(t *testing.T) {
	root, src := fixture(t)
	for _, cmd := range []string{"", "overview", "brief", "games", "game", "recent", "achievements", "screenshots", "timeline"} {
		args := append([]string{"--root", "hidden-root"}, strings.Fields(cmd+" --help")...)
		var out, stderr bytes.Buffer
		if code := run(args, &out, &stderr, sources{}, now); code != 0 || stderr.Len() != 0 || !strings.Contains(out.String(), "Usage: steamlog") || strings.Contains(out.String(), "hidden-root") {
			t.Errorf("%s --help: %d, %s, %s", cmd, code, &out, &stderr)
		}
	}
	for _, args := range []string{
		"unknown", "--unknown", "game", "game -1", "game 0", "game 4294967296", "game 1 2",
		"games --limit 101", "games --offset -1", "timeline --paths", "achievements --game=",
		"brief --anchor last", "brief --anchor latest --since 2025-02-01", "brief --anchor latest --since 2024-03-01T12:00:00Z",
		"game 1 --unlock-limit 0", "game 1 --unlock-limit 101", "brief --unlock-limit 3", "brief --descriptions",
		"brief --since 0d", "recent --since=", "recent --since 99999999999d",
		"recent --limit private", "screenshots --game private", "achievements --game Fox",
	} {
		var out, stderr bytes.Buffer
		if code := run(strings.Fields(args), &out, &stderr, sources{}, now); code != 2 || out.Len() != 0 || stderr.Len() == 0 || strings.Contains(stderr.String(), "private") {
			t.Errorf("%s: %d, %s, %s", args, code, &out, &stderr)
		}
	}
	for _, args := range [][]string{
		{"game", "999", "--root", root},
		{"recent", "--root", filepath.Join(root, "missing")},
		{"games", "--root", root, "--account", "private"},
	} {
		var out, stderr bytes.Buffer
		if code := run(args, &out, &stderr, src, now); code != 1 || out.Len() != 0 || stderr.Len() == 0 || strings.Contains(stderr.String(), root) || strings.Contains(stderr.String(), "private") {
			t.Errorf("%s: %d, %s, %s", args, code, &out, &stderr)
		}
	}
}

func TestCutoff(t *testing.T) {
	for input, want := range map[string]string{
		"2024-03-01":                "2024-03-01T00:00:00Z",
		"2024-03-01T12:00:00+08:00": "2024-03-01T04:00:00Z",
		"7d":                        now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
	} {
		if got, err := cutoff(input, now); err != nil || got.Format(time.RFC3339) != want {
			t.Errorf("cutoff(%s) = %s, %v", input, got, err)
		}
	}
}

func TestBoundedDiagnosticsAndPreview(t *testing.T) {
	d := diagnostics{}
	for range 100 {
		d.add("test", []string{"missing", "older", "bad", "private/file", "account " + account}, account)
	}
	if d["test"].Warnings != 500 || !slices.Equal(d["test"].Examples, []string{"bad", "missing"}) {
		t.Fatal(d["test"])
	}
	items := []event{{}, {At: &now, AchievementID: "b"}, {At: &now, AchievementID: "a"}, {At: &now, AchievementID: "c"}}
	preview, more := preview(items, 3)
	if more != 1 || len(preview) != 3 || preview[0].AchievementID != "a" || preview[2].AchievementID != "c" {
		t.Fatal(preview, more)
	}
}

func TestMissingPlayData(t *testing.T) {
	root, src := fixture(t)
	if err := os.Remove(filepath.Join(root, "userdata", account, "config", "localconfig.vdf")); err != nil {
		t.Fatal(err)
	}
	src.enrich = func(model.Profile, map[uint32]model.Game) []string { return []string{"catalog unavailable"} }
	src.load = nil // Overview and recent do not need per-game stats.
	p := model.Profile{Root: root, Account: account}
	r, err := report(options{command: "overview", limit: 5}, p, src)
	if err != nil {
		t.Fatal(err)
	}
	c := r["local_records"].(result)
	if c["installed"] != nil || c["with_play_record"] != nil || r["sources"].(diagnostics)["localconfig"].Warnings == 0 {
		t.Fatalf("missing data treated as known: %v", r)
	}
	src.list = nil
	if _, err := report(options{command: "recent", limit: 1}, p, src); err != nil {
		t.Fatal(err)
	}
}

func TestEmptyBrief(t *testing.T) {
	root, src := fixture(t)
	p := model.Profile{Root: root, Account: account}
	// The latest evidence is an unlock for a game with no LastPlayed.
	latest := now.Add(time.Hour)
	src.load = func(_ model.Profile, id uint32) (model.AchievementSet, []string) {
		if id == 9 {
			return model.AchievementSet{Items: []model.Achievement{{UnlockedAt: &latest, Unlocked: true}}}, nil
		}
		return model.AchievementSet{}, nil
	}
	o, err := parse([]string{"brief"}, &bytes.Buffer{}, now.Add(8*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	r, err := report(o, p, src)
	if err != nil || r["matched"] != 0 || r["empty_reason"] != "outside_window" {
		t.Fatal(r, err)
	}
	if r["anchor"] != "now" || !r["latest_available_at"].(*time.Time).Equal(latest) || !strings.Contains(r["hint"].(string), "--anchor latest") {
		t.Fatal(r, err)
	}
	historical := executeWith(t, root, src, "brief --anchor latest --since 30m")
	rows(t, historical, 9)
	if historical["anchor_at"] != latest.Format(time.RFC3339) {
		t.Fatal(historical)
	}
	if r := execute(t, "brief --offset 99"); r["empty_reason"] != nil {
		t.Fatal(r)
	}
	r = result{}
	activity(r, o, nil, nil, nil)
	if r["empty_reason"] != "no_dated_evidence" || r["hint"] != nil {
		t.Fatal(r)
	}
}

func TestEmptyScreenshots(t *testing.T) {
	if r := execute(t, "screenshots --game 9"); r["empty_reason"] != "no_match" {
		t.Fatal(r)
	}
	root, src := fixture(t)
	src.list = func(model.Profile) ([]model.Screenshot, []string) { return nil, []string{"missing cache"} }
	r, err := report(options{command: "screenshots"}, model.Profile{Root: root, Account: account}, src)
	if err != nil || r["empty_reason"] != "incomplete_source" {
		t.Fatal(r, err)
	}
}

func TestExactGameName(t *testing.T) {
	root, src := fixture(t)
	for _, name := range []string{"Fox Run", "Fox"} {
		src.enrich = func(_ model.Profile, games map[uint32]model.Game) []string {
			games[1] = model.Game{AppID: 1, Name: "Fox Run"}
			games[2] = model.Game{AppID: 2, Name: name}
			return nil
		}
		var out, stderr bytes.Buffer
		code := run([]string{"game", "fOx rUn", "--root", root}, &out, &stderr, src, now)
		if name == "Fox Run" {
			if code != 1 || out.Len() > 0 || !strings.Contains(stderr.String(), "games --query") {
				t.Fatal(code, &out, &stderr)
			}
		} else if code != 0 || !strings.Contains(out.String(), `"app_id":1`) {
			t.Fatal(code, &out, &stderr)
		}
	}
}

func TestCandidateEvidence(t *testing.T) {
	root, src := fixture(t)
	enrich, load := src.enrich, src.load
	src.enrich = func(p model.Profile, games map[uint32]model.Game) []string {
		issues := enrich(p, games)
		games[10] = model.Game{AppID: 10, HasPlayEvidence: true}
		games[11] = model.Game{AppID: 11}
		games[12] = model.Game{AppID: 12}
		games[13] = model.Game{AppID: 13, Name: "Aardvark", MachineOnly: true, Installed: ptr(true)}
		games[14] = model.Game{AppID: 14, Type: "Tool"}
		return issues
	}
	src.load = func(p model.Profile, id uint32) (model.AchievementSet, []string) {
		if id == 11 {
			return model.AchievementSet{HasUnlockEvidence: true}, []string{"conflict"}
		}
		return load(p, id)
	}
	src.list = func(model.Profile) ([]model.Screenshot, []string) {
		return []model.Screenshot{
			{AppID: 12, IndexOnly: true, TakenAt: &now, Path: "private.jpg"},
			{AppID: 15, IndexOnly: true, TakenAt: &now},
		}, []string{"missing image"}
	}
	query := func(args string) map[string]any { return executeWith(t, root, src, args) }
	items := rows(t, query("games --unplayed"), 3, 4, 13)
	if items[2]["machine_only"] != true || items[2]["owned"] != nil {
		t.Fatal(items)
	}
	if counts := query("overview")["local_records"].(map[string]any); counts["with_play_record"] != 5.0 {
		t.Fatal(counts)
	}
	rows(t, query("games --query 14 --unplayed"))
	rows(t, query("games --query 15"))
	rows(t, query("screenshots --paths"))
	rows(t, query("timeline --game 12"))
	g := query("game 12")["game"].(map[string]any)
	if g["last_capture_at"] != nil || len(g["screenshots"].([]any)) != 0 {
		t.Fatal(g)
	}
}

func TestLookupDiagnostics(t *testing.T) {
	root, src := fixture(t)
	lookup := func(args string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		argv := append([]string{"--root", root}, strings.Fields(args)...)
		code := run(argv, &out, &stderr, src, now)
		text := stderr.String()
		if code != 1 || out.Len() != 0 || len(text) > 180 || strings.Contains(text, root) || strings.Contains(text, account) || strings.Contains(text, "private") {
			t.Fatal(code, &out, text)
		}
		return text
	}
	if text := lookup("game 999"); strings.Contains(text, "incomplete") || !strings.Contains(text, "not found") {
		t.Fatal(text)
	}
	path := filepath.Join(root, "userdata", account, "config", "localconfig.vdf")
	if err := os.WriteFile(path, []byte(`"UserLocalConfigStore" { "private"`), 0600); err != nil {
		t.Fatal(err)
	}
	if text := lookup("game 999"); !strings.Contains(text, "localconfig") || strings.Contains(text, "catalog") {
		t.Fatal(text)
	}
	src.list = func(model.Profile) ([]model.Screenshot, []string) {
		return nil, []string{root, account, strings.Repeat("private", 1000)}
	}
	src.enrich = func(model.Profile, map[uint32]model.Game) []string { return []string{"catalog unavailable"} }
	for _, args := range []string{"game private", "screenshots --game 999", "achievements --game 999", "timeline --game 999"} {
		if text := lookup(args); !strings.Contains(text, "localconfig, catalog, screenshots") {
			t.Fatal(text)
		}
	}
}

func TestDemoEventsAndDescriptionLimit(t *testing.T) {
	root, src := fixture(t)
	src.enrich = func(_ model.Profile, games map[uint32]model.Game) []string {
		g := games[1]
		g.Type, g.Name = "Demo", "Sample"
		games[1] = g
		return nil
	}
	prefix := strings.Repeat("🌱", descriptionLimit)
	src.load = func(_ model.Profile, id uint32) (model.AchievementSet, []string) {
		if id != 1 {
			return model.AchievementSet{}, nil
		}
		return model.AchievementSet{Items: []model.Achievement{
			{ID: "a", Unlocked: true, UnlockedAt: &now, Description: prefix + strings.Repeat("森", 65536)},
			{ID: "b", Unlocked: true, UnlockedAt: &now, Description: prefix},
		}}, nil
	}
	query := func(args string) map[string]any { return executeWith(t, root, src, args) }
	rows(t, query("games --query Sample"), 1)
	rows(t, query("games --query 1"), 1)
	rows(t, query("screenshots"), 8, 1, 1)
	rows(t, query("timeline --since 7d"), 1, 1, 2, 8, 1, 1)
	items := rows(t, query("achievements"), 1, 1)
	if items[0]["description"] != prefix || items[0]["description_truncated"] != true || items[1]["description"] != prefix || items[1]["description_truncated"] != nil {
		t.Fatal("unexpected Unicode truncation or marker")
	}
}

func TestLatestBrief(t *testing.T) {
	root, src := fixture(t)
	list, load := src.list, src.load
	var scans int
	calls := make(map[uint32]int)
	src.list = func(p model.Profile) ([]model.Screenshot, []string) {
		scans++
		shots, issues := list(p)
		return append(shots, model.Screenshot{AppID: 1, IndexOnly: true, TakenAt: ptr(now.Add(24 * time.Hour))}), issues
	}
	src.load = func(p model.Profile, id uint32) (model.AchievementSet, []string) {
		calls[id]++
		if calls[id] > 1 {
			t.Fatalf("loaded app %d twice", id)
		}
		return load(p, id)
	}
	var out, stderr bytes.Buffer
	args := []string{"brief", "--anchor", "latest", "--root", root}
	if code := run(args, &out, &stderr, src, now.Add(30*24*time.Hour)); code != 0 {
		t.Fatal(code, &stderr)
	}
	var r map[string]any
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if scans != 1 || r["anchor"] != "latest" || r["anchor_at"] != now.Format(time.RFC3339) || r["since"] != now.Add(-7*24*time.Hour).Format(time.RFC3339) {
		t.Fatal(scans, r)
	}
	g := rows(t, r, 8, 1, 9)[1]
	if len(g["unlocks"].([]any)) != 1 || len(g["screenshots"].([]any)) != 1 || g["playtime_2_weeks_minutes"] != nil {
		t.Fatal(g)
	}
	rows(t, execute(t, "brief --anchor latest --since 30s"), 8)

	// LastPlayed alone can anchor a window. Undated evidence cannot.
	src.list = func(model.Profile) ([]model.Screenshot, []string) { return nil, nil }
	src.load = func(model.Profile, uint32) (model.AchievementSet, []string) {
		return model.AchievementSet{Items: []model.Achievement{{ID: "undated", Unlocked: true}}}, nil
	}
	r = executeWith(t, root, src, "brief --anchor latest")
	rows(t, r, 1)
	if r["anchor_at"] != now.Add(-time.Hour).Format(time.RFC3339) {
		t.Fatal(r)
	}
	if err := os.Remove(filepath.Join(root, "userdata", account, "config", "localconfig.vdf")); err != nil {
		t.Fatal(err)
	}
	r = executeWith(t, root, src, "brief --anchor latest")
	rows(t, r)
	if r["anchor_at"] != nil || r["since"] != nil || r["empty_reason"] != "no_dated_evidence" {
		t.Fatal(r)
	}
}

func TestGameUnlockPreview(t *testing.T) {
	root, src := fixture(t)
	src.list = func(model.Profile) ([]model.Screenshot, []string) {
		return slices.Repeat([]model.Screenshot{{AppID: 1, TakenAt: &now}}, 4), nil
	}
	src.load = func(model.Profile, uint32) (model.AchievementSet, []string) {
		var set model.AchievementSet
		for i := range 12 {
			set.Items = append(set.Items, model.Achievement{ID: string(rune('a' + i)), Unlocked: true,
				UnlockedAt: ptr(now.Add(time.Duration(i) * time.Hour)), Description: strings.Repeat("森", descriptionLimit+1)})
		}
		return set, nil
	}
	for args, want := range map[string]int{"game 1": 3, "game Fox --unlock-limit 10 --descriptions": 10, "game 1 --unlock-limit 1": 1, "game 1 --unlock-limit 100": 12} {
		g := executeWith(t, root, src, args)["game"].(map[string]any)
		unlocks := g["unlocks"].([]any)
		if len(unlocks) != want || len(g["screenshots"].([]any)) != 3 || g["more_screenshots"] != 1.0 || (want < 12 && g["more_unlocks"] != float64(12-want)) {
			t.Fatal(args, g)
		}
		first := unlocks[0].(map[string]any)
		if first["achievement_id"] != "l" {
			t.Fatal(first)
		}
		if strings.Contains(args, "--descriptions") {
			if first["description_truncated"] != true || first["description"] != strings.Repeat("森", descriptionLimit) {
				t.Fatal(first)
			}
		} else if first["description"] != nil || first["description_truncated"] != nil {
			t.Fatal(first)
		}
	}
}
