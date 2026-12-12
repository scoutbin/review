// Package git reads a change from a repository. git runs with a fixed argument
// list, never through a shell, and with the settings that shape its output
// pinned.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// maxOutput is the most a git command may write.
const maxOutput = 64 << 20

// waitDelay is how long a killed git may keep its pipes open before they are
// closed under it, as when a child of git holds them.
const waitDelay = 2 * time.Second

// Kind says what went wrong, so a caller can pick its exit message.
type Kind string

const (
	// KindSyntax is a range argument that is not a range.
	KindSyntax Kind = "syntax"
	// KindRepo is a directory that is not a repository.
	KindRepo Kind = "repo"
	// KindRange is a range that names nothing or has no merge base.
	KindRange Kind = "range"
	// KindGit is a failure of git itself.
	KindGit Kind = "git"
)

// Error is a failure with its kind.
type Error struct {
	Kind Kind
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func fail(kind Kind, format string, args ...any) *Error {
	return &Error{Kind: kind, Msg: fmt.Sprintf(format, args...)}
}

func isKind(err error, kind Kind) bool {
	var e *Error
	return errors.As(err, &e) && e.Kind == kind
}

// Repo is a repository root.
type Repo struct {
	Dir string
	// attrSource is the tree-ish whose .gitattributes apply to every command,
	// so the change under review cannot set its own attributes. Empty reads
	// the working tree.
	attrSource string
}

// Open returns the repository at dir. An empty dir means the nearest directory
// above start that has a .git, as a directory or a file.
func Open(dir, start string) (Repo, error) {
	if dir != "" {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
			return Repo{}, fail(KindRepo, "%s is not a git repository root", dir)
		}
		return Repo{Dir: dir}, nil
	}
	abs, err := filepath.Abs(start)
	if err != nil {
		return Repo{}, fail(KindGit, "%v", err)
	}
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return Repo{Dir: d}, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return Repo{}, fail(KindGit, "%v", err)
		}
		if filepath.Dir(d) == d {
			return Repo{}, fail(KindRepo, "not a git repository, pass --root")
		}
	}
}

// pinned are the arguments that stand before every command. They keep user
// settings that change what git writes, or that run programs, out of the
// output.
func pinned() []string {
	return []string{
		"--no-pager",
		"-c", "core.quotePath=true",
		"-c", "core.fsmonitor=false",
		"-c", "diff.autoRefreshIndex=false",
		"-c", "core.attributesFile=" + os.DevNull,
		"-c", "color.ui=never",
		"-c", "diff.noprefix=false",
		"-c", "diff.mnemonicPrefix=false",
	}
}

// strippedEnv are the environment variables, by name or prefix, that would
// redirect git or change its output.
var strippedEnv = []string{
	"GIT_EXTERNAL_DIFF", "GIT_DIFF_OPTS", "GIT_PAGER", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE",
	"GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE",
	"GIT_PREFIX", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_", "GIT_CONFIG_VALUE_",
	"GIT_ATTR_SOURCE", "GIT_OPTIONAL_LOCKS", "GIT_NO_LAZY_FETCH", "GIT_ATTR_NOSYSTEM", "GIT_TERMINAL_PROMPT",
}

// env is the environment of git. It never takes optional locks and never
// fetches missing objects.
func (r Repo) env() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.ContainsFunc(strippedEnv, func(p string) bool {
			return len(name) >= len(p) && strings.EqualFold(name[:len(p)], p)
		})
	})
	env = append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ATTR_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	if r.attrSource != "" {
		env = append(env, "GIT_ATTR_SOURCE="+r.attrSource)
	}
	return env
}

// exitError is a git command that ran and failed.
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

// capped keeps what it is written, up to max bytes.
type capped struct {
	buf  bytes.Buffer
	max  int
	over bool
}

var errTooLarge = errors.New("output is too large")

func (c *capped) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) > c.max {
		c.over = true
		return 0, errTooLarge
	}
	return c.buf.Write(p)
}

// command prepares git with args after the pinned ones. ctx ending kills it.
func (r Repo) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append(pinned(), args...)...)
	cmd.Dir = r.Dir
	cmd.Env = r.env()
	cmd.WaitDelay = waitDelay
	return cmd
}

// run executes git with args after the pinned ones and returns its stdout.
// stdin is empty for most commands.
func (r Repo) run(ctx context.Context, stdin string, args ...string) ([]byte, error) {
	cmd := r.command(ctx, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, stderr := &capped{max: maxOutput}, &capped{max: 1 << 16}
	cmd.Stdout, cmd.Stderr = out, stderr
	name := "git"
	if len(args) > 0 {
		name += " " + args[0]
	}
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, fail(KindGit, "%s: %v", name, context.Cause(ctx))
	}
	if out.over {
		return nil, fail(KindGit, "%s: output is over %d MiB, use a narrower range", name, maxOutput>>20)
	}
	if err == nil {
		return out.buf.Bytes(), nil
	}
	msg, _, _ := strings.Cut(strings.TrimSpace(stderr.buf.String()), "\n")
	if msg == "" {
		msg = err.Error()
	}
	code := -1
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	}
	return nil, &exitError{code: code, msg: name + ": " + msg}
}

// git is run for commands whose failure is a failure of git.
func (r Repo) git(ctx context.Context, stdin string, args ...string) ([]byte, error) {
	out, err := r.run(ctx, stdin, args...)
	var exit *exitError
	if errors.As(err, &exit) {
		return nil, fail(KindGit, "%s", exit.msg)
	}
	return out, err
}
