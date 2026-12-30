package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// makeFastRepo creates a deterministic repository through git fast-import.
// It is used for large-history lifecycle regression fixtures where thousands
// of ordinary git commit invocations would be excessively slow.
func makeFastRepo(t *testing.T, dir string, files, commits int, withReadme bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init", "-q", "-b", "main")
	var stream bytes.Buffer
	writeData := func(s string) {
		fmt.Fprintf(&stream, "data %d\n%s", len(s), s)
		if !strings.HasSuffix(s, "\n") {
			stream.WriteByte('\n')
		}
	}
	baseTime := int64(1704164645)
	stream.WriteString("commit refs/heads/main\n")
	stream.WriteString("mark :1\n")
	fmt.Fprintf(&stream, "author Bench Author <bench@example.invalid> %d +0000\n", baseTime)
	fmt.Fprintf(&stream, "committer Bench Author <bench@example.invalid> %d +0000\n", baseTime)
	writeData("initial\n")
	for i := 0; i < files; i++ {
		name := fmt.Sprintf("dir%02d/file%05d.go", i%20, i)
		body := fmt.Sprintf("package main\n\nfunc F%d() int { return %d }\n", i, i)
		fmt.Fprintf(&stream, "M 100644 inline %s\n", name)
		writeData(body)
	}
	if withReadme {
		stream.WriteString("M 100644 inline README.md\n")
		writeData("# Fast synthetic repository\n\nGenerated with fast-import.\n")
	}
	last := 1
	for c := 2; c <= commits; c++ {
		stream.WriteString("commit refs/heads/main\n")
		fmt.Fprintf(&stream, "mark :%d\n", c)
		ts := baseTime + int64(c)
		fmt.Fprintf(&stream, "author Bench Author <bench@example.invalid> %d +0000\n", ts)
		fmt.Fprintf(&stream, "committer Bench Author <bench@example.invalid> %d +0000\n", ts)
		writeData(fmt.Sprintf("history commit %d\n", c))
		fmt.Fprintf(&stream, "from :%d\n", last)
		name := "dir00/file00000.go"
		fmt.Fprintf(&stream, "M 100644 inline %s\n", name)
		writeData(fmt.Sprintf("package main\n\n// change %d\nfunc F0() int { return %d }\n", c, c))
		last = c
	}
	cmd := exec.Command("git", "-C", dir, "fast-import", "--quiet")
	cmd.Stdin = &stream
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git fast-import: %v\n%s", err, out)
	}
}

func makeSmallFixtureRepo(t *testing.T, root, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	initRepo(t, dir)
	for p, body := range files {
		writeFile(t, dir, p, body)
	}
	commit(t, dir, "fixture "+name)
	return dir
}

func requireCleanBuild(t *testing.T, args ...string) string {
	t.Helper()
	code, stdout, stderr := runCLI(t, append(args, "--quiet")...)
	if code != 0 {
		t.Fatalf("build failed (%d): %s %s", code, stdout, stderr)
	}
	return stderr
}

func TestBatchLifecycleSmallFixturesRepeated(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	fixtures := []struct {
		name  string
		files map[string]string
	}{
		{"one-file-no-readme", map[string]string{"only.txt": "one\n"}},
		{"multiple-files-no-readme", map[string]string{"a.txt": "a\n", "b.txt": "b\n", "c.md": "# c\n"}},
		{"binary-only", map[string]string{"blob.bin": "\x00\x01\x02\x03"}},
		{"empty-file-only", map[string]string{"empty.txt": ""}},
		{"nested-only", map[string]string{"a/b/c/deep.txt": "deep\n"}},
		{"license-no-readme", map[string]string{"LICENSE": "MIT License\nPermission is hereby granted, free of charge, to any person\n", "main.go": "package main\n"}},
		{"with-readme", map[string]string{"README.md": "# Readme\n\nHello.\n", "main.go": "package main\n"}},
	}
	for _, fx := range fixtures {
		fx := fx
		t.Run(fx.name, func(t *testing.T) {
			repo := makeSmallFixtureRepo(t, root, fx.name, fx.files)
			out := filepath.Join(root, "out-"+fx.name)
			for i := 0; i < 30; i++ {
				code, stdout, stderr := runCLI(t, repo, "-out", out, "--quiet")
				if code != 0 {
					t.Fatalf("iteration %d failed (%d): %s %s", i, code, stdout, stderr)
				}
				if strings.Contains(stderr, "close git reader") || strings.Contains(stderr, "signal: killed") {
					t.Fatalf("iteration %d lifecycle failure: %s", i, stderr)
				}
			}
		})
	}
}

func TestBatchLifecycleLargeHistoryNoReadme(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	repo := filepath.Join(root, "large")
	makeFastRepo(t, repo, 500, 5000, false)
	out := filepath.Join(root, "out")
	for i := 0; i < 2; i++ {
		start := time.Now()
		code, stdout, stderr := runCLI(t, repo, "-out", out, "--quiet")
		if code != 0 {
			t.Fatalf("large history build %d failed (%d): %s %s", i, code, stdout, stderr)
		}
		if strings.Contains(stderr, "close git reader") || strings.Contains(stderr, "signal: killed") {
			t.Fatalf("large history build %d lifecycle failure: %s", i, stderr)
		}
		t.Logf("500 files / 5000 commits iteration %d: %v", i, time.Since(start))
	}
	// Incremental rebuild also exercises lifecycle + partial blob reuse.
	code, stdout, stderr := runCLI(t, repo, "-out", out, "--incremental")
	if code != 0 {
		t.Fatalf("large history incremental failed: %s %s", stdout, stderr)
	}
	if strings.Contains(stderr, "close git reader") || strings.Contains(stderr, "signal: killed") {
		t.Fatalf("large history incremental lifecycle failure: %s", stderr)
	}
}

func TestBatchLifecycleMultipleBranchesNoReadme(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	repo := makeSmallFixtureRepo(t, root, "multibranch", map[string]string{"a.txt": "main\n"})
	gitRun(t, repo, "checkout", "-q", "-b", "feature/one")
	writeFile(t, repo, "feature.txt", "feature one\n")
	commit(t, repo, "feature one")
	gitRun(t, repo, "checkout", "-q", "main")
	out := filepath.Join(root, "out")
	for i := 0; i < 30; i++ {
		code, stdout, stderr := runCLI(t, repo, "-out", out, "--quiet", "--extra-branches", "feature/one", "--jobs", "4")
		if code != 0 {
			t.Fatalf("iteration %d failed (%d): %s %s", i, code, stdout, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "multibranch/tree/feature%2Fone/index.html")); err != nil {
		t.Errorf("extra branch output missing: %v", err)
	}
}

func TestBatchLifecycleConcurrentRepositoriesAndJobs(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	specs := map[string]map[string]string{
		"no-readme":      {"only.txt": "one\n"},
		"with-readme":    {"README.md": "# R\n\nBody\n", "main.go": "package main\n"},
		"binary":         {"data.bin": "\x00\x01\x02"},
		"license":        {"LICENSE": "Apache License\nVersion 2.0\n"},
		"nested":         {"a/b/c/file.txt": "nested\n"},
		"partial-readme": {"README.md": "# Partial\n", "a.txt": "a\n"},
	}
	var tsv strings.Builder
	for name, files := range specs {
		dir := makeSmallFixtureRepo(t, root, name, files)
		fmt.Fprintf(&tsv, "%s\t%s\t%s\n", name, dir, name)
	}
	tsvPath := filepath.Join(root, "repos.tsv")
	if err := os.WriteFile(tsvPath, []byte(tsv.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	for i := 0; i < 10; i++ {
		code, stdout, stderr := runCLI(t, "-repos", tsvPath, "-out", out, "--jobs", "4", "--quiet")
		if code != 0 {
			t.Fatalf("concurrent iteration %d failed (%d): %s %s", i, code, stdout, stderr)
		}
	}
	// Explicit jobs=1 loop on a no-README repository.
	one := filepath.Join(root, "no-readme")
	outOne := filepath.Join(root, "out-one")
	for i := 0; i < 30; i++ {
		code, stdout, stderr := runCLI(t, one, "-out", outOne, "--jobs", "1", "--quiet")
		if code != 0 {
			t.Fatalf("jobs=1 iteration %d failed (%d): %s %s", i, code, stdout, stderr)
		}
	}
}

func TestBatchLifecycleIncrementalPartiallyReusedBlobs(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	repo := filepath.Join(root, "inc")
	files := map[string]string{}
	for i := 0; i < 8; i++ {
		files[fmt.Sprintf("dir%d/file%d.txt", i%3, i)] = fmt.Sprintf("content %d\n", i)
	}
	initRepo(t, repo)
	for p, body := range files {
		writeFile(t, repo, p, body)
	}
	commit(t, repo, "initial")
	out := filepath.Join(root, "out")
	requireCleanBuild(t, repo, "-out", out, "--incremental")
	writeFile(t, repo, "dir0/file0.txt", "content 0 changed\n")
	commit(t, repo, "change one file")
	code, stdout, stderr := runCLI(t, repo, "-out", out, "--incremental")
	if code != 0 {
		t.Fatalf("incremental failed: %s %s", stdout, stderr)
	}
	m := regexp.MustCompile(`incremental: reused (\d+) of (\d+)`).FindStringSubmatch(stdout)
	if len(m) != 3 {
		t.Fatalf("incremental summary missing reuse counts: %s", stdout)
	}
	var reused, total int
	fmt.Sscanf(m[1], "%d", &reused)
	fmt.Sscanf(m[2], "%d", &total)
	if reused == 0 || reused >= total {
		t.Errorf("expected partial reuse (0 < reused < total), got %d of %d", reused, total)
	}
}

func TestBatchLifecycleCancellationDuringGeneration(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	repo := filepath.Join(root, "cancel")
	makeFastRepo(t, repo, 800, 50, false)
	out := filepath.Join(root, "out")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	var stdout, stderr bytes.Buffer
	go func() {
		done <- Run(ctx, []string{repo, "-out", out, "--quiet"}, &stdout, &stderr, testInfo())
	}()
	time.Sleep(15 * time.Millisecond)
	cancel()
	select {
	case code := <-done:
		if code != 130 && code != 0 {
			t.Fatalf("unexpected exit code after cancellation: %d stderr=%s", code, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled generation did not terminate promptly")
	}
	// Staging artifacts must be cleaned up; previous output (none) untouched.
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".stativ-tmp-") {
			t.Errorf("staging directory left behind after cancellation: %s", e.Name())
		}
	}
	// A subsequent clean build must succeed (no leaked repo/batch state).
	requireCleanBuild(t, repo, "-out", out)
}
