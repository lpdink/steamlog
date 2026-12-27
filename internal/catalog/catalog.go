package catalog

import (
	"bufio"
	"encoding/binary"
	"io"
	"strings"
)

// App holds product metadata. Missing fields are left unset. Type is the
// original Steam type (Game, DLC, Tool, Demo, etc.), not inferred from usage.
type App struct {
	Name, Type, Developer, Publisher  string
	OSList, ReleaseState              string
	ReleaseDate, Parent               uint32
	Genres, Tags                      []uint32
	OnlyWhenInstalled, OnlyOnPlatform bool
}

func (a App) IsGame() bool { return strings.EqualFold(a.Type, "game") }

func (a *App) field(path []string, key string, v value) error {
	if len(path) == 1 && path[0] == "extended" {
		switch strings.ToLower(key) {
		case "developer":
			a.Developer = v.text
		case "publisher":
			a.Publisher = v.text
		case "validoslist":
			if a.OSList == "" {
				a.OSList = v.text
			}
		case "visibleonlywheninstalled":
			a.OnlyWhenInstalled = v.num == 1 || v.text == "1"
		}
	}
	if len(path) == 0 || path[0] != "common" {
		return nil
	}
	if len(path) == 2 && (path[1] == "genres" || path[1] == "store_tags") {
		n, err := v.uint32()
		if err != nil {
			return err
		}
		if path[1] == "genres" {
			a.Genres = append(a.Genres, n)
		} else {
			a.Tags = append(a.Tags, n)
		}
	}
	if len(path) != 1 {
		return nil
	}
	var err error
	switch strings.ToLower(key) {
	case "name":
		a.Name = v.text
	case "type":
		a.Type = v.text
	case "oslist":
		a.OSList = v.text
	case "releasestate":
		a.ReleaseState = v.text
	case "steam_release_date":
		a.ReleaseDate, err = v.uint32()
	case "parent":
		a.Parent, err = v.uint32()
	case "visibleonlyonavailableplatforms":
		a.OnlyOnPlatform = v.num == 1 || v.text == "1"
	}
	return err
}

// ReadApps parses appinfo v39-v41. On error only complete preceding records
// are returned. Section boundaries exclude the PICS fields from reads.
func ReadApps(r io.ReaderAt, size int64) (map[uint32]App, error) {
	return readApps(r, size, nil)
}

func readApps(r io.ReaderAt, size int64, include func(uint32) bool) (map[uint32]App, error) {
	var h [16]byte
	if _, err := r.ReadAt(h[:8], 0); err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	version := le.Uint32(h[:])
	if version < 0x07564427 || version > 0x07564429 || le.Uint32(h[4:]) != 1 {
		return nil, ErrUnsupported
	}
	var names []string
	pos, end := int64(8), size
	if version == 0x07564429 {
		if _, err := r.ReadAt(h[8:], 8); err != nil {
			return nil, err
		}
		pos, end = 16, int64(le.Uint64(h[8:]))
		var err error
		names, err = table(r, end, size)
		if err != nil {
			return nil, err
		}
	}
	skip := int64(60)
	if version == 0x07564427 {
		skip = 40
	}
	apps := make(map[uint32]App)
	d := decoder{bufio.NewReader(nil), names}
	for pos <= end-4 {
		if _, err := r.ReadAt(h[:4], pos); err != nil {
			return apps, err
		}
		id := le.Uint32(h[:])
		if id == 0 && pos == end-4 {
			return apps, nil
		}
		if _, exists := apps[id]; exists || id == 0 || end-pos < 8 {
			return apps, ErrInvalid
		}
		if _, err := r.ReadAt(h[:4], pos+4); err != nil {
			return apps, err
		}
		n := int64(le.Uint32(h[:]))
		pos += 8
		if n <= skip || n > maxRecord || n > end-pos {
			return apps, ErrInvalid
		}
		if include != nil && !include(id) {
			pos += n
			continue
		}
		d.Reset(io.NewSectionReader(r, pos+skip, n-skip))
		var app App
		if err := d.record(id, &app); err != nil {
			return apps, err
		}
		if _, err := d.ReadByte(); err != io.EOF {
			return apps, ErrInvalid
		}
		apps[id] = app
		pos += n
	}
	return apps, ErrInvalid
}
