package manifest

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// literal is a TOML value that is not a string, table or array: a number, a
// boolean or a date, kept as written.
type literal string

// maxTOMLDepth bounds nested arrays and inline tables.
const maxTOMLDepth = 32

// toml parses the subset of TOML that manifests use into maps, slices, strings
// and literals. It checks syntax, not every rule of the specification:
// duplicate keys keep the last value.
func toml(data []byte) (map[string]any, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("not UTF-8")
	}
	p := &tomlParser{s: string(data)}
	root := map[string]any{}
	cur := root
	for {
		p.skipSpace(true)
		if p.i >= len(p.s) {
			return root, nil
		}
		var err error
		if p.s[p.i] == '[' {
			cur, err = p.header(root)
		} else {
			err = p.pair(cur)
		}
		if err != nil {
			return nil, fmt.Errorf("toml: offset %d: %w", p.i, err)
		}
		p.skipSpace(false)
		if p.i < len(p.s) && p.s[p.i] != '\n' {
			return nil, fmt.Errorf("toml: offset %d: unexpected text after a value", p.i)
		}
	}
}

type tomlParser struct {
	s string
	i int
}

// skipSpace skips blanks and comments, and line breaks with lines set.
func (p *tomlParser) skipSpace(lines bool) {
	for p.i < len(p.s) {
		switch c := p.s[p.i]; {
		case c == ' ' || c == '\t' || c == '\r':
			p.i++
		case c == '\n' && lines:
			p.i++
		case c == '#':
			for p.i < len(p.s) && p.s[p.i] != '\n' {
				p.i++
			}
		default:
			return
		}
	}
}

func (p *tomlParser) header(root map[string]any) (map[string]any, error) {
	closer := "]"
	if strings.HasPrefix(p.s[p.i:], "[[") {
		closer = "]]"
	}
	p.i += len(closer)
	path, err := p.dotted()
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(p.s[p.i:], closer) {
		return nil, errors.New("unclosed table header")
	}
	p.i += len(closer)
	parent, err := descend(root, path[:len(path)-1])
	if err != nil {
		return nil, err
	}
	last := path[len(path)-1]
	if closer == "]" {
		return child(parent, last)
	}
	list, isList := parent[last].([]any)
	if _, set := parent[last]; set && !isList {
		return nil, errors.New("not an array of tables")
	}
	m := map[string]any{}
	parent[last] = append(list, m)
	return m, nil
}

// descend follows a path from t, creating tables. A name that holds an array of
// tables leads into its last table.
func descend(t map[string]any, path []string) (map[string]any, error) {
	for _, name := range path {
		var err error
		if t, err = child(t, name); err != nil {
			return nil, err
		}
	}
	return t, nil
}

func child(t map[string]any, name string) (map[string]any, error) {
	switch v := t[name].(type) {
	case nil:
		m := map[string]any{}
		t[name] = m
		return m, nil
	case map[string]any:
		return v, nil
	case []any:
		if len(v) > 0 {
			if m, ok := v[len(v)-1].(map[string]any); ok {
				return m, nil
			}
		}
	}
	return nil, errors.New("not a table")
}

func (p *tomlParser) pair(t map[string]any) error {
	path, err := p.dotted()
	if err != nil {
		return err
	}
	return p.assign(t, path, 0)
}

// assign reads "= value" and stores it at path under t.
func (p *tomlParser) assign(t map[string]any, path []string, depth int) error {
	p.skipSpace(false)
	if p.i >= len(p.s) || p.s[p.i] != '=' {
		return errors.New("expected =")
	}
	p.i++
	p.skipSpace(false)
	v, err := p.value(depth)
	if err != nil {
		return err
	}
	if t, err = descend(t, path[:len(path)-1]); err != nil {
		return err
	}
	t[path[len(path)-1]] = v
	return nil
}

// dotted reads a key of one or more names joined by dots.
func (p *tomlParser) dotted() ([]string, error) {
	var path []string
	for {
		p.skipSpace(false)
		name, err := p.segment()
		if err != nil {
			return nil, err
		}
		path = append(path, name)
		p.skipSpace(false)
		if p.i >= len(p.s) || p.s[p.i] != '.' {
			return path, nil
		}
		p.i++
	}
}

func (p *tomlParser) segment() (string, error) {
	if p.i >= len(p.s) {
		return "", errors.New("missing name")
	}
	switch p.s[p.i] {
	case '"':
		return p.basic(false)
	case '\'':
		return p.literalString(false)
	}
	start := p.i
	for p.i < len(p.s) && isBare(p.s[p.i]) {
		p.i++
	}
	if start == p.i {
		return "", errors.New("missing name")
	}
	return p.s[start:p.i], nil
}

func isBare(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

func (p *tomlParser) value(depth int) (any, error) {
	if depth > maxTOMLDepth {
		return nil, errors.New("nested too deep")
	}
	if p.i >= len(p.s) {
		return nil, errors.New("missing value")
	}
	switch p.s[p.i] {
	case '"':
		return p.basic(strings.HasPrefix(p.s[p.i:], `"""`))
	case '\'':
		return p.literalString(strings.HasPrefix(p.s[p.i:], "'''"))
	case '[':
		return p.array(depth)
	case '{':
		return p.inline(depth)
	}
	start := p.i
	for p.i < len(p.s) && !strings.ContainsRune(" \t\r\n,]}#", rune(p.s[p.i])) {
		p.i++
	}
	if start == p.i {
		return nil, errors.New("missing value")
	}
	return literal(p.s[start:p.i]), nil
}

func (p *tomlParser) array(depth int) (any, error) {
	p.i++
	list := []any{}
	for {
		p.skipSpace(true)
		if p.i >= len(p.s) {
			return nil, errors.New("unclosed array")
		}
		if p.s[p.i] == ']' {
			p.i++
			return list, nil
		}
		v, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		list = append(list, v)
		if err := p.separator(']'); err != nil {
			return nil, err
		}
	}
}

func (p *tomlParser) inline(depth int) (any, error) {
	p.i++
	t := map[string]any{}
	for {
		p.skipSpace(true)
		if p.i >= len(p.s) {
			return nil, errors.New("unclosed inline table")
		}
		if p.s[p.i] == '}' {
			p.i++
			return t, nil
		}
		path, err := p.dotted()
		if err != nil {
			return nil, err
		}
		if err := p.assign(t, path, depth+1); err != nil {
			return nil, err
		}
		if err := p.separator('}'); err != nil {
			return nil, err
		}
	}
}

// separator consumes the comma after an item, or leaves the closing byte.
func (p *tomlParser) separator(closer byte) error {
	p.skipSpace(true)
	switch {
	case p.i < len(p.s) && p.s[p.i] == ',':
		p.i++
	case p.i >= len(p.s) || p.s[p.i] != closer:
		return fmt.Errorf("expected , or %c", closer)
	}
	return nil
}

func (p *tomlParser) literalString(multi bool) (string, error) {
	quote := "'"
	if multi {
		quote = "'''"
		p.i += 2
	}
	p.i++
	if multi {
		p.skipFirstNewline()
	}
	end := strings.Index(p.s[p.i:], quote)
	if end < 0 || (!multi && strings.Contains(p.s[p.i:p.i+end], "\n")) {
		return "", errors.New("unclosed string")
	}
	s := p.s[p.i : p.i+end]
	p.i += end + len(quote)
	return s, nil
}

func (p *tomlParser) skipFirstNewline() {
	if strings.HasPrefix(p.s[p.i:], "\r\n") {
		p.i += 2
	} else if strings.HasPrefix(p.s[p.i:], "\n") {
		p.i++
	}
}

func (p *tomlParser) basic(multi bool) (string, error) {
	quote := `"`
	if multi {
		quote = `"""`
	}
	p.i += len(quote)
	if multi {
		p.skipFirstNewline()
	}
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case strings.HasPrefix(p.s[p.i:], quote):
			p.i += len(quote)
			return b.String(), nil
		case c == '\n' && !multi:
			return "", errors.New("unclosed string")
		case c != '\\':
			b.WriteByte(c)
			p.i++
		default:
			if err := p.escape(&b, multi); err != nil {
				return "", err
			}
		}
	}
	return "", errors.New("unclosed string")
}

var simpleEscapes = map[byte]string{'b': "\b", 't': "\t", 'n': "\n", 'f': "\f", 'r': "\r", '"': `"`, '\\': `\`}

func (p *tomlParser) escape(b *strings.Builder, multi bool) error {
	p.i++
	if p.i >= len(p.s) {
		return errors.New("bad escape")
	}
	c := p.s[p.i]
	p.i++
	switch s, simple := simpleEscapes[c]; {
	case simple:
		b.WriteString(s)
	case c == 'u' || c == 'U':
		n := 4
		if c == 'U' {
			n = 8
		}
		if p.i+n > len(p.s) {
			return errors.New("bad escape")
		}
		r, err := strconv.ParseUint(p.s[p.i:p.i+n], 16, 32)
		if err != nil || !utf8.ValidRune(rune(r)) {
			return errors.New("bad escape")
		}
		b.WriteRune(rune(r))
		p.i += n
	case multi && strings.ContainsRune(" \t\r\n", rune(c)):
		rest := strings.TrimLeft(p.s[p.i-1:], " \t\r\n")
		p.i = len(p.s) - len(rest)
	default:
		return errors.New("bad escape")
	}
	return nil
}
