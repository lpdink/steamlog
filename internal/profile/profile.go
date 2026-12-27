// Package profile finds local Steam accounts and reads their game activity.
package profile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/lpdink/steamlog/internal/model"
	"github.com/lpdink/steamlog/internal/vdf"
)

const steamIDBase uint64 = 76561197960265728

// Open selects a local userdata account. Steam's MostRecent flag does not indicate a live login.
func Open(root, account string) (model.Profile, error) {
	if account != "" {
		id, ok := decimal(account, 32)
		if !ok || id == 0 {
			return model.Profile{}, errors.New("account must be a nonzero 32-bit decimal Steam userdata ID")
		}
		account = strconv.FormatUint(id, 10)
	}
	if root == "" {
		root = defaultRoot()
		if root == "" {
			return model.Profile{}, errors.New("Steam userdata was not found in the default locations; specify --root")
		}
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return model.Profile{}, errors.New("could not resolve the Steam root path")
	}
	steam, err := os.OpenRoot(root)
	if err != nil {
		return model.Profile{}, errors.New("could not open the Steam root directory")
	}
	defer steam.Close()
	userdata, err := steam.OpenRoot("userdata")
	if err != nil {
		return model.Profile{}, errors.New("could not open the Steam userdata directory")
	}
	defer userdata.Close()

	if account != "" {
		entry, err := userdata.Lstat(account)
		if err != nil || !entry.IsDir() {
			return model.Profile{}, errors.New("specified account has no Steam userdata directory")
		}
		return model.Profile{Root: root, Account: account}, nil
	}

	entries, err := fs.ReadDir(userdata.FS(), ".")
	if err != nil {
		return model.Profile{}, errors.New("could not list Steam userdata accounts")
	}
	accounts := make(map[string]bool)
	for _, entry := range entries {
		id, ok := decimal(entry.Name(), 32)
		if entry.IsDir() && ok && id != 0 && strconv.FormatUint(id, 10) == entry.Name() {
			accounts[entry.Name()] = true
			account = entry.Name()
		}
	}
	switch len(accounts) {
	case 0:
		return model.Profile{}, errors.New("no Steam accounts found in userdata")
	case 1:
		return model.Profile{Root: root, Account: account}, nil
	}
	if account = mostRecent(steam, accounts); account != "" {
		return model.Profile{Root: root, Account: account}, nil
	}
	return model.Profile{}, errors.New("multiple Steam accounts in userdata without a unique MostRecent match; specify --account")
}

func mostRecent(steam *os.Root, accounts map[string]bool) string {
	// Only the SteamID64 key and MostRecent flag are used from this metadata file.
	settings, err := readVDF(steam, filepath.Join("config", "loginusers.vdf"))
	if err != nil {
		return ""
	}
	users, duplicate := selectionField(settings, "users")
	if duplicate {
		return ""
	}
	var account string
	seen := make(map[uint64]bool)
	for _, user := range users.Object {
		flag, duplicate := selectionField(user.Object, "MostRecent")
		if duplicate {
			return ""
		}
		steamID, ok := decimal(user.Key, 64)
		if !ok || steamID <= steamIDBase || steamID-steamIDBase > 1<<32-1 {
			continue
		}
		if seen[steamID] {
			return ""
		}
		seen[steamID] = true
		if flag.Text == "1" {
			if account != "" {
				return ""
			}
			account = strconv.FormatUint(steamID-steamIDBase, 10)
		}
	}
	if accounts[account] {
		return account
	}
	return ""
}

// selectionField returns the field and whether it appears more than once.
func selectionField(object vdf.Object, key string) (vdf.Entry, bool) {
	var match vdf.Entry
	for _, entry := range object {
		if strings.EqualFold(entry.Key, key) {
			if match.Key != "" {
				return vdf.Entry{}, true
			}
			match = entry
		}
	}
	return match, false
}

func defaultRoot() string {
	home, _ := os.UserHomeDir()
	var candidates []string
	switch runtime.GOOS {
	case "windows":
		for _, key := range []string{"ProgramFiles(x86)", "ProgramW6432", "ProgramFiles"} {
			if dir := os.Getenv(key); filepath.IsAbs(dir) {
				candidates = append(candidates, filepath.Join(dir, "Steam"))
			}
		}
	case "darwin":
		if home != "" {
			candidates = append(candidates, filepath.Join(home, "Library", "Application Support", "Steam"))
		}
	default:
		if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
			candidates = append(candidates, filepath.Join(dir, "Steam"))
		}
		if home != "" {
			candidates = append(candidates,
				filepath.Join(home, ".local", "share", "Steam"),
				filepath.Join(home, ".steam", "steam"),
				filepath.Join(home, ".steam", "root"),
				filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", ".local", "share", "Steam"),
				filepath.Join(home, "snap", "steam", "common", ".local", "share", "Steam"),
			)
		}
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(filepath.Join(candidate, "userdata")); err == nil && info.IsDir() {
			return candidate
		}
	}
	return ""
}

func decimal(value string, bits int) (uint64, bool) {
	for i := range len(value) {
		if value[i] < '0' || value[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(value, 10, bits)
	return n, err == nil
}

func readVDF(root *os.Root, name string) (vdf.Object, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("VDF is not a regular file")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return vdf.Parse(file)
}
