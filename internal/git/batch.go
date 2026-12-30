package git

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

// batchProc is a persistent `git cat-file --batch` process. Object reads are
// bounded and streamed, so large blobs do not need to be loaded into memory.
//
// The process is bound to the repository session context (Repo.ctx), never to
// a short-lived per-worker or per-operation context. Individual object
// operations honor their own context cooperatively while keeping the protocol
// stream in sync by draining an interrupted object before returning.
type batchProc struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	stderr limitedBuffer

	parentCtx context.Context
	cancel    context.CancelFunc
	waitCh    chan struct{}
	waitErr   error

	closed   bool
	closeErr error
}

func (r *Repo) batchReader(ctx context.Context) (*batchProc, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, fmt.Errorf("git repository session is closed")
	}
	if r.batch != nil {
		return r.batch, nil
	}
	parent := r.ctx
	if parent == nil {
		parent = context.Background()
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	bctx, cancel := context.WithCancel(parent)
	cmd := gitCommand(bctx, r.Path, "cat-file", "--batch")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("git cat-file: stdin pipe: %w", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		cancel()
		return nil, fmt.Errorf("git cat-file: stdout pipe: %w", err)
	}
	bp := &batchProc{
		cmd:       cmd,
		stdin:     stdin,
		stdout:    bufio.NewReaderSize(stdoutPipe, 64*1024),
		parentCtx: parent,
		cancel:    cancel,
		waitCh:    make(chan struct{}),
	}
	cmd.Stderr = &bp.stderr
	if err := cmd.Start(); err != nil {
		_ = stdoutPipe.Close()
		_ = stdin.Close()
		cancel()
		return nil, formatGitError([]string{"cat-file", "--batch"}, err, bp.stderr.Bytes(), ctx)
	}
	go func() {
		bp.waitErr = cmd.Wait()
		close(bp.waitCh)
	}()
	r.batch = bp
	return bp, nil
}

// Close releases the persistent cat-file process, if one was started.
// Repeated and concurrent Close calls are safe and return the same result.
func (r *Repo) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return r.closeErr
	}
	r.closed = true
	if r.batch != nil {
		r.closeErr = r.batch.close()
		r.batch = nil
	}
	return r.closeErr
}

func (b *batchProc) close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return b.closeErr
	}
	b.closed = true
	// Closing stdin is the documented graceful shutdown path for
	// `git cat-file --batch`. Ignore a broken pipe only if the process has
	// already terminated; the wait result below reports that condition.
	stdinErr := b.stdin.Close()
	<-b.waitCh
	b.cancel()
	if b.waitErr != nil {
		msg := strings.TrimSpace(b.stderr.buf.String())
		if msg != "" {
			b.closeErr = fmt.Errorf("git cat-file: %v: %s", b.waitErr, msg)
		} else {
			b.closeErr = fmt.Errorf("git cat-file: %w", b.waitErr)
		}
		return b.closeErr
	}
	if stdinErr != nil && !isBenignPipeClose(stdinErr) {
		b.closeErr = fmt.Errorf("git cat-file: close stdin: %w", stdinErr)
		return b.closeErr
	}
	return nil
}

func isBenignPipeClose(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "file already closed") || strings.Contains(msg, "broken pipe") || strings.Contains(msg, "closed pipe")
}

// processFailure returns an informative error if the process exited.
// Callers must hold b.mu.
func (b *batchProc) processFailure(prefix string, err error) error {
	select {
	case <-b.waitCh:
		if b.waitErr != nil {
			msg := strings.TrimSpace(b.stderr.buf.String())
			if msg != "" {
				return fmt.Errorf("%s: %w: %s", prefix, b.waitErr, msg)
			}
			return fmt.Errorf("%s: %w", prefix, b.waitErr)
		}
		if ctxErr := b.parentCtx.Err(); ctxErr != nil {
			return fmt.Errorf("%s: %w", prefix, ctxErr)
		}
		return fmt.Errorf("%s: %v", prefix, err)
	default:
		if ctxErr := b.parentCtx.Err(); ctxErr != nil {
			return fmt.Errorf("%s: %w", prefix, ctxErr)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", prefix, err)
		}
		return fmt.Errorf("%s: git cat-file process is not running", prefix)
	}
}

// ObjectInfo describes one blob from cat-file.
type ObjectInfo struct {
	OID  string
	Type string
	Size int64
}

func (b *batchProc) request(ctx context.Context, oid string) (ObjectInfo, error) {
	if b.closed {
		return ObjectInfo{}, fmt.Errorf("git batch reader is closed")
	}
	if err := ctx.Err(); err != nil {
		return ObjectInfo{}, err
	}
	if oid == "" || strings.ContainsAny(oid, "\r\n \t") {
		return ObjectInfo{}, fmt.Errorf("invalid object id %q", oid)
	}
	if _, err := io.WriteString(b.stdin, oid+"\n"); err != nil {
		return ObjectInfo{}, b.processFailure("write to git cat-file", err)
	}
	header, err := b.stdout.ReadString('\n')
	if err != nil {
		return ObjectInfo{}, b.processFailure("read git cat-file header", err)
	}
	header = strings.TrimRight(header, "\r\n")
	fields := strings.Fields(header)
	if len(fields) >= 2 && fields[1] == "missing" {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ObjectInfo{}, ctxErr
		}
		return ObjectInfo{}, fmt.Errorf("git object %s is missing", oid)
	}
	if len(fields) != 3 {
		return ObjectInfo{}, b.processFailure("unexpected git cat-file response", fmt.Errorf("%q", header))
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("invalid object size in %q", header)
	}
	info := ObjectInfo{OID: fields[0], Type: fields[1], Size: size}
	if ctxErr := ctx.Err(); ctxErr != nil {
		// No object body has been consumed yet; the caller uses info.Size to
		// drain the body and terminator before returning cancellation.
		return info, ctxErr
	}
	return info, nil
}

func (b *batchProc) finishObject() error {
	c, err := b.stdout.ReadByte()
	if err != nil {
		return b.processFailure("read git cat-file terminator", err)
	}
	if c != '\n' {
		return fmt.Errorf("unexpected git cat-file object terminator %q", c)
	}
	return nil
}

func (b *batchProc) drainObject(n int64) error {
	if n <= 0 {
		return nil
	}
	if _, err := io.CopyN(io.Discard, b.stdout, n); err != nil {
		return b.processFailure("discard git object", err)
	}
	return nil
}

// ReadBlob reads at most limit bytes of a blob from the persistent batch
// process and reports the full object size and whether it was truncated.
func (r *Repo) ReadBlob(ctx context.Context, oid string, limit int64) ([]byte, int64, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}
	b, err := r.batchReader(ctx)
	if err != nil {
		return nil, 0, false, err
	}
	return b.ReadBlob(ctx, oid, limit)
}

// CopyBlobTo streams a blob to dst while capturing up to captureLimit bytes.
func (r *Repo) CopyBlobTo(ctx context.Context, oid string, dst io.Writer, captureLimit int64) ([]byte, int64, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}
	b, err := r.batchReader(ctx)
	if err != nil {
		return nil, 0, false, err
	}
	return b.CopyBlob(ctx, oid, dst, captureLimit)
}

// ReadBlob reads at most limit bytes of a blob and reports the full object
// size and whether it was truncated. limit < 0 reads the entire blob.
func (b *batchProc) ReadBlob(ctx context.Context, oid string, limit int64) ([]byte, int64, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}
	info, err := b.request(ctx, oid)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			// If cancellation happened after the header was consumed, drain
			// the body and terminator so the next operation stays aligned.
			if info.Size > 0 || info.OID != "" {
				_ = b.drainObject(info.Size + 1)
			}
			return nil, info.Size, false, ctxErr
		}
		return nil, 0, false, err
	}
	if info.Type != "blob" {
		if err := b.drainObject(info.Size + 1); err != nil {
			return nil, info.Size, false, err
		}
		return nil, info.Size, false, fmt.Errorf("git object %s is %s, not blob", oid, info.Type)
	}
	if info.Size < 0 {
		return nil, info.Size, false, fmt.Errorf("negative object size for %s", oid)
	}
	readN := info.Size
	truncated := false
	if limit >= 0 && readN > limit {
		readN = limit
		truncated = true
	}
	buf := make([]byte, 0, readN)
	remaining := readN
	chunk := make([]byte, 64*1024)
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			if derr := b.drainObject(remaining + (info.Size - readN) + 1); derr != nil {
				return nil, info.Size, false, derr
			}
			return nil, info.Size, false, err
		}
		n := int64(len(chunk))
		if remaining < n {
			n = remaining
		}
		if _, err := io.ReadFull(b.stdout, chunk[:n]); err != nil {
			return nil, info.Size, false, b.processFailure("read blob "+oid, err)
		}
		buf = append(buf, chunk[:n]...)
		remaining -= n
	}
	if err := ctx.Err(); err != nil {
		if derr := b.drainObject((info.Size - readN) + 1); derr != nil {
			return nil, info.Size, false, derr
		}
		return nil, info.Size, false, err
	}
	if truncated {
		if err := b.drainObject(info.Size - readN); err != nil {
			return nil, info.Size, false, err
		}
	}
	if err := b.finishObject(); err != nil {
		return nil, info.Size, truncated, err
	}
	return buf, info.Size, truncated, nil
}

// CopyBlob streams a blob to dst (if non-nil), captures up to captureLimit
// bytes for preview, and discards the remainder. It never loads the whole
// object into memory.
func (b *batchProc) CopyBlob(ctx context.Context, oid string, dst io.Writer, captureLimit int64) (captured []byte, size int64, truncated bool, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}
	info, err := b.request(ctx, oid)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			if info.Size > 0 || info.OID != "" {
				_ = b.drainObject(info.Size + 1)
			}
			return nil, info.Size, false, ctxErr
		}
		return nil, 0, false, err
	}
	if info.Type != "blob" {
		if derr := b.drainObject(info.Size + 1); derr != nil {
			return nil, info.Size, false, derr
		}
		return nil, info.Size, false, fmt.Errorf("git object %s is %s, not blob", oid, info.Type)
	}
	if info.Size < 0 {
		return nil, info.Size, false, fmt.Errorf("negative object size for %s", oid)
	}
	if captureLimit < 0 {
		captureLimit = info.Size
	}
	capBuf := bytes.NewBuffer(make([]byte, 0, int(min64(captureLimit, info.Size))))
	remaining := info.Size
	buf := make([]byte, 64*1024)
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			if derr := b.drainObject(remaining + 1); derr != nil {
				return nil, info.Size, false, derr
			}
			return nil, info.Size, false, err
		}
		n := int64(len(buf))
		if remaining < n {
			n = remaining
		}
		if _, err := io.ReadFull(b.stdout, buf[:n]); err != nil {
			return nil, info.Size, false, b.processFailure("read blob "+oid, err)
		}
		chunk := buf[:n]
		if dst != nil {
			if _, err := dst.Write(chunk); err != nil {
				// Keep the persistent batch protocol synchronized before
				// returning; otherwise a later Close could wait on a child
				// blocked writing to the unread pipe.
				if derr := b.drainObject(remaining - n + 1); derr != nil {
					return nil, info.Size, false, derr
				}
				return nil, info.Size, false, err
			}
		}
		if int64(capBuf.Len()) < captureLimit {
			need := captureLimit - int64(capBuf.Len())
			if need > int64(len(chunk)) {
				need = int64(len(chunk))
			}
			capBuf.Write(chunk[:need])
		}
		remaining -= n
	}
	if err := b.finishObject(); err != nil {
		return nil, info.Size, false, err
	}
	if info.Size > captureLimit {
		truncated = true
	}
	return capBuf.Bytes(), info.Size, truncated, nil
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// ContextError lets callers verify the session context without exposing Repo
// internals.
func (r *Repo) ContextError() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.ctx.Err(); err != nil {
		return err
	}
	return nil
}
