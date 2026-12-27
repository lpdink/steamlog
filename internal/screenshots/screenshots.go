// Package screenshots reads the selected Steam account's local screenshot cache.
package screenshots

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lpdink/steamlog/internal/model"
	"github.com/lpdink/steamlog/internal/vdf"
)

type imageKey struct {
	appID uint32
	name  string
}

// List returns local screenshots newest first, with warnings about incomplete caches.
// Screenshot paths are available to the caller but excluded from the model's JSON.
func List(p model.Profile) ([]model.Screenshot, []string) {
	if p.Root == "" || steamID(p.Account) == 0 {
		return nil, []string{"Steam screenshot profile is invalid"}
	}
	path, err := filepath.Abs(p.Root)
	if err != nil {
		return nil, []string{"Steam root could not be resolved for screenshots"}
	}
	steam, err := os.OpenRoot(path)
	if err != nil {
		return nil, []string{"Steam root could not be opened for screenshots"}
	}
	defer steam.Close()

	cache := steam
	for _, name := range []string{"userdata", p.Account, "760"} {
		dir, err := openDir(cache, name)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, []string{"Steam screenshot cache is missing for the selected account"}
		}
		if err != nil {
			return nil, []string{"Steam screenshot cache could not be opened safely"}
		}
		defer dir.Close()
		cache = dir
	}

	// Index entries supply times for discovered images, never paths to open.
	index, indexWarning := readIndex(cache)
	shots, scanWarning := scan(cache, index)
	var warnings []string
	for _, warning := range []string{indexWarning, scanWarning} {
		if warning != "" {
			warnings = append(warnings, warning)
		}
	}
	if len(index) > 0 {
		warnings = append(warnings, "Some indexed Steam screenshots have no matching local image")
	}

	slices.SortFunc(shots, func(a, b model.Screenshot) int {
		switch {
		case a.TakenAt != nil && b.TakenAt != nil:
			if order := b.TakenAt.Compare(*a.TakenAt); order != 0 {
				return order
			}
		case a.TakenAt != nil:
			return -1
		case b.TakenAt != nil:
			return 1
		}
		if order := cmp.Compare(a.AppID, b.AppID); order != 0 {
			return order
		}
		return strings.Compare(a.Path, b.Path)
	})
	return shots, warnings
}

func readIndex(cache *os.Root) (map[imageKey]time.Time, string) {
	const name = "screenshots.vdf"
	const unreadable = "Steam screenshot index could not be read safely"
	info, err := cache.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "Steam screenshot index is missing"
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, unreadable
	}
	file, err := cache.Open(name)
	if err != nil {
		return nil, unreadable
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, unreadable
	}
	doc, err := vdf.Parse(file)
	if err != nil {
		return nil, "Steam screenshot index is damaged"
	}
	if len(doc) == 0 {
		return nil, "Steam screenshot index is empty"
	}
	groups := doc.Child("screenshots")
	if groups == nil {
		return nil, "Steam screenshot index is damaged"
	}

	index := make(map[imageKey]time.Time)
	invalid := false
	for _, group := range groups {
		if group.Object != nil && strings.EqualFold(group.Key, "shortcutnames") {
			continue
		}
		appID := steamID(group.Key)
		if appID == 0 || group.Object == nil {
			invalid = true
			continue
		}
		for _, row := range group.Object {
			filename, _ := row.Object.String("filename")
			name := indexedName(group.Key, filename)
			if name == "" {
				invalid = true
				continue
			}
			key := imageKey{appID: appID, name: name}
			creation, _ := row.Object.String("creation")
			seconds, err := strconv.ParseUint(creation, 10, 32)
			var stamp time.Time
			if err == nil && seconds > 0 {
				stamp = time.Unix(int64(seconds), 0).UTC()
			}
			if previous, ok := index[key]; !ok || stamp.After(previous) {
				index[key] = stamp
			}
		}
	}
	if invalid {
		return index, "Steam screenshot index contains invalid or unsupported entries"
	}
	if len(index) == 0 {
		return index, "Steam screenshot index is empty"
	}
	return index, ""
}

func indexedName(app, filename string) string {
	filename = strings.ReplaceAll(filename, `\`, "/")
	if name, ok := strings.CutPrefix(filename, "remote/"+app+"/screenshots/"); ok {
		filename = name
	} else {
		filename = strings.TrimPrefix(filename, app+"/screenshots/")
	}
	if strings.ContainsAny(filename, "/:") || !imageName(filename) {
		return ""
	}
	return filename
}

func scan(cache *os.Root, index map[imageKey]time.Time) ([]model.Screenshot, string) {
	shots := make([]model.Screenshot, 0)
	remote, err := openDir(cache, "remote")
	if errors.Is(err, fs.ErrNotExist) {
		return shots, "Steam screenshot image directory is missing"
	}
	if err != nil {
		return shots, "Steam screenshot image directory could not be opened safely"
	}
	defer remote.Close()
	apps, err := fs.ReadDir(remote.FS(), ".")
	if err != nil {
		return shots, "Steam screenshot image directory could not be listed"
	}

	incomplete := false
	for _, app := range apps {
		appID := steamID(app.Name())
		if appID == 0 {
			continue
		}
		var err error
		shots, err = scanApp(remote, app.Name(), appID, index, shots)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			incomplete = true
		}
	}
	if incomplete {
		return shots, "Some Steam screenshot image entries could not be read safely"
	}
	return shots, ""
}

func scanApp(remote *os.Root, name string, appID uint32, index map[imageKey]time.Time, shots []model.Screenshot) ([]model.Screenshot, error) {
	app, err := openDir(remote, name)
	if err != nil {
		return shots, err
	}
	defer app.Close()
	images, err := openDir(app, "screenshots")
	if err != nil {
		return shots, err
	}
	defer images.Close()

	entries, err := fs.ReadDir(images.FS(), ".")
	if err != nil {
		return shots, err
	}
	var skipped error
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !imageName(name) {
			continue
		}
		info, err := images.Lstat(name)
		if err != nil {
			skipped = errUnsafeEntry
			continue
		}
		if !info.Mode().IsRegular() {
			skipped = errUnsafeEntry
			continue
		}

		key := imageKey{appID: appID, name: name}
		stamp := index[key]
		delete(index, key)
		shot := model.Screenshot{AppID: appID, Path: filepath.Join(images.Name(), name)}
		if !stamp.IsZero() {
			shot.TakenAt, shot.TimeSource = &stamp, "screenshots.vdf"
		} else if stamp = info.ModTime().UTC(); !stamp.IsZero() {
			shot.TakenAt, shot.TimeSource = &stamp, "file_mtime"
		}
		shots = append(shots, shot)
	}
	return shots, skipped
}

var errUnsafeEntry = errors.New("unsafe screenshot cache entry")

// Each descent checks one component and verifies the opened directory's identity.
func openDir(root *os.Root, name string) (*os.Root, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errUnsafeEntry
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err := dir.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		dir.Close()
		return nil, errUnsafeEntry
	}
	return dir, nil
}

func steamID(name string) uint32 {
	id, err := strconv.ParseUint(name, 10, 32)
	if err != nil || strconv.FormatUint(id, 10) != name {
		return 0
	}
	return uint32(id)
}

func imageName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".bmp", ".gif", ".webp", ".tga", ".tif", ".tiff", ".avif", ".heic", ".jxr":
		return true
	}
	return false
}
