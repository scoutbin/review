package git

import (
	"context"
	"errors"
	"strings"
)

// Scope says what two sides a range compares.
type Scope string

const (
	// ScopeBranch is the merge base with the default branch up to the working tree.
	ScopeBranch Scope = "branch"
	// ScopeUncommitted is HEAD up to the working tree.
	ScopeUncommitted Scope = "uncommitted"
	// ScopeStaged is HEAD up to the index.
	ScopeStaged Scope = "staged"
	// ScopeUnstaged is the index up to the working tree.
	ScopeUnstaged Scope = "unstaged"
	// ScopeCommits is two commits.
	ScopeCommits Scope = "commits"
)

// WorkingTree is whether the head side is the working tree, with the
// untracked files that are not ignored.
func (s Scope) WorkingTree() bool {
	return s == ScopeBranch || s == ScopeUncommitted || s == ScopeUnstaged
}

// Range is the two sides of a change. Base and Head are full commit SHAs where
// a side is a commit. For a scope on local work, Head is the commit HEAD that
// the index and the working tree sit on, and Base is a commit only when that is
// the base side. Both are empty when there is no commit yet, and Base is empty
// for ScopeUnstaged, whose base is the index.
type Range struct {
	Scope Scope
	Base  string
	Head  string
}

// WorkingTree is whether the head side is the working tree.
func (r Range) WorkingTree() bool { return r.Scope.WorkingTree() }

// Local returns the range of local work for a scope that is not a commit
// range. A repository without commits has no HEAD, and its base is empty.
func (r Repo) Local(ctx context.Context, scope Scope) (Range, error) {
	head, err := r.commit(ctx, "HEAD")
	if isKind(err, KindRange) {
		head, err = "", nil
	}
	if err != nil {
		return Range{}, err
	}
	rng := Range{Scope: scope, Head: head}
	if scope != ScopeUnstaged {
		rng.Base = head
	}
	return rng, nil
}

// Resolve turns a range argument into SHAs. An empty arg is the merge base of
// HEAD and the default branch up to the working tree. A..B compares two
// commits and A...B starts at their merge base.
func (r Repo) Resolve(ctx context.Context, arg string) (Range, error) {
	if arg == "" {
		head, err := r.commit(ctx, "HEAD")
		if err != nil {
			return Range{}, err
		}
		def, err := r.defaultBranch(ctx)
		if err != nil {
			return Range{}, err
		}
		base, err := r.mergeBase(ctx, def, head)
		return Range{Scope: ScopeBranch, Base: base, Head: head}, err
	}
	left, right, threeDot, err := splitRange(arg)
	if err != nil {
		return Range{}, err
	}
	base, err := r.namedCommit(ctx, left)
	if err != nil {
		return Range{}, err
	}
	head, err := r.namedCommit(ctx, right)
	if err != nil {
		return Range{}, err
	}
	if threeDot {
		base, err = r.mergeBase(ctx, base, head)
	}
	return Range{Scope: ScopeCommits, Base: base, Head: head}, err
}

func splitRange(arg string) (left, right string, threeDot bool, err error) {
	i := strings.Index(arg, "..")
	if i < 0 {
		return "", "", false, fail(KindSyntax, "range %q is not A..B or A...B", arg)
	}
	left, right = arg[:i], arg[i+2:]
	if threeDot = strings.HasPrefix(right, "."); threeDot {
		right = right[1:]
	}
	if left == "" || right == "" {
		return "", "", false, fail(KindSyntax, "range %q needs a ref on both sides", arg)
	}
	return left, right, threeDot, nil
}

// commit resolves ref to the SHA of a commit. A ref that starts with - is a
// ref, never an option.
func (r Repo) commit(ctx context.Context, ref string) (string, error) {
	out, err := r.run(ctx, "", "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	var exit *exitError
	switch {
	case errors.As(err, &exit) && exit.code == 1:
		return "", fail(KindRange, "%q is not a commit", ref)
	case errors.As(err, &exit):
		return "", fail(KindGit, "%s", exit.msg)
	case err != nil:
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// namedCommit resolves a ref the user typed, and says how to fetch it when it
// is missing.
func (r Repo) namedCommit(ctx context.Context, ref string) (string, error) {
	sha, err := r.commit(ctx, ref)
	if isKind(err, KindRange) {
		return "", fail(KindRange, "%v: check the name, or fetch it first (git fetch origin <name>)", err)
	}
	return sha, err
}

// defaultBranch is the commit of the branch refs/remotes/origin/HEAD points
// to, else of main or master, locally or on origin.
func (r Repo) defaultBranch(ctx context.Context) (string, error) {
	if out, err := r.run(ctx, "", "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil {
		sha, err := r.commit(ctx, strings.TrimSpace(out))
		if err == nil || !isKind(err, KindRange) {
			return sha, err
		}
	}
	for _, ref := range []string{"refs/heads/main", "refs/heads/master", "refs/remotes/origin/main", "refs/remotes/origin/master"} {
		sha, err := r.commit(ctx, ref)
		if err == nil || !isKind(err, KindRange) {
			return sha, err
		}
	}
	return "", fail(KindRange, "no default branch: refs/remotes/origin/HEAD, main and master are missing locally and on origin (a shallow or single-branch clone may not have fetched them: git fetch origin main), else pass a range such as A..B or A...B")
}

// mergeBase is the best common ancestor of two commits.
func (r Repo) mergeBase(ctx context.Context, a, b string) (string, error) {
	out, err := r.run(ctx, "", "merge-base", "--end-of-options", a, b)
	var exit *exitError
	switch {
	case errors.As(err, &exit) && exit.code == 1:
		return "", fail(KindRange, "%.7s and %.7s have no merge base (unrelated history or a shallow clone): in a shallow clone fetch the history (git fetch --unshallow, or fetch-depth: 0 in actions/checkout), else pass a range such as A..B", a, b)
	case errors.As(err, &exit):
		return "", fail(KindGit, "%s", exit.msg)
	case err != nil:
		return "", err
	}
	return strings.TrimSpace(out), nil
}
