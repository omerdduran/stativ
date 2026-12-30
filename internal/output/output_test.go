package output

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func entryFor(t *testing.T, root, rel, key string) Entry {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return Entry{Key: key, SHA256: contentDigest(b), Size: int64(len(b))}
}

func writeOldFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWriterSafety(t *testing.T) {
	root := t.TempDir()
	w, err := NewWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.WriteString("a/b.txt", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteString("../escape", "x"); err == nil {
		t.Error("escaping path accepted")
	}
	if err := w.WriteString("/abs", "x"); err == nil {
		t.Error("absolute path accepted")
	}
	if err := w.WriteString("a/b.txt", "again"); err == nil {
		t.Error("duplicate write accepted")
	}
	if err := w.WriteString(`a\b`, "x"); err == nil {
		t.Error("backslash path accepted")
	}
	if _, err := w.Create(""); err == nil {
		t.Error("empty path accepted")
	}
	if err := w.WriteString("a/control\x01.txt", "x"); err == nil {
		t.Error("control character path accepted")
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err == nil {
		if err := w.WriteString("link/file", "bad"); err == nil {
			t.Error("write through symlink accepted")
		}
	}
	// A file where a directory component is expected must be rejected.
	if err := w.WriteString("a/b.txt/child", "no"); err == nil {
		t.Error("write through regular file accepted")
	}
}

func TestSinkReuseIntegrityAndCopyIndependence(t *testing.T) {
	oldRoot := t.TempDir()
	writeOldFile(t, oldRoot, "x.txt", "old")
	oldEntry := entryFor(t, oldRoot, "x.txt", "k")
	newRoot := t.TempDir()
	nw, _ := NewWriter(newRoot)
	s := NewSink(nw, oldRoot, map[string]Entry{"x.txt": oldEntry}, true)
	if !s.Reusable("x.txt", "k") {
		t.Fatal("expected reusable")
	}
	called := false
	err := s.Render("x.txt", "k", func() ([]byte, error) {
		called = true
		return []byte("new"), nil
	})
	if err != nil || called {
		t.Fatalf("reuse failed: err=%v called=%v", err, called)
	}
	b, _ := os.ReadFile(filepath.Join(newRoot, "x.txt"))
	if string(b) != "old" {
		t.Errorf("copied = %q", b)
	}
	if s.Reused() != 1 || s.Rendered() != 0 {
		t.Errorf("stats reused=%d rendered=%d", s.Reused(), s.Rendered())
	}
	// Reused files must be independent copies, not shared inodes/hardlinks.
	if oldInfo, err := os.Stat(filepath.Join(oldRoot, "x.txt")); err == nil {
		if newInfo, err := os.Stat(filepath.Join(newRoot, "x.txt")); err == nil && os.SameFile(oldInfo, newInfo) {
			t.Error("reused file shares inode with previous output")
		}
	}
	// Mutating the staged copy must not modify the previous published output.
	if err := os.WriteFile(filepath.Join(newRoot, "x.txt"), []byte("mutated staged"), 0o644); err != nil {
		t.Fatal(err)
	}
	if old, _ := os.ReadFile(filepath.Join(oldRoot, "x.txt")); string(old) != "old" {
		t.Errorf("staging write modified previous output: %q", old)
	}
	// Wrong key is a miss.
	if s.Reusable("x.txt", "other") {
		t.Error("wrong key reported reusable")
	}
	// Modified old content with the same size invalidates the cache entry.
	writeOldFile(t, oldRoot, "x.txt", "OLD")
	s2 := NewSink(mustWriter(t), oldRoot, map[string]Entry{"x.txt": oldEntry}, true)
	if s2.Reusable("x.txt", "k") {
		t.Error("modified same-size old file reported reusable")
	}
	// Modified size invalidates too.
	writeOldFile(t, oldRoot, "x.txt", "old content longer")
	if s2.Reusable("x.txt", "k") {
		t.Error("modified size old file reported reusable")
	}
	// Missing digest is invalid.
	writeOldFile(t, oldRoot, "x.txt", "old")
	s3 := NewSink(mustWriter(t), oldRoot, map[string]Entry{"x.txt": Entry{Key: "k"}}, true)
	if s3.Reusable("x.txt", "k") {
		t.Error("entry without digest reported reusable")
	}
}

func mustWriter(t *testing.T) *Writer {
	t.Helper()
	w, err := NewWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestSinkMissingFileAndCorruptIntegrityEntry(t *testing.T) {
	oldRoot := t.TempDir()
	writeOldFile(t, oldRoot, "y.txt", "old")
	nw, _ := NewWriter(t.TempDir())
	s := NewSink(nw, oldRoot, map[string]Entry{}, true)
	if s.Reusable("y.txt", "k") {
		t.Error("missing manifest entry reported reusable")
	}
	// Missing old file with matching manifest entry must rerender.
	if err := os.Remove(filepath.Join(oldRoot, "y.txt")); err != nil {
		t.Fatal(err)
	}
	// Recreate entry data mismatch first.
	writeOldFile(t, oldRoot, "y.txt", "old")
	ent := entryFor(t, oldRoot, "y.txt", "k")
	ent.SHA256 = strings.Repeat("0", 64)
	s2 := NewSink(mustWriter(t), oldRoot, map[string]Entry{"y.txt": ent}, true)
	if s2.Reusable("y.txt", "k") {
		t.Error("bad digest reported reusable")
	}
	ent = entryFor(t, oldRoot, "y.txt", "k")
	if err := os.Remove(filepath.Join(oldRoot, "y.txt")); err != nil {
		t.Fatal(err)
	}
	s3 := NewSink(mustWriter(t), oldRoot, map[string]Entry{"y.txt": ent}, true)
	if s3.Reusable("y.txt", "k") {
		t.Error("missing old file reported reusable")
	}
	called := false
	if err := s3.Render("y.txt", "k", func() ([]byte, error) { called = true; return []byte("fresh"), nil }); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Error("cache miss did not render")
	}
	ents := s3.Entries()
	if ents["y.txt"].Key != "k" || ents["y.txt"].SHA256 != contentDigest([]byte("fresh")) || ents["y.txt"].Size != 5 {
		t.Errorf("new manifest entry wrong: %+v", ents["y.txt"])
	}
}

func TestSinkRenderToStreamingIntegrity(t *testing.T) {
	root := t.TempDir()
	w, err := NewWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSink(w, "", nil, false)
	payload := "streamed archive bytes\n"
	if err := s.RenderTo("a.bin", "key", func(w io.Writer) error {
		_, err := w.Write([]byte(payload))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	ent := s.Entries()["a.bin"]
	if ent.Key != "key" || ent.SHA256 != contentDigest([]byte(payload)) || ent.Size != int64(len(payload)) {
		t.Errorf("stream entry = %+v", ent)
	}
	// Reuse streamed file with matching entry.
	newRoot := t.TempDir()
	nw, _ := NewWriter(newRoot)
	s2 := NewSink(nw, root, map[string]Entry{"a.bin": ent}, true)
	called := false
	if err := s2.RenderTo("a.bin", "key", func(w io.Writer) error {
		called = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Error("stream callback called on cache hit")
	}
	b, _ := os.ReadFile(filepath.Join(newRoot, "a.bin"))
	if string(b) != payload {
		t.Errorf("copied stream = %q", b)
	}
}

func TestSinkSymlinkOldOutputNeverFollowed(t *testing.T) {
	oldRoot := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(oldRoot, "linked")); err == nil {
		nw, _ := NewWriter(t.TempDir())
		ent := Entry{Key: "k", SHA256: contentDigest([]byte("secret")), Size: 6}
		s := NewSink(nw, oldRoot, map[string]Entry{"linked/secret.txt": ent}, true)
		if s.Reusable("linked/secret.txt", "k") {
			t.Error("old output symlink directory reported reusable")
		}
		if err := s.Writer.CopyFile(oldRoot, "linked/secret.txt"); err == nil {
			t.Error("copied file through old output symlink")
		}
	}
}

func TestTransactionPublishRebuildAndFailurePreservation(t *testing.T) {
	parent := t.TempDir()
	out := filepath.Join(parent, "site")
	ctx := context.Background()

	build := func(content string, abort bool) error {
		tx, err := Begin(out)
		if err != nil {
			return err
		}
		defer func() {
			if !tx.committed {
				tx.Abort()
			}
		}()
		if err := tx.Writer.WriteString("index.html", `<meta name="generator" content="stativ">`+content); err != nil {
			return err
		}
		if err := tx.Writer.WriteString("old.txt", "old"); err != nil {
			return err
		}
		if abort {
			return os.ErrClosed
		}
		entries := map[string]Entry{
			"index.html": entryFor(t, tx.Stage, "index.html", "index:"+content),
			"old.txt":    entryFor(t, tx.Stage, "old.txt", "old"),
		}
		return tx.Commit(ctx, &Manifest{Entries: entries})
	}
	if err := build("one", false); err != nil {
		t.Fatal(err)
	}
	// Successful rebuild must replace and remove stale files.
	tx, err := Begin(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Writer.WriteString("index.html", `<meta name="generator" content="stativ">two`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx, &Manifest{Entries: map[string]Entry{
		"index.html": entryFor(t, tx.Stage, "index.html", "index:two"),
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "old.txt")); !os.IsNotExist(err) {
		t.Error("stale generated file survived rebuild")
	}
	b, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if !strings.Contains(string(b), "two") {
		t.Errorf("new content missing: %s", b)
	}
	// Failed generation before publication preserves previous output.
	if err := build("bad", true); err == nil {
		t.Fatal("expected simulated failure")
	}
	b, _ = os.ReadFile(filepath.Join(out, "index.html"))
	if !strings.Contains(string(b), "two") {
		t.Errorf("failed build damaged output: %s", b)
	}
	// Unrelated non-empty output directory must be refused untouched.
	unrelated := filepath.Join(parent, "unrelated")
	if err := os.MkdirAll(unrelated, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unrelated, "keep.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Begin(unrelated); err == nil {
		t.Error("unrelated output directory accepted")
	}
	b, _ = os.ReadFile(filepath.Join(unrelated, "keep.txt"))
	if string(b) != "mine" {
		t.Error("unrelated file changed")
	}
	// Symlink output is rejected.
	link := filepath.Join(parent, "link-out")
	if err := os.Symlink(out, link); err == nil {
		if _, err := Begin(link); err == nil {
			t.Error("symlink output accepted")
		}
	}
	// Empty existing directory is accepted.
	empty := filepath.Join(parent, "empty-out")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := buildAt(t, empty, "empty-ok"); err != nil {
		t.Errorf("empty output destination rejected: %v", err)
	}
}

func buildAt(t *testing.T, out, content string) error {
	t.Helper()
	tx, err := Begin(out)
	if err != nil {
		return err
	}
	defer func() {
		if !tx.committed {
			tx.Abort()
		}
	}()
	if err := tx.Writer.WriteString("index.html", `<meta name="generator" content="stativ">`+content); err != nil {
		return err
	}
	return tx.Commit(context.Background(), &Manifest{Entries: map[string]Entry{
		"index.html": entryFor(t, tx.Stage, "index.html", "index"),
	}})
}

func TestTransactionCancelDuringPublicationRollsBack(t *testing.T) {
	parent := t.TempDir()
	out := filepath.Join(parent, "site")
	if err := buildAt(t, out, "previous"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(out, "index.html"))
	ctx, cancel := context.WithCancel(context.Background())
	tx, err := Begin(out)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Abort()
	if err := tx.Writer.WriteString("index.html", `<meta name="generator" content="stativ">replacement`); err != nil {
		t.Fatal(err)
	}
	// Cancel immediately after the old output is moved aside, during publication.
	tx.renameFn = func(oldpath, newpath string) error {
		err := os.Rename(oldpath, newpath)
		if oldpath == tx.Out {
			cancel()
		}
		return err
	}
	err = tx.Commit(ctx, &Manifest{Entries: map[string]Entry{
		"index.html": entryFor(t, tx.Stage, "index.html", "replacement"),
	}})
	if err == nil {
		t.Fatal("cancelled publication succeeded")
	}
	after, readErr := os.ReadFile(filepath.Join(out, "index.html"))
	if readErr != nil || string(after) != string(before) {
		t.Errorf("previous output not restored after cancellation: %v %q", readErr, after)
	}
	tx.Abort()
}

func TestTransactionFailureDuringSiteRenamePreservesPrevious(t *testing.T) {
	parent := t.TempDir()
	out := filepath.Join(parent, "site")
	if err := buildAt(t, out, "previous"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(out, "index.html"))
	beforeManifest, _ := os.ReadFile(out + ".stativ-manifest.json")
	tx, err := Begin(out)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Abort()
	if err := tx.Writer.WriteString("index.html", `<meta name="generator" content="stativ">replacement`); err != nil {
		t.Fatal(err)
	}
	failed := false
	tx.renameFn = func(oldpath, newpath string) error {
		if newpath == tx.Out && !failed {
			failed = true
			return errors.New("simulated publish failure")
		}
		return os.Rename(oldpath, newpath)
	}
	if err := tx.Commit(context.Background(), &Manifest{Entries: map[string]Entry{
		"index.html": entryFor(t, tx.Stage, "index.html", "replacement"),
	}}); err == nil {
		t.Fatal("publish failure was not returned")
	}
	tx.Abort()
	after, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if string(after) != string(before) {
		t.Error("previous output changed after rename failure")
	}
	afterManifest, _ := os.ReadFile(out + ".stativ-manifest.json")
	if string(afterManifest) != string(beforeManifest) {
		t.Error("previous manifest changed after rename failure")
	}
	// No staging/backup/lock artifacts should remain.
	assertNoArtifacts(t, parent, "site")
}

func TestTransactionFailureDuringManifestPublishRollsBack(t *testing.T) {
	parent := t.TempDir()
	out := filepath.Join(parent, "site")
	if err := buildAt(t, out, "previous"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(out, "index.html"))
	beforeManifest, _ := os.ReadFile(out + ".stativ-manifest.json")
	tx, err := Begin(out)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Abort()
	if err := tx.Writer.WriteString("index.html", `<meta name="generator" content="stativ">replacement`); err != nil {
		t.Fatal(err)
	}
	failed := false
	tx.renameFn = func(oldpath, newpath string) error {
		if newpath == tx.ManifestPath && !failed {
			failed = true
			return errors.New("simulated manifest rename failure")
		}
		return os.Rename(oldpath, newpath)
	}
	if err := tx.Commit(context.Background(), &Manifest{Entries: map[string]Entry{
		"index.html": entryFor(t, tx.Stage, "index.html", "replacement"),
	}}); err == nil {
		t.Fatal("manifest failure was not returned")
	}
	tx.Abort()
	after, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if string(after) != string(before) {
		t.Error("previous output not rolled back after manifest failure")
	}
	afterManifest, _ := os.ReadFile(out + ".stativ-manifest.json")
	if string(afterManifest) != string(beforeManifest) {
		t.Error("previous manifest not restored after manifest failure")
	}
	assertNoArtifacts(t, parent, "site")
}

func TestTransactionManifestWriteFailurePreservesOutput(t *testing.T) {
	parent := t.TempDir()
	out := filepath.Join(parent, "site")
	if err := buildAt(t, out, "previous"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(out, "index.html"))
	tx, err := Begin(out)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Abort()
	if err := tx.Writer.WriteString("index.html", `<meta name="generator" content="stativ">new`); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0o555); err != nil {
		t.Skipf("cannot make directory readonly: %v", err)
	}
	defer os.Chmod(parent, 0o755)
	err = tx.Commit(context.Background(), &Manifest{Entries: map[string]Entry{
		"index.html": entryFor(t, tx.Stage, "index.html", "new"),
	}})
	os.Chmod(parent, 0o755)
	if err == nil {
		// Root can bypass mode bits; only treat as failure if not root.
		if os.Geteuid() != 0 {
			t.Fatal("manifest write failure not returned")
		}
	}
	after, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if string(after) != string(before) {
		t.Error("output changed after manifest write failure")
	}
}

func assertNoArtifacts(t *testing.T, parent, base string) {
	t.Helper()
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if strings.Contains(name, "."+base+".stativ-tmp-") ||
			strings.Contains(name, "."+base+".stativ-old-") ||
			name == "."+base+".stativ.lock" ||
			strings.Contains(name, "."+base+".stativ-manifest-tmp-") {
			t.Errorf("leftover transaction artifact: %s", name)
		}
	}
}

func TestLockContentionStaleRecoveryAndCleanup(t *testing.T) {
	parent := t.TempDir()
	out := filepath.Join(parent, "site")
	lock := filepath.Join(parent, ".site.stativ.lock")
	// Stale dead PID is recovered.
	if err := os.WriteFile(lock, []byte("99999999\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tx, err := Begin(out)
	if err != nil {
		t.Fatalf("stale lock not recovered: %v", err)
	}
	// While lock held, another Begin must fail.
	if _, err := Begin(out); err == nil {
		t.Error("concurrent Begin succeeded")
	}
	// Finite lock content that is malformed must be refused, not deleted.
	tx.Abort()
	if err := os.WriteFile(lock, []byte("not-a-pid\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Begin(out); err == nil {
		t.Error("malformed lock accepted")
	}
	_ = os.Remove(lock)
	// A live PID lock (current process) must block.
	if err := os.WriteFile(lock, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Begin(out); err == nil {
		t.Error("live lock accepted")
	}
	_ = os.Remove(lock)
	// Stale lock created by an interrupted build is removed on next Begin.
	tx2, err := Begin(out)
	if err != nil {
		t.Fatal(err)
	}
	tx2.Abort()
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Error("lock not removed on Abort")
	}
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestRecoveryRestoresInterruptedPublish(t *testing.T) {
	parent := t.TempDir()
	out := filepath.Join(parent, "site")
	backup := filepath.Join(parent, ".site.stativ-old-20000101000000.000000000")
	if err := os.MkdirAll(backup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup, "index.html"), []byte(`<meta name="generator" content="stativ">previous`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Stale temporary staging dir should be cleaned up.
	tmp := filepath.Join(parent, ".site.stativ-tmp-stale")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "junk"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	tx, err := Begin(out)
	if err != nil {
		t.Fatalf("recovery failed: %v", err)
	}
	tx.Abort()
	b, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil || !strings.Contains(string(b), "previous") {
		t.Errorf("backup not restored: %v %q", err, b)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Error("stale staging dir not cleaned")
	}
}

func TestManifestRoundTripVersionAndCorruption(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "site.stativ-manifest.json")
	if m, err := LoadManifest(path); err != nil || m != nil {
		t.Errorf("missing manifest = %v, %v", m, err)
	}
	tx, err := Begin(filepath.Join(dir, "site"))
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Writer.WriteString("index.html", `<meta name="generator" content="stativ">`); err != nil {
		t.Fatal(err)
	}
	ent := entryFor(t, tx.Stage, "index.html", "k")
	if err := tx.Commit(context.Background(), &Manifest{Entries: map[string]Entry{"index.html": ent}}); err != nil {
		t.Fatal(err)
	}
	m, err := LoadManifest(tx.ManifestPath)
	if err != nil || m == nil || m.Entries["index.html"] != ent {
		t.Fatalf("manifest = %+v, %v", m, err)
	}
	if m.Version != ManifestVersion || m.Generator != "stativ" {
		t.Errorf("manifest metadata = %+v", m)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadManifest(path); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Errorf("corrupt manifest error = %v", err)
	}
	// Version mismatch is an error.
	versionMismatch := `{"version":` + itoaSimple(ManifestVersion+99) + `,"generator":"stativ","entries":{}}`
	if err := os.WriteFile(path, []byte(versionMismatch), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadManifest(path); err == nil || !strings.Contains(err.Error(), "unsupported manifest version") {
		t.Errorf("version mismatch error = %v", err)
	}
	// Wrong generator is an error.
	if err := os.WriteFile(path, []byte(`{"version":2,"generator":"other","entries":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadManifest(path); err == nil {
		t.Error("foreign manifest accepted")
	}
	if err := ValidateDestination(filepath.Join(dir, "site")); err != nil {
		t.Errorf("generated output rejected: %v", err)
	}
}

func TestWriterAdditionalSafetyAndCopyPaths(t *testing.T) {
	// NewWriter rejects missing root, file root and symlink root.
	if _, err := NewWriter(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("NewWriter accepted missing root")
	}
	fileRoot := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(fileRoot, []byte("x"), 0o644)
	if _, err := NewWriter(fileRoot); err == nil {
		t.Error("NewWriter accepted regular file root")
	}
	realRoot := t.TempDir()
	linkRoot := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(realRoot, linkRoot); err == nil {
		if _, err := NewWriter(linkRoot); err == nil {
			t.Error("NewWriter accepted symlink root")
		}
	}
	root := t.TempDir()
	w, err := NewWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	if w.Root() == "" {
		t.Error("Root is empty")
	}
	// WriteFile failure when the target path already exists (not marked seen).
	existing := filepath.Join(root, "exists.txt")
	if err := os.WriteFile(existing, []byte("preexisting"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteFile("exists.txt", []byte("new")); err == nil {
		t.Error("WriteFile overwrote an existing file")
	}
	// Create failure when path already exists.
	if _, err := w.Create("exists.txt"); err == nil {
		t.Error("Create overwrote an existing file")
	}
	// Create on a path whose parent is a regular file.
	if err := os.WriteFile(filepath.Join(root, "regular"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Create("regular/child"); err == nil {
		t.Error("Create through regular file component succeeded")
	}
	// CopyFile edge cases.
	oldRoot := t.TempDir()
	writeOldFile(t, oldRoot, "dir/file.txt", "data")
	if err := w.CopyFile(oldRoot, "dir/file.txt"); err != nil {
		t.Errorf("CopyFile valid: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "dir/file.txt")); err != nil {
		t.Error("copied file missing")
	}
	if err := w.CopyFile(oldRoot, "missing.txt"); err == nil {
		t.Error("CopyFile missing accepted")
	}
	if err := w.CopyFile(filepath.Join(oldRoot, "missing-root"), "dir/file.txt"); err == nil {
		t.Error("CopyFile missing old root accepted")
	}
	// CopyFile must reject an old symlink root.
	oldLink := filepath.Join(t.TempDir(), "oldlink")
	if err := os.Symlink(oldRoot, oldLink); err == nil {
		if err := w.CopyFile(oldLink, "dir/file.txt"); err == nil {
			t.Error("CopyFile accepted symlink old root")
		}
	}
	// CopyFile rejects a directory as the source file.
	if err := w.CopyFile(oldRoot, "dir"); err == nil {
		t.Error("CopyFile accepted directory source")
	}
}

func TestSinkStreamErrorsAndFallbacks(t *testing.T) {
	root := t.TempDir()
	w, _ := NewWriter(root)
	s := NewSink(w, "", nil, false)
	if err := s.RenderTo("fail.bin", "k", func(io.Writer) error { return errors.New("boom") }); err == nil {
		t.Error("RenderTo callback error not returned")
	}
	if _, ok := s.Entries()["fail.bin"]; ok {
		t.Error("failed stream recorded manifest entry")
	}
	if err := s.Render("renderfail.txt", "k", func() ([]byte, error) { return nil, errors.New("boom") }); err == nil {
		t.Error("Render callback error not returned")
	}
	if _, ok := s.Entries()["renderfail.txt"]; ok {
		t.Error("failed render recorded manifest entry")
	}
	if err := s.Render("ok.txt", "k", func() ([]byte, error) { return []byte("ok"), nil }); err != nil {
		t.Fatal(err)
	}
	if s.Rendered() != 1 || s.Reused() != 0 {
		t.Errorf("stats = rendered %d reused %d", s.Rendered(), s.Reused())
	}
	// Render on a duplicate path fails without corrupting counters.
	if err := s.Render("ok.txt", "k", func() ([]byte, error) { return []byte("ok"), nil }); err == nil {
		t.Error("duplicate render succeeded")
	}
}

func TestBeginRejectsRootAndCommitInactive(t *testing.T) {
	if _, err := Begin(string(filepath.Separator)); err == nil {
		t.Error("Begin accepted filesystem root")
	}
	if err := (&Transaction{}).Commit(context.Background(), &Manifest{}); err == nil {
		t.Error("Commit on inactive transaction succeeded")
	}
	tx := &Transaction{}
	tx.Abort() // must be safe on an unopened transaction
}

func TestRecoveryPreservesUnrelatedPrefixedDirectory(t *testing.T) {
	parent := t.TempDir()
	out := filepath.Join(parent, "site")
	// A user directory whose name happens to share the static prefix but lacks
	// the generator marker must not be deleted.
	unrelated := filepath.Join(parent, ".site.stativ-old-userdata")
	if err := os.MkdirAll(unrelated, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unrelated, "keep.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	tx, err := Begin(out)
	if err != nil {
		t.Fatal(err)
	}
	tx.Abort()
	if b, err := os.ReadFile(filepath.Join(unrelated, "keep.txt")); err != nil || string(b) != "mine" {
		t.Errorf("unrelated prefixed directory was modified: %v %q", err, b)
	}
}

func TestAbortAfterCommitAndManifestPath(t *testing.T) {
	out := filepath.Join(t.TempDir(), "site")
	mp, err := ManifestPath(out)
	if err != nil || mp != out+".stativ-manifest.json" {
		t.Errorf("ManifestPath = %q, %v", mp, err)
	}
	tx, err := Begin(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Writer.WriteString("index.html", `<meta name="generator" content="stativ">`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(context.Background(), &Manifest{Entries: map[string]Entry{}}); err != nil {
		t.Fatal(err)
	}
	tx.Abort() // no-op after commit, must not remove published output
	if _, err := os.Stat(filepath.Join(out, "index.html")); err != nil {
		t.Error("Abort after commit removed published output")
	}
}

func TestValidateDestinationCases(t *testing.T) {
	dir := t.TempDir()
	if err := ValidateDestination(filepath.Join(dir, "missing")); err != nil {
		t.Errorf("missing destination rejected: %v", err)
	}
	empty := filepath.Join(dir, "empty")
	_ = os.MkdirAll(empty, 0o755)
	if err := ValidateDestination(empty); err != nil {
		t.Errorf("empty destination rejected: %v", err)
	}
	unrelated := filepath.Join(dir, "unrelated")
	_ = os.MkdirAll(unrelated, 0o755)
	_ = os.WriteFile(filepath.Join(unrelated, "keep"), []byte("x"), 0o644)
	if err := ValidateDestination(unrelated); err == nil {
		t.Error("unrelated destination accepted")
	}
	gen := filepath.Join(dir, "gen")
	_ = os.MkdirAll(gen, 0o755)
	_ = os.WriteFile(filepath.Join(gen, "index.html"), []byte(`<meta name="generator" content="stativ">`), 0o644)
	if err := ValidateDestination(gen); err != nil {
		t.Errorf("generated destination rejected: %v", err)
	}
	file := filepath.Join(dir, "file")
	_ = os.WriteFile(file, []byte("x"), 0o644)
	if err := ValidateDestination(file); err == nil {
		t.Error("file destination accepted")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(gen, link); err == nil {
		if err := ValidateDestination(link); err == nil {
			t.Error("symlink destination accepted")
		}
	}
}
