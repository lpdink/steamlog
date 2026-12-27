package profile

import (
	"strings"
	"testing"
	"time"
)

func TestGames(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, appConfig(`
		"6" { "Playtime" "0" "Playtime2wks" "15" "LastPlayed" "1700000000" }
		"7" { "LastPlayed" "0" }
		"8" { "Playtime" "-1" "Playtime2wks" {} "LastPlayed" "253402300800" }
		"9" { "Playtime" "3" }
		"9" { "Playtime" "4" }
		"9" { "Playtime" "3" }
		"10" "wrong shape"
		"arbitrary input" {}
		"-2147483648" { "Playtime" "45" }
		"2147483648" { "Playtime2wks" "5" }
		"-2147483649" { "Playtime" "9" }
		"-1" { "Playtime" "6" }
		"4294967295" { "Playtime" "7" }
	`), "userdata", "42", "config", "localconfig.vdf")
	writeFile(t, root, appConfig(`"77" { "Playtime" "60" }`), "userdata", "43", "config", "localconfig.vdf")
	p, err := Open(root, "42")
	if err != nil {
		t.Fatal(err)
	}
	games, warnings := Games(p)
	if len(games) != 6 || len(warnings) != 5 {
		t.Fatalf("Games = %#v, %v", games, warnings)
	}
	if strings.Contains(strings.Join(warnings, " "), "arbitrary input") {
		t.Error("warnings included untrusted source text")
	}
	got := games[6]
	wantTime := time.Unix(1700000000, 0).UTC()
	if got.AppID != 6 || got.PlaytimeMinutes == nil || *got.PlaytimeMinutes != 0 ||
		got.Playtime2WeeksMinutes == nil || *got.Playtime2WeeksMinutes != 15 ||
		got.LastPlayed == nil || *got.LastPlayed != wantTime || got.Installed != nil || got.Owned != nil {
		t.Errorf("known and unknown fields on app 6 = %#v", got)
	}
	signed := games[1<<31]
	if signed.AppID != 1<<31 || signed.PlaytimeMinutes == nil || *signed.PlaytimeMinutes != 45 ||
		signed.Playtime2WeeksMinutes == nil || *signed.Playtime2WeeksMinutes != 5 {
		t.Errorf("merged play fields for signed app ID = %#v", signed)
	}
	for _, id := range []uint32{7, 8, 9, 1<<32 - 1} {
		got, exists := games[id]
		if !exists || got.PlaytimeMinutes != nil || got.Playtime2WeeksMinutes != nil || got.LastPlayed != nil {
			t.Errorf("unknown fields on app %d = %#v", id, got)
		}
	}
	for _, id := range []uint32{6, 9, 1 << 31, 1<<32 - 1} {
		if !games[id].HasPlayEvidence {
			t.Errorf("app %d lost positive play evidence", id)
		}
	}
	for _, id := range []uint32{7, 8} {
		if games[id].HasPlayEvidence {
			t.Errorf("app %d has evidence from an unknown or invalid value", id)
		}
	}
}

func TestGamesRepeatedPlayFields(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, appConfig(`
		41 { Playtime 0 playTIME 31 }
		41 { Playtime 0 }
		42 { Playtime2wks 2 playtime2WKS 1 }
		43 { LastPlayed 1700000000 lastplayed 1700000001 }
		44 { Playtime 0 PLAYTIME 0 LastPlayed 0 }
		45 {}
		46 { Playtime 0 playtime 0 Playtime {} }
		47 { Playtime 5 playtime 5 }
	`), "userdata", "42", "config", "localconfig.vdf")
	p, err := Open(root, "42")
	if err != nil {
		t.Fatal(err)
	}
	games, warnings := Games(p)
	if got := strings.Join(warnings, "\n"); got != "localconfig: 3 app records with conflicting play fields\nlocalconfig: 1 invalid Playtime values" {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	for _, id := range []uint32{41, 42, 43} {
		if !games[id].HasPlayEvidence {
			t.Errorf("app %d lost positive play evidence", id)
		}
	}
	if games[41].PlaytimeMinutes != nil || games[42].Playtime2WeeksMinutes != nil || games[43].LastPlayed != nil {
		t.Errorf("conflicting play fields should be unknown: %v", games)
	}
	if minutes := games[47].PlaytimeMinutes; minutes == nil || *minutes != 5 {
		t.Errorf("matching duplicates lost their value: %v", minutes)
	}
	for _, id := range []uint32{44, 46} {
		got := games[id]
		if got.HasPlayEvidence || got.PlaytimeMinutes == nil || *got.PlaytimeMinutes != 0 || got.LastPlayed != nil {
			t.Errorf("app %d should retain zero without positive evidence: %#v", id, got)
		}
	}
	if got := games[45]; got.AppID != 45 || got.HasPlayEvidence || got.PlaytimeMinutes != nil || got.Playtime2WeeksMinutes != nil || got.LastPlayed != nil {
		t.Errorf("app 45 should have unknown play fields and no evidence: %#v", got)
	}
}

func TestGamesSourceAvailability(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "userdata", "42")
	p, err := Open(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if games, warnings := Games(p); len(games) != 0 || len(warnings) != 1 || !strings.Contains(warnings[0], "file is missing") {
		t.Fatalf("Games with missing file = %#v, %v", games, warnings)
	}
	for _, tc := range []struct {
		data, warning string
	}{
		{`"config" {}`, "app records are missing"},
		{`"config" {`, "could not read or parse"},
		{appConfig(""), ""},
	} {
		writeFile(t, root, tc.data, "userdata", "42", "config", "localconfig.vdf")
		games, warnings := Games(p)
		if len(games) != 0 || (tc.warning == "" && len(warnings) != 0) ||
			(tc.warning != "" && (len(warnings) != 1 || !strings.Contains(warnings[0], tc.warning))) {
			t.Errorf("Games with input %q = %#v, %v; want warning %q", tc.data, games, warnings, tc.warning)
		}
	}
}

func appConfig(apps string) string {
	return `"UserLocalConfigStore" { "Software" { "Valve" { "steam" { "Apps" {` + apps + `} } } } }`
}
