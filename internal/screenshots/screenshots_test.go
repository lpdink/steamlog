package screenshots

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lpdink/steamlog/internal/model"
)

func TestListMergesIndexAndLocalImages(t *testing.T) {
	p, cache := fixture(t)
	writeFile(t, cache, "screenshots.vdf", `
		"Screenshots" {
			"ShortcutNames" { "20" "Synthetic shortcut" }
			"20" {
				"8" { "filename" "remote\\20\\screenshots\\early.jpg" "creation" "100" }
				"1" { "filename" "20/screenshots/latest.PNG" "creation" "300"
				      "thumbnail" "20/screenshots/thumbnails/latest.PNG" }
				"3" { "filename" "latest.PNG" "creation" "300" }
				"4" { "filename" "invalid.webp" "creation" "4294967296" }
				"5" { "filename" "no-time.jpeg" }
				"6" { "filename" "a-tie.gif" "creation" "250" }
			}
			"10" {
				"0" { "filename" "10/screenshots/tie.bmp" "creation" "250" }
				"1" { "filename" "10/screenshots/hdr.jxr" "creation" "280" }
			}
		}`)

	writeImage(t, cache, "20/screenshots/early.jpg", 999)
	writeImage(t, cache, "20/screenshots/latest.PNG", 101)
	writeImage(t, cache, "20/screenshots/thumbnails/latest.PNG", 1000)
	writeImage(t, cache, "20/screenshots/unindexed.tga", 260)
	writeImage(t, cache, "20/screenshots/unindexed-hdr.JXR", 270)
	writeImage(t, cache, "10/screenshots/hdr.jxr", 110)
	writeImage(t, cache, "20/screenshots/invalid.webp", 240)
	writeImage(t, cache, "20/screenshots/no-time.jpeg", 230)
	writeImage(t, cache, "20/screenshots/z-tie.avif", 250)
	writeImage(t, cache, "20/screenshots/a-tie.gif", 99)
	writeImage(t, cache, "10/screenshots/tie.bmp", 200)
	writeImage(t, cache, "10/screenshots/readme.txt", 2000)
	writeImage(t, cache, "extraneous/screenshots/game.jpg", 2000)
	writeImage(t, cache, "4294967296/screenshots/game.jpg", 2000)
	otherCache := filepath.Join(p.Root, "userdata", "77", "760")
	writeImage(t, otherCache, "20/screenshots/other-account.jpg", 2000)

	shots, warnings := List(p)
	if len(warnings) != 0 {
		t.Fatalf("warnings = %q", warnings)
	}
	want := []struct {
		appID uint32
		path  string
		stamp int64
		src   string
	}{
		{20, "20/screenshots/latest.PNG", 300, "screenshots.vdf"},
		{10, "10/screenshots/hdr.jxr", 280, "screenshots.vdf"},
		{20, "20/screenshots/unindexed-hdr.JXR", 270, "file_mtime"},
		{20, "20/screenshots/unindexed.tga", 260, "file_mtime"},
		{10, "10/screenshots/tie.bmp", 250, "screenshots.vdf"},
		{20, "20/screenshots/a-tie.gif", 250, "screenshots.vdf"},
		{20, "20/screenshots/z-tie.avif", 250, "file_mtime"},
		{20, "20/screenshots/invalid.webp", 240, "file_mtime"},
		{20, "20/screenshots/no-time.jpeg", 230, "file_mtime"},
		{20, "20/screenshots/early.jpg", 100, "screenshots.vdf"},
	}
	if len(shots) != len(want) {
		t.Fatalf("got %d screenshots, want %d", len(shots), len(want))
	}
	for i, shot := range shots {
		w := want[i]
		path := filepath.Join(cache, "remote", filepath.FromSlash(w.path))
		if shot.AppID != w.appID || shot.Path != path || shot.TimeSource != w.src ||
			shot.TakenAt == nil || *shot.TakenAt != time.Unix(w.stamp, 0).UTC() {
			t.Errorf("screenshot %d = %+v, want %+v", i, shot, w)
		}
	}
	data, err := json.Marshal(shots)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"path"`) || strings.Contains(string(data), "latest.PNG") {
		t.Fatalf("encoded screenshots expose local image paths: %s", data)
	}
}

func TestListCacheStates(t *testing.T) {
	t.Run("missing account cache", func(t *testing.T) {
		p := model.Profile{Root: t.TempDir(), Account: "42"}
		shots, warnings := List(p)
		if len(shots) != 0 || !reflect.DeepEqual(warnings, []string{"Steam screenshot cache is missing for the selected account"}) {
			t.Fatalf("got %d screenshots, warnings %q", len(shots), warnings)
		}
	})
	for _, tc := range []struct {
		name    string
		index   string
		warning string
	}{
		{"missing index", "", "Steam screenshot index is missing"},
		{"empty index", `"screenshots" {}`, "Steam screenshot index is empty"},
		{"metadata only", `"screenshots" { "shortcutnames" {} }`, "Steam screenshot index is empty"},
		{"invalid metadata group", `"screenshots" { "shortcutnames" "invalid" }`, "Steam screenshot index contains invalid or unsupported entries"},
		{"unknown group alongside metadata", `"screenshots" { "shortcutnames" {} "unknown" {} }`, "Steam screenshot index contains invalid or unsupported entries"},
		{"blank index", "\n", "Steam screenshot index is empty"},
		{"truncated index", `"screenshots" {`, "Steam screenshot index is damaged"},
		{"unexpected index structure", `"screenshots" "invalid"`, "Steam screenshot index is damaged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, cache := fixture(t)
			if tc.index != "" {
				writeFile(t, cache, "screenshots.vdf", tc.index)
			}
			writeImage(t, cache, "20/screenshots/available.jpg", 100)
			shots, warnings := List(p)
			if len(shots) != 1 || shots[0].TimeSource != "file_mtime" || !reflect.DeepEqual(warnings, []string{tc.warning}) {
				t.Fatalf("got %d screenshots, warnings %q", len(shots), warnings)
			}
		})
	}
	t.Run("missing local images", func(t *testing.T) {
		p, cache := fixture(t)
		writeFile(t, cache, "screenshots.vdf", `
			"screenshots" {
				"20" { "0" { "filename" "20/screenshots/missing.jpg" "creation" "200" } }
				"21" { "0" { "filename" "undated.jpg" } }
				"22" { "0" { "filename" "bad-time.jpg" "creation" "0" } }
				"23" { "0" { "filename" "../outside.jpg" "creation" "300" } }
			}`)
		shots, warnings := List(p)
		want := []string{
			"Steam screenshot index contains invalid or unsupported entries",
			"Steam screenshot image directory is missing",
			"Some indexed Steam screenshots have no matching local image",
		}
		if len(shots) != 1 || !reflect.DeepEqual(warnings, want) {
			t.Fatalf("got %d screenshots, warnings %q", len(shots), warnings)
		}
		shot := shots[0]
		if shot.AppID != 20 || !shot.IndexOnly || shot.Path != "" || shot.TimeSource != "screenshots.vdf" ||
			shot.TakenAt == nil || shot.TakenAt.Unix() != 200 {
			t.Errorf("unexpected index-only evidence: %+v", shot)
		}
	})
}

func TestListMatchesCaseOnVolume(t *testing.T) {
	for _, tc := range []struct {
		name          string
		exactEntry    string
		foldedTime    int64
		sensitiveTime int64
	}{
		{"case variant", "", 300, 900},
		{"exact spelling wins", `"1" { "filename" "shot.jpg" "creation" "200" }`, 200, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, cache := fixture(t)
			writeFile(t, cache, "screenshots.vdf", `
				"screenshots" { "20" {
					"0" { "filename" "shot.JPG" "creation" "300" }
					`+tc.exactEntry+`
				} }`)
			path := writeImage(t, cache, "20/screenshots/shot.jpg", 900)
			alias := filepath.Join(filepath.Dir(path), "shot.JPG")
			aliasInfo, err := os.Lstat(alias)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			shots, warnings := List(p)
			var local, evidence model.Screenshot
			for _, shot := range shots {
				if shot.IndexOnly {
					evidence = shot
				} else {
					local = shot
				}
			}
			if local.Path != path || local.TakenAt == nil {
				t.Fatalf("expected the enumerated local path and time, got %+v", shots)
			}
			if aliasInfo != nil && os.SameFile(info, aliasInfo) {
				t.Log("both spellings resolve to the same file")
				if len(shots) != 1 || len(warnings) != 0 || local.TimeSource != "screenshots.vdf" || local.TakenAt.Unix() != tc.foldedTime {
					t.Fatalf("got %d screenshots, warnings %q, local %+v", len(shots), warnings, local)
				}
				return
			}
			source := "file_mtime"
			if tc.exactEntry != "" {
				source = "screenshots.vdf"
			}
			want := []string{"Some indexed Steam screenshots have no matching local image"}
			if len(shots) != 2 || !reflect.DeepEqual(warnings, want) || local.TimeSource != source || local.TakenAt.Unix() != tc.sensitiveTime {
				t.Fatalf("got %d screenshots, warnings %q, local %+v", len(shots), warnings, local)
			}
			if !evidence.IndexOnly || evidence.Path != "" || evidence.TakenAt == nil || evidence.TakenAt.Unix() != 300 {
				t.Errorf("expected separate index-only evidence, got %+v", evidence)
			}
		})
	}
}

func TestListKeepsCaseVariantsDistinct(t *testing.T) {
	p, cache := fixture(t)
	lower := writeImage(t, cache, "20/screenshots/shot.jpg", 900)
	if _, err := os.Lstat(filepath.Join(filepath.Dir(lower), "shot.JPG")); !os.IsNotExist(err) {
		if err != nil {
			t.Fatal(err)
		}
		t.Skip("volume does not distinguish filename case")
	}
	upper := writeImage(t, cache, "20/screenshots/shot.JPG", 800)
	writeFile(t, cache, "screenshots.vdf", `
		"screenshots" { "20" {
			"0" { "filename" "shot.jpg" "creation" "200" }
			"1" { "filename" "shot.JpG" "creation" "100" }
		} }`)
	shots, warnings := List(p)
	want := []string{"Some indexed Steam screenshots have no matching local image"}
	if len(shots) != 3 || !reflect.DeepEqual(warnings, want) {
		t.Fatalf("got %d screenshots, warnings %q", len(shots), warnings)
	}
	if shots[0].Path != upper || shots[0].TimeSource != "file_mtime" ||
		shots[1].Path != lower || shots[1].TimeSource != "screenshots.vdf" || !shots[2].IndexOnly || shots[2].Path != "" {
		t.Errorf("expected two distinct local images and one pathless index record, got %+v", shots)
	}
}

func TestListRejectsCaseAliasSymlink(t *testing.T) {
	p, cache := fixture(t)
	path := writeImage(t, cache, "20/screenshots/shot.jpg", 900)
	alias := filepath.Join(filepath.Dir(path), "shot.JPG")
	if _, err := os.Lstat(alias); !os.IsNotExist(err) {
		if err != nil {
			t.Fatal(err)
		}
		t.Skip("volume does not distinguish filename case")
	}
	symlink(t, "shot.jpg", alias)
	writeFile(t, cache, "screenshots.vdf", `"screenshots" { "20" { "0" { "filename" "shot.JPG" "creation" "200" } } }`)
	shots, warnings := List(p)
	want := []string{"Some Steam screenshot image entries could not be read safely", "Some indexed Steam screenshots have no matching local image"}
	if len(shots) != 2 || !reflect.DeepEqual(warnings, want) {
		t.Fatalf("got %d screenshots, warnings %q", len(shots), warnings)
	}
	if shots[0].Path != path || shots[0].TimeSource != "file_mtime" || !shots[1].IndexOnly || shots[1].Path != "" {
		t.Errorf("expected the local image and pathless evidence, got %+v", shots)
	}
}

func TestListRejectsInjectedIndexPaths(t *testing.T) {
	p, cache := fixture(t)
	writeFile(t, cache, "screenshots.vdf", `
		"screenshots" {
			"20" {
				"0" { "filename" "../20/screenshots/safe.jpg" "creation" "900" }
				"1" { "filename" "/tmp/safe.jpg" "creation" "900" }
				"2" { "filename" "C:\\safe.jpg" "creation" "900" }
				"3" { "filename" "21/screenshots/safe.jpg" "creation" "900" }
				"4" { "filename" "20/screenshots/thumbnails/safe.jpg" "creation" "900" }
				"5" { "filename" "remote/20/screenshots/20/screenshots/safe.jpg" "creation" "900" }
				"6" { "filename" "remote/20/screenshots/other.jpeg" "creation" "700" }
			}
		}`)
	writeImage(t, cache, "20/screenshots/safe.jpg", 100)
	writeImage(t, cache, "20/screenshots/other.jpeg", 200)
	writeImage(t, cache, "21/screenshots/safe.jpg", 100)
	shots, warnings := List(p)
	want := []string{"Steam screenshot index contains invalid or unsupported entries"}
	if len(shots) != 3 || !reflect.DeepEqual(warnings, want) {
		t.Fatalf("got %d screenshots, warnings %q", len(shots), warnings)
	}
	if shots[0].TimeSource != "screenshots.vdf" || shots[0].TakenAt == nil || shots[0].TakenAt.Unix() != 700 {
		t.Errorf("the valid index row did not set the capture time: %+v", shots[0])
	}
	for _, shot := range shots[1:] {
		if shot.TimeSource != "file_mtime" || shot.TakenAt == nil || shot.TakenAt.Unix() != 100 {
			t.Errorf("an injected path affected a local image: %+v", shot)
		}
	}
}

func TestListRejectsSymlinks(t *testing.T) {
	p, cache := fixture(t)
	otherCache := filepath.Join(p.Root, "userdata", "77", "760")
	image := writeImage(t, otherCache, "20/screenshots/outside.jpg", 100)
	index := writeFile(t, otherCache, "screenshots.vdf", `"screenshots" { "20" { "0" { "filename" "safe.jpg" "creation" "200" } } }`)
	safe := writeImage(t, cache, "20/screenshots/safe.jpg", 50)
	images := filepath.Dir(safe)
	symlink(t, image, filepath.Join(images, "outside.jpg"))
	symlink(t, "safe.jpg", filepath.Join(images, "alias.jpg"))
	symlink(t, index, filepath.Join(cache, "screenshots.vdf"))
	remote := filepath.Join(cache, "remote")
	symlink(t, filepath.Join(otherCache, "remote", "20"), filepath.Join(remote, "21"))
	app := filepath.Join(remote, "22")
	if err := os.Mkdir(app, 0700); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Dir(image), filepath.Join(app, "screenshots"))

	shots, warnings := List(p)
	want := []string{"Steam screenshot index could not be read safely", "Some Steam screenshot image entries could not be read safely"}
	if len(shots) != 1 || shots[0].Path != safe || shots[0].TimeSource != "file_mtime" || !reflect.DeepEqual(warnings, want) {
		t.Fatalf("got %d screenshots, warnings %q", len(shots), warnings)
	}

	t.Run("symlink account", func(t *testing.T) {
		symlink(t, "77", filepath.Join(p.Root, "userdata", "43"))
		p.Account = "43"
		shots, warnings := List(p)
		if len(shots) != 0 || !reflect.DeepEqual(warnings, []string{"Steam screenshot cache could not be opened safely"}) {
			t.Fatalf("got %d screenshots, warnings %q", len(shots), warnings)
		}
	})
	t.Run("invalid account", func(t *testing.T) {
		p.Account = "../userdata/77"
		shots, warnings := List(p)
		if len(shots) != 0 || !reflect.DeepEqual(warnings, []string{"Steam screenshot profile is invalid"}) {
			t.Fatalf("got %d screenshots, warnings %q", len(shots), warnings)
		}
	})
}

func fixture(t *testing.T) (model.Profile, string) {
	t.Helper()
	p := model.Profile{Root: t.TempDir(), Account: "42"}
	return p, filepath.Join(p.Root, "userdata", p.Account, "760")
}

func writeFile(t *testing.T, dir, rel, contents string) string {
	t.Helper()
	name := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

func writeImage(t *testing.T, cache, rel string, seconds int64) string {
	t.Helper()
	name := writeFile(t, filepath.Join(cache, "remote"), rel, "")
	stamp := time.Unix(seconds, 0)
	if err := os.Chtimes(name, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	return name
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("could not create symlink: %v", err)
	}
}
