// Package git centralizes every Git subprocess stativ runs.
//
// No command is ever passed through a shell, repository-controlled text is
// always passed as a separate argv element, and stativ never adds
// safe.directory overrides. Git's own ownership checks and the user's global
// configuration are respected.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
)

// Repo is a session for one local Git repository. A Repo is safe for
// concurrent use; the batch reader serializes access to its single process.
type Repo struct {
	Path string
	ctx  context.Context

	mu       sync.Mutex
	batch    *batchProc
	closed   bool
	closeErr error
}

// Open validates that path is a readable Git repository using Git's own
// safeguards. It does not modify any Git configuration.
func Open(ctx context.Context, path string) (*Repo, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("open repository %q: %w", path, err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("repository %q is not a directory", path)
	}
	r := &Repo{Path: path, ctx: ctx}
	if _, err := r.run(ctx, "rev-parse", "--git-dir"); err != nil {
		return nil, fmt.Errorf("repository %q: %w", path, err)
	}
	return r, nil
}

func gitCommand(ctx context.Context, repoPath string, args ...string) *exec.Cmd {
	base := []string{
		"--no-optional-locks",
		"-C", repoPath,
		"-c", "core.quotepath=false",
		"-c", "core.fsmonitor=false",
		"-c", "protocol.allow=never",
	}
	base = append(base, args...)
	cmd := exec.CommandContext(ctx, "git", base...)
	env := os.Environ()
	env = append(env,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=",
		"SSH_ASKPASS=",
		"GIT_PAGER=cat",
		"PAGER=cat",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_NO_LAZY_FETCH=1",
		"GIT_FLUSH=1",
	)
	cmd.Env = env
	return cmd
}

func (r *Repo) run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := gitCommand(ctx, r.Path, args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return nil, formatGitError(args, err, errb.Bytes(), ctx)
	}
	return out.Bytes(), nil
}

// stream runs a command and hands its stdout to fn. stderr is captured and
// included in errors. The process is killed if the context is cancelled.
func (r *Repo) stream(ctx context.Context, fn func(io.Reader) error, args ...string) error {
	cmd := gitCommand(ctx, r.Path, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var errb limitedBuffer
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		return formatGitError(args, err, errb.Bytes(), ctx)
	}
	ferr := fn(stdout)
	if ferr != nil {
		// Stop the child promptly; fn may have returned early on a bad record.
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	werr := cmd.Wait()
	if ferr != nil {
		return ferr
	}
	if werr != nil {
		return formatGitError(args, werr, errb.Bytes(), ctx)
	}
	return nil
}

// Archive streams a ZIP archive of commit into dst. The archive prefix is
// repository-controlled only through the validated repository name.
func (r *Repo) Archive(ctx context.Context, commit, prefix string, dst io.Writer) error {
	if !isHexObjectName(commit) {
		return fmt.Errorf("archive: invalid commit %q", commit)
	}
	args := []string{"archive", "--format=zip", "--prefix=" + prefix + "/", commit}
	cmd := gitCommand(ctx, r.Path, args...)
	var errb limitedBuffer
	cmd.Stderr = &errb
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return formatGitError(args, err, errb.Bytes(), ctx)
	}
	_, copyErr := io.Copy(dst, stdout)
	if copyErr != nil {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		return fmt.Errorf("archive: %w", copyErr)
	}
	if err := cmd.Wait(); err != nil {
		return formatGitError(args, err, errb.Bytes(), ctx)
	}
	return nil
}

func formatGitError(args []string, err error, stderr []byte, ctx context.Context) error {
	if ctx != nil && ctx.Err() != nil {
		return fmt.Errorf("git %s: %w", args[0], ctx.Err())
	}
	msg := strings.TrimSpace(string(stderr))
	if len(msg) > 2000 {
		msg = msg[:2000] + "…"
	}
	if msg == "" {
		return fmt.Errorf("git %s: %w", args[0], err)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("git %s: %w", args[0], err)
	}
	return fmt.Errorf("git %s: %v: %s", args[0], err, msg)
}

type limitedBuffer struct {
	buf bytes.Buffer
	n   int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	const limit = 8192
	if b.n < limit {
		keep := len(p)
		if b.n+keep > limit {
			keep = limit - b.n
		}
		_, _ = b.buf.Write(p[:keep])
		b.n += keep
	}
	return len(p), nil
}

func (b *limitedBuffer) Bytes() []byte { return b.buf.Bytes() }

// runExit is like run but exposes the process exit code when the command
// failed. Callers use it only to distinguish expected "not found" results
// from real errors.
func (r *Repo) runExit(ctx context.Context, args ...string) (out []byte, code int, err error) {
	cmd := gitCommand(ctx, r.Path, args...)
	var ob, errb bytes.Buffer
	cmd.Stdout = &ob
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ob.Bytes(), ee.ExitCode(), formatGitError(args, err, errb.Bytes(), ctx)
		}
		return ob.Bytes(), -1, formatGitError(args, err, errb.Bytes(), ctx)
	}
	return ob.Bytes(), 0, nil
}
