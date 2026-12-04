package output

import (
	"strconv"
	"strings"
)

// CommentMarker is the first line of a pull request comment, so a workflow can
// find the comment it wrote.
const CommentMarker = "<!-- scoutbin/review -->"

// maxComment is the size cap of a comment body in bytes, below the 65,536
// characters GitHub accepts.
const maxComment = 60000

// omittedReserve leaves room for the line that reports the lines left out.
const omittedReserve = 64

// CommentBody wraps summary text as a pull request comment: the marker, then
// the text in a code fence that no line of the text can close, so paths and
// symbol names of the change render as plain text. A body over maxComment is
// cut at a line boundary and ends with a line that counts the lines left out.
func CommentBody(summary string) string {
	fence := strings.Repeat("`", max(3, longestRun(summary, '`')+1))
	lines := strings.SplitAfter(strings.TrimSuffix(summary, "\n"), "\n")
	budget := maxComment - len(CommentMarker) - 1 - 2*(len(fence)+1) - omittedReserve - 1
	kept, size := 0, 0
	for _, l := range lines {
		if size+len(l)+1 > budget {
			break
		}
		size += len(l) + 1
		kept++
	}
	var b strings.Builder
	b.WriteString(CommentMarker + "\n" + fence + "\n")
	for _, l := range lines[:kept] {
		b.WriteString(strings.TrimSuffix(l, "\n") + "\n")
	}
	b.WriteString(fence + "\n")
	if left := len(lines) - kept; left > 0 {
		b.WriteString(strconv.Itoa(left) + " " + plural(left, "line") + " left out\n")
	}
	return b.String()
}

func plural(n int, noun string) string {
	if n == 1 {
		return noun
	}
	return noun + "s"
}

func longestRun(s string, c byte) int {
	longest, run := 0, 0
	for i := range len(s) {
		if s[i] != c {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return longest
}
