package catalog

import (
	"bytes"
	"encoding/binary"
	"errors"
	"reflect"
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
	b := appFile(40).Bytes()
	for i := range b {
		apps, err := ReadApps(bytes.NewReader(b[:i]), int64(i))
		if err == nil || (i == len(b)-1 && len(apps) == 0) {
			t.Fatalf("truncation at %d: %d, %v", i, len(apps), err)
		}
	}
}

func TestSkipUnrelatedApp(t *testing.T) {
	f := appFile(41)
	// Guard the first payload in addition to the excluded header fields.
	f.gaps = append(f.gaps, 16+8+60)
	apps, err := readApps(f, int64(f.Len()), func(id uint32) bool { return id == 12 })
	if err != nil || len(apps) != 1 || apps[12].Type != "DLC" {
		t.Fatalf("filtered appinfo: %v, %v", apps, err)
	}
}
