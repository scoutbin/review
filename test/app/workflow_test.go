package app_test

import (
	"strings"
	"testing"
)

const workflowBase = `on: push
permissions:
  contents: read
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3a5f2c1d4e6b8a0c9d7e5f3a1b2c4d6e8f0a1b2c
`

const workflowHead = `on:
  push:
  pull_request_target:
permissions:
  contents: write
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: echo "${{ github.event.pull_request.title }}"
`

func TestWorkflowFactsOfARange(t *testing.T) {
	testcases := []struct {
		name       string
		file       string
		base, head string
		line       string
		notable    []string
		absent     []string
		json       string
	}{
		{"workflow", ".github/workflows/ci.yml", workflowBase, workflowHead,
			"  .github/workflows/ci.yml  ci file, modified: 4 findings\n",
			[]string{
				"trigger added: pull_request_target",
				"permissions widened: contents write",
				"uses not pinned to a commit: actions/checkout@v4, changed from 3a5f2c1",
				"untrusted input in run: github.event.pull_request.title",
			},
			nil,
			`"rule":"injection"`},
		{"unchanged workflow", ".github/workflows/ci.yml", workflowBase, workflowBase + "      - run: make\n",
			"  .github/workflows/ci.yml  ci file, modified: no findings\n", nil,
			[]string{"trigger added", "untrusted input"}, `"workflow":[]`},
		{"workflow that does not parse", ".github/workflows/ci.yml", workflowBase, "on: [push\n",
			"  .github/workflows/ci.yml  ci file, modified: not parsed: head line 1: unterminated value\n", nil,
			nil, `"workflowNotParsed":true`},
		{"composite action", ".github/actions/x/action.yml", "runs:\n  using: composite\n  steps: []\n",
			"runs:\n  using: composite\n  steps:\n    - uses: a/b@v1\n",
			"  .github/actions/x/action.yml  ci file, modified: 1 finding\n",
			[]string{"uses not pinned to a commit: a/b@v1, added"}, nil, `"rule":"uses"`},
		{"workflow nested in a directory is not a workflow", ".github/workflows/sub/ci.yml", "on: push\n", "on: pull_request_target\n",
			"", nil, []string{"trigger added"}, `"sensitive"`},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := rangeOf(t, map[string]string{tc.file: tc.base}, map[string]string{tc.file: tc.head})
			brief := r.run(t, "summary", "main..feature")
			if brief.code != 0 {
				t.Fatalf("code %d: %s", brief.code, brief.stderr)
			}
			for _, want := range append([]string{tc.line}, tc.notable...) {
				if !strings.Contains(columns(brief.stdout), want) {
					t.Errorf("summary lacks %q:\n%s", want, brief.stdout)
				}
			}
			for _, bad := range tc.absent {
				if strings.Contains(brief.stdout, bad) {
					t.Errorf("summary has %q:\n%s", bad, brief.stdout)
				}
			}
			if out := r.run(t, "summary", "--json", "main..feature").stdout; !strings.Contains(out, tc.json) {
				t.Errorf("JSON lacks %q:\n%s", tc.json, out)
			}
		})
	}
}

func TestWorkflowDetailsOfAllFlag(t *testing.T) {
	r := rangeOf(t, map[string]string{".github/workflows/ci.yml": workflowBase}, map[string]string{".github/workflows/ci.yml": workflowHead})
	all := r.run(t, "summary", "--all", "main..feature").stdout
	for _, want := range []string{
		"workflow: .github/workflows/ci.yml\n",
		"trigger added: pull_request_target",
		"job build",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("--all lacks %q:\n%s", want, all)
		}
	}
}

func TestWorkflowOnAPatchIsAPathFact(t *testing.T) {
	patch := "diff --git a/.github/workflows/ci.yml b/.github/workflows/ci.yml\n--- a/.github/workflows/ci.yml\n+++ b/.github/workflows/ci.yml\n@@ -1 +1 @@\n-on: push\n+on: pull_request_target\n"
	out := run(t, patch, "summary").stdout
	if !strings.Contains(out, ".github/workflows/ci.yml") || strings.Contains(out, "trigger added") {
		t.Errorf("patch output:\n%s", out)
	}
}
