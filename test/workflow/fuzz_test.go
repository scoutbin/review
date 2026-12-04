package workflow_test

import (
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/review/internal/workflow"
)

func FuzzDiff(f *testing.F) {
	for _, s := range []string{
		"on: [push, pull_request_target]\npermissions: write-all\njobs:\n  b:\n    steps:\n      - uses: a/b@v1\n      - run: |\n          echo ${{ github.head_ref }}\n",
		"on:\n  push:\n  workflow_run: {workflows: [a]}\njobs:\n  c:\n    uses: ./x.yml\n    secrets: inherit\n",
		"on:\n- push\njobs:\n  b:\n    steps:\n    - {uses: \"a/b@v1\", with: {script: '${{ github.event.issue.title }}'}}\n",
		"runs:\n  using: composite\n  steps:\n    - run: x\n      shell: bash\n",
		"a: \"\\u0024{{ github.head_ref\n",
	} {
		f.Add("", s)
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, base, head string) {
		if len(base) > 1<<16 || len(head) > 1<<16 {
			t.Skip()
		}
		for _, p := range []string{wf, "action.yml"} {
			if got, err := workflow.Diff(p, []byte(head), []byte(head)); err == nil && len(got) > 0 {
				t.Fatalf("identical sides report %d findings: %q", len(got), head)
			}
			workflow.Diff(p, []byte(base), []byte(head))
		}
	})
}

func TestAdversarialInputIsLinear(t *testing.T) {
	const size = 1 << 20
	repeat := func(unit string) string { return strings.Repeat(unit, size/len(unit)+1)[:size] }
	testcases := []struct {
		name string
		data string
	}{
		{"unclosed expressions", "jobs:\n  b:\n    steps:\n      - run: " + repeat("${{ ")},
		{"expression per line", "jobs:\n  b:\n    steps:\n      - run: |\n" + repeat("          ${{ github.head_ref }}\n")},
		{"many steps", "jobs:\n  b:\n    steps:\n" + repeat("      - uses: a/b@v1\n")},
		{"many jobs", "jobs:\n" + repeat("  j:\n    uses: a/b@v1\n")},
		{"deep flow", "on: " + repeat("[")},
		{"deep blocks", repeat("- ")},
		{"deep indentation", func() string {
			var b strings.Builder
			for i := 0; b.Len() < size; i++ {
				b.WriteString(strings.Repeat(" ", i%200) + "k:\n")
			}
			return b.String()
		}()},
		{"open quote over rows", "on: \"" + repeat("a\n")},
		{"open flow over rows", "on: [" + repeat("a,\n")},
		{"long plain scalar", "on: " + repeat("a ")},
		{"long block scalar header lines", "jobs:\n  b:\n    steps:\n      - run: |\n" + repeat("          x\n")},
		{"many comments", repeat("# c\n")},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			workflow.Diff(wf, nil, []byte(tc.data))
			workflow.Diff(wf, []byte(tc.data), []byte(tc.data))
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("took %s", d)
			}
		})
	}
}
