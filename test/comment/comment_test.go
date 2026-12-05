package comment_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const marker = "<!-- scoutbin/review -->"

const sha = "0123456789abcdef0123456789abcdef01234567"

// Records every call and answers from canned files in $FAKE.
const fakeGH = `#!/usr/bin/env bash
echo "$*" >>"$FAKE/gh.log"
echo "$GH_TOKEN" >>"$FAKE/gh.token"
body=""
for a in "$@"; do
  case "$a" in
    body=@*) body=${a#body=@} ;;
  esac
done
case "$*" in
  *--paginate*) cat "$FAKE/list.tsv" ;;
  *) if [ -n "$body" ]; then cp "$body" "$FAKE/sent"; echo 99; else cat "$FAKE/current"; fi ;;
esac
`

const fakeReview = `#!/usr/bin/env bash
echo "$*" >"$FAKE/review.args"
echo "${INPUT_TOKEN:-}" >"$FAKE/review.token"
cat "$FAKE/review.out"
echo "review failed" >&2
exit "$(cat "$FAKE/review.code")"
`

type setup struct {
	event, headRepo, all string
	reviewCode           string
	noReview             bool
	list, current        string
}

func TestComment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs bash")
	}
	hostile := marker + "\n```\nquote \" dollar $HOME tick ` $(id)\nline two\\n\n```\n"
	testcases := []struct {
		name       string
		s          setup
		wantErr    string
		wantAction string
		wantWrite  string // POST or PATCH, empty for none
		wantNoAPI  bool
	}{
		{name: "creates when none", s: setup{list: ""}, wantAction: "created", wantWrite: "POST"},
		{name: "updates a matching bot comment", s: setup{list: "7\tgithub-actions[bot]\t" + marker + "\n", current: "old\n"}, wantAction: "updated", wantWrite: "PATCH"},
		{name: "ignores a marker comment by another user", s: setup{list: "7\tmallory\t" + marker + "\n8\tgithub-actions[bot]\thello\n"}, wantAction: "created", wantWrite: "POST"},
		{name: "unchanged body makes no write", s: setup{list: "7\tgithub-actions[bot]\t" + marker + "\n", current: hostile}, wantAction: "unchanged"},
		{name: "fork skips the api", s: setup{headRepo: "fork/repo"}, wantAction: "skipped", wantNoAPI: true},
		{name: "deleted fork skips the api", s: setup{headRepo: "-"}, wantAction: "skipped", wantNoAPI: true},
		{name: "wrong event errors", s: setup{event: "pull_request_target"}, wantErr: "pull_request_target gives a write token", wantNoAPI: true},
		{name: "review exit 1 still posts", s: setup{reviewCode: "1"}, wantAction: "created", wantWrite: "POST"},
		{name: "review exit 2 fails", s: setup{reviewCode: "2"}, wantErr: "review failed", wantNoAPI: true},
		{name: "missing review errors", s: setup{noReview: true}, wantErr: "::error::review is not on PATH", wantNoAPI: true},
		{name: "custom author is matched", s: setup{list: "7\tmy-bot\t" + marker + "\n", current: "old"}, wantAction: "updated", wantWrite: "PATCH"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.s
			dir := t.TempDir()
			bin := filepath.Join(dir, "bin")
			must(t, os.Mkdir(bin, 0o755))
			must(t, os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeGH), 0o755))
			if !s.noReview {
				must(t, os.WriteFile(filepath.Join(bin, "review"), []byte(fakeReview), 0o755))
			}
			code := s.reviewCode
			if code == "" {
				code = "0"
			}
			files := map[string]string{
				"review.out":  hostile,
				"review.code": code,
				"list.tsv":    s.list,
				"current":     s.current,
				"summary":     "",
				"output":      "",
			}
			for name, content := range files {
				must(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
			}
			event := orDefault(s.event, "pull_request")
			headRepo := orDefault(s.headRepo, "o/r")
			if headRepo == "-" {
				headRepo = ""
			}
			author := "github-actions[bot]"
			if tc.name == "custom author is matched" {
				author = "my-bot"
			}
			cmd := exec.Command("bash", scriptPath(t))
			cmd.Env = []string{
				"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
				"FAKE=" + dir,
				"GITHUB_OUTPUT=" + filepath.Join(dir, "output"),
				"GITHUB_STEP_SUMMARY=" + filepath.Join(dir, "summary"),
				"GITHUB_REPOSITORY=o/r",
				"GITHUB_SERVER_URL=https://github.com",
				"EVENT_NAME=" + event,
				"BASE_SHA=" + sha,
				"HEAD_SHA=" + sha,
				"HEAD_REPO=" + headRepo,
				"PR_NUMBER=5",
				"INPUT_ALL=true",
				"INPUT_TOKEN=secret-token",
				"INPUT_AUTHOR=" + author,
			}
			out, err := cmd.CombinedOutput()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(string(out), tc.wantErr) {
					t.Fatalf("err %v, output %q, want %q", err, out, tc.wantErr)
				}
			} else if err != nil {
				t.Fatalf("%v: %s", err, out)
			}

			log := read(t, filepath.Join(dir, "gh.log"))
			if tc.wantNoAPI && log != "" {
				t.Errorf("api called: %q", log)
			}
			if tc.wantWrite != "" {
				if !strings.Contains(log, "-X "+tc.wantWrite+" ") {
					t.Errorf("want %s, log %q", tc.wantWrite, log)
				}
				if sent := read(t, filepath.Join(dir, "sent")); sent != hostile {
					t.Errorf("sent %q, want %q", sent, hostile)
				}
			} else if strings.Contains(log, "-X ") {
				t.Errorf("unexpected write: %q", log)
			}
			if tc.wantAction != "" {
				if got := read(t, filepath.Join(dir, "output")); !strings.Contains(got, "action="+tc.wantAction+"\n") {
					t.Errorf("output %q, want action %s", got, tc.wantAction)
				}
				if got := read(t, filepath.Join(dir, "summary")); got != hostile {
					t.Errorf("step summary %q", got)
				}
				if got := strings.TrimSpace(read(t, filepath.Join(dir, "review.args"))); got != "summary --all --comment --pr-url https://github.com/o/r/pull/5 "+sha+"..."+sha {
					t.Errorf("review args %q", got)
				}
			}
			if got := strings.TrimSpace(read(t, filepath.Join(dir, "review.token"))); got != "" {
				t.Errorf("review saw the token %q", got)
			}
			for _, tok := range strings.Fields(read(t, filepath.Join(dir, "gh.token"))) {
				if tok != "secret-token" {
					t.Errorf("gh token %q", tok)
				}
			}
		})
	}
}

func scriptPath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../comment/comment.sh")
	must(t, err)
	return p
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
