package profile

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lpdink/steamlog/internal/model"
)

func TestOpenAccount(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "userdata", "0")
	mkdir(t, root, "userdata", "42")
	mkdir(t, root, "userdata", "4294967296")
	mkdir(t, root, "userdata", "other")
	writeFile(t, root, "", "userdata", "12")
	check := func(account, want string) {
		t.Helper()
		got, err := Open(root, account)
		if err != nil || got != (model.Profile{Root: root, Account: want}) {
			t.Fatalf("Open(%q) = %#v, %v; want account %q", account, got, err, want)
		}
	}
	check("", "42")
	check("00042", "42")
	for _, account := range []string{"0", "4294967296", "76561197960265770", "../42", `42\..`, "+42", "１２", "12"} {
		if _, err := Open(root, account); err == nil {
			t.Errorf("Open accepted account %q", account)
		}
	}

	mkdir(t, root, "userdata", "43")
	if _, err := Open(root, ""); err == nil || !strings.Contains(err.Error(), "--account") {
		t.Fatalf("Open with no selection metadata = %v; want an ambiguity error", err)
	}
	writeFile(t, root, recentUsers(43), "config", "loginusers.vdf")
	check("", "43")
	check("42", "42")
	for _, users := range [][]uint64{{44}, {42, 43}, {43, 44}} {
		writeFile(t, root, recentUsers(users...), "config", "loginusers.vdf")
		if _, err := Open(root, ""); err == nil {
			t.Errorf("Open selected an account for MostRecent flags on %v", users)
		}
	}
}

func TestOpenRejectsDuplicateSelectionFields(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "userdata", "42")
	mkdir(t, root, "userdata", "43")
	a, b := steamIDBase+42, steamIDBase+43
	for _, tc := range []struct{ name, data string }{
		{"users objects", recentUsers(42) + strings.Replace(recentUsers(43), `"users"`, `"UsErS"`, 1)},
		{"users object and scalar", recentUsers(42) + ` "Users" "unexpected"`},
		{"conflicting flags", fmt.Sprintf(`users { %d { MostRecent 1 mostrecent 0 } %d { MostRecent 0 MOSTRECENT 1 } }`, a, b)},
		{"identical flags", fmt.Sprintf(`users { %d { MostRecent 1 mostrecent 1 } }`, a)},
		{"repeated account", fmt.Sprintf(`users { %d { MostRecent 1 } %d { MostRecent 0 } }`, a, a)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, root, tc.data, "config", "loginusers.vdf")
			if p, err := Open(root, ""); err == nil || !strings.Contains(err.Error(), "--account") {
				t.Errorf("automatic Open = %#v, %v; want an ambiguity error", p, err)
			}
			if p, err := Open(root, "43"); err != nil || p.Account != "43" {
				t.Errorf("explicit Open = %#v, %v; want account 43", p, err)
			}
		})
	}
}

func TestDefaultRoot(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG_DATA_HOME applies to Linux Steam installations")
	}
	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)
	mkdir(t, xdg, "Steam", "userdata", "42")
	p, err := Open("", "")
	if err != nil || p != (model.Profile{Root: filepath.Join(xdg, "Steam"), Account: "42"}) {
		t.Fatalf("Open default = %#v, %v", p, err)
	}
	if _, err := Open(filepath.Join(xdg, "missing"), ""); err == nil {
		t.Fatal("Open fell back to a default for an explicit missing root")
	}
}

func TestAccountPathIsolation(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "userdata", "42")
	outside := t.TempDir()
	writeFile(t, outside, appConfig(`"1" { "Playtime" "30" }`), "localconfig.vdf")
	if err := os.Symlink(outside, filepath.Join(root, "userdata", "43")); err != nil {
		t.Skipf("directory symlinks unavailable: %v", err)
	}
	if _, err := Open(root, "43"); err == nil {
		t.Fatal("Open followed an account symlink")
	}
	p, err := Open(root, "")
	if err != nil || p.Account != "42" {
		t.Fatalf("Open = %#v, %v; want account 42", p, err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "userdata", "42", "config")); err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{"42", "43", "../../"} {
		games, warnings := Games(model.Profile{Root: root, Account: account})
		if len(games) != 0 || len(warnings) != 1 {
			t.Fatalf("Games(%q) = %#v, %v; want a path warning", account, games, warnings)
		}
	}
}

func recentUsers(accounts ...uint64) string {
	var data strings.Builder
	data.WriteString(`"users" {`)
	for _, account := range accounts {
		fmt.Fprintf(&data, `"%d" { "MostRecent" "1" }`, steamIDBase+account)
	}
	data.WriteString(`}`)
	return data.String()
}

func mkdir(t *testing.T, root string, path ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(append([]string{root}, path...)...), 0o700); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, root, data string, path ...string) {
	t.Helper()
	mkdir(t, root, path[:len(path)-1]...)
	name := filepath.Join(append([]string{root}, path...)...)
	if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}
