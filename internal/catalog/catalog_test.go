package catalog

import (
	"bytes"
	"encoding/binary"
	"errors"
	"reflect"
	"strconv"
	"testing"
)

// Generate synthetic binary KeyValues, with optional indexed keys.
type fixture struct {
	bytes.Buffer
	keys []string
	gaps []int64
}

func (f *fixture) u(n uint32)   { f.Write(binary.LittleEndian.AppendUint32(nil, n)) }
func (f *fixture) str(s string) { f.WriteString(s); f.WriteByte(0) }
func (f *fixture) key(tag byte, k string) {
	f.WriteByte(tag)
	if f.keys == nil {
		f.str(k)
	} else {
		f.u(uint32(len(f.keys)))
		f.keys = append(f.keys, k)
	}
}
func (f *fixture) number(k string, n uint32) { f.key(2, k); f.u(n) }
func (f *fixture) text(k, s string)          { f.key(1, k); f.str(s) }
func (f *fixture) end()                      { f.WriteByte(8) }

func appFile(version uint32) *fixture {
	f := new(fixture)
	f.u(0x07564400 + version)
	f.u(1)
	if version == 41 {
		f.keys = []string{}
		f.Write(make([]byte, 8))
	}
	for i, kind := range []string{"Game", "DLC", "Tool", "Demo", ""} {
		id := uint32(i + 11)
		f.u(id)
		size := f.Len()
		f.u(0)
		f.gaps = append(f.gaps, int64(f.Len()+8))
		f.Write(make([]byte, 40))
		if version >= 40 {
			f.Write(make([]byte, 20))
		}
		f.key(0, "appinfo")
		f.number("appid", id)
		if kind != "" {
			f.key(0, "common")
			f.text("name", "Example 世界")
			f.text("type", kind)
			f.text("ReleaseState", "released")
			f.number("steam_release_date", 12345)
			if kind == "DLC" {
				f.number("parent", 11)
			}
			f.key(0, "genres")
			f.number("0", 3)
			f.end()
			f.key(0, "store_tags")
			f.text("0", "25")
			f.end()
			f.key(0, "associations")
			f.text("name", "ignore")
			f.end()
			f.end()
			f.key(0, "extended")
			f.text("developer", "Author")
			f.text("publisher", "Example")
			f.text("validoslist", "linux")
			f.number("VisibleOnlyWhenInstalled", 1)
			f.end()
		}
		f.end()
		f.end()
		binary.LittleEndian.PutUint32(f.Bytes()[size:], uint32(f.Len()-size-4))
	}
	f.u(0)
	if version == 41 {
		binary.LittleEndian.PutUint64(f.Bytes()[8:], uint64(f.Len()))
		f.u(uint32(len(f.keys)))
		for _, k := range f.keys {
			f.str(k)
		}
	}
	return f
}

func packageFile(version uint32) *fixture {
	f := new(fixture)
	f.u(0x06565500 + version)
	f.u(1)
	for i := 0; i < 4; i++ {
		f.u(uint32(i))
		f.Write(make([]byte, 24))
		if version == 40 {
			f.gaps = append(f.gaps, int64(f.Len()))
			f.Write(make([]byte, 8))
		}
		f.key(0, strconv.Itoa(i))
		f.number("packageid", uint32(i))
		f.key(0, "appids")
		f.number("0", uint32(10+i))
		f.end()
		f.key(0, "depotids")
		f.number("0", 99)
		f.end()
		f.key(0, "extended")
		if i == 2 {
			f.number("expirytime", 500)
		}
		if i == 3 {
			f.number("starttime", 501)
		}
		f.end()
		f.end()
		f.end()
	}
	f.u(0xffffffff)
	return f
}

func (f *fixture) ReadAt(p []byte, off int64) (int, error) {
	for _, start := range f.gaps {
		if off < start+8 && off+int64(len(p)) > start {
			return 0, errors.New("read crossed excluded header field")
		}
	}
	return bytes.NewReader(f.Bytes()).ReadAt(p, off)
}

func TestApps(t *testing.T) {
	for _, version := range []uint32{39, 40, 41} {
		f := appFile(version)
		apps, err := ReadApps(f, int64(f.Len()))
		if err != nil || len(apps) != 5 {
			t.Fatalf("v%d: %d records, %v", version, len(apps), err)
		}
		want := App{Name: "Example 世界", Type: "Game", ReleaseState: "released", ReleaseDate: 12345, Developer: "Author", Publisher: "Example", OSList: "linux", Genres: []uint32{3}, Tags: []uint32{25}, OnlyWhenInstalled: true}
		if !reflect.DeepEqual(apps[11], want) || apps[12].Parent != 11 || apps[15].Name != "" {
			t.Fatalf("v%d: unexpected metadata %+v", version, apps)
		}
		for id, a := range apps {
			if a.IsGame() != (id == 11) {
				t.Errorf("unexpected game type %q", a.Type)
			}
		}
	}
}

func TestPackagesAndLicenses(t *testing.T) {
	for _, version := range []uint32{39, 40} {
		f := packageFile(version)
		p, err := ReadPackages(f, int64(f.Len()))
		if err != nil || len(p) != 4 || p[2].Expiry != 500 || p[3].Start != 501 {
			t.Fatalf("v%d: %+v, %v", version, p, err)
		}
		licenses := []License{{OwnerID: 7, Type: 1}, {PackageID: 1, OwnerID: 7, Type: 1, Flags: 0x200}, {PackageID: 2, OwnerID: 7, Type: 1}, {PackageID: 3, OwnerID: 7, Type: 1}}
		apps, err := LicensedApps(7, licenses, p, 500)
		if err != nil || !reflect.DeepEqual(apps, map[uint32]bool{11: true}) {
			t.Fatalf("got %v, %v", apps, err)
		}
	}
}

func TestLicenseEvidence(t *testing.T) {
	p := map[uint32]Package{1: {Apps: []uint32{11}}, 2: {Apps: []uint32{11, 12}}}
	valid := License{PackageID: 1, OwnerID: 7, Type: 1}
	for _, l := range []License{
		{PackageID: 2, OwnerID: 8, Type: 1},
		{PackageID: 2, OwnerID: 7, Type: 1, Flags: 0x4000},
		{PackageID: 2, OwnerID: 7, Type: 1, Flags: 0x08},
		{PackageID: 2, OwnerID: 7, Type: 1, Flags: 0x800},
		{PackageID: 2, OwnerID: 7, Type: 2, MinuteLimit: 10, MinutesUsed: 10},
	} {
		a, err := LicensedApps(7, []License{valid, l}, p, 500)
		if err != nil || !a[11] || a[12] {
			t.Errorf("unexpected union %v, %v", a, err)
		}
	}
	for _, list := range [][]License{
		nil,
		{{PackageID: 2, Type: 1}},
		{{PackageID: 8, OwnerID: 7, Type: 1}},
		{{PackageID: 1, OwnerID: 7}},
		{{PackageID: 1, OwnerID: 7, Type: 1, Flags: 0x80000000}},
	} {
		if a, err := LicensedApps(7, list, p, 500); len(a) != 0 || err != ErrIncomplete {
			t.Fatalf("missing evidence: %v %v", a, err)
		}
	}
}

func TestMalformed(t *testing.T) {
	for _, test := range []struct {
		name   string
		offset int
		n      uint32
	}{
		{"version", 0, 0x0756442a}, {"table", 8, 0xffffffff}, {"size", 20, 59}, {"key index", 85, 0xffffffff}, {"id", 94, 55},
	} {
		b := appFile(41).Bytes()
		binary.LittleEndian.PutUint32(b[test.offset:], test.n)
		if a, err := ReadApps(bytes.NewReader(b), int64(len(b))); err == nil || len(a) > 0 {
			t.Errorf("accepted bad %s", test.name)
		}
	}
	b := packageFile(40).Bytes()
	b[44] = 99
	if _, err := ReadPackages(bytes.NewReader(b), int64(len(b))); err == nil {
		t.Error("accepted bad root")
	}
	for _, app := range []bool{true, false} {
		b = packageFile(40).Bytes()
		if app {
			b = appFile(40).Bytes()
		}
		for i := range b {
			var err error
			var n int
			r := bytes.NewReader(b[:i])
			if app {
				a, e := ReadApps(r, int64(i))
				n, err = len(a), e
			} else {
				p, e := ReadPackages(r, int64(i))
				n, err = len(p), e
			}
			if err == nil || (i == len(b)-1 && n == 0) {
				t.Fatalf("app=%v truncation at %d: %d, %v", app, i, n, err)
			}
		}
	}
}

func TestInvalidPackageFields(t *testing.T) {
	for _, key := range []string{"starttime", "expirytime"} {
		f := packageFile(40)
		b := f.Bytes()
		i := bytes.Index(b, []byte(key))
		b[i-1] = 3 // a float cannot demonstrate a valid license interval
		p, err := ReadPackages(f, int64(f.Len()))
		if err != ErrInvalid || len(p) < 2 {
			t.Fatalf("invalid %s: %d records, %v", key, len(p), err)
		}
	}
}
