package catalog

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lpdink/steamlog/internal/vdf"
)

func readVDF(dir *os.Root, path string) (vdf.Object, error) {
	file, err := openRegular(dir, path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return vdf.Parse(file)
}

// Always scan the primary library, even when library discovery fails.
func libraryPaths(steam *os.Root) (map[string]bool, bool) {
	paths := map[string]bool{filepath.Clean(steam.Name()): true}
	doc, err := readVDF(steam, filepath.Join("steamapps", "libraryfolders.vdf"))
	if os.IsNotExist(err) {
		doc, err = readVDF(steam, filepath.Join("config", "libraryfolders.vdf"))
	}
	folders := doc.Child("libraryfolders")
	if err != nil || folders == nil {
		return paths, false
	}
	complete := true
	for _, folder := range folders {
		if _, err := strconv.ParseUint(folder.Key, 10, 32); err != nil {
			continue // legacy metadata keys
		}
		path := folder.Text // older versions stored the path directly
		if folder.Object != nil {
			path, _ = folder.Object.String("path")
		}
		path, ok := localLibraryPath(path)
		if !ok {
			complete = false
			continue
		}
		paths[path] = true
	}
	return paths, complete
}

// Only accept drive-letter volumes on Windows. Clean resolves mixed slashes.
func localLibraryPath(path string) (string, bool) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || strings.HasPrefix(path, "//") {
		return "", false
	}
	if volume := filepath.VolumeName(clean); volume != "" {
		c := volume[0]
		letter := 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z'
		if len(volume) != 2 || volume[1] != ':' || !letter {
			return "", false
		}
	}
	return clean, true
}

func installations(steam *os.Root) (map[uint32]string, bool) {
	paths, complete := libraryPaths(steam)
	installed := make(map[uint32]string)
	for path := range paths {
		dir, err := os.OpenRoot(filepath.Join(path, "steamapps"))
		if err != nil {
			complete = false
			continue
		}
		if !scanManifests(dir, installed) {
			complete = false
		}
		dir.Close()
	}
	return installed, complete
}

func scanManifests(dir *os.Root, installed map[uint32]string) bool {
	entries, err := fs.ReadDir(dir.FS(), ".")
	complete := err == nil
	for _, entry := range entries {
		id := fileID(entry.Name(), "appmanifest_", ".acf")
		if id == 0 {
			continue
		}
		doc, err := readVDF(dir, entry.Name())
		state := doc.Child("AppState")
		appID, _ := state.String("appid")
		flags, _ := state.String("StateFlags")
		bits, parseErr := strconv.ParseUint(flags, 10, 32)
		const uninstalled, fullyInstalled = 1, 4
		if err != nil || decimalID(appID) != id || parseErr != nil || bits == 0 ||
			(bits&uninstalled != 0 && bits&fullyInstalled != 0) {
			complete = false
			continue
		}
		// FullyInstalled may coexist with UpdateRequired or other flags.
		if bits&fullyInstalled != 0 {
			name, _ := state.String("name")
			if installed[id] == "" || (name != "" && name < installed[id]) {
				installed[id] = name
			}
		}
	}
	return complete
}
