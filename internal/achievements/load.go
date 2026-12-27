package achievements

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"github.com/lpdink/steamlog/internal/model"
)

// Load returns unlocked achievements for one local account. Complete means the
// distinct unlocks cover a known cached count without conflicts. Individual
// times may still be unknown, and neither cache guarantees online freshness.
func Load(p model.Profile, appID uint32) (model.AchievementSet, []string) {
	empty := model.AchievementSet{Items: []model.Achievement{}}
	id, err := strconv.ParseUint(p.Account, 10, 32)
	if err != nil || id == 0 || strconv.FormatUint(id, 10) != p.Account || appID == 0 || p.Root == "" {
		return empty, []string{"achievements: invalid profile or app ID"}
	}
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		return empty, []string{"achievements: could not open Steam root"}
	}
	defer root.Close()
	app := strconv.FormatUint(uint64(appID), 10)
	var warnings []string
	lib, err := readLibrary(root, p.Account, app)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		warnings = append(warnings, "achievements: could not read or parse library cache")
	}
	var stats BinaryStats
	dir, err := root.OpenRoot(filepath.Join("appcache", "stats"))
	if err == nil {
		defer dir.Close()
		stats, err = readBinary(dir, p.Account, app, "schinese")
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, ErrNoStats) {
		warnings = append(warnings, "achievements: could not read or parse binary stats")
	}
	set, conflict := merge(lib, stats)
	if conflict {
		warnings = append(warnings, "achievements: conflicting cached achievement data")
	}
	return set, warnings
}

func readCache(dir *os.Root, path string) ([]byte, error) {
	// Keep local paths and account IDs out of returned errors.
	info, err := dir.Lstat(path)
	if err != nil {
		return nil, errors.Unwrap(err)
	}
	const limit = 8 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errInvalid
	}
	f, err := dir.Open(path)
	if err != nil {
		return nil, errors.Unwrap(err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit {
		return nil, errInvalid
	}
	return b, nil
}
