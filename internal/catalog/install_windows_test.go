package catalog

import "testing"

func TestLocalLibraryPath(t *testing.T) {
	for _, path := range []string{
		`\\server\share`, `//server/share`, `\/server\share`, `/\server/share`,
		`\\?\UNC\server\share`, `\\.\C:\Library`, `\??\C:\Library`, `\\?\C:\Library`,
		`C:relative`, `\rooted`, `1:\Library`,
	} {
		if got, ok := localLibraryPath(path); ok {
			t.Errorf("accepted %q as %q", path, got)
		}
	}
	for path, want := range map[string]string{
		`C:\`: `C:\`, `D:/Steam Library`: `D:\Steam Library`, `e:/Steam\old/../apps`: `e:\Steam\apps`,
	} {
		if got, ok := localLibraryPath(path); !ok || got != want {
			t.Errorf("localLibraryPath(%q) = %q, %v, want %q", path, got, ok, want)
		}
	}
}
