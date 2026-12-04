package git

import (
	"bufio"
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
	// ErrUnusable is a side that is not read: it is over change.MaxSize, is
	// not a regular file or a blob, or is gone.
	ErrUnusable = errors.New("side is unusable")
)

var fullOID = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// Sources reads the content of both sides of the changed files. The base and
// a head commit or the index are read through one git cat-file process, the
// working tree from disk. It is safe for concurrent use. Close it when done.
type Sources struct {
	repo        Repo
	workingTree bool

	mu  sync.Mutex
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
	err *capped
}

// OpenSources starts the object reader for a range.
func (r Repo) OpenSources(rng Range) (*Sources, error) {
	cmd := exec.Command("git", append(pinned(), "cat-file", "--batch")...)
	cmd.Dir = r.Dir
	cmd.Env = r.env()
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
	return &Sources{repo: r, workingTree: rng.WorkingTree(), cmd: cmd, in: in, out: bufio.NewReader(out), err: stderr}, nil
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

// Base returns the content of f before the change.
func (s *Sources) Base(f patch.File) ([]byte, error) {
	if f.Status == patch.Added {
		return nil, ErrAbsent
	}
	return s.blob(f.OldOID)
}

// Head returns the content of f after the change.
func (s *Sources) Head(f patch.File) ([]byte, error) {
	if f.Status == patch.Deleted {
		return nil, ErrAbsent
	}
	if s.workingTree {
		return s.repo.readFile(f.Path)
	}
	return s.blob(f.NewOID)
}

// blob reads an object. A reply that is not a blob of at most change.MaxSize
// bytes is ErrUnusable, as is an object name that is not a full one.
func (s *Sources) blob(oid string) ([]byte, error) {
	if !fullOID.MatchString(oid) {
		return nil, ErrUnusable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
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
	if fields[1] != "blob" || size > change.MaxSize {
		if _, err := io.CopyN(io.Discard, s.out, size+1); err != nil {
			return nil, s.broken(err)
		}
		return nil, ErrUnusable
	}
	data := make([]byte, size+1)
	if _, err := io.ReadFull(s.out, data); err != nil {
		return nil, s.broken(err)
	}
	return data[:size], nil
}

func (s *Sources) broken(err error) error {
	msg, _, _ := strings.Cut(strings.TrimSpace(s.err.buf.String()), "\n")
	if msg == "" {
		msg = err.Error()
	}
	return fail(KindGit, "git cat-file: %s", msg)
}

// readFile reads a regular file of the working tree. It never follows a
// symlink.
func (r Repo) readFile(p string) ([]byte, error) {
	full := r.abs(p)
	fi, err := os.Lstat(full)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > change.MaxSize {
		return nil, ErrUnusable
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, ErrUnusable
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, change.MaxSize+1))
	if err != nil || len(data) > change.MaxSize {
		return nil, ErrUnusable
	}
	return data, nil
}
