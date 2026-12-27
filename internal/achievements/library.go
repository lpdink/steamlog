package achievements

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
)

type libraryStats struct {
	Total      *int          `json:"nTotal"`
	Unlocked   *int          `json:"nAchieved"`
	Highlight  []libraryItem `json:"vecHighlight"`
	Hidden     []libraryItem `json:"vecAchievedHidden"`
	Unachieved []libraryItem `json:"vecUnachieved"`
}

type libraryItem struct {
	ID          string `json:"strID"`
	Name        string `json:"strName"`
	Description string `json:"strDescription"`
	Achieved    *bool  `json:"bAchieved"`
	Time        int64  `json:"rtUnlocked"`
}

func readLibrary(root *os.Root, account, app string) (libraryStats, error) {
	path := filepath.Join("userdata", account)
	info, err := root.Lstat(path)
	if err != nil {
		return libraryStats{}, err
	}
	if !info.IsDir() {
		return libraryStats{}, errInvalid
	}
	dir, err := root.OpenRoot(path)
	if err != nil {
		return libraryStats{}, err
	}
	defer dir.Close()
	b, err := readCache(dir, filepath.Join("config", "librarycache", app+".json"))
	if err != nil {
		return libraryStats{}, err
	}
	return parseLibrary(b)
}

func parseLibrary(b []byte) (libraryStats, error) {
	var pairs [][]json.RawMessage
	d := json.NewDecoder(bytes.NewReader(b))
	if d.Decode(&pairs) != nil || pairs == nil {
		return libraryStats{}, errInvalid
	}
	// Steam can append more [key,value] pairs after the first array, with
	// a final closing bracket but no second opening bracket.
	if tail := bytes.TrimSpace(b[d.InputOffset():]); len(tail) > 0 {
		var extra [][]json.RawMessage
		if json.Unmarshal(append([]byte{'['}, tail...), &extra) != nil {
			return libraryStats{}, errInvalid
		}
		pairs = append(pairs, extra...)
	}
	var section struct {
		Data *libraryStats `json:"data"`
	}
	for _, pair := range pairs {
		var key string
		if len(pair) != 2 || json.Unmarshal(pair[0], &key) != nil {
			return libraryStats{}, errInvalid
		}
		if key != "achievements" {
			continue
		}
		if section.Data != nil || json.Unmarshal(pair[1], &section) != nil || section.Data == nil {
			return libraryStats{}, errInvalid
		}
	}
	if section.Data == nil {
		return libraryStats{}, nil
	}
	v := *section.Data
	if (v.Total != nil && *v.Total < 0) || (v.Unlocked != nil && *v.Unlocked < 0) ||
		(v.Total != nil && v.Unlocked != nil && *v.Unlocked > *v.Total) {
		return libraryStats{}, errInvalid
	}
	// Zero/zero is a common placeholder even for games with many unlocks.
	if v.Total != nil && *v.Total == 0 {
		v.Total = nil
	}
	if v.Total == nil && v.Unlocked != nil && *v.Unlocked == 0 {
		v.Unlocked = nil
	}
	return v, nil
}
