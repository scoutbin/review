package git

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
)

var (
	// ErrAbsent is a side of a file that does not exist: the base of an added
	// file and the head of a deleted one.
	ErrAbsent = errors.New("side is absent")
	// ErrUnusable is a side that is not read: it is over its size limit, is
	// not a regular file or a blob, or is gone.
	ErrUnusable = errors.New("side is unusable")
	// ErrTooLarge is a side over its size limit. It is an ErrUnusable too.
	ErrTooLarge = fmt.Errorf("%w: over the size limit", ErrUnusable)
)

var fullOID = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// Sources reads the content of both sides of the changed files. The base and
// a head commit or the index are read through one git cat-file process, the
// working tree from disk. It is safe for concurrent use. Close it when done.
type Sources struct {
	ctx         context.Context
	repo        Repo
	workingTree bool

	mu  sync.Mutex
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
	err *capped
}

// OpenSources starts the object reader for a range. It is killed when ctx
// ends, and a read after that is an error.
func (r Repo) OpenSources(ctx context.Context, rng Range) (*Sources, error) {
	cmd := r.command(ctx, "cat-file", "--batch")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, fail(KindGit, "git cat-file: %v", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fail(KindGit, "git cat-file: %v", err)
	}
	stderr := &capped{max: 1 << 16}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fail(KindGit, "git cat-file: %v", err)
	}
	return &Sources{ctx: ctx, repo: r, workingTree: rng.WorkingTree(), cmd: cmd, in: in, out: bufio.NewReader(out), err: stderr}, nil
}

// Close stops the object reader.
func (s *Sources) Close() error {
	s.in.Close()
	err := s.cmd.Wait()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return fail(KindGit, "git cat-file: %v", err)
	}
	return nil
}

// Base returns the content of f before the change, up to change.MaxSize bytes.
func (s *Sources) Base(f patch.File) ([]byte, error) { return s.BaseUpTo(f, change.MaxSize) }

// Head returns the content of f after the change, up to change.MaxSize bytes.
func (s *Sources) Head(f patch.File) ([]byte, error) { return s.HeadUpTo(f, change.MaxSize) }

// BaseUpTo returns the content of f before the change, or ErrTooLarge when it
// is over limit bytes.
func (s *Sources) BaseUpTo(f patch.File, limit int64) ([]byte, error) {
	if f.Status == patch.Added {
		return nil, ErrAbsent
	}
	return s.blob(f.OldOID, limit)
}

// HeadUpTo returns the content of f after the change, or ErrTooLarge when it
// is over limit bytes.
func (s *Sources) HeadUpTo(f patch.File, limit int64) ([]byte, error) {
	if f.Status == patch.Deleted {
		return nil, ErrAbsent
	}
	if s.workingTree {
		return s.repo.readFile(f.Path, limit)
	}
	return s.blob(f.NewOID, limit)
}

// blob reads an object. A reply that is not a blob of at most limit bytes is
// ErrUnusable, ErrTooLarge when it is over limit, as is an object name that is
// not a full one.
func (s *Sources) blob(oid string, limit int64) ([]byte, error) {
	if !fullOID.MatchString(oid) {
		return nil, ErrUnusable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return nil, s.broken(nil)
	}
	if _, err := io.WriteString(s.in, oid+"\n"); err != nil {
		return nil, s.broken(err)
	}
	line, err := s.out.ReadString('\n')
	if err != nil {
		return nil, s.broken(err)
	}
	fields := strings.Fields(line)
	if len(fields) != 3 {
		return nil, ErrUnusable
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || size < 0 {
		return nil, s.broken(fmt.Errorf("bad reply %q", strings.TrimSpace(line)))
	}
	if fields[1] != "blob" || size > limit {
		if _, err := io.CopyN(io.Discard, s.out, size+1); err != nil {
			return nil, s.broken(err)
		}
		if fields[1] == "blob" {
			return nil, ErrTooLarge
		}
		return nil, ErrUnusable
	}
	data := make([]byte, size+1)
	if _, err := io.ReadFull(s.out, data); err != nil {
		return nil, s.broken(err)
	}
	return data[:size], nil
}

// broken is a failed read. A killed git closes its pipes, so a read that
// blocked on a hung git ends here once ctx is done.
func (s *Sources) broken(err error) error {
	if s.ctx.Err() != nil {
		return fail(KindGit, "git cat-file: %v", context.Cause(s.ctx))
	}
	msg, _, _ := strings.Cut(strings.TrimSpace(s.err.buf.String()), "\n")
	if msg == "" {
		msg = err.Error()
	}
	return fail(KindGit, "git cat-file: %s", msg)
}

// readFile reads a regular file of the working tree. It never follows a
// symlink.
func (r Repo) readFile(p string, limit int64) ([]byte, error) {
	full := r.abs(p)
	fi, err := os.Lstat(full)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, ErrUnusable
	}
	if fi.Size() > limit {
		return nil, ErrTooLarge
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, ErrUnusable
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, ErrUnusable
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}
