package catalog

import (
	"bufio"
	"encoding/binary"
	"io"
	"strconv"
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
		d.Reset(io.NewSectionReader(r, pos+skip, n-skip))
		var app App
		if err := d.record("appinfo", "appid", id, app.field); err != nil {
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

// Package is a global mapping, including packages the user may never have held.
type Package struct {
	Apps          []uint32
	Start, Expiry uint32 // optional Unix seconds
}

func (p *Package) field(path []string, key string, v value) error {
	if len(path) != 1 {
		return nil
	}
	var err error
	switch path[0] {
	case "appids":
		id, err := v.uint32()
		if err != nil || id == 0 {
			return ErrInvalid
		}
		p.Apps = append(p.Apps, id)
	case "extended":
		switch key {
		case "starttime":
			p.Start, err = v.uint32()
		case "expirytime":
			p.Expiry, err = v.uint32()
		}
	}
	return err
}

// Package records have no length prefix. Limit lookahead to the next ID,
// digest and change number so buffering never reaches the next PICS field.
type packageReader struct {
	r   io.ReaderAt
	pos int64
	end int64
}

func (p *packageReader) Read(b []byte) (int, error) {
	if p.pos >= p.end {
		return 0, io.EOF
	}
	n, err := p.r.ReadAt(b[:min(int64(len(b)), 28, p.end-p.pos)], p.pos)
	p.pos += int64(n)
	return n, err
}

// ReadPackages parses packageinfo v39-v40. Check the error before treating
// absence from the returned map as absence from the cache.
func ReadPackages(r io.ReaderAt, size int64) (map[uint32]Package, error) {
	var b [8]byte
	if _, err := r.ReadAt(b[:], 0); err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	version := le.Uint32(b[:])
	if (version != 0x06565527 && version != 0x06565528) || le.Uint32(b[4:]) != 1 {
		return nil, ErrUnsupported
	}
	header := int64(36)
	if version == 0x06565527 {
		header = 28
	}
	packages := make(map[uint32]Package)
	d := decoder{Reader: bufio.NewReader(nil)}
	for pos := int64(8); pos <= size-4; {
		if _, err := r.ReadAt(b[:4], pos); err != nil {
			return packages, err
		}
		id := le.Uint32(b[:])
		if id == 0xffffffff && pos == size-4 {
			return packages, nil
		}
		if _, exists := packages[id]; exists || id == 0xffffffff || size-pos < header {
			return packages, ErrInvalid
		}
		pos += header
		src := &packageReader{r, pos, pos + min(size-pos, maxRecord)}
		d.Reset(src)
		var pkg Package
		root := strconv.FormatUint(uint64(id), 10)
		if err := d.record(root, "packageid", id, pkg.field); err != nil {
			return packages, err
		}
		packages[id] = pkg
		pos = src.pos - int64(d.Buffered())
	}
	return packages, ErrInvalid
}
