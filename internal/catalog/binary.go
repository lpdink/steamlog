// Package catalog reads Steam's local product metadata. Neither cache is an
// account inventory. Callers must supply independent evidence of a license.
package catalog

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"strconv"
)

var (
	ErrUnsupported = errors.New("unsupported Steam catalog format")
	ErrInvalid     = errors.New("invalid Steam catalog data")
)

const (
	maxRecord = 16 << 20
	maxTable  = 32 << 20
	maxDepth  = 64
)

func word(r io.Reader) (uint32, error) {
	var b [4]byte
	_, err := io.ReadFull(r, b[:])
	return binary.LittleEndian.Uint32(b[:]), err
}

func table(r io.ReaderAt, start, size int64) ([]string, error) {
	if start < 20 || start > size-4 || size-start > maxTable {
		return nil, ErrInvalid
	}
	b := bufio.NewReader(io.NewSectionReader(r, start, size-start))
	n, err := word(b)
	if err != nil || n > 1<<20 || int64(n) > size-start-4 {
		return nil, ErrInvalid
	}
	names := make([]string, n)
	for i := range names {
		if names[i], err = cstring(b); err != nil {
			return nil, err
		}
	}
	if _, err = b.ReadByte(); err != io.EOF {
		return nil, ErrInvalid
	}
	return names, nil
}

func cstring(b *bufio.Reader) (string, error) {
	s, err := b.ReadString(0)
	if err != nil {
		return "", err
	}
	return s[:len(s)-1], nil
}

// Only string and uint32 values are of interest to the catalog.
type value struct {
	kind byte
	text string
	num  uint32
}

func (v value) uint32() (uint32, error) {
	switch v.kind {
	case 2:
		return v.num, nil
	case 1:
		if n, err := strconv.ParseUint(v.text, 10, 32); err == nil {
			return uint32(n), nil
		}
	}
	return 0, ErrInvalid
}

type decoder struct {
	*bufio.Reader
	names []string // nil before appinfo v41 and in packageinfo
}

func (d decoder) key() (string, error) {
	if d.names == nil {
		return cstring(d.Reader)
	}
	i, err := word(d.Reader)
	if err != nil || i >= uint32(len(d.names)) {
		return "", ErrInvalid
	}
	return d.names[i], nil
}

type visitor func(path []string, key string, v value) error

func (d decoder) record(root, idKey string, id uint32, visit visitor) error {
	if tag, err := d.ReadByte(); err != nil || tag != 0 {
		return ErrInvalid
	}
	if key, err := d.key(); err != nil || key != root {
		return ErrInvalid
	}
	var stack [maxDepth]string
	path := stack[:0]
	seenID := false
	for {
		tag, err := d.ReadByte()
		if err != nil {
			return err
		}
		if tag == 8 {
			if len(path) == 0 {
				if end, err := d.ReadByte(); err != nil || end != 8 || !seenID {
					return ErrInvalid
				}
				return nil
			}
			path = path[:len(path)-1]
			continue
		}
		key, err := d.key()
		if err != nil {
			return err
		}
		v := value{kind: tag}
		switch tag {
		case 0:
			if len(path) == maxDepth {
				return ErrInvalid
			}
			path = append(path, key)
			continue
		case 1:
			v.text, err = cstring(d.Reader)
		case 2:
			v.num, err = word(d.Reader)
		case 3, 4, 6:
			_, err = d.Discard(4)
		case 7, 10:
			_, err = d.Discard(8)
		default:
			return ErrUnsupported
		}
		if err != nil {
			return err
		}
		if len(path) == 0 && key == idKey {
			if inner, err := v.uint32(); err != nil || inner != id || seenID {
				return ErrInvalid
			}
			seenID = true
			continue
		}
		if err := visit(path, key, v); err != nil {
			return err
		}
	}
}
