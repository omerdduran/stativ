package git

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func repoWithFile(t *testing.T, name, content string) (string, string) {
	t.Helper()
	dir := initRepo(t)
	writeRepoFile(t, dir, name, content)
	commitAll(t, dir, "initial")
	ctx := context.Background()
	repo, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := repo.Resolve(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := repo.LoadTree(ctx, res.Commit)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	e, ok := tree.Files[name]
	if !ok {
		t.Fatalf("file %q missing from tree", name)
	}
	return dir, e.Hash
}

func TestBatchOutlivesOperationContext(t *testing.T) {
	dir, oid := repoWithFile(t, "one.txt", "one\n")
	parent := context.Background()
	repo, err := Open(parent, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repo.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()
	child, cancel := context.WithCancel(parent)
	defer cancel()
	b, size, trunc, err := repo.ReadBlob(child, oid, 100)
	if err != nil || size != 4 || trunc || string(b) != "one\n" {
		t.Fatalf("ReadBlob(child) = %q %d %v %v", b, size, trunc, err)
	}
	// Cancelling the operation/worker context must not kill the persistent
	// process bound to the repository session.
	cancel()
	if err := repo.ContextError(); err != nil {
		t.Fatalf("parent context unexpectedly cancelled: %v", err)
	}
	b, _, _, err = repo.ReadBlob(parent, oid, 100)
	if err != nil || string(b) != "one\n" {
		t.Fatalf("ReadBlob after child cancel = %q %v", b, err)
	}
	// The batch process must still be alive and healthy.
	if err := repo.Close(); err != nil {
		t.Fatalf("Close after child cancel: %v", err)
	}
	// Repeated Close is safe and returns the same result.
	if err := repo.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

type cancelAfterWrite struct {
	cancel context.CancelFunc
	n      int
}

func (w *cancelAfterWrite) Write(p []byte) (int, error) {
	w.n += len(p)
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
	return len(p), nil
}

func TestBatchOperationCancellationDrainsProtocolAndStaysUsable(t *testing.T) {
	content := strings.Repeat("large content line\n", 20000)
	dir, oid := repoWithFile(t, "large.txt", content)
	parent := context.Background()
	repo, err := Open(parent, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	ctx, cancel := context.WithCancel(parent)
	dst := &cancelAfterWrite{cancel: cancel}
	_, size, _, err := repo.CopyBlobTo(ctx, oid, dst, 0)
	if err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("cancelled CopyBlobTo error = %v", err)
	}
	if size != int64(len(content)) {
		t.Errorf("CopyBlobTo size = %d, want %d", size, len(content))
	}
	// The protocol stream must remain aligned for the next operation.
	b, _, _, err := repo.ReadBlob(parent, oid, 100)
	if err != nil {
		t.Fatalf("ReadBlob after cancelled stream: %v", err)
	}
	if string(b) != content[:100] {
		t.Errorf("ReadBlob after cancelled stream returned wrong prefix")
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestBatchCancelledBeforeRequest(t *testing.T) {
	dir, oid := repoWithFile(t, "one.txt", "one\n")
	repo, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, _, err := repo.ReadBlob(ctx, oid, 10); err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("pre-cancelled ReadBlob error = %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("Close after pre-cancelled read: %v", err)
	}
}

func TestBatchUnexpectedTerminationIsReported(t *testing.T) {
	dir, oid := repoWithFile(t, "one.txt", "one\n")
	repo, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	// Initialize the batch process, then terminate it externally.
	if _, _, _, err := repo.ReadBlob(context.Background(), oid, 10); err != nil {
		t.Fatal(err)
	}
	repo.mu.Lock()
	bp := repo.batch
	repo.mu.Unlock()
	if bp == nil {
		t.Fatal("batch process not initialized")
	}
	if err := bp.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-bp.waitCh:
	case <-time.After(5 * time.Second):
		t.Fatal("batch process did not exit after kill")
	}
	// Close must surface the legitimate process termination error.
	err = repo.Close()
	if err == nil || !strings.Contains(err.Error(), "killed") {
		t.Fatalf("Close after kill = %v, want killed error", err)
	}
	// Repeated Close returns the same error and is safe.
	if err2 := repo.Close(); err2 == nil || err2.Error() != err.Error() {
		t.Fatalf("second Close = %v, want %v", err2, err)
	}
}

func TestBatchTerminationDuringOperationIsReported(t *testing.T) {
	dir, oid := repoWithFile(t, "one.txt", "one\n")
	repo, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, _, _, err := repo.ReadBlob(context.Background(), oid, 10); err != nil {
		t.Fatal(err)
	}
	repo.mu.Lock()
	bp := repo.batch
	repo.mu.Unlock()
	_ = bp.cmd.Process.Kill()
	select {
	case <-bp.waitCh:
	case <-time.After(5 * time.Second):
		t.Fatal("batch process did not exit after kill")
	}
	// The operation must fail with an informative error, never hang or return
	// silent empty data.
	done := make(chan error, 1)
	go func() {
		_, _, _, err := repo.ReadBlob(context.Background(), oid, 10)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "killed") {
			t.Errorf("ReadBlob after kill = %v, want killed error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReadBlob hung after batch process kill")
	}
}

func TestBatchStartFailureCleansUpAndAllowsRetry(t *testing.T) {
	dir, oid := repoWithFile(t, "one.txt", "one\n")
	repo, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	oldPath := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	if _, _, _, err := repo.ReadBlob(context.Background(), oid, 10); err == nil {
		t.Fatal("ReadBlob succeeded with git unavailable")
	}
	// No half-initialized batch may remain, and Close must not panic.
	repo.mu.Lock()
	if repo.batch != nil {
		t.Errorf("batch process remained after initialization failure")
	}
	repo.mu.Unlock()
	if err := os.Setenv("PATH", oldPath); err != nil {
		t.Fatal(err)
	}
	if b, _, _, err := repo.ReadBlob(context.Background(), oid, 10); err != nil || string(b) != "one\n" {
		t.Fatalf("ReadBlob after retry = %q %v", b, err)
	}
}

func TestBatchRepeatedAndConcurrentClose(t *testing.T) {
	dir, oid := repoWithFile(t, "one.txt", "one\n")
	repo, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := repo.ReadBlob(context.Background(), oid, 10); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = repo.Close()
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("concurrent Close[%d] = %v", i, err)
		}
	}
	// Use after Close must fail cleanly.
	if _, _, _, err := repo.ReadBlob(context.Background(), oid, 10); err == nil {
		t.Error("ReadBlob after Close succeeded")
	}
}

func TestBatchParentCancellationDoesNotDeadlock(t *testing.T) {
	dir, oid := repoWithFile(t, "one.txt", "one\n")
	ctx, cancel := context.WithCancel(context.Background())
	repo, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := repo.ReadBlob(ctx, oid, 10); err != nil {
		t.Fatal(err)
	}
	cancel()
	done := make(chan error, 1)
	go func() { done <- repo.Close() }()
	select {
	case <-done:
		// A killed process may surface an error; what matters is no deadlock
		// and cleanup completion.
	case <-time.After(5 * time.Second):
		t.Fatal("Close deadlocked after parent cancellation")
	}
}

func TestBatchReadBlobLargeAndMissing(t *testing.T) {
	content := bytes.Repeat([]byte("abcdef0123456789"), 70000)
	dir, oid := repoWithFile(t, "big.bin", string(content))
	repo, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	all, size, trunc, err := repo.ReadBlob(context.Background(), oid, -1)
	if err != nil || trunc || size != int64(len(content)) || !bytes.Equal(all, content) {
		t.Fatalf("ReadBlob all: len=%d size=%d trunc=%v err=%v", len(all), size, trunc, err)
	}
	part, size, trunc, err := repo.ReadBlob(context.Background(), oid, 17)
	if err != nil || !trunc || size != int64(len(content)) || len(part) != 17 {
		t.Fatalf("ReadBlob part: len=%d size=%d trunc=%v err=%v", len(part), size, trunc, err)
	}
	if _, _, _, err := repo.ReadBlob(context.Background(), strings.Repeat("0", 40), 1); err == nil {
		t.Error("missing object read succeeded")
	}
	// Stream a whole blob and ensure dst receives exact bytes.
	var dst bytes.Buffer
	captured, size, trunc, err := repo.CopyBlobTo(context.Background(), oid, &dst, 32)
	if err != nil || !trunc || size != int64(len(content)) || dst.Len() != len(content) || len(captured) != 32 {
		t.Fatalf("CopyBlobTo: cap=%d size=%d trunc=%v dst=%d err=%v", len(captured), size, trunc, dst.Len(), err)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestBatchDrainOnWriteError(t *testing.T) {
	content := strings.Repeat("0123456789abcdef\n", 20000)
	dir, oid := repoWithFile(t, "large.txt", content)
	repo, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	// Initialize through ReadBlob first and then use a failing writer.
	if _, _, _, err := repo.ReadBlob(context.Background(), oid, 10); err != nil {
		t.Fatal(err)
	}
	_, _, _, err = repo.CopyBlobTo(context.Background(), oid, failingWriter{}, 0)
	if err == nil {
		t.Fatal("CopyBlobTo succeeded with failing writer")
	}
	if b, _, _, err := repo.ReadBlob(context.Background(), oid, 16); err != nil || string(b) != content[:16] {
		t.Fatalf("batch unusable after drained write error: %q %v", b, err)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrShortWrite }

func TestBatchNoReadmeBuildLifecycleFixture(t *testing.T) {
	// Direct git-level reproduction: first batch operation is a blob read for a
	// repository with one file and no README/license, then session close.
	dir := initRepo(t)
	writeRepoFile(t, dir, "only.txt", "hello\n")
	commitAll(t, dir, "only")
	ctx, cancel := context.WithCancel(context.Background())
	repo, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := repo.Resolve(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := repo.LoadTree(ctx, res.Commit)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate blob worker context that is cancelled when the worker finishes.
	workerCtx, workerCancel := context.WithCancel(ctx)
	entry := tree.Files["only.txt"]
	b, _, _, err := repo.ReadBlob(workerCtx, entry.Hash, 100)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "hello\n" {
		t.Fatalf("blob = %q", b)
	}
	workerCancel()
	cancel()
	if err := repo.Close(); err == nil {
		// Parent cancellation killed the process; Close must report the
		// legitimate process termination error, not hide it.
		t.Fatal("Close with killed parent context returned nil")
	}
	if _, err := os.Stat(filepath.Join(dir, "only.txt")); err != nil {
		t.Fatal(err)
	}
}
