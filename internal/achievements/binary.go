// Package achievements reads local Steam achievement caches.
package achievements

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// BinaryStats describes one cached snapshot, which may lag behind Steam.
type BinaryStats struct {
	Total              int  // Number of defined achievement bits in the schema.
	HasAchievementData bool // False means the unlock count is unknown.
	Unlocked           []BinaryUnlock
}

type BinaryUnlock struct {
	ID         string // Steam achievement API name.
	Name       string
	UnlockedAt int64 // Unix seconds, or zero if the time is unknown.
}

var (
	ErrNoStats = errors.New("no cached achievement data")
	errInvalid = errors.New("invalid or unsupported Steam stats cache")
)

// ReadBinary reads exactly one account's file and the matching app schema from
// appcache/stats. The caller supplies a verified Steam account ID (32-bit) and
// an optional Steam language key such as "schinese".
func ReadBinary(dir string, accountID, appID uint32, language string) (BinaryStats, error) {
	if accountID == 0 || appID == 0 {
		return BinaryStats{}, errInvalid
	}
	account := strconv.FormatUint(uint64(accountID), 10)
	app := strconv.FormatUint(uint64(appID), 10)
	user, err := readKV(filepath.Join(dir, "UserGameStats_"+account+"_"+app+".bin"))
	if err != nil {
		return BinaryStats{}, err
	}
	cache := user.child("cache")
	if _, ok := cache["crc"].(uint32); !ok {
		return BinaryStats{}, errInvalid
	}
	if pending, ok := cache["PendingChanges"].(uint32); !ok || pending != 0 {
		return BinaryStats{}, errInvalid
	}
	delete(cache, "PendingChanges")
	delete(cache, "crc")
	schema, err := readKV(filepath.Join(dir, "UserGameStatsSchema_"+app+".bin"))
	if err != nil {
		return BinaryStats{}, err
	}
	stats := schema.child(app).child("stats")
	if stats == nil {
		return BinaryStats{}, errInvalid
	}
	return matchStats(stats, cache, language)
}

func matchStats(stats, cache object, language string) (BinaryStats, error) {
	var result BinaryStats
	seen := make(map[string]bool)
	for key := range cache {
		entry := cache.child(key)
		if _, ok := entry["data"].(uint32); !ok || stats.child(key) == nil {
			return BinaryStats{}, errInvalid
		}
	}
	for key := range stats {
		index, err := strconv.ParseUint(key, 10, 32)
		if err != nil || strconv.FormatUint(index, 10) != key {
			return BinaryStats{}, errInvalid
		}
		stat, entry := stats.child(key), cache.child(key)
		bits := stat.child("bits")
		kind, _ := stat["type"].(string)
		if kind != "ACHIEVEMENTS" {
			if kind == "" || stat["bits"] != nil || entry["AchievementTimes"] != nil {
				return BinaryStats{}, errInvalid
			}
			continue
		}
		times := entry.child("AchievementTimes")
		if bits == nil || (entry["AchievementTimes"] != nil && times == nil) {
			return BinaryStats{}, errInvalid
		}
		// Cache entries are sparse. The bitmask establishes unlocks, while
		// AchievementTimes is indexed by bit number, not by API name.
		if entry != nil && len(bits) != 0 {
			result.HasAchievementData = true
		}
		mask, _ := entry["data"].(uint32)
		for bit := range bits {
			n, err := strconv.ParseUint(bit, 10, 5)
			def := bits.child(bit)
			id, _ := def["name"].(string)
			if err != nil || strconv.FormatUint(n, 10) != bit || id == "" || seen[id] {
				return BinaryStats{}, errInvalid
			}
			seen[id] = true
			if mask&(1<<n) == 0 {
				continue
			}
			mask &^= 1 << n
			stamp, ok := times[bit].(uint32)
			if !ok && times[bit] != nil {
				return BinaryStats{}, errInvalid
			}
			delete(times, bit)
			names := def.child("display").child("name")
			name := names.label(language)
			if name == "" {
				name = names.label("english")
			}
			result.Unlocked = append(result.Unlocked, BinaryUnlock{id, name, int64(stamp)})
		}
		if mask != 0 || len(times) != 0 {
			return BinaryStats{}, errInvalid
		}
	}
	if len(seen) == 0 {
		return BinaryStats{}, ErrNoStats
	}
	result.Total = len(seen)
	slices.SortFunc(result.Unlocked, func(a, b BinaryUnlock) int { return strings.Compare(a.ID, b.ID) })
	return result, nil
}

// Only the binary KeyValues types observed in stats files are supported.
type object map[string]any

func (o object) child(key string) object {
	v, _ := o[key].(object)
	return v
}

func (o object) label(language string) string {
	switch v := o[language].(type) {
	case string:
		return v
	case uint32: // Steam also stores numeric display names as integers.
		return strconv.FormatUint(uint64(v), 10)
	}
	return ""
}

func readKV(path string) (object, error) {
	// Avoid including account IDs and local paths in errors.
	info, err := os.Lstat(path)
	if err != nil {
		return nil, errors.Unwrap(err)
	}
	const limit = 8 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.Unwrap(err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, errors.New("cannot read Steam stats cache")
	}
	if len(b) > limit {
		return nil, errInvalid
	}
	d := decoder{data: b}
	root, err := d.object(0)
	if err != nil || len(d.data) != 0 {
		return nil, errInvalid
	}
	return root, nil
}

type decoder struct {
	data   []byte
	fields int
}

func (d *decoder) text() (string, bool) {
	n := bytes.IndexByte(d.data, 0)
	if n < 0 {
		return "", false
	}
	s := string(d.data[:n])
	d.data = d.data[n+1:]
	return s, true
}

func (d *decoder) object(depth int) (object, error) {
	if depth > 16 {
		return nil, errInvalid
	}
	o := make(object)
	for len(d.data) > 0 {
		t := d.data[0]
		d.data = d.data[1:]
		if t == 8 {
			return o, nil
		}
		d.fields++
		key, ok := d.text()
		if !ok || o[key] != nil || d.fields > 250000 {
			return nil, errInvalid
		}
		switch t {
		case 0:
			v, err := d.object(depth + 1)
			if err != nil {
				return nil, err
			}
			o[key] = v
		case 1:
			s, ok := d.text()
			if !ok {
				return nil, errInvalid
			}
			o[key] = s
		case 2:
			if len(d.data) < 4 {
				return nil, errInvalid
			}
			o[key] = binary.LittleEndian.Uint32(d.data)
			d.data = d.data[4:]
		default:
			return nil, errInvalid
		}
	}
	return nil, errInvalid
}
