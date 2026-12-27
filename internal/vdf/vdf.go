// Package vdf reads the text form of Valve KeyValues used by Steam.
package vdf

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	maxBytes = 64 << 20
	maxDepth = 128
)

// Object preserves entry order and repeated keys.
type Object []Entry

// Entry holds either Text or a non-nil Object, including for empty objects.
type Entry struct {
	Key    string
	Text   string
	Object Object
}

// Lookup returns the first entry with a case-insensitive key match.
func (o Object) Lookup(key string) (Entry, bool) {
	for _, entry := range o {
		if strings.EqualFold(entry.Key, key) {
			return entry, true
		}
	}
	return Entry{}, false
}

// String returns the first matching scalar, including an explicit empty string.
func (o Object) String(key string) (string, bool) {
	entry, ok := o.Lookup(key)
	return entry.Text, ok && entry.Object == nil
}

// Child returns the object of the first matching entry.
func (o Object) Child(key string) Object {
	entry, _ := o.Lookup(key)
	return entry.Object
}

// ReadFile opens a text VDF file for reading.
func ReadFile(path string) (Object, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return Parse(file)
}

// Parse reads a complete text VDF document without resolving directives.
func Parse(reader io.Reader) (Object, error) {
	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("VDF exceeds %d bytes", maxBytes)
	}
	p := parser{data: bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))}
	return p.object(0)
}

type tokenKind uint8

const (
	end tokenKind = iota
	text
	open
	closeBrace
)

type parser struct {
	data []byte
	pos  int
}

func (p *parser) object(depth int) (Object, error) {
	if depth > maxDepth {
		return nil, p.error("object nesting exceeds limit")
	}
	entries := make(Object, 0)
	for {
		kind, key, err := p.next()
		if err != nil {
			return nil, err
		}
		switch kind {
		case end:
			if depth == 0 {
				return entries, nil
			}
			return nil, p.error("unclosed object")
		case closeBrace:
			if depth > 0 {
				return entries, nil
			}
			return nil, p.error("unexpected closing brace")
		case open:
			return nil, p.error("expected a key")
		}

		kind, value, err := p.next()
		if err != nil {
			return nil, err
		}
		entry := Entry{Key: key, Text: value}
		switch kind {
		case text:
		case open:
			entry.Object, err = p.object(depth + 1)
			if err != nil {
				return nil, err
			}
		default:
			return nil, p.error("expected a value or object")
		}
		entries = append(entries, entry)
	}
}

func (p *parser) next() (tokenKind, string, error) {
	for p.pos < len(p.data) {
		switch {
		case space(p.data[p.pos]):
			p.pos++
		case p.comment():
			for p.pos < len(p.data) && p.data[p.pos] != '\n' && p.data[p.pos] != '\r' {
				p.pos++
			}
		default:
			return p.token()
		}
	}
	return end, "", nil
}

func (p *parser) token() (tokenKind, string, error) {
	start := p.pos
	p.pos++
	switch p.data[start] {
	case '{':
		return open, "", nil
	case '}':
		return closeBrace, "", nil
	case '"':
		value, err := p.quoted()
		return text, value, err
	case 0:
		return end, "", p.error("unexpected NUL")
	}
	for p.pos < len(p.data) {
		b := p.data[p.pos]
		if space(b) || b == '{' || b == '}' || b == '"' {
			break
		}
		if b == 0 {
			return end, "", p.error("unexpected NUL")
		}
		p.pos++
	}
	return text, string(p.data[start:p.pos]), nil
}

func (p *parser) quoted() (string, error) {
	start := p.pos
	var value strings.Builder
	for p.pos < len(p.data) {
		b := p.data[p.pos]
		if b == '"' {
			segment := p.data[start:p.pos]
			p.pos++
			if value.Len() == 0 {
				return string(segment), nil
			}
			value.Write(segment)
			return value.String(), nil
		}
		if b == 0 {
			return "", p.error("unexpected NUL")
		}
		if b == '\\' && p.pos+1 < len(p.data) {
			next := p.data[p.pos+1]
			if next == '"' || next == '\\' {
				value.Write(p.data[start:p.pos])
				value.WriteByte(next)
				p.pos += 2
				start = p.pos
				continue
			}
		}
		p.pos++
	}
	return "", p.error("unclosed quoted string")
}

func (p *parser) comment() bool {
	return p.data[p.pos] == '/' && p.pos+1 < len(p.data) && p.data[p.pos+1] == '/'
}

func (p *parser) error(message string) error {
	return fmt.Errorf("VDF byte %d: %s", p.pos, message)
}

func space(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == '\v' || b == '\f'
}
