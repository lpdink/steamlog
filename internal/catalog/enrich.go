package catalog

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lpdink/steamlog/internal/model"
)

// Enrich adds selected-account cache IDs and machine installations to games.
// Product metadata only describes IDs for which another source has evidence.
func Enrich(p model.Profile, games map[uint32]model.Game) []string {
	warnings := []string{"catalog: incomplete library (account records and machine installs only). License ownership unknown"}
	if games == nil || decimalID(p.Account) == 0 {
		return append(warnings, "catalog: invalid game map or account")
	}
	steam, err := os.OpenRoot(p.Root)
	if err != nil {
		return append(warnings, "catalog: could not open Steam root")
	}
	defer steam.Close()
	if !accountApps(steam, p.Account, games) {
		warnings = append(warnings, "catalog: account cache filenames unavailable or incomplete")
	}
	installed, complete := installations(steam)
	if !complete {
		warnings = append(warnings, "catalog: incomplete Steam library scan, some install states unknown")
	}
	for id, name := range installed {
		g, exists := games[id]
		if !exists {
			g.MachineOnly = true
		}
		if g.Name == "" {
			g.Name = name
		}
		games[id] = g
	}
	apps, err := metadata(steam, games)
	if err != nil {
		warnings = append(warnings, "appinfo: missing, unsupported or incomplete metadata")
	}
	missing := 0
	for id, g := range games {
		g.AppID, g.Owned, g.Installed = id, nil, nil
		if _, ok := installed[id]; ok || complete {
			g.Installed = &ok
		}
		a := apps[id]
		if a.Name != "" {
			g.Name = a.Name
		}
		if a.Type != "" {
			g.Type = appType(a.Type)
		}
		if a.Developer != "" {
			g.Developer = a.Developer
		}
		if len(a.Genres) > 0 {
			g.Genres = genreNames(a.Genres)
		}
		if g.Name == "" || g.Type == "" {
			missing++
		}
		games[id] = g
	}
	if missing > 0 && err == nil {
		warnings = append(warnings, fmt.Sprintf("appinfo: %d apps lack a name or type", missing))
	}
	return warnings
}

func decimalID(s string) uint32 {
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n == 0 || s[0] == '0' {
		return 0
	}
	return uint32(n)
}

func fileID(name, prefix, suffix string) uint32 {
	name, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return 0
	}
	key, ok := strings.CutSuffix(name, suffix)
	if !ok {
		return 0
	}
	return decimalID(key)
}

// Cache contents aren't needed. Match the full filename and skip links.
func cacheIDs(root *os.Root, dir, prefix, suffix string, games map[uint32]model.Game) bool {
	entries, err := fs.ReadDir(root.FS(), dir)
	for _, entry := range entries {
		id := fileID(entry.Name(), prefix, suffix)
		if id != 0 && entry.Type().IsRegular() {
			g := games[id]
			g.AppID, g.MachineOnly = id, false
			games[id] = g
		}
	}
	return err == nil || os.IsNotExist(err)
}

func accountApps(steam *os.Root, account string, games map[uint32]model.Game) bool {
	stats := cacheIDs(steam, "appcache/stats", "UserGameStats_"+account+"_", ".bin", games)
	path := filepath.Join("userdata", account)
	if info, err := steam.Lstat(path); err != nil || !info.IsDir() {
		return false
	}
	user, err := steam.OpenRoot(path)
	if err != nil {
		return false
	}
	defer user.Close()
	return cacheIDs(user, "config/librarycache", "", ".json", games) && stats
}

func openRegular(root *os.Root, path string) (*os.File, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrInvalid
	}
	return root.Open(path)
}

func metadata(steam *os.Root, games map[uint32]model.Game) (map[uint32]App, error) {
	file, err := openRegular(steam, filepath.Join("appcache", "appinfo.vdf"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	return readApps(file, info.Size(), func(id uint32) bool {
		_, ok := games[id]
		return ok
	})
}

func appType(s string) string {
	for _, label := range []string{"Game", "Demo", "DLC", "Tool", "Application", "Music", "Config", "Beta", "Video", "Mod"} {
		if strings.EqualFold(s, label) {
			return label
		}
	}
	return s
}

// Steam store genres use a separate ID space from user tags.
var genres = map[uint32]string{
	1: "Action", 2: "Strategy", 3: "RPG", 4: "Casual", 9: "Racing",
	18: "Sports", 23: "Indie", 25: "Adventure", 28: "Simulation",
	29: "Massively Multiplayer", 37: "Free to Play", 50: "Accounting",
	51: "Animation & Modeling", 52: "Audio Production", 53: "Design & Illustration",
	54: "Education", 55: "Photo Editing", 56: "Software Training", 57: "Utilities",
	58: "Video Production", 59: "Web Publishing", 60: "Game Development", 70: "Early Access",
}

func genreNames(ids []uint32) []string {
	labels := make([]string, 0, len(ids))
	for _, id := range ids {
		label := genres[id]
		if label == "" {
			label = fmt.Sprintf("genre:%d", id)
		}
		labels = append(labels, label)
	}
	return labels
}
