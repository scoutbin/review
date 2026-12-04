package analyze

import (
	"bytes"
	"strings"

	"github.com/scoutbin/syntax/symbols"
)

// docStarts returns, for each symbol, the first line of the comment lines that
// stand directly above it with no blank line between, or its own start line
// when it has none. Decorators and attributes that syntax leaves out of a
// symbol end the block.
func docStarts(src []byte, syms []symbols.Symbol) []int {
	var lines [][]byte
	from := make([]int, len(syms))
	for i, s := range syms {
		from[i] = s.StartLine
		if s.StartLine < 2 {
			continue
		}
		if lines == nil {
			lines = bytes.Split(src, []byte("\n"))
		}
		for n := s.StartLine - 1; n >= 1 && n <= len(lines) && isComment(lines[n-1]); n-- {
			from[i] = n
		}
	}
	return from
}

// isComment reports whether a line holds nothing but a comment or part of a
// block comment.
func isComment(line []byte) bool {
	t := strings.TrimSpace(string(line))
	switch {
	case strings.HasPrefix(t, "//"), strings.HasPrefix(t, "/*"):
		return true
	case strings.HasPrefix(t, "#"):
		return len(t) == 1 || t[1] == ' ' || t[1] == '#'
	case strings.HasPrefix(t, "*"):
		return len(t) == 1 || t[1] == ' ' || t[1] == '/'
	}
	return false
}
