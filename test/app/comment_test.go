package app_test

import (
	"strings"
	"testing"
)

const commentMarker = "<!-- scoutbin/review -->"

func TestCommentFromPatch(t *testing.T) {
	patch := testdata(t, "change.patch")
	testcases := []struct {
		name string
		args []string
	}{
		{"summary", []string{"summary", "--comment"}},
		{"bare review", []string{"--comment"}},
		{"with all", []string{"summary", "--comment", "--all"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, patch, tc.args...)
			if got.code != 0 || got.stderr != "" {
				t.Fatalf("code %d, stderr %q", got.code, got.stderr)
			}
			lines := strings.Split(got.stdout, "\n")
			if lines[0] != commentMarker || lines[1] != "```" || lines[len(lines)-2] != "```" {
				t.Fatalf("body is not marker then fenced text:\n%s", got.stdout)
			}
			if strings.Contains(got.stdout, "\x1b") {
				t.Error("body has an escape sequence")
			}
		})
	}
}

func TestCommentHasTheSummaryText(t *testing.T) {
	patch := testdata(t, "change.patch")
	for _, all := range []bool{false, true} {
		args := []string{"summary"}
		if all {
			args = append(args, "--all")
		}
		want := run(t, patch, args...).stdout
		got := run(t, patch, append(args, "--comment")...).stdout
		if got != commentMarker+"\n```\n"+want+"```\n" {
			t.Errorf("all=%v: body does not wrap the summary:\n%s", all, got)
		}
	}
}

func TestCommentRejections(t *testing.T) {
	patch := testdata(t, "change.patch")
	testcases := []struct {
		name       string
		args       []string
		stderrPart string
	}{
		{"with json", []string{"summary", "--comment", "--json"}, "--comment and --json cannot be combined"},
		{"bare review with json", []string{"--comment", "--json"}, "--comment and --json cannot be combined"},
		{"on diff", []string{"diff", "--comment"}, "unknown flag --comment"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, patch, tc.args...)
			if got.code != 2 || !strings.Contains(got.stderr, tc.stderrPart) {
				t.Errorf("code %d, stderr %q", got.code, got.stderr)
			}
			if strings.HasPrefix(got.stdout, commentMarker) {
				t.Errorf("a rejected call wrote a body: %q", got.stdout)
			}
		})
	}
}

func TestCommentJSONConflictCode(t *testing.T) {
	got := run(t, testdata(t, "change.patch"), "summary", "--comment", "--json")
	if !strings.Contains(got.stdout, `"code": "usage"`) && !strings.Contains(got.stdout, `"code":"usage"`) {
		t.Errorf("stdout %q", got.stdout)
	}
}

func TestCommentFenceOutgrowsBackticksInAPath(t *testing.T) {
	r := newRepo(t, "main")
	r.write("a.txt", "one\n")
	r.commit("c1")
	name := "dir/```evil``.txt"
	r.write(name, "x\n")
	r.commit("c2")
	got := r.run(t, "summary", "--comment", "HEAD~1..HEAD")
	if got.code != 0 {
		t.Fatalf("code %d, stderr %q", got.code, got.stderr)
	}
	lines := strings.Split(got.stdout, "\n")
	if lines[0] != commentMarker || lines[1] != "````" || lines[len(lines)-2] != "````" {
		t.Fatalf("fence is not four backticks:\n%s", got.stdout)
	}
	if !strings.Contains(got.stdout, name) {
		t.Errorf("path missing:\n%s", got.stdout)
	}
}

func TestCommentKeepsExitOneWithABody(t *testing.T) {
	r := newRepo(t, "main")
	r.write("a.txt", "one\n")
	r.commit("c1")
	got := r.run(t, "summary", "--comment", "HEAD..HEAD")
	if got.code != 1 || !strings.HasPrefix(got.stdout, commentMarker+"\n```\n") {
		t.Errorf("code %d, stdout %q", got.code, got.stdout)
	}
}
