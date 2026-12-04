package analyze

import (
	"errors"
	"slices"
	"strconv"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/git"
	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/review/internal/workflow"
)

// readWorkflows sets the findings of the changed workflows and action files in
// files, vendored ones excepted. A file that cannot be read or parsed is
// marked so and never fails the run, and the files after the first
// change.MaxWorkflows are not read. A deleted file and a change of mode alone
// introduce nothing and are not read. An error is a failure of git.
func readWorkflows(src *git.Sources, files []change.SensitiveFile, vendored map[string]bool) error {
	var n int
	for i, s := range files {
		if vendored[s.Path] || !workflow.Supported(s.Path) || s.Status == patch.Deleted || s.Status == patch.ModeOnly {
			continue
		}
		files[i].WorkflowState = change.ManifestNotParsed
		if n++; n > change.MaxWorkflows {
			files[i].Reason = "after the first " + strconv.Itoa(change.MaxWorkflows) + " workflows"
			continue
		}
		if slices.ContainsFunc(s.Kinds, func(k change.Kind) bool { return k == change.Symlink || k == change.Submodule }) {
			files[i].Reason = "symlink or submodule"
			continue
		}
		sides, err := readSides(src, s, change.MaxSize)
		switch {
		case errors.Is(err, git.ErrTooLarge):
			files[i].Reason = "over 1 MiB"
			continue
		case errors.Is(err, git.ErrUnusable):
			files[i].Reason = "unreadable"
			continue
		case err != nil:
			return err
		}
		findings, err := workflow.Diff(s.Path, sides[0], sides[1])
		if err != nil {
			files[i].Reason = err.Error()
			continue
		}
		files[i].WorkflowState, files[i].Workflow = change.ManifestParsed, findings
	}
	return nil
}
