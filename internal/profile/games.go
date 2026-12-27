package profile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lpdink/steamlog/internal/model"
	"github.com/lpdink/steamlog/internal/vdf"
)

// Games returns the selected account's app records and source warnings.
func Games(p model.Profile) (map[uint32]model.Game, []string) {
	games := make(map[uint32]model.Game)
	if p.Root == "" {
		return games, []string{"localconfig: missing Steam root"}
	}
	id, ok := decimal(p.Account, 32)
	if !ok || id == 0 || strconv.FormatUint(id, 10) != p.Account {
		return games, []string{"localconfig: invalid Steam userdata account ID"}
	}
	steam, err := os.OpenRoot(p.Root)
	if err != nil {
		return games, []string{"localconfig: could not open the Steam root directory"}
	}
	defer steam.Close()
	userdata, err := steam.OpenRoot("userdata")
	if err != nil {
		return games, []string{"localconfig: could not open the Steam userdata directory"}
	}
	defer userdata.Close()
	entry, err := userdata.Lstat(p.Account)
	if err != nil || !entry.IsDir() {
		return games, []string{"localconfig: could not find the selected account directory"}
	}
	account, err := userdata.OpenRoot(p.Account)
	if err != nil {
		return games, []string{"localconfig: could not open the selected account directory"}
	}
	defer account.Close()

	local, err := readVDF(account, filepath.Join("config", "localconfig.vdf"))
	if errors.Is(err, fs.ErrNotExist) {
		return games, []string{"localconfig: file is missing"}
	}
	if err != nil {
		return games, []string{"localconfig: could not read or parse the file"}
	}
	apps := local.Child("UserLocalConfigStore").Child("Software").Child("Valve").Child("Steam").Child("apps")
	if apps == nil {
		return games, []string{"localconfig: app records are missing"}
	}

	return appRecords(apps, games)
}

func appRecords(apps vdf.Object, games map[uint32]model.Game) (map[uint32]model.Game, []string) {
	var malformed, badPlaytime, badRecentPlaytime, badLastPlayed int
	type fieldConflicts struct{ playtime, recentPlaytime, lastPlayed bool }
	conflicts := make(map[uint32]fieldConflicts)
	for _, app := range apps {
		appID := appRecordID(app.Key)
		if appID == 0 || app.Object == nil {
			malformed++
			continue
		}
		game := games[appID]
		game.AppID = appID
		c := conflicts[appID]
		for _, field := range app.Object {
			switch {
			case strings.EqualFold(field.Key, "Playtime"):
				value := minutes(field, &badPlaytime)
				game.HasPlayEvidence = game.HasPlayEvidence || (value != nil && *value > 0)
				game.PlaytimeMinutes = mergeField(game.PlaytimeMinutes, value, &c.playtime)
			case strings.EqualFold(field.Key, "Playtime2wks"):
				value := minutes(field, &badRecentPlaytime)
				game.HasPlayEvidence = game.HasPlayEvidence || (value != nil && *value > 0)
				game.Playtime2WeeksMinutes = mergeField(game.Playtime2WeeksMinutes, value, &c.recentPlaytime)
			case strings.EqualFold(field.Key, "LastPlayed"):
				value := lastPlayed(field, &badLastPlayed)
				game.HasPlayEvidence = game.HasPlayEvidence || value != nil
				game.LastPlayed = mergeField(game.LastPlayed, value, &c.lastPlayed)
			}
		}
		if c.playtime || c.recentPlaytime || c.lastPlayed {
			conflicts[appID] = c
		}
		games[appID] = game
	}
	var warnings []string
	for _, issue := range []struct {
		count   int
		message string
	}{
		{malformed, "malformed app records skipped"},
		{len(conflicts), "app records with conflicting play fields"},
		{badPlaytime, "invalid Playtime values"},
		{badRecentPlaytime, "invalid Playtime2wks values"},
		{badLastPlayed, "invalid LastPlayed values"},
	} {
		if issue.count > 0 {
			warnings = append(warnings, fmt.Sprintf("localconfig: %d %s", issue.count, issue.message))
		}
	}
	return games, warnings
}

func mergeField[T comparable](previous, next *T, conflict *bool) *T {
	if *conflict || next == nil {
		return previous
	}
	if previous != nil && *previous != *next {
		*conflict = true
		return nil
	}
	return next
}

func appRecordID(key string) uint32 {
	if n, ok := decimal(key, 32); ok {
		return uint32(n)
	}
	// Steam also writes some app IDs as signed 32-bit values.
	if len(key) > 0 && key[0] == '-' {
		if n, err := strconv.ParseInt(key, 10, 32); err == nil {
			return uint32(n)
		}
	}
	return 0
}

func minutes(field vdf.Entry, invalid *int) *int {
	value, ok := appNumber(field, strconv.IntSize-1, invalid)
	if !ok {
		return nil
	}
	minutes := int(value)
	return &minutes
}

func lastPlayed(field vdf.Entry, invalid *int) *time.Time {
	const lastJSONSecond = 253402300799 // 9999-12-31T23:59:59Z
	value, ok := appNumber(field, 64, invalid)
	if !ok || value == 0 {
		return nil
	}
	if value > lastJSONSecond {
		*invalid += 1
		return nil
	}
	played := time.Unix(int64(value), 0).UTC()
	return &played
}

func appNumber(field vdf.Entry, bits int, invalid *int) (uint64, bool) {
	value, ok := decimal(field.Text, bits)
	if field.Object != nil || !ok {
		*invalid += 1
		return 0, false
	}
	return value, true
}
