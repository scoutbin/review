// Package app holds review's commands.
package app

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/output"
	"github.com/scoutbin/review/internal/patch"
	"github.com/scoutbin/review/internal/text"
	"github.com/scoutbin/spine"
	"github.com/scoutbin/spine/cli"
)

// maxInput is the largest patch that is read.
const maxInput = 64 << 20

// Deps are the seams the commands run against.
type Deps struct {
	// Stdin is where a patch is read from.
	Stdin io.Reader
	// StdinPatch is whether Stdin is a pipe or a file, which holds a patch
	// when a call names no range. A terminal does not.
	StdinPatch bool
}

// OSDeps returns the Deps of the real process.
func OSDeps() Deps {
	info, err := os.Stdin.Stat()
	piped := err == nil && (info.Mode().IsRegular() || info.Mode()&os.ModeNamedPipe != 0)
	return Deps{Stdin: os.Stdin, StdinPatch: piped}
}

type app struct {
	env  spine.Env
	deps Deps
}

// Run executes args as review. A call without a command name runs diff.
func Run(t spine.Tool, env spine.Env, deps Deps, args []string) int {
	a := &app{env: env, deps: deps}
	cmds := a.commands()
	return spine.RunWithDefault(t, env, args, cmds[0], cmds...)
}

var rangeArg = []cli.Arg{{Name: "range", Help: "A git range, or - to read a patch from stdin. Without it a patch on stdin is read"}}

func (a *app) commands() []*cli.Command {
	return []*cli.Command{
		{
			Name:    "diff",
			Summary: "Show the changed lines of a change, without context",
			Args:    rangeArg,
			Run: func(c *cli.Context) error {
				return a.run(c, output.DiffText, output.DiffJSON)
			},
		},
		{
			Name:    "summary",
			Summary: "Show the facts of a change",
			Args:    rangeArg,
			Run: func(c *cli.Context) error {
				return a.run(c, output.SummaryText, output.SummaryJSON)
			},
		},
	}
}

// run reads the change of the call and writes it with the renderer of the
// output mode. It exits 1 when the change has no files.
func (a *app) run(c *cli.Context, render func(string, change.Change) string, renderJSON func(output.Source, change.Change) []byte) error {
	ch, err := a.load(c.Arg("range"))
	if err != nil {
		return a.finish(c, err)
	}
	if c.Bool("json") {
		a.env.Stdout.Write(renderJSON(output.Stdin, ch))
	} else {
		io.WriteString(a.env.Stdout, render(output.StdinHeader, ch))
	}
	if len(ch.Files) == 0 && ch.Skipped.Total() == 0 {
		return &cli.ExitError{Code: 1}
	}
	return nil
}

// load reads the patch the range names.
func (a *app) load(rng string) (change.Change, error) {
	if rng != "-" && (rng != "" || !a.deps.StdinPatch) {
		return change.Change{}, usage("git ranges are not implemented yet, pipe a patch to stdin or use - as the range")
	}
	data, err := io.ReadAll(io.LimitReader(a.deps.Stdin, maxInput+1))
	if err != nil {
		return change.Change{}, &failure{code: output.CodeInput, msg: fmt.Sprintf("read stdin: %v", err)}
	}
	if len(data) > maxInput {
		return change.Change{}, &failure{code: output.CodeInput, msg: fmt.Sprintf("patch is over %d MiB", maxInput>>20)}
	}
	files, err := patch.Parse(string(data))
	if err != nil {
		return change.Change{}, &failure{code: output.CodeInput, msg: err.Error()}
	}
	return change.New(files), nil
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
