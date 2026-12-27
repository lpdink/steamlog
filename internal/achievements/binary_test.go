package achievements

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Synthetic binary KeyValues fixtures.
func obj(k, body string) string { return "\x00" + k + "\x00" + body + "\x08" }
func str(k, v string) string    { return "\x01" + k + "\x00" + v + "\x00" }
func num(k string, v uint32) string {
	return "\x02" + k + "\x00" + string(binary.LittleEndian.AppendUint32(nil, v))
}

func group(k, bits string) string {
	return obj(k, str("type", "ACHIEVEMENTS")+obj("bits", bits))
}

func schema(stats string) string { return obj("42", obj("stats", stats)) + "\x08" }
func user(entries string) string {
	return obj("cache", num("crc", 9)+num("PendingChanges", 0)+entries) + "\x08"
}

func fixture(t *testing.T, cache, definitions string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{
		"UserGameStats_123_42.bin":   cache,
		"UserGameStatsSchema_42.bin": definitions,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestReadBinary(t *testing.T) {
	definitions := schema(obj("1", str("type", "INT")) +
		group("3", obj("0", str("name", "C")+obj("display", obj("name", num("english", 17))))+
			obj("31", str("name", "A")+obj("display", obj("name", str("schinese", "甲")+str("english", "First"))))) +
		group("5", obj("0", str("name", "B"))+obj("7", str("name", "Locked"))) +
		group("7", obj("15", str("name", "Absent"))))
	cache := user(obj("1", num("data", 11)) +
		obj("3", num("data", 1<<31|1)+obj("AchievementTimes", num("31", 1700000000))) +
		obj("5", num("data", 1)+obj("AchievementTimes", num("0", 1700000001))))
	dir := fixture(t, cache, definitions)
	got, err := ReadBinary(dir, 123, 42, "schinese")
	want := []BinaryUnlock{{"A", "甲", "", 1700000000}, {"B", "", "", 1700000001}, {"C", "17", "", 0}}
	if err != nil || !got.HasAchievementData || got.Total != 5 || !slices.Equal(got.Unlocked, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err = ReadBinary(dir, 456, 42, ""); !errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), "456") {
		t.Fatalf("unexpected other-account error: %v", err)
	}
}

func TestEmptyCacheUnknown(t *testing.T) {
	defs := schema(group("1", obj("0", str("name", "A"))))
	for _, tc := range []struct {
		entries string
		known   bool
	}{{"", false}, {obj("1", num("data", 0)), true}} {
		got, err := ReadBinary(fixture(t, user(tc.entries), defs), 123, 42, "")
		if err != nil || got.Total != 1 || got.HasAchievementData != tc.known || len(got.Unlocked) != 0 {
			t.Fatalf("got %+v, %v", got, err)
		}
	}
}

func TestRejectInconsistentStats(t *testing.T) {
	bit := obj("0", str("name", "A"))
	defs := schema(group("1", bit))
	cache := user(obj("1", num("data", 1)))
	for name, tc := range map[string][2]string{
		"wrong app":        {cache, strings.Replace(defs, "42", "43", 1)},
		"unknown group":    {user(obj("3", num("data", 1))), defs},
		"unknown bit":      {user(obj("1", num("data", 3))), defs},
		"bad mask":         {user(obj("1", str("data", "1"))), defs},
		"locked timestamp": {user(obj("1", num("data", 0)+obj("AchievementTimes", num("0", 123)))), defs},
		"duplicate id":     {cache, schema(group("1", bit) + group("2", bit))},
		"out of range":     {cache, schema(group("1", bit+obj("32", str("name", "B"))))},
		"pending":          {strings.Replace(cache, num("PendingChanges", 0), num("PendingChanges", 1), 1), defs},
		"trailing":         {cache + "\x08", defs},
		"truncated":        {cache, defs[:len(defs)-1]},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ReadBinary(fixture(t, tc[0], tc[1]), 123, 42, "")
			if !errors.Is(err, errInvalid) || len(got.Unlocked) != 0 {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestRejectMalformedKV(t *testing.T) {
	for _, b := range []string{"\x01key", "\x01k\x00value", "\x02k\x00\x01", "\x03k\x00", str("k", "v") + str("k", "w") + "\x08", strings.Repeat("\x00k\x00", 18) + strings.Repeat("\x08", 19)} {
		d := decoder{data: []byte(b)}
		if _, err := d.object(0); err == nil {
			t.Fatal("accepted malformed input")
		}
	}
}

func TestNoAchievementDefinitions(t *testing.T) {
	dir := fixture(t, user(""), schema(group("1", "")))
	if _, err := ReadBinary(dir, 123, 42, ""); !errors.Is(err, ErrNoStats) {
		t.Fatalf("unexpected error: %v", err)
	}
}
