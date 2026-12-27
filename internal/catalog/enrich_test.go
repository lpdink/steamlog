package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/lpdink/steamlog/internal/model"
)

func put(t *testing.T, root, path, data string) {
	t.Helper()
	name := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func manifest(t *testing.T, root string, id int, flags string) {
	t.Helper()
	put(t, root, fmt.Sprintf("steamapps/appmanifest_%d.acf", id),
		fmt.Sprintf(`"AppState" { "AppID" "%d" "name" "Manifest title" "StateFlags" %q }`, id, flags))
}

func TestEnrich(t *testing.T) {
	p := model.Profile{Root: t.TempDir(), Account: "42"}
	other := filepath.Join(t.TempDir(), "Other Library")
	put(t, p.Root, "appcache/appinfo.vdf", appFile(41).String())
	put(t, p.Root, "steamapps/libraryfolders.vdf", fmt.Sprintf(`"LibraryFolders" {
		"0" { "path" %q "apps" { "90" "1" } }
		"1" { "path" %q }
	}`, p.Root, other))
	manifest(t, p.Root, 11, "6")
	manifest(t, other, 21, "4")
	manifest(t, other, 22, "1")
	manifest(t, other, 23, "1024")
	for _, file := range []string{
		"userdata/42/config/librarycache/12.json",
		"userdata/42/config/librarycache/0.json",
		"userdata/42/config/librarycache/4294967296.json",
		"userdata/42/config/librarycache/14.json.tmp",
		"userdata/43/config/librarycache/14.json",
		"appcache/stats/UserGameStats_42_13.bin",
		"appcache/stats/UserGameStats_42_12.bin",
		"appcache/stats/UserGameStats_420_14.bin",
		"appcache/stats/UserGameStats_42_14.bin.bak",
		"appcache/stats/UserGameStatsSchema_14.bin",
	} {
		put(t, p.Root, file, "invalid contents are never parsed")
	}
	minutes := 27
	games := map[uint32]model.Game{11: {PlaytimeMinutes: &minutes}, 15: {}}
	warnings := strings.Join(Enrich(p, games), " ")
	if !strings.Contains(warnings, "ownership unknown") || !strings.Contains(warnings, "incomplete library") || len(games) != 5 {
		t.Fatalf("games = %+v warnings = %q", games, warnings)
	}
	for id, kind := range map[uint32]string{11: "Game", 12: "DLC", 13: "Tool", 15: "", 21: ""} {
		g := games[id]
		installed := id == 11 || id == 21
		if id != g.AppID || g.Type != kind || g.Installed == nil || *g.Installed != installed || g.Owned != nil {
			t.Errorf("id %d: %+v", id, g)
		}
	}
	if g := games[11]; g.Name != "Example 世界" || g.PlaytimeMinutes != &minutes || g.Developer != "Author" || !reflect.DeepEqual(g.Genres, []string{"RPG"}) {
		t.Errorf("metadata %+v", g)
	}
	if games[21].Name != "Manifest title" || games[21].PlaytimeMinutes != nil {
		t.Error("unexpected machine-only install")
	}
	games[14] = model.Game{} // screenshot-only ID
	Enrich(p, games)
	if g := games[14]; g.Name != "Example 世界" || g.Type != "Demo" || g.AppID != 14 {
		t.Errorf("missing metadata for existing empty record: %+v", g)
	}
}

func TestIncompleteInstallScan(t *testing.T) {
	for _, test := range []struct{ name, path, contents string }{
		{"missing index", "", ""},
		{"broken index", "steamapps/libraryfolders.vdf", `libraryfolders {`},
		{"relative path", "steamapps/libraryfolders.vdf", `libraryfolders { 1 { path ../other } }`},
		{"bad id", "steamapps/appmanifest_22.acf", `AppState { appid 23 StateFlags 4 }`},
		{"missing flags", "steamapps/appmanifest_22.acf", `AppState { appid 22 }`},
		{"conflicting flags", "steamapps/appmanifest_22.acf", `AppState { appid 22 StateFlags 5 }`},
		{"unmounted", "steamapps/libraryfolders.vdf", fmt.Sprintf(`libraryfolders { 1 %q }`, filepath.Join(t.TempDir(), "unmounted"))},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := model.Profile{Root: t.TempDir(), Account: "42"}
			put(t, p.Root, "userdata/42/config/librarycache/22.json", "")
			manifest(t, p.Root, 21, "4")
			if test.path != "" {
				put(t, p.Root, "steamapps/libraryfolders.vdf", fmt.Sprintf(`libraryfolders { 0 { path %q } }`, p.Root))
				put(t, p.Root, test.path, test.contents)
			}
			games := make(map[uint32]model.Game)
			warnings := strings.Join(Enrich(p, games), " ")
			if len(games) != 2 || games[21].Installed == nil || !*games[21].Installed || games[22].Installed != nil || games[22].Name != "" {
				t.Errorf("unexpected install evidence %+v", games)
			}
			if strings.Contains(warnings, p.Root) || !strings.Contains(warnings, "install states unknown") || !strings.Contains(warnings, "appinfo") {
				t.Errorf("warnings: %q", warnings)
			}
		})
	}
}

func TestLegacyLibraryAndPartialMetadata(t *testing.T) {
	p := model.Profile{Root: t.TempDir(), Account: "42"}
	other := t.TempDir()
	put(t, p.Root, "userdata/42/config/librarycache/11.json", "")
	put(t, p.Root, "config/libraryfolders.vdf", fmt.Sprintf(`LibraryFolders { TimeNextStatsReport 12 1 %q }`, other))
	manifest(t, p.Root, 11, "1")
	manifest(t, other, 12, "4")
	f := appFile(40)
	put(t, p.Root, "appcache/appinfo.vdf", f.String()[:f.Len()-4])
	games := make(map[uint32]model.Game)
	warnings := strings.Join(Enrich(p, games), " ")
	if len(games) != 2 || games[11].Installed == nil || *games[11].Installed || games[12].Installed == nil || !*games[12].Installed || games[11].Type != "Game" || !strings.Contains(warnings, "appinfo") {
		t.Fatalf("games=%+v warnings=%q", games, warnings)
	}
}

func TestLabels(t *testing.T) {
	if appType("game") != "Game" || appType("dlc") != "DLC" || appType("Other") != "Other" {
		t.Error("unexpected app type")
	}
	if got := genreNames([]uint32{1, 23, 999}); !reflect.DeepEqual(got, []string{"Action", "Indie", "genre:999"}) {
		t.Errorf("genres: %v", got)
	}
}

func TestAccountIsolation(t *testing.T) {
	p := model.Profile{Root: t.TempDir(), Account: "42"}
	put(t, p.Root, "userdata/43/config/librarycache/11.json", "")
	put(t, p.Root, "appcache/stats/UserGameStats_43_12.bin", "")
	games := make(map[uint32]model.Game)
	Enrich(model.Profile{Root: p.Root, Account: "../userdata/43"}, games)
	if len(games) != 0 {
		t.Fatal("invalid account selected a cache")
	}
	if err := os.Symlink("43", filepath.Join(p.Root, "userdata", "42")); err != nil {
		t.Skip("symlinks unavailable")
	}
	Enrich(p, games)
	if len(games) != 0 {
		t.Fatal("followed a link to a different account")
	}
}

func TestMachineOnly(t *testing.T) {
	p := model.Profile{Root: t.TempDir(), Account: "42"}
	put(t, p.Root, "userdata/42/config/librarycache/12.json", "")
	put(t, p.Root, "appcache/stats/UserGameStats_42_13.bin", "")
	put(t, p.Root, "userdata/43/config/librarycache/14.json", "")
	put(t, p.Root, "appcache/stats/UserGameStats_43_14.bin", "")
	put(t, p.Root, "appcache/appinfo.vdf", appFile(39).String())
	for id := 11; id <= 14; id++ {
		manifest(t, p.Root, id, "4")
	}
	games := map[uint32]model.Game{11: {}}
	for range 2 {
		Enrich(p, games)
		for id := uint32(11); id <= 14; id++ {
			g := games[id]
			if g.Installed == nil || !*g.Installed || g.Owned != nil || g.MachineOnly != (id == 14) {
				t.Errorf("app %d: %+v", id, g)
			}
		}
	}
	put(t, p.Root, "userdata/42/config/librarycache/14.json", "")
	Enrich(p, games)
	if games[14].MachineOnly {
		t.Error("account cache did not clear machine-only flag")
	}
}
