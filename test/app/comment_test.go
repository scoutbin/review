package app_test

import (
	"strings"
	"testing"
)

const commentMarker = "<!-- scoutbin/review -->"

const prURL = "https://github.com/o/r/pull/1"

func TestCommentFromPatch(t *testing.T) {
	patch := testdata(t, "change.patch")
	testcases := []struct {
		name string
		args []string
	}{
		{"summary", []string{"summary", "--comment"}},
		{"bare review", []string{"--comment"}},
		{"with all", []string{"summary", "--comment", "--all"}},
		{"with a link", []string{"summary", "--comment", "--pr-url", prURL}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, patch, tc.args...)
			if got.code != 0 || got.stderr != "" {
				t.Fatalf("code %d, stderr %q", got.code, got.stderr)
			}
			lines := strings.Split(got.stdout, "\n")
			if lines[0] != commentMarker || !strings.HasPrefix(lines[1], "**review** `") || !strings.Contains(got.stdout, "\n#### Look at\n") {
				t.Fatalf("body is not the marker then the markdown brief:\n%s", got.stdout)
			}
			if strings.Contains(got.stdout, "```\n") || strings.Contains(got.stdout, "\x1b") {
				t.Error("body has a code fence or an escape sequence")
			}
			if linked := strings.Contains(got.stdout, "]("+prURL+"/files#diff-"); linked != (len(tc.args) > 3) {
				t.Errorf("linked %v", linked)
			}
		})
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
		{"pr-url on diff", []string{"diff", "--pr-url", prURL}, "unknown flag --pr-url"},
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

func TestCommentPRURLValidation(t *testing.T) {
	patch := testdata(t, "change.patch")
	testcases := []struct {
		name    string
		url     string
		comment bool
		valid   bool
	}{
		{"github", prURL, true, true},
		{"enterprise host", "https://git.corp.example.com/team-1/repo.name_x/pull/12", true, true},
		{"http", "http://github.com/o/r/pull/1", true, false},
		{"query", prURL + "?x=1", true, false},
		{"fragment", prURL + "#diff", true, false},
		{"extra path", prURL + "/files", true, false},
		{"trailing slash", prURL + "/", true, false},
		{"trailing newline", prURL + "\n", true, false},
		{"owner with other characters", "https://github.com/o$/r/pull/1", true, false},
		{"owner of dots", "https://github.com/../r/pull/1", true, false},
		{"repo with a space", "https://github.com/o/r r/pull/1", true, false},
		{"missing number", "https://github.com/o/r/pull/", true, false},
		{"number with letters", "https://github.com/o/r/pull/1a", true, false},
		{"not a pull path", "https://github.com/o/r/issues/1", true, false},
		{"user info in host", "https://u@github.com/o/r/pull/1", true, false},
		{"port", "https://github.com:8443/o/r/pull/1", true, false},
		{"host with an underscore", "https://git_hub.com/o/r/pull/1", true, false},
		{"valid url without --comment", prURL, false, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"summary", "--pr-url", tc.url}
			if tc.comment {
				args = append(args, "--comment")
			}
			got := run(t, patch, args...)
			if tc.valid {
				if got.code != 0 || !strings.HasPrefix(got.stdout, commentMarker) {
					t.Errorf("code %d, stderr %q", got.code, got.stderr)
				}
				return
			}
			if got.code != 2 || !strings.HasPrefix(got.stderr, "error: --pr-url") || got.stdout != "" {
				t.Errorf("code %d, stderr %q, stdout %q", got.code, got.stderr, got.stdout)
			}
		})
	}
}

func TestCommentRejectionCodes(t *testing.T) {
	testcases := []struct {
		name string
		args []string
	}{
		{"json conflict", []string{"summary", "--comment", "--json"}},
		{"pr-url without comment", []string{"summary", "--pr-url", prURL, "--json"}},
		{"bad pr-url", []string{"summary", "--comment", "--pr-url", "http://x", "--json"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, testdata(t, "change.patch"), tc.args...)
			if got.code != 2 || !strings.Contains(strings.ReplaceAll(got.stdout, " ", ""), `"code":"usage"`) {
				t.Errorf("code %d, stdout %q", got.code, got.stdout)
			}
		})
	}
}

func TestCommentSpanOutgrowsBackticksInAPath(t *testing.T) {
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
	if !strings.Contains(got.stdout, "\n- ````"+name+"```` ") {
		t.Errorf("path is not in a four backtick span:\n%s", got.stdout)
	}
}

func TestCommentLinksTheAddedLineOfAFact(t *testing.T) {
	r := newRepo(t, "main")
	r.write("a.txt", "one\n")
	r.commit("c1")
	r.write("a.go", "package a\n\n// Hello greets.\nfunc Hello() {}\n")
	r.commit("c2")
	got := r.run(t, "summary", "--comment", "--pr-url", prURL, "HEAD~1..HEAD")
	if got.code != 0 {
		t.Fatalf("code %d, stderr %q", got.code, got.stderr)
	}
	if !strings.Contains(got.stdout, "R4) function `Hello` exported, added\n") {
		t.Errorf("no link to the line of Hello:\n%s", got.stdout)
	}
	if !strings.Contains(got.stdout, "\n- `./` code changed, no test changed\n") {
		t.Errorf("a directory is linked or missing:\n%s", got.stdout)
	}
}

func TestCommentKeepsExitOneWithABody(t *testing.T) {
	r := newRepo(t, "main")
	r.write("a.txt", "one\n")
	r.commit("c1")
	got := r.run(t, "summary", "--comment", "HEAD..HEAD")
	if got.code != 1 || !strings.HasPrefix(got.stdout, commentMarker+"\n**review** `") {
		t.Errorf("code %d, stdout %q", got.code, got.stdout)
	}
}
