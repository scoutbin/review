// Package text makes untrusted text safe for a terminal.
package text

import (
	"strings"
	"unicode/utf8"
)

// Escape makes s safe for a terminal. Control characters, bidirectional
// overrides and bytes that are not UTF-8 are written as \x, \u or \r, \n and
// \t escapes. Tab is kept.
func Escape(s string) string {
	if !strings.ContainsFunc(s, needsEscape) && utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteString(hex(`\x`, uint32(s[i]), 2))
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\n':
			b.WriteString(`\n`)
		case needsEscape(r) && r < 0x80:
			b.WriteString(hex(`\x`, uint32(r), 2))
		case needsEscape(r):
			b.WriteString(hex(`\u`, uint32(r), 4))
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

func needsEscape(r rune) bool {
	switch {
	case r == '\t':
		return false
	case r < 0x20, r == 0x7f, r >= 0x80 && r < 0xa0:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x2028, r == 0x2029:
		return true
	}
	return false
}

func hex(prefix string, v uint32, width int) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(prefix)+width)
	out = append(out, prefix...)
	for shift := (width - 1) * 4; shift >= 0; shift -= 4 {
		out = append(out, digits[(v>>shift)&0xf])
	}
	return string(out)
}
