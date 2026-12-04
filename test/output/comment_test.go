package output_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/scoutbin/review/internal/output"
)

func TestCommentBodyFence(t *testing.T) {
	testcases := []struct {
		name  string
		in    string
		fence string
	}{
		{"no backticks", "a.go\n", "```"},
		{"run shorter than the minimum", "a`b``c\n", "```"},
		{"run of three", "dir/```.go\n", "````"},
		{"longest run of several", "`` ````` `\n", "``````"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			lines := strings.Split(output.CommentBody(tc.in), "\n")
			if lines[0] != output.CommentMarker {
				t.Errorf("first line %q", lines[0])
			}
			if lines[1] != tc.fence || lines[len(lines)-2] != tc.fence {
				t.Errorf("fence %q ... %q, want %q", lines[1], lines[len(lines)-2], tc.fence)
			}
		})
	}
}

func TestCommentBodyKeepsTextWithoutLoss(t *testing.T) {
	in := "review patch\n1 file\nnext: review diff\n"
	want := output.CommentMarker + "\n```\n" + in + "```\n"
	if got := output.CommentBody(in); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCommentBodyCap(t *testing.T) {
	const limit = 60000
	testcases := []struct {
		name     string
		lines    int
		width    int
		wantLeft bool
	}{
		{"under the cap", 100, 40, false},
		{"over the cap", 5000, 40, true},
		{"long lines over the cap", 400, 400, true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var in strings.Builder
			for i := range tc.lines {
				in.WriteString(fmt.Sprintf("%0*d\n", tc.width, i))
			}
			got := output.CommentBody(in.String())
			if len(got) > limit {
				t.Fatalf("body is %d bytes", len(got))
			}
			lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
			closing := -1
			for i := len(lines) - 1; i > 0; i-- {
				if lines[i] == "```" {
					closing = i
					break
				}
			}
			kept := closing - 2
			if tc.wantLeft {
				want := fmt.Sprintf("%d lines left out", tc.lines-kept)
				if closing != len(lines)-2 || lines[len(lines)-1] != want {
					t.Errorf("tail %q, want %q after the closing fence", lines[closing+1:], want)
				}
				if lines[closing-1] != fmt.Sprintf("%0*d", tc.width, kept-1) {
					t.Errorf("cut is not at a line boundary: %q", lines[closing-1])
				}
			} else if closing != len(lines)-1 || kept != tc.lines {
				t.Errorf("unexpected cut: closing %d of %d lines, kept %d", closing, len(lines), kept)
			}
		})
	}
}

func TestCommentBodyReportsOneLeftOutLineInTheSingular(t *testing.T) {
	long := strings.Repeat("x", 59900) + "\n"
	got := output.CommentBody(long + "tail\n")
	if !strings.HasSuffix(got, "```\n1 line left out\n") {
		t.Errorf("tail of %d bytes: %q", len(got), got[len(got)-30:])
	}
}
