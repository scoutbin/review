package text_test

import (
	"testing"
	"unicode/utf8"

	"github.com/scoutbin/review/internal/text"
)

func TestClipCutsAtACharacterBoundary(t *testing.T) {
	testcases := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"short", "abc", 3, "abc"},
		{"cut", "abcdef", 3, "abc..."},
		{"inside a multi-byte character", "aé", 2, "a..."},
		{"after a multi-byte character", "éa!", 3, "éa..."},
		{"empty", "", 0, ""},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := text.Clip(tc.in, tc.n)
			if got != tc.want || !utf8.ValidString(got) {
				t.Errorf("Clip(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
			}
		})
	}
}
