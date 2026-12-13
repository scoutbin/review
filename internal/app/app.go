// Package app holds review's commands.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/scoutbin/review/internal/analyze"
	"github.com/scoutbin/review/internal/cache"
	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/git"
	"github.com/scoutbin/review/internal/output"
	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/review/internal/text"
	"github.com/scoutbin/spine"
	"github.com/scoutbin/spine/cli"
	"github.com/scoutbin/syntax/engine"
)

// pullRequestURL is a pull request address: a plain host, an owner and a
// repository of name characters, and a number, with no port, query, fragment
// or trailing slash.
var pullRequestURL = regexp.MustCompile(`^https://[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*/(\.*[A-Za-z0-9_-][A-Za-z0-9._-]*)/(\.*[A-Za-z0-9_-][A-Za-z0-9._-]*)/pull/[0-9]+$`)

// maxInput is the largest patch that is read.
const maxInput = 64 << 20

// Deps are the seams the commands run against.
type Deps struct {
	// Stdin is where a patch is read from.
	Stdin io.Reader
	// StdinPatch is whether Stdin is a pipe or a file, which holds a patch
	// when a call names no range. A terminal does not.
	StdinPatch bool
	// Dir is the directory the search for a repository starts in.
	Dir string
	// CompiledDir keeps the compiled grammars between calls. It is created
	// and checked to be private to the user. Empty compiles them in memory.
	CompiledDir string
	// Timeout is how long the git commands and the analysis of a repository
	// may take together. Zero sets no limit.
	Timeout time.Duration
}

// runTimeout is how long a call may spend on a repository. A diff of the
// largest accepted change takes seconds, so the limit only cuts off a git that
// hangs, on a stalled network file system or a lock that is never released.
const runTimeout = 5 * time.Minute

// OSDeps returns the Deps of the real process.
func OSDeps() (Deps, error) {
	info, err := os.Stdin.Stat()
	piped := err == nil && (info.Mode().IsRegular() || info.Mode()&os.ModeNamedPipe != 0)
	dir, err := os.Getwd()
	if err != nil {
		return Deps{}, fmt.Errorf("working directory: %w", err)
	}
	return Deps{Stdin: os.Stdin, StdinPatch: piped, Dir: dir, CompiledDir: cache.Dir(), Timeout: runTimeout}, nil
}

type app struct {
	env  spine.Env
	deps Deps
}

// Run executes args as review. A call without a command name runs summary.
func Run(t spine.Tool, env spine.Env, deps Deps, args []string) int {
	a := &app{env: env, deps: deps}
	cmds := a.commands()
	return spine.RunWithDefault(t, env, args, cmds[0], cmds...)
}

var (
	rangeArg = []cli.Arg{{Name: "range", Help: "A..B, A...B, or - to read a patch from stdin. Without it a patch on stdin is read, else the work since the default branch"}}
	rootFlag = []cli.Flag{{Name: "root", Kind: cli.KindString, Help: "Repository root. Without it the nearest directory above the current one with a .git"}}
	// scopeFlags name the local scopes, as git does: HEAD to the working tree, HEAD to the index, the index to the working tree.
	scopeFlags = []cli.Flag{
		{Name: "uncommitted", Kind: cli.KindBool, Help: "Compare HEAD with the working tree and untracked files, like git diff HEAD"},
		{Name: "staged", Kind: cli.KindBool, Help: "Compare HEAD with the index, like git diff --staged"},
		{Name: "unstaged", Kind: cli.KindBool, Help: "Compare the index with the working tree and untracked files, like git diff"},
	}
	scopes = []git.Scope{git.ScopeUncommitted, git.ScopeStaged, git.ScopeUnstaged}
)

func (a *app) commands() []*cli.Command {
	return []*cli.Command{
		{
			Name:    "summary",
			Summary: "Show a reviewer brief of a change: what to look at first and the counts",
			Args:    rangeArg,
			Flags: append(slices.Concat(rootFlag, scopeFlags), cli.Flag{Name: "all", Kind: cli.KindBool, Help: "List every file, symbol and API change, and every fact to look at"},
				cli.Flag{Name: "comment", Kind: cli.KindBool, Help: "Write the brief as a pull request comment body in markdown, to pipe into gh pr comment"},
				cli.Flag{Name: "pr-url", Kind: cli.KindString, Help: "With --comment, link the files to this pull request: https://<host>/<owner>/<repo>/pull/<number>"}),
			Run: func(c *cli.Context) error {
				all, comment, prURL := c.Bool("all"), c.Bool("comment"), c.String("pr-url")
				switch {
				case comment && c.Bool("json"):
					return a.finish(c, usage("--comment and --json cannot be combined"))
				case prURL != "" && !comment:
					return a.finish(c, usage("--pr-url needs --comment"))
				case prURL != "" && !pullRequestURL.MatchString(prURL):
					return a.finish(c, usage("--pr-url must be https://<host>/<owner>/<repo>/pull/<number>"))
				}
				return a.run(c, func(src source, ch change.Change) string {
					if comment {
						return output.SummaryComment(src.header, ch, all, prURL)
					}
					return output.SummaryText(src.header, src.next, ch, all)
				}, output.SummaryJSON)
			},
		},
		{
			Name:    "diff",
			Summary: "Show the changed lines of a change, grouped by symbol, with one context line around each run",
			Args:    rangeArg,
			Flags:   slices.Concat(rootFlag, scopeFlags),
			Run: func(c *cli.Context) error {
				return a.run(c, func(src source, ch change.Change) string {
					return output.DiffText(src.header, ch)
				}, output.DiffJSON)
			},
		},
	}
}

// source is where a change came from, as the text header, the JSON range and
// the hint that shows the same change with diff.
type source struct {
	header string
	next   string
	json   any
}

// run reads the change of the call and writes it with the renderer of the
// output mode. It exits 1 when the change has no files.
func (a *app) run(c *cli.Context, render func(source, change.Change) string, renderJSON func(any, change.Change) []byte) error {
	ch, src, err := a.load(c)
	if err != nil {
		return a.finish(c, err)
	}
	if c.Bool("json") {
		a.env.Stdout.Write(renderJSON(src.json, ch))
	} else {
		io.WriteString(a.env.Stdout, render(src, ch))
	}
	if len(ch.Files) == 0 && ch.Skipped.Total() == 0 {
		return &cli.ExitError{Code: 1}
	}
	return nil
}

// scope returns the local scope a call asks for, or empty for none.
func (a *app) scope(c *cli.Context) (git.Scope, error) {
	var set []git.Scope
	for _, s := range scopes {
		if c.Bool(string(s)) {
			set = append(set, s)
		}
	}
	switch {
	case len(set) == 0:
		return "", nil
	case len(set) > 1:
		return "", usage("--uncommitted, --staged and --unstaged cannot be combined")
	case c.Arg("range") != "":
		return "", usage("--%s does not apply to a range", set[0])
	}
	return set[0], nil
}

// load reads the change the call names, from stdin or from the repository.
func (a *app) load(c *cli.Context) (change.Change, source, error) {
	rng, root := c.Arg("range"), c.String("root")
	scope, err := a.scope(c)
	if err != nil {
		return change.Change{}, source{}, err
	}
	// A scope flag or --root names the repository, so a stdin that merely is a
	// pipe, as in many harnesses, is not read then.
	if scope == "" && (rng == "-" || (rng == "" && root == "" && a.deps.StdinPatch)) {
		if root != "" {
			return change.Change{}, source{}, usage("--root does not apply to a patch from stdin")
		}
		ch, err := a.loadPatch()
		return ch, source{output.StdinHeader, "pipe the same patch into review diff", output.Stdin}, err
	}
	repo, err := git.Open(root, a.deps.Dir)
	if err != nil {
		return change.Change{}, source{}, gitFailure(err)
	}
	ctx, cancel := a.runContext()
	defer cancel()
	var r git.Range
	if scope != "" {
		r, err = repo.Local(ctx, scope)
	} else {
		r, err = repo.Resolve(ctx, rng)
	}
	if err != nil {
		return change.Change{}, source{}, gitFailure(err)
	}
	loaded, err := repo.Load(ctx, r)
	if err != nil {
		return change.Change{}, source{}, gitFailure(err)
	}
	ch, err := a.analyzeRange(ctx, repo, r, change.New(loaded.Files, loaded.Marks))
	if err != nil {
		return change.Change{}, source{}, gitFailure(err)
	}
	out := output.Range{Scope: string(r.Scope), Base: r.Base, Head: r.Head, WorkingTree: r.WorkingTree()}
	next := "review diff"
	switch {
	case scope != "":
		next += " --" + string(scope)
	case rng != "":
		next += " " + text.Escape(rng)
	}
	return ch, source{out.Header(), next + " for the changed lines", out}, nil
}

// runContext ends when the time limit of a call on a repository is over.
func (a *app) runContext() (context.Context, context.CancelFunc) {
	if a.deps.Timeout <= 0 {
		return context.WithCancel(context.Background())
	}
	return context.WithTimeoutCause(context.Background(), a.deps.Timeout, fmt.Errorf("timed out after %s", a.deps.Timeout))
}

// analyzeRange groups the changes of a range by symbol.
func (a *app) analyzeRange(ctx context.Context, repo git.Repo, r git.Range, ch change.Change) (change.Change, error) {
	if len(ch.Files) == 0 && len(ch.Sensitive) == 0 {
		return ch, nil
	}
	src, err := repo.OpenSources(ctx, r)
	if err != nil {
		return ch, err
	}
	eng := engine.New(ctx, a.compiledDir())
	defer eng.Close(context.WithoutCancel(ctx))
	ch, err = analyze.Run(ctx, eng, src, ch)
	if cerr := src.Close(); err == nil {
		err = cerr
	}
	return ch, err
}

// compiledDir returns the directory for compiled grammars, or empty with a
// warning when it cannot be used.
func (a *app) compiledDir() string {
	dir := a.deps.CompiledDir
	if dir == "" {
		return ""
	}
	if err := cache.Ensure(dir); err != nil {
		fmt.Fprintf(a.env.Stderr, "warning: compiled code cache ignored: %s: %v\n", text.Escape(dir), err)
		return ""
	}
	return dir
}

// loadPatch reads the patch on stdin.
func (a *app) loadPatch() (change.Change, error) {
	var data strings.Builder
	_, err := io.Copy(&data, io.LimitReader(a.deps.Stdin, maxInput+1))
	if err != nil {
		return change.Change{}, &failure{code: output.CodeInput, msg: fmt.Sprintf("read stdin: %v", err)}
	}
	if data.Len() > maxInput {
		return change.Change{}, &failure{code: output.CodeInput, msg: fmt.Sprintf("patch is over %d MiB", maxInput>>20)}
	}
	files, err := patch.Parse(data.String())
	if err != nil {
		return change.Change{}, &failure{code: output.CodeInput, msg: err.Error()}
	}
	return change.New(files, nil), nil
}

// gitFailure turns an error of the git package into a failure.
func gitFailure(err error) error {
	var e *git.Error
	if !errors.As(err, &e) {
		return err
	}
	codes := map[git.Kind]string{git.KindSyntax: output.CodeUsage, git.KindRepo: output.CodeRepo, git.KindRange: output.CodeRange}
	code, ok := codes[e.Kind]
	if !ok {
		code = output.CodeGit
	}
	return &failure{code: code, msg: e.Msg}
}

// failure is an error that ends a call with exit code 2 and a message in the
// error document.
type failure struct {
	code string
	msg  string
}

func (f *failure) Error() string { return f.msg }

func usage(format string, args ...any) error {
	return &failure{code: output.CodeUsage, msg: fmt.Sprintf(format, args...)}
}

// finish turns a command's error into its exit code.
func (a *app) finish(c *cli.Context, err error) error {
	var exit *cli.ExitError
	var f *failure
	switch {
	case err == nil, errors.As(err, &exit):
		return err
	case errors.As(err, &f):
	default:
		f = &failure{code: output.CodeInternal, msg: err.Error()}
	}
	a.report(f, c.Bool("json"))
	return &cli.ExitError{Code: 2}
}

// report writes a failure to stderr as one line, and to stdout as the error
// document with json.
func (a *app) report(f *failure, json bool) {
	fmt.Fprintf(a.env.Stderr, "error: %s\n", text.Escape(f.msg))
	if json {
		a.env.Stdout.Write(output.ErrorDocument(f.code, f.msg))
	}
}

// OnUsageError returns the handler for Env.OnUsageError, which reports
// command line errors that arise before a command runs like any other usage
// error of review.
func OnUsageError(env spine.Env) func(*cli.UsageError, bool) {
	a := &app{env: env}
	return func(err *cli.UsageError, json bool) {
		a.report(&failure{code: output.CodeUsage, msg: err.Msg}, json)
	}
}
