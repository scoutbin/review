package workflow

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// The reader below understands the subset of YAML that workflows and action
// metadata use: block mappings and sequences (a sequence may stand at the
// indent of its key), plain, quoted and block scalars, and flow collections
// that may span lines. Anchors, aliases, tags, merge keys, complex keys,
// several documents and tabs in indentation are not read: they fail, so the
// file is reported as not parsed and never read wrongly. Every line is looked
// at a bounded number of times, so the time is linear in the size of the file.

const (
	maxDepth     = 64
	maxFlowDepth = 32
)

type kind uint8

const (
	null kind = iota
	scalar
	mapping
	sequence
)

type node struct {
	kind  kind
	text  string
	line  int
	keys  []string
	klns  []int
	vals  []*node
	items []*node
}

// get returns the value of a key of a mapping, or nil.
func (n *node) get(key string) *node {
	if n == nil || n.kind != mapping {
		return nil
	}
	for i, k := range n.keys {
		if k == key {
			return n.vals[i]
		}
	}
	return nil
}

type parseError struct {
	line int
	msg  string
}

func (e *parseError) Error() string { return "line " + strconv.Itoa(e.line) + ": " + e.msg }

func fail(line int, msg string) { panic(&parseError{line, msg}) }

// errEOF stops a flow collection or quoted scalar that needs more lines.
var errEOF = &parseError{msg: "unexpected end"}

type row struct {
	indent int
	text   string
	line   int
}

type parser struct {
	rows  []row
	pos   int
	depth int
}

// parse reads a document. It panics with a *parseError on input it does not
// read, which the caller turns into an error.
func parse(data string) *node {
	p := &parser{}
	p.load(data)
	r := p.peek()
	if r == nil {
		return &node{}
	}
	root := p.block(r.indent)
	if r := p.peek(); r != nil {
		fail(r.line, "unexpected content")
	}
	return root
}

func (p *parser) load(data string) {
	var content bool
	for line := 1; data != ""; line++ {
		var s string
		s, data, _ = strings.Cut(data, "\n")
		s = strings.TrimRight(s, "\r")
		indent := len(s) - len(strings.TrimLeft(s, " "))
		text := strings.TrimRight(s[indent:], " \t")
		if indent == 0 && (strings.HasPrefix(text, "---") || strings.HasPrefix(text, "...")) &&
			(len(text) == 3 || text[3] == ' ' || text[3] == '\t') {
			if content || text[:3] != "---" || stripComment(strings.TrimLeft(text[3:], " \t")) != "" {
				fail(line, "document marker")
			}
			text = ""
		}
		if text != "" && text[0] != '#' {
			content = true
		}
		p.rows = append(p.rows, row{indent, text, line})
	}
}

// peek returns the next row that is not blank or a comment, without taking
// it.
func (p *parser) peek() *row {
	for p.pos < len(p.rows) {
		r := &p.rows[p.pos]
		if r.text == "" || r.text[0] == '#' {
			p.pos++
			continue
		}
		if r.text[0] == '\t' {
			fail(r.line, "tab in indentation")
		}
		return r
	}
	return nil
}

func isDash(s string) bool { return s == "-" || strings.HasPrefix(s, "- ") }

// stripComment cuts a plain scalar at a comment, which is a # after a space.
func stripComment(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			s = s[:i]
			break
		}
	}
	return strings.TrimRight(s, " \t")
}

func (p *parser) block(indent int) *node {
	if p.depth++; p.depth > maxDepth {
		fail(p.peek().line, "nested too deeply")
	}
	defer func() { p.depth-- }()
	if isDash(p.peek().text) {
		return p.sequence(indent)
	}
	return p.mapping(indent)
}

func (p *parser) mapping(indent int) *node {
	n := &node{kind: mapping}
	seen := map[string]bool{}
	for {
		r := p.peek()
		if r == nil || r.indent < indent || r.indent == indent && isDash(r.text) {
			return n
		}
		if r.indent > indent {
			fail(r.line, "bad indentation")
		}
		key, rest, ok := splitKey(r.text)
		if !ok {
			fail(r.line, "expected a key")
		}
		if key == "<<" {
			fail(r.line, "merge key")
		}
		if seen[key] {
			fail(r.line, "duplicate key")
		}
		seen[key] = true
		line := r.line
		p.pos++
		if n.line == 0 {
			n.line = line
		}
		n.keys, n.klns = append(n.keys, key), append(n.klns, line)
		n.vals = append(n.vals, p.value(indent, rest, line, true))
	}
}

func (p *parser) sequence(indent int) *node {
	n := &node{kind: sequence}
	for {
		r := p.peek()
		if r == nil || r.indent < indent || r.indent == indent && !isDash(r.text) {
			return n
		}
		if r.indent > indent {
			fail(r.line, "bad indentation")
		}
		if n.line == 0 {
			n.line = r.line
		}
		rest := strings.TrimLeft(r.text[1:], " ")
		if rest != "" && rest[0] == '\t' {
			fail(r.line, "tab in indentation")
		}
		_, _, isKey := splitKey(rest)
		if stripComment(rest) != "" && (isDash(rest) || isKey) {
			r.indent += len(r.text) - len(rest)
			r.text = rest
			n.items = append(n.items, p.block(r.indent))
			continue
		}
		line := r.line
		p.pos++
		n.items = append(n.items, p.value(indent, rest, line, false))
	}
}

// value reads what follows a key or a dash. parent is the indent of the
// mapping or sequence it belongs to.
func (p *parser) value(parent int, rest string, line int, sameIndentSequence bool) *node {
	c := stripComment(rest)
	if c == "" {
		return p.nested(parent, line, sameIndentSequence)
	}
	switch c[0] {
	case '|', '>':
		return p.blockScalar(parent, c, line)
	case '[', '{':
		return p.flow(rest, line)
	case '"', '\'':
		return p.quoted(rest, line)
	case '&', '*', '!', '%', '@', '`':
		fail(line, "anchor, alias, tag or reserved indicator")
	}
	return p.plain(parent, c, line)
}

// nested reads the block under a key or a dash that has no value on its line.
func (p *parser) nested(parent, line int, sameIndentSequence bool) *node {
	r := p.peek()
	switch {
	case r == nil:
		return &node{line: line}
	case r.indent > parent:
		if _, _, isKey := splitKey(r.text); !isDash(r.text) && !isKey {
			p.pos++
			return p.value(parent, r.text, r.line, false)
		}
		return p.block(r.indent)
	case r.indent == parent && sameIndentSequence && isDash(r.text):
		return p.block(r.indent)
	}
	return &node{line: line}
}

// plain reads a plain scalar and the lines that continue it.
func (p *parser) plain(parent int, first string, line int) *node {
	text := first
	for p.pos < len(p.rows) {
		r := p.rows[p.pos]
		if r.text == "" || r.text[0] == '#' || r.indent <= parent {
			break
		}
		if r.text[0] == '\t' {
			fail(r.line, "tab in indentation")
		}
		if _, _, isKey := splitKey(r.text); isKey {
			fail(r.line, "mapping inside a scalar")
		}
		text += "\n" + stripComment(r.text)
		p.pos++
	}
	return &node{kind: scalar, text: text, line: line}
}

// blockScalar reads the lines of a | or > scalar, as one text with a newline
// between lines. Chomping and folding do not matter to what is read from it.
func (p *parser) blockScalar(parent int, header string, line int) *node {
	if strings.Trim(header[1:], "+-") != "" {
		fail(line, "unsupported block scalar header")
	}
	n := &node{kind: scalar, line: line + 1}
	start := p.pos
	if start < len(p.rows) {
		n.line = p.rows[start].line
	}
	content := -1
	var lines []string
loop:
	for p.pos < len(p.rows) {
		r := p.rows[p.pos]
		switch {
		case r.text == "":
			lines = append(lines, "")
		case content < 0 && r.indent <= parent:
			break loop
		case content < 0:
			content = r.indent
			fallthrough
		case r.indent >= content:
			lines = append(lines, strings.Repeat(" ", r.indent-content)+r.text)
		case r.indent <= parent || r.text[0] == '#':
			break loop
		default:
			fail(r.line, "bad indentation")
		}
		p.pos++
	}
	n.text = strings.Join(lines, "\n")
	return n
}

// gather adds the following rows to rest until try finds the end of the value
// in the text. try returns false when the text ends too soon. Rows are added
// in growing steps, so the work stays linear. It returns the text and the end
// of the value.
func (p *parser) gather(rest string, line int, try func(string) (int, bool)) (string, int) {
	text, next, step := rest, p.pos, 1
	for {
		if end, done := try(text); done {
			p.pos = p.pos + strings.Count(text[:end], "\n")
			tail, _, _ := strings.Cut(text[end:], "\n")
			if c := strings.TrimLeft(tail, " \t"); c != "" && (c[0] != '#' || len(c) == len(tail)) {
				fail(line, "text after the end of a value")
			}
			return text, end
		}
		if next >= len(p.rows) {
			fail(line, "unterminated value")
		}
		var b strings.Builder
		b.WriteString(text)
		for ; step > 0 && next < len(p.rows); step-- {
			b.WriteString("\n" + p.rows[next].text)
			next++
		}
		text, step = b.String(), 2*(next-p.pos)
	}
}

func (p *parser) quoted(rest string, line int) *node {
	var val string
	p.gather(rest, line, func(t string) (int, bool) {
		v, end, st := scanQuoted(t)
		switch st {
		case quoteBad:
			fail(line, "unsupported escape")
		case quoteOpen:
			return 0, false
		}
		val = v
		return end, true
	})
	return &node{kind: scalar, text: val, line: line}
}

func (p *parser) flow(rest string, line int) *node {
	var n *node
	p.gather(rest, line, func(t string) (int, bool) {
		f := &flowParser{s: t, line: line}
		var end int
		var done bool
		n, end, done = f.run()
		return end, done
	})
	return n
}

type quoteState uint8

const (
	quoteOK quoteState = iota
	quoteOpen
	quoteBad
)

// scanQuoted reads the quoted scalar that starts s, and returns its value and
// the index after the closing quote.
func scanQuoted(s string) (string, int, quoteState) {
	q := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c == q && q == '\'' && i+1 < len(s) && s[i+1] == '\'':
			b.WriteByte('\'')
			i++
		case c == q:
			return b.String(), i + 1, quoteOK
		case c != '\\' || q == '\'':
			b.WriteByte(c)
		case i+1 >= len(s):
			return "", 0, quoteOpen
		default:
			r, width, ok := unescape(s[i+1:])
			if !ok {
				return "", 0, quoteBad
			}
			b.WriteRune(r)
			i += width
		}
	}
	return "", 0, quoteOpen
}

var (
	simpleEscapes = map[byte]rune{'0': 0, 'a': 7, 'b': 8, 't': '\t', '\t': '\t', 'n': '\n', 'v': 11, 'f': 12, 'r': '\r',
		'e': 27, ' ': ' ', '"': '"', '/': '/', '\\': '\\', 'N': 0x85, '_': 0xa0, 'L': 0x2028, 'P': 0x2029}
	hexEscapes = map[byte]int{'x': 2, 'u': 4, 'U': 8}
)

// unescape reads the escape after a backslash of a double-quoted scalar, and
// returns the character and the length of the escape.
func unescape(s string) (rune, int, bool) {
	if r, ok := simpleEscapes[s[0]]; ok {
		return r, 1, true
	}
	width := hexEscapes[s[0]]
	if width == 0 || len(s) < 1+width {
		return 0, 0, false
	}
	v, err := strconv.ParseUint(s[1:1+width], 16, 32)
	if err != nil || !utf8.ValidRune(rune(v)) {
		return 0, 0, false
	}
	return rune(v), 1 + width, true
}

// splitKey splits a line into the key of a mapping entry and what follows the
// colon.
func splitKey(s string) (key, rest string, ok bool) {
	if s == "" {
		return "", "", false
	}
	switch s[0] {
	case '"', '\'':
		v, end, st := scanQuoted(s)
		t := strings.TrimLeft(s[min(end, len(s)):], " \t")
		if st != quoteOK || !strings.HasPrefix(t, ":") || len(t) > 1 && t[1] != ' ' && t[1] != '\t' {
			return "", "", false
		}
		return v, strings.TrimLeft(t[1:], " \t"), true
	case '[', '{', '&', '*', '!', '|', '>', '%', '@', '`', '#', '?':
		return "", "", false
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ':':
			if i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\t' {
				key = strings.TrimRight(s[:i], " \t")
				return key, strings.TrimLeft(s[i+1:], " \t"), key != ""
			}
		case '#':
			if i > 0 && (s[i-1] == ' ' || s[i-1] == '\t') {
				return "", "", false
			}
		}
	}
	return "", "", false
}

type flowParser struct {
	s     string
	i     int
	line  int
	depth int
}

// run reads one flow collection or scalar. It is not done when the text ends
// inside it.
func (f *flowParser) run() (n *node, end int, done bool) {
	defer func() {
		if r := recover(); r != nil {
			if r != any(errEOF) {
				panic(r)
			}
			n, end, done = nil, 0, false
		}
	}()
	n = f.node()
	return n, f.i, true
}

func (f *flowParser) skip() {
	for f.i < len(f.s) {
		switch c := f.s[f.i]; {
		case c == '\n':
			f.line++
			f.i++
		case c == ' ' || c == '\t':
			f.i++
		case c == '#' && (f.i == 0 || f.s[f.i-1] == ' ' || f.s[f.i-1] == '\t' || f.s[f.i-1] == '\n'):
			for f.i < len(f.s) && f.s[f.i] != '\n' {
				f.i++
			}
		default:
			return
		}
	}
}

// next skips to the next character and stops the parse when there is none.
func (f *flowParser) next() byte {
	f.skip()
	if f.i >= len(f.s) {
		panic(errEOF)
	}
	return f.s[f.i]
}

func (f *flowParser) node() *node {
	if f.depth++; f.depth > maxFlowDepth {
		fail(f.line, "nested too deeply")
	}
	defer func() { f.depth-- }()
	switch f.next() {
	case '[':
		return f.sequence()
	case '{':
		return f.mapping()
	case '"', '\'':
		v, end, st := scanQuoted(f.s[f.i:])
		switch st {
		case quoteBad:
			fail(f.line, "unsupported escape")
		case quoteOpen:
			panic(errEOF)
		}
		n := &node{kind: scalar, text: v, line: f.line}
		f.line += strings.Count(f.s[f.i:f.i+end], "\n")
		f.i += end
		return n
	case '&', '*', '!', '%', '@', '`':
		fail(f.line, "anchor, alias, tag or reserved indicator")
	}
	return f.plain()
}

func (f *flowParser) plain() *node {
	start := f.i
loop:
	for ; f.i < len(f.s); f.i++ {
		switch c := f.s[f.i]; c {
		case ',', ']', '}', '[', '{', '\n':
			break loop
		case ':':
			if f.i+1 == len(f.s) || strings.IndexByte(" \t\n,]}", f.s[f.i+1]) >= 0 {
				break loop
			}
		case '#':
			if f.i > start && (f.s[f.i-1] == ' ' || f.s[f.i-1] == '\t') {
				break loop
			}
		}
	}
	text := strings.TrimRight(f.s[start:f.i], " \t")
	if text == "" {
		fail(f.line, "empty entry in a flow collection")
	}
	return &node{kind: scalar, text: text, line: f.line}
}

func (f *flowParser) sequence() *node {
	n := &node{kind: sequence, line: f.line}
	f.i++
	for {
		if f.next() == ']' {
			f.i++
			return n
		}
		n.items = append(n.items, f.node())
		switch f.next() {
		case ',':
			f.i++
		case ']':
			f.i++
			return n
		default:
			fail(f.line, "expected , or ] in a flow sequence")
		}
	}
}

func (f *flowParser) mapping() *node {
	n := &node{kind: mapping, line: f.line}
	seen := map[string]bool{}
	f.i++
	for {
		if f.next() == '}' {
			f.i++
			return n
		}
		line := f.line
		key := f.node()
		if key.kind != scalar {
			fail(line, "key of a flow mapping is not a scalar")
		}
		val := &node{line: line}
		if f.next() == ':' {
			f.i++
			if c := f.next(); c != ',' && c != '}' {
				val = f.node()
			}
		}
		if seen[key.text] || key.text == "<<" {
			fail(line, "duplicate or merge key")
		}
		seen[key.text] = true
		n.keys, n.klns, n.vals = append(n.keys, key.text), append(n.klns, line), append(n.vals, val)
		switch f.next() {
		case ',':
			f.i++
		case '}':
			f.i++
			return n
		default:
			fail(f.line, "expected , or } in a flow mapping")
		}
	}
}
