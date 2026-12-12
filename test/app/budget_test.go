package app_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestUntrackedFilesOverTheTotalBudgetAreLargeAndUnread(t *testing.T) {
	testcases := []struct {
		name  string
		files int
		body  string
		large []string
	}{
		{"bytes", 33, strings.Repeat(strings.Repeat("a", 1023)+"\n", 1024), []string{"f32.txt"}},
		{"lines", 8, strings.Repeat("a\n", 1<<17), []string{"f07.txt"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRepo(t, "main")
			r.write("seed.txt", "x\n")
			r.commit("seed")
			for i := range tc.files {
				r.write(fmt.Sprintf("f%02d.txt", i), tc.body)
			}
			var doc struct {
				Skipped      map[string]int
				SkippedFiles []struct {
					Path, Reason string
					Added        int
				}
			}
			got := r.run(t, "summary", "--json")
			if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
				t.Fatalf("%v\n%s", err, got.stderr)
			}
			var large []string
			for _, f := range doc.SkippedFiles {
				if f.Reason != "large" {
					continue
				}
				large = append(large, f.Path)
				if f.Added != 0 {
					t.Errorf("%s was read: %d lines added", f.Path, f.Added)
				}
			}
			if strings.Join(large, ",") != strings.Join(tc.large, ",") || doc.Skipped["large"] != len(tc.large) {
				t.Errorf("large files %v (skipped %v), want %v", large, doc.Skipped, tc.large)
			}
		})
	}
}
