package workflow_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/scoutbin/review/internal/workflow"
)

const wf = ".github/workflows/ci.yml"

// render lists the findings of a change as "line rule job: detail", with a
// marker for one that is not notable. "-" stands for a side that does not
// exist.
func render(path, base, head string) []string {
	var b, h []byte
	if base != "-" {
		b = []byte(base)
	}
	if head != "-" {
		h = []byte(head)
	}
	findings, err := workflow.Diff(path, b, h)
	if err != nil {
		return []string{"not parsed: " + err.Error()}
	}
	var out []string
	for _, f := range findings {
		line := fmt.Sprintf("%d %s %s: %s", f.Line, f.Rule, f.Job, f.Detail)
		if !f.Notable {
			line += " (not notable)"
		}
		out = append(out, line)
	}
	return out
}

type testcase struct {
	name       string
	path       string
	base, head string
	want       []string
}

func run(t *testing.T, testcases []testcase) {
	t.Helper()
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.path
			if path == "" {
				path = wf
			}
			if got := render(path, tc.base, tc.head); !slices.Equal(got, tc.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

const sha = "3a5f2c1d4e6b8a0c9d7e5f3a1b2c4d6e8f0a1b2c"
const sha2 = "9b8a7c6d5e4f30211203f4e5d6c7b8a998877665"

func TestTriggers(t *testing.T) {
	run(t, []testcase{
		{name: "scalar form added", base: "on: push\n", head: "on: pull_request_target\n",
			want: []string{"1 trigger : trigger added: pull_request_target"}},
		{name: "flow sequence", base: "on: [push]\n", head: "on: [push, workflow_run]\n",
			want: []string{"1 trigger : trigger added: workflow_run"}},
		{name: "block sequence", base: "on:\n  - push\n", head: "on:\n  - push\n  - pull_request_target\n",
			want: []string{"3 trigger : trigger added: pull_request_target"}},
		{name: "map form with types", base: "on:\n  push:\n", head: "on:\n  push:\n  workflow_run:\n    workflows: [ci]\n    types: [completed]\n",
			want: []string{"3 trigger : trigger added: workflow_run"}},
		{name: "flow map", base: "on: {push: {}}\n", head: "on: {push: {}, pull_request_target: {types: [opened]}}\n",
			want: []string{"1 trigger : trigger added: pull_request_target"}},
		{name: "quoted key and upper case", base: "on: push\n", head: "\"on\":\n  Pull_Request_Target:\n",
			want: []string{"2 trigger : trigger added: pull_request_target"}},
		{name: "already there", base: "on: [pull_request_target, workflow_run]\n", head: "name: x\non:\n  workflow_run:\n  pull_request_target:\n"},
		{name: "other events", base: "on: push\n", head: "on: [push, pull_request, issue_comment, issues, workflow_dispatch]\n"},
		{name: "added file", base: "-", head: "on: pull_request_target\n",
			want: []string{"1 trigger : trigger added: pull_request_target"}},
		{name: "deleted file", base: "on: pull_request_target\n", head: "-"},
	})
}

func TestPermissions(t *testing.T) {
	jobs := "jobs:\n  build:\n    runs-on: x\n"
	run(t, []testcase{
		{name: "write-all", base: "permissions:\n  contents: read\n", head: "permissions: write-all\n",
			want: []string{"1 permissions : permissions widened: write-all"}},
		{name: "scope to write", base: "permissions:\n  contents: read\n  issues: read\n", head: "permissions:\n  contents: write\n  issues: read\n  id-token: write\n",
			want: []string{"2 permissions : permissions widened: contents write, id-token write"}},
		{name: "flow map", base: "permissions: {contents: read}\n", head: "permissions: {contents: read, packages: write}\n",
			want: []string{"1 permissions : permissions widened: packages write"}},
		{name: "key added granting write", base: "on: push\n", head: "on: push\npermissions:\n  contents: write\n",
			want: []string{"3 permissions : permissions widened: contents write"}},
		{name: "job level", base: jobs + "    permissions:\n      contents: read\n", head: jobs + "    permissions:\n      contents: write\n",
			want: []string{"5 permissions build: permissions widened: contents write"}},
		{name: "workflow key removed where it restricted", base: "permissions:\n  contents: read\n", head: "on: push\n",
			want: []string{"0 permissions : permissions removed"}},
		{name: "job key removed where it restricted", base: jobs + "    permissions: read-all\n", head: jobs,
			want: []string{"2 permissions build: permissions removed"}},
		{name: "job inherits a widened workflow key", base: "permissions: {contents: read}\n" + jobs, head: "permissions: {contents: write}\n" + jobs,
			want: []string{"1 permissions : permissions widened: contents write"}},
		{name: "narrowed", base: "permissions: write-all\n", head: "permissions:\n  contents: read\n"},
		{name: "write to read", base: "permissions:\n  contents: write\n", head: "permissions:\n  contents: read\n  packages: none\n"},
		{name: "write kept", base: "permissions:\n  contents: write\n", head: "permissions:\n  contents: write\n  issues: read\n"},
		{name: "write-all removed", base: "permissions: write-all\n", head: "on: push\n"},
		{name: "write-all covers a scope", base: "permissions: write-all\n", head: "permissions:\n  contents: write\n"},
		{name: "read-all and empty", base: "permissions: read-all\n", head: "permissions: {}\n"},
		{name: "unsupported value", base: "on: push\n", head: "permissions: write\n", want: []string{"not parsed: head line 1: unsupported permissions"}},
	})
}

func TestUses(t *testing.T) {
	step := func(uses string) string {
		return "jobs:\n  build:\n    steps:\n      - uses: " + uses + "\n"
	}
	run(t, []testcase{
		{name: "tag added", base: step("actions/checkout@" + sha), head: step("actions/checkout@"+sha) + "      - uses: actions/setup-go@v5\n",
			want: []string{"5 uses build: uses not pinned to a commit: actions/setup-go@v5, added"}},
		{name: "sha changed to tag", base: step("actions/checkout@" + sha), head: step("actions/checkout@v4"),
			want: []string{"4 uses build: uses not pinned to a commit: actions/checkout@v4, changed from 3a5f2c1"}},
		{name: "tag changed to branch", base: step("a/b@v1"), head: step("a/b@main"),
			want: []string{"4 uses build: uses not pinned to a commit: a/b@main, changed from v1"}},
		{name: "action path", base: "-", head: step("a/b/sub/dir@v2"),
			want: []string{"4 uses build: uses not pinned to a commit: a/b/sub/dir@v2, added"}},
		{name: "docker tag", base: "-", head: step("docker://alpine:3.19"),
			want: []string{"4 uses build: uses not pinned to a commit: docker://alpine:3.19, added"}},
		{name: "no ref", base: "-", head: step("a/b"),
			want: []string{"4 uses build: uses not pinned to a commit: a/b, added"}},
		{name: "short and upper case sha", base: "-", head: step("a/b@"+sha[:39]) + "      - uses: a/c@" + strings.ToUpper(sha) + "\n",
			want: []string{"4 uses build: uses not pinned to a commit: a/b@" + sha[:39] + ", added", "5 uses build: uses not pinned to a commit: a/c@" + strings.ToUpper(sha) + ", added"}},
		{name: "quoted and commented", base: "-", head: step(`"a/b@v1" # pin me`),
			want: []string{"4 uses build: uses not pinned to a commit: a/b@v1, added"}},
		{name: "reusable workflow of a job", base: "-", head: "jobs:\n  call:\n    uses: o/r/.github/workflows/x.yml@main\n",
			want: []string{"3 uses call: uses not pinned to a commit: o/r/.github/workflows/x.yml@main, added"}},
		{name: "same tag stays", base: step("actions/checkout@v4"), head: step("actions/checkout@v4") + "      - run: echo\n"},
		{name: "pinned added", base: "-", head: step("actions/checkout@" + sha),
			want: []string{"4 uses build: uses added, pinned: actions/checkout@3a5f2c1 (not notable)"}},
		{name: "pinned changed", base: step("actions/checkout@" + sha), head: step("actions/checkout@" + sha2),
			want: []string{"4 uses build: uses pinned commit changed: actions/checkout, 3a5f2c1 -> 9b8a7c6 (not notable)"}},
		{name: "docker digest", base: "-", head: step("docker://alpine@sha256:" + strings.Repeat("ab", 32)),
			want: []string{"4 uses build: uses added, pinned: alpine@sha256:ababababababababa... (not notable)"}},
		{name: "local action", base: "-", head: step("./.github/actions/setup")},
		{name: "same tag in another job", base: step("a/b@v1"), head: "jobs:\n  other:\n    steps:\n      - uses: a/b@v1\n",
			want: []string{"4 uses other: uses not pinned to a commit: a/b@v1, added"}},
		{name: "unchanged tag among changed ones", base: step("a/b@v1") + "      - uses: a/c@v1\n", head: step("a/b@v1") + "      - uses: a/c@v2\n",
			want: []string{"5 uses build: uses not pinned to a commit: a/c@v2, changed from v1"}},
	})
}

func TestExpressionInjection(t *testing.T) {
	runs := func(script string) string {
		return "jobs:\n  build:\n    steps:\n      - name: s\n        run: " + script + "\n"
	}
	block := func(lines ...string) string {
		return runs("|\n          " + strings.Join(lines, "\n          "))
	}
	run(t, []testcase{
		{name: "block scalar", base: "-", head: block("echo start", `echo "${{ github.event.pull_request.title }}"`),
			want: []string{"7 injection build: untrusted input in run: github.event.pull_request.title"}},
		{name: "folded and chomped", base: "-", head: runs(">-\n          echo ${{ github.head_ref }}"),
			want: []string{"6 injection build: untrusted input in run: github.head_ref"}},
		{name: "single line", base: "-", head: runs("echo ${{ github.event.comment.body }}"),
			want: []string{"5 injection build: untrusted input in run: github.event.comment.body"}},
		{name: "quoted with an escape for the dollar", base: "-", head: runs(`"echo \u0024{{ github.event.issue.body }}"`),
			want: []string{"5 injection build: untrusted input in run: github.event.issue.body"}},
		{name: "quoted", base: "-", head: runs(`"echo ${{ github.event.issue.body }}"`),
			want: []string{"5 injection build: untrusted input in run: github.event.issue.body"}},
		{name: "bracket form", base: "-", head: runs(`echo ${{ github['event']["issue"]['title'] }}`),
			want: []string{"5 injection build: untrusted input in run: github.event.issue.title"}},
		{name: "index and wildcard", base: "-", head: block("echo ${{ github.event.commits[0].message }} ${{ join(github.event.commits.*.author.name) }}"),
			want: []string{"6 injection build: untrusted input in run: github.event.commits.*.message", "6 injection build: untrusted input in run: github.event.commits.*.author.name"}},
		{name: "case does not matter", base: "-", head: runs("echo ${{ GitHub.Head_Ref }}"),
			want: []string{"5 injection build: untrusted input in run: github.head_ref"}},
		{name: "whole event", base: "-", head: runs("echo '${{ toJSON(github.event) }}'"),
			want: []string{"5 injection build: untrusted input in run: github.event"}},
		{name: "expression over lines", base: "-", head: block("echo one", "echo ${{", "  github.event.review.body", "}}"),
			want: []string{"7 injection build: untrusted input in run: github.event.review.body"}},
		{name: "github-script", base: "-", head: "jobs:\n  j:\n    steps:\n      - uses: actions/github-script@" + sha + "\n        with:\n          script: |\n            core.info('${{ github.event.pull_request.body }}')\n",
			want: []string{"4 uses j: uses added, pinned: actions/github-script@3a5f2c1 (not notable)", "7 injection j: untrusted input in github-script: github.event.pull_request.body"}},
		{name: "env mapped and used as a variable", base: "-", head: "jobs:\n  build:\n    steps:\n      - run: echo \"$TITLE\"\n        env:\n          TITLE: ${{ github.event.pull_request.title }}\n"},
		{name: "other contexts", base: "-", head: block("echo ${{ github.sha }} ${{ github.event.number }} ${{ github.event.pull_request.head.sha }} ${{ github.repository }} ${{ secrets.X }}")},
		{name: "name in a string literal", base: "-", head: runs("echo ${{ contains('github.event.issue.title', 'x') }}")},
		{name: "not in a script", base: "-", head: "jobs:\n  build:\n    if: contains(github.event.issue.title, 'x')\n    steps:\n      - name: ${{ github.event.issue.title }}\n        with:\n          script: ${{ github.event.issue.title }}\n"},
		{name: "unchanged", base: block(`echo ${{ github.event.issue.title }}`), head: block("echo first", `echo ${{ github.event.issue.title }}`)},
		{name: "second use of the same context", base: block(`echo ${{ github.event.issue.title }}`), head: block(`echo ${{ github.event.issue.title }}`, `echo ${{ github.event.issue.title }}`),
			want: []string{"7 injection build: untrusted input in run: github.event.issue.title"}},
		{name: "another context in the same line", base: block(`echo ${{ github.event.issue.title }}`), head: block(`echo ${{ github.event.issue.title }} ${{ github.event.issue.body }}`),
			want: []string{"6 injection build: untrusted input in run: github.event.issue.body"}},
		{name: "unclosed expression", base: "-", head: runs("echo ${{ github.head_ref"),
			want: []string{"5 injection build: untrusted input in run: github.head_ref"}},
	})
}

func TestSecretsInherit(t *testing.T) {
	call := func(secrets string) string {
		return "jobs:\n  call:\n    uses: ./.github/workflows/x.yml\n    secrets: " + secrets + "\n"
	}
	run(t, []testcase{
		{name: "added", base: call("{A: x}"), head: call("inherit"), want: []string{"4 secrets call: secrets: inherit added"}},
		{name: "new job", base: "-", head: call("inherit"), want: []string{"4 secrets call: secrets: inherit added"}},
		{name: "unchanged", base: call("inherit"), head: call("inherit") + "    with: {a: b}\n"},
		{name: "mapped secrets", base: "-", head: call("{A: x}")},
	})
}

func TestActionFile(t *testing.T) {
	const action = ".github/actions/setup/action.yml"
	composite := func(steps string) string {
		return "name: setup\ninputs:\n  x: {}\nruns:\n  using: composite\n  steps:\n" + steps
	}
	run(t, []testcase{
		{name: "composite", path: action, base: composite("    - run: echo ok\n      shell: bash\n"),
			head: composite("    - uses: a/b@v1\n    - run: echo ${{ github.event.issue.title }}\n      shell: bash\n"),
			want: []string{"7 uses : uses not pinned to a commit: a/b@v1, added", "8 injection : untrusted input in run: github.event.issue.title"}},
		{name: "at the root", path: "action.yaml", base: "-", head: composite("    - uses: a/b@v1\n"),
			want: []string{"7 uses : uses not pinned to a commit: a/b@v1, added"}},
		{name: "javascript action", path: "action.yml", base: "-", head: "name: x\nruns:\n  using: node20\n  main: index.js\n"},
		{name: "triggers and permissions of a workflow are not read from an action", path: "action.yml", base: "-", head: "on: pull_request_target\npermissions: write-all\n"},
		{name: "workflow named action.yml", path: ".github/workflows/action.yml", base: "-", head: "on: workflow_run\n",
			want: []string{"1 trigger : trigger added: workflow_run"}},
	})
}

func TestYAMLForms(t *testing.T) {
	run(t, []testcase{
		{name: "sequence at the indent of its key", base: "-", head: "on:\n- pull_request_target\njobs:\n  b:\n    steps:\n    - uses: a/b@v1\n    - run: echo\n",
			want: []string{"2 trigger : trigger added: pull_request_target", "6 uses b: uses not pinned to a commit: a/b@v1, added"}},
		{name: "comments, blank lines and document start", base: "-", head: "# c\n---\n\non: # why\n  # more\n  pull_request_target: # x\n\n    types: [opened] # y\n",
			want: []string{"6 trigger : trigger added: pull_request_target"}},
		{name: "flow collection over lines", base: "-", head: "on: [\n  push,   # a\n  \"workflow_run\"\n]\n",
			want: []string{"3 trigger : trigger added: workflow_run"}},
		{name: "windows line ends", base: "-", head: "on: pull_request_target\r\njobs:\r\n  b:\r\n    steps:\r\n      - run: |\r\n          echo ${{ github.head_ref }}\r\n",
			want: []string{"1 trigger : trigger added: pull_request_target", "6 injection b: untrusted input in run: github.head_ref"}},
		{name: "hash inside a block scalar is text", base: "-", head: "jobs:\n  b:\n    steps:\n      - run: |\n          # ${{ github.head_ref }}\n",
			want: []string{"5 injection b: untrusted input in run: github.head_ref"}},
		{name: "hash after a space ends a plain scalar", base: "-", head: "jobs:\n  b:\n    steps:\n      - run: echo ok # ${{ github.head_ref }}\n"},
		{name: "plain scalar over lines", base: "-", head: "jobs:\n  b:\n    steps:\n      - run: echo one\n          ${{ github.head_ref }}\n",
			want: []string{"5 injection b: untrusted input in run: github.head_ref"}},
		{name: "colon in a script", base: "-", head: "jobs:\n  b:\n    steps:\n      - run: git log --format=%s:%b ${{ github.head_ref }}\n",
			want: []string{"4 injection b: untrusted input in run: github.head_ref"}},
		{name: "block scalar ends at a shallower comment", base: "-", head: "jobs:\n  b:\n    steps:\n      - run: |\n          echo\n      # note\n      - uses: a/b@v1\n",
			want: []string{"7 uses b: uses not pinned to a commit: a/b@v1, added"}},
		{name: "empty file", base: "-", head: ""},
		{name: "empty values", base: "-", head: "on:\njobs:\n  a:\n    steps:\n    - run:\n"},
	})
}

func TestUnreadableWorkflows(t *testing.T) {
	good := "on: push\n"
	run(t, []testcase{
		{name: "tab in indentation", base: good, head: "on:\n\tpush:\n", want: []string{"not parsed: head line 2: tab in indentation"}},
		{name: "anchor", base: good, head: "on: &a push\n", want: []string{"not parsed: head line 1: anchor, alias, tag or reserved indicator"}},
		{name: "alias", base: good, head: "on: *a\n", want: []string{"not parsed: head line 1: anchor, alias, tag or reserved indicator"}},
		{name: "tag", base: good, head: "run: !!str x\n", want: []string{"not parsed: head line 1: anchor, alias, tag or reserved indicator"}},
		{name: "merge key", base: good, head: "a: {b: 1}\njobs:\n  <<: *x\n", want: []string{"not parsed: head line 3: merge key"}},
		{name: "duplicate key", base: good, head: "on: push\non: pull_request_target\n", want: []string{"not parsed: head line 2: duplicate key"}},
		{name: "second document", base: good, head: "on: push\n---\non: pull_request_target\n", want: []string{"not parsed: head line 2: document marker"}},
		{name: "unterminated flow", base: good, head: "on: [push\njobs:\n", want: []string{"not parsed: head line 2: expected , or ] in a flow sequence"}},
		{name: "unterminated quote", base: good, head: "on: \"push\n", want: []string{"not parsed: head line 1: unterminated value"}},
		{name: "bad escape", base: good, head: "on: \"pu\\qsh\"\n", want: []string{"not parsed: head line 1: unsupported escape"}},
		{name: "text after a flow collection", base: good, head: "on: [push] x\n", want: []string{"not parsed: head line 1: text after the end of a value"}},
		{name: "bad indentation", base: good, head: "on:\n    push:\n  pull_request:\n", want: []string{"not parsed: head line 3: bad indentation"}},
		{name: "not a mapping", base: good, head: "- a\n", want: []string{"not parsed: head line 1: not a mapping"}},
		{name: "job that is not a mapping", base: good, head: "jobs:\n  a: x\n", want: []string{"not parsed: head line 2: job is not a mapping"}},
		{name: "mapping as a script", base: good, head: "jobs:\n  a:\n    steps:\n      - run: {a: b}\n", want: []string{"not parsed: head line 4: expected a scalar"}},
		{name: "base that does not parse", base: "on: [push\n", head: good, want: []string{"not parsed: base line 1: unterminated value"}},
		{name: "nested too deeply", base: good, head: "on: " + strings.Repeat("[", 40) + strings.Repeat("]", 40) + "\n", want: []string{"not parsed: head line 1: nested too deeply"}},
	})
}
