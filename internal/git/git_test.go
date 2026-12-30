package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolateGit(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test Author")
	t.Setenv("GIT_AUTHOR_EMAIL", "author@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Test Committer")
	t.Setenv("GIT_COMMITTER_EMAIL", "committer@example.invalid")
	t.Setenv("GIT_AUTHOR_DATE", "2024-01-02T03:04:05+02:00")
	t.Setenv("GIT_COMMITTER_DATE", "2024-01-02T03:04:05+02:00")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
}

func gitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test Author", "GIT_AUTHOR_EMAIL=author@example.invalid", "GIT_COMMITTER_NAME=Test Committer", "GIT_COMMITTER_EMAIL=committer@example.invalid")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeRepoFile(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func initRepo(t *testing.T) string {
	t.Helper()
	isolateGit(t)
	dir := t.TempDir()
	gitCmd(t, dir, "init", "-q", "-b", "main")
	return dir
}

func commitAll(t *testing.T, dir, msg string) string {
	t.Helper()
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", msg)
	return gitCmd(t, dir, "rev-parse", "HEAD")
}

func TestParseHunkHeaderAndRanges(t *testing.T) {
	cases := []struct {
		in, hs                 string
		oldS, oldC, newS, newC int
		ok                     bool
	}{
		{"@@ -15,8 +17,9 @@ func x", "", 15, 8, 17, 9, true},
		{"@@ -1 +1 @@", "", 1, 1, 1, 1, true},
		{"@@ -0,0 +1,2 @@", "", 0, 0, 1, 2, true},
		{"@@ -1,2 +0,0 @@", "", 1, 2, 0, 0, true},
		{"not a hunk", "", 0, 0, 0, 0, false},
		{"@@ -x +1 @@", "", 0, 0, 0, 0, false},
		{"@@ -9999999999 +1 @@", "", 0, 0, 0, 0, false},
	}
	for _, c := range cases {
		os, oc, ns, nc, ok := ParseHunkHeader(c.in)
		_ = c.hs
		if ok != c.ok || os != c.oldS || oc != c.oldC || ns != c.newS || nc != c.newC {
			t.Errorf("ParseHunkHeader(%q) = %d,%d,%d,%d,%v", c.in, os, oc, ns, nc, ok)
		}
	}
}

func TestParsePatchRich(t *testing.T) {
	patch := `diff --git a/hello world.txt b/hello world.txt
new file mode 100644
index 0000000..1111111
--- /dev/null
+++ b/hello world.txt
@@ -0,0 +1,2 @@
+hello
+world
\ No newline at end of file
diff --git a/empty.txt b/empty.txt
new file mode 100644
index 0000000..e69de29
diff --git a/gone.txt b/gone.txt
deleted file mode 100644
index e69de29..0000000
diff --git a/run.sh b/run.sh
old mode 100644
new mode 100755
diff --git a/old name.go b/new name.go
similarity index 80%
rename from old name.go
rename to new name.go
index 1111111..2222222 100644
--- a/old name.go
+++ b/new name.go
@@ -10,3 +10,3 @@ func x() {
 a
-b
+c
 d
diff --git "a/tab\tname.bin" "b/tab\tname.bin"
index 1111111..2222222 100644
Binary files "a/tab\tname.bin" and "b/tab\tname.bin" differ
diff --git a/copy.go b/copy.go
similarity index 100%
copy from copy.go
copy to copied.go
diff --git "a/\303\274n\303\257.md" "b/\303\274n\303\257.md"
new file mode 100644
index 0000000..3333333
--- /dev/null
+++ "b/\303\274n\303\257.md"
@@ -0,0 +1 @@
+text
diff --git a/mod.go b/mod.go
--- a/mod.go
+++ b/mod.go
@@ -1,2 +1,2 @@
 package main
-x
+y
diff --git a/empty-new.txt b/empty-new.txt
new file mode 100644
index 0000000..e69de29
`
	files := ParsePatch(patch)
	if len(files) != 10 {
		t.Fatalf("got %d files: %+v", len(files), files)
	}
	if files[0].Path != "hello world.txt" || files[0].Status != "added" || files[0].Adds != 2 {
		t.Errorf("file0 = %+v", files[0])
	}
	if files[0].Hunks[0].Lines[0].New != 1 || files[0].Hunks[0].Lines[1].Text != "world" {
		t.Errorf("file0 lines = %+v", files[0].Hunks[0].Lines)
	}
	if files[1].Path != "empty.txt" || files[1].Status != "added" || len(files[1].Hunks) != 0 {
		t.Errorf("empty add = %+v", files[1])
	}
	if files[2].Path != "gone.txt" || files[2].Status != "deleted" {
		t.Errorf("empty delete = %+v", files[2])
	}
	if !files[3].ModeOnly || files[3].OldMode != "100644" || files[3].NewMode != "100755" {
		t.Errorf("mode only = %+v", files[3])
	}
	ren := files[4]
	if ren.Path != "new name.go" || ren.OldPath != "old name.go" || !ren.Renamed || ren.Adds != 1 || ren.Dels != 1 {
		t.Errorf("rename = %+v", ren)
	}
	lines := ren.Hunks[0].Lines
	if lines[0].Old != 10 || lines[0].New != 10 || lines[1].Old != 11 || lines[1].New != 0 || lines[2].New != 11 {
		t.Errorf("rename line numbers = %+v", lines)
	}
	if !files[5].Binary || files[5].Path != "tab\tname.bin" {
		t.Errorf("binary = %+v", files[5])
	}
	if !files[6].Copied || files[6].Path != "copied.go" || files[6].OldPath != "copy.go" {
		t.Errorf("copy = %+v", files[6])
	}
	if files[7].Path != "ünï.md" {
		t.Errorf("quoted unicode = %+v", files[7])
	}
	if files[8].Path != "mod.go" || files[8].Adds != 1 || files[8].Dels != 1 {
		t.Errorf("modified = %+v", files[8])
	}
	if files[9].Path != "empty-new.txt" || files[9].Status != "added" {
		t.Errorf("empty add 2 = %+v", files[9])
	}
}

func TestParsePatchBinaryWithSpacesAndMissingNewline(t *testing.T) {
	patch := `diff --git a/bin file.bin b/bin file.bin
index 1111111..2222222 100644
Binary files a/bin file.bin and b/bin file.bin differ
diff --git a/new bin.bin b/new bin.bin
new file mode 100644
index 0000000..4444444
Binary files /dev/null and b/new bin.bin differ
diff --git a/del bin.bin b/del bin.bin
deleted file mode 100644
index 4444444..0000000
Binary files a/del bin.bin and /dev/null differ
`
	files := ParsePatch(patch)
	if len(files) != 3 {
		t.Fatalf("got %d", len(files))
	}
	if !files[0].Binary || files[0].Path != "bin file.bin" {
		t.Errorf("modified binary = %+v", files[0])
	}
	if !files[1].Binary || files[1].Status != "added" || files[1].Path != "new bin.bin" {
		t.Errorf("added binary = %+v", files[1])
	}
	if !files[2].Binary || files[2].Status != "deleted" || files[2].Path != "del bin.bin" {
		t.Errorf("deleted binary = %+v", files[2])
	}
}

func TestUnquoteGitPath(t *testing.T) {
	cases := map[string]string{
		`"a\tb"`:              "a\tb",
		`"a\nb"`:              "a\nb",
		`"a\\b"`:              "a\\b",
		`"a\"b"`:              `a"b`,
		`"\303\274n\303\257"`: "ünï",
	}
	for in, want := range cases {
		got, ok := UnquoteGitPath(in)
		if !ok || got != want {
			t.Errorf("UnquoteGitPath(%s) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{`"unterminated`, `abc`, `"bad\`} {
		if _, ok := UnquoteGitPath(bad); ok {
			t.Errorf("UnquoteGitPath(%q) ok=true", bad)
		}
	}
}

func TestLineCountingAndBinary(t *testing.T) {
	cases := []struct {
		in   string
		line int
	}{
		{"", 0}, {"a", 1}, {"a\n", 1}, {"a\nb", 2}, {"a\nb\n", 2}, {"\n", 1}, {"a\r\nb\r\n", 2}, {"a\n\n", 2},
	}
	for _, c := range cases {
		if got := CountLines([]byte(c.in)); got != c.line {
			t.Errorf("CountLines(%q) = %d, want %d", c.in, got, c.line)
		}
	}
	if IsBinary([]byte("hello")) {
		t.Error("text flagged binary")
	}
	if !IsBinary([]byte("a\x00b")) {
		t.Error("NUL not flagged binary")
	}
	lateNUL := append(bytes.Repeat([]byte("a"), 9000), make([]byte, 1000)...)
	if IsBinary(lateNUL) {
		t.Error("NUL bytes after the inspection prefix should not be binary")
	}
}

func TestDetectSPDX(t *testing.T) {
	cases := map[string]string{
		"MIT License\n\nPermission is hereby granted, free of charge, to any person": "MIT",
		"Permission is hereby granted, free of charge, to any person":                "MIT",
		"GNU AFFERO GENERAL PUBLIC LICENSE\nVersion 3":                               "AGPL-3.0",
		"GNU LESSER GENERAL PUBLIC LICENSE\nVersion 3":                               "LGPL-3.0",
		"GNU LESSER GENERAL PUBLIC LICENSE\nVersion 2.1":                             "LGPL-2.1",
		"GNU GENERAL PUBLIC LICENSE\nVersion 3, 29 June 2007":                        "GPL-3.0",
		"GNU GENERAL PUBLIC LICENSE\nVersion 2, June 1991":                           "GPL-2.0",
		"Apache License\nVersion 2.0, January 2004":                                  "Apache-2.0",
		"Mozilla Public License Version 2.0":                                         "MPL-2.0",
		"Eclipse Public License - v 2.0":                                             "EPL-2.0",
		"Boost Software License - Version 1.0":                                       "BSL-1.0",
		"Redistribution and use in source and binary forms, with or without modification, are permitted provided that the following conditions are met: Redistributions of source code must retain the above copyright notice. Neither the name of the copyright holder": "BSD-3-Clause",
		"Redistribution and use in source and binary forms, with or without modification, are permitted provided that the following conditions are met: Redistributions of source code must retain the above copyright notice.":                                          "BSD-2-Clause",
		"Permission to use, copy, modify, and/or distribute this software for any purpose": "ISC",
		"This is free and unencumbered software released into the public domain.":          "Unlicense",
		"CC0 1.0 Universal": "CC0-1.0",
		"Creative Commons Attribution 4.0 International Public License": "CC-BY-4.0",
		"Creative Commons Attribution-NonCommercial 4.0 International":  "CC-BY-NC-4.0",
		"Creative Commons Attribution-ShareAlike 4.0 International":     "CC-BY-SA-4.0",
		"All rights reserved.":             "",
		"Creative Commons something vague": "",
	}
	for text, want := range cases {
		if got := DetectSPDX(text); got != want {
			t.Errorf("DetectSPDX(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestResolveTreeHistoryRefsAndBatch(t *testing.T) {
	dir := initRepo(t)
	writeRepoFile(t, dir, "README.md", "# Demo\n")
	writeRepoFile(t, dir, "hello world.txt", "line1\nline2")
	writeRepoFile(t, dir, "ünïcode-日本.md", "hello\n")
	writeRepoFile(t, dir, "dir with space/nested.txt", "nested\n")
	writeRepoFile(t, dir, "LICENSE", "MIT License\nPermission is hereby granted, free of charge, to any person")
	writeRepoFile(t, dir, "empty.txt", "")
	writeRepoFile(t, dir, "bin.dat", "\x00\x01\x02")
	writeRepoFile(t, dir, "old name.txt", "rename me\n")
	writeRepoFile(t, dir, "src/main.go", "package main\n\nfunc main() {}\n")
	c1 := commitAll(t, dir, "initial commit\n\nBody line 1\nBody line 2")
	gitCmd(t, dir, "mv", "old name.txt", "new name.txt")
	writeRepoFile(t, dir, "hello world.txt", "line1\nline2 changed")
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "second commit")
	c2 := gitCmd(t, dir, "rev-parse", "HEAD")
	gitCmd(t, dir, "tag", "v1.0")
	gitCmd(t, dir, "-c", "tag.gpgsign=false", "-c", "user.name=Test", "-c", "user.email=t@example.invalid", "tag", "-a", "v1.1", "-m", "release")
	gitCmd(t, dir, "checkout", "-q", "-b", "feature/slash")
	writeRepoFile(t, dir, "feature.txt", "feature\n")
	commitAll(t, dir, "feature commit")
	gitCmd(t, dir, "checkout", "-q", "main")

	// symlink
	c3 := c2
	if err := os.Symlink("README.md", filepath.Join(dir, "link")); err == nil {
		gitCmd(t, dir, "add", "link")
		c3 = commitAll(t, dir, "symlink")
	}

	ctx := context.Background()
	repo, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	res, err := repo.Resolve(ctx, "")
	if err != nil || res.Branch != "main" || res.Commit == "" || res.Empty || res.Detached {
		t.Fatalf("Resolve = %+v, %v", res, err)
	}
	if _, err := repo.Resolve(ctx, "does-not-exist"); err == nil {
		t.Error("missing ref resolved")
	}
	detachedRef := c1
	gitCmd(t, dir, "checkout", "-q", detachedRef)
	res, err = repo.Resolve(ctx, "")
	if err != nil || !res.Detached || res.Branch != "HEAD" || res.Commit != c1 {
		t.Errorf("detached Resolve = %+v, %v", res, err)
	}
	gitCmd(t, dir, "checkout", "-q", "main")

	tree, err := repo.LoadTree(ctx, res2Commit(t, repo, ctx))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"hello world.txt", "ünïcode-日本.md", "dir with space/nested.txt", "new name.txt"} {
		if _, ok := tree.Files[p]; !ok {
			t.Errorf("file %q missing from tree", p)
		}
	}
	if _, ok := tree.Dirs["dir with space"]; !ok {
		t.Error("directory with space missing")
	}
	// directories sort before files
	rootEntries := tree.Dirs[""]
	if len(rootEntries) < 2 || rootEntries[0].Type != "tree" {
		t.Errorf("root ordering: %+v", rootEntries)
	}

	hist, err := repo.LoadHistory(ctx, c3, 0, tree)
	if err != nil {
		t.Fatal(err)
	}
	wantLen := 3
	if c3 == c2 {
		wantLen = 2
	}
	if len(hist.Commits) != wantLen {
		t.Fatalf("history commits = %d, want %d", len(hist.Commits), wantLen)
	}
	if hist.Commits[0].Hash != c3 {
		t.Errorf("newest = %s, want %s", hist.Commits[0].Hash, c3)
	}
	var rootCommit *Commit
	for i := range hist.Commits {
		if hist.Commits[i].Hash == c1 {
			rootCommit = &hist.Commits[i]
		}
	}
	if rootCommit == nil {
		t.Fatalf("root commit %s missing from history", c1)
	}
	if rootCommit.Body != "Body line 1\nBody line 2" {
		t.Errorf("multiline body = %q", rootCommit.Body)
	}
	if len(rootCommit.Parents) != 0 {
		t.Errorf("root parent = %v", rootCommit.Parents)
	}
	if got := hist.LastByPath["new name.txt"].Hash; got != c2 {
		t.Errorf("rename new path last = %s, want %s", got, c2)
	}

	// patch loading preserves rename and line numbers
	var target *Commit
	for i := range hist.Commits {
		if hist.Commits[i].Hash == c2 {
			target = &hist.Commits[i]
		}
	}
	if err := repo.LoadPatches(ctx, []*Commit{target}, 1<<20, func(c *Commit) error {
		if len(c.Files) == 0 {
			t.Errorf("no files in second commit")
		}
		foundRename := false
		for _, f := range c.Files {
			if f.Renamed && f.OldPath == "old name.txt" && f.Path == "new name.txt" {
				foundRename = true
			}
		}
		if !foundRename {
			t.Errorf("rename not detected: %+v", c.Files)
		}
		if c.Adds == 0 || c.Dels == 0 {
			t.Errorf("adds/dels = %d/%d", c.Adds, c.Dels)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// truncation is reported
	var target2 *Commit
	for i := range hist.Commits {
		if hist.Commits[i].Hash == c1 {
			target2 = &hist.Commits[i]
		}
	}
	target2.Files = nil
	if err := repo.LoadPatches(ctx, []*Commit{target2}, 20, func(c *Commit) error {
		if !c.DiffTruncated {
			t.Error("small diff limit did not set DiffTruncated")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Refs
	branches, tags, err := repo.Refs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(branches) != 2 || branches[0].Name != "feature/slash" || branches[1].Name != "main" {
		t.Errorf("branches = %+v", branches)
	}
	if len(tags) != 2 {
		t.Fatalf("tags = %+v", tags)
	}
	var lightweight, annotated bool
	for _, tg := range tags {
		if tg.Name == "v1.0" && !tg.Annotated && tg.Commit == c2 {
			lightweight = true
		}
		if tg.Name == "v1.1" && tg.Annotated && tg.Commit == c2 {
			annotated = true
		}
	}
	if !lightweight || !annotated {
		t.Errorf("tags wrong: %+v", tags)
	}

	// License and language stats
	lic, err := LicenseOf(ctx, repo, tree)
	if err != nil || lic != "MIT" {
		t.Errorf("LicenseOf = %q, %v", lic, err)
	}
	langs, top := LanguagesByBytes(tree)
	if langs == nil || top == "" {
		t.Errorf("languages = %v top=%q", langs, top)
	}

	// Batch reads and streaming
	blobEntry := tree.Files["bin.dat"]
	b, size, trunc, err := repo.ReadBlob(ctx, blobEntry.Hash, 100)
	if err != nil || size != 3 || trunc || !bytes.Equal(b, []byte{0, 1, 2}) {
		t.Errorf("ReadBlob = %v %d %v %v", b, size, trunc, err)
	}
	b, size, trunc, err = repo.ReadBlob(ctx, blobEntry.Hash, 1)
	if err != nil || size != 3 || !trunc || len(b) != 1 {
		t.Errorf("ReadBlob limit = %v %d %v %v", b, size, trunc, err)
	}
	var buf bytes.Buffer
	capBytes, size, trunc, err := repo.CopyBlobTo(ctx, blobEntry.Hash, &buf, 2)
	if err != nil || size != 3 || !trunc || len(capBytes) != 2 || buf.Len() != 3 {
		t.Errorf("CopyBlobTo = %v %d %v %v buf=%d", capBytes, size, trunc, err, buf.Len())
	}
	if _, _, _, err := repo.ReadBlob(ctx, "0000000000000000000000000000000000000000", 10); err == nil {
		t.Error("missing object read succeeded")
	}

	// Archive produces a valid zip containing the commit
	var zipBuf bytes.Buffer
	if err := repo.Archive(ctx, res2Commit(t, repo, ctx), "demo", &zipBuf); err != nil {
		t.Fatal(err)
	}
	if zipBuf.Len() < 20 || !bytes.HasPrefix(zipBuf.Bytes(), []byte("PK")) {
		t.Errorf("archive not zip: %d bytes", zipBuf.Len())
	}
}

func res2Commit(t *testing.T, repo *Repo, ctx context.Context) string {
	t.Helper()
	res, err := repo.Resolve(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	return res.Commit
}

func TestEmptyAndBareRepositories(t *testing.T) {
	isolateGit(t)
	dir := t.TempDir()
	gitCmd(t, dir, "init", "-q", "-b", "main")
	ctx := context.Background()
	repo, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	res, err := repo.Resolve(ctx, "")
	if err != nil || !res.Empty {
		t.Errorf("empty resolve = %+v, %v", res, err)
	}
	branches, tags, err := repo.Refs(ctx)
	if err != nil || len(branches) != 0 || len(tags) != 0 {
		t.Errorf("empty refs = %v %v %v", branches, tags, err)
	}
	if _, err := repo.Resolve(ctx, "main"); err == nil {
		t.Error("explicit ref on empty repo resolved")
	}

	// make a non-empty bare repo
	src := initRepo(t)
	// use existing helper with explicit init? initRepo calls isolateGit again
	writeRepoFile(t, src, "a.txt", "a")
	commitAll(t, src, "initial")
	bare2 := filepath.Join(t.TempDir(), "bare2.git")
	gitCmd(t, filepath.Dir(bare2), "clone", "-q", "--bare", src, bare2)
	repo2, err := Open(ctx, bare2)
	if err != nil {
		t.Fatal(err)
	}
	defer repo2.Close()
	res, err = repo2.Resolve(ctx, "")
	if err != nil || res.Empty || res.Commit == "" {
		t.Errorf("bare resolve = %+v, %v", res, err)
	}
	if _, err := repo2.LoadTree(ctx, res.Commit); err != nil {
		t.Errorf("bare tree: %v", err)
	}
}

func TestGitErrorPropagationAndCancellation(t *testing.T) {
	isolateGit(t)
	if _, err := Open(context.Background(), filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("missing repo opened")
	}
	notRepo := t.TempDir()
	if _, err := Open(context.Background(), notRepo); err == nil {
		t.Error("non-repo opened")
	}
	dir := initRepo(t)
	writeRepoFile(t, dir, "a.txt", "a")
	commitAll(t, dir, "initial")
	repo, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := repo.runExit(ctx, "rev-parse", "HEAD"); err == nil || !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled git error = %v", err)
	}
}

func TestHistoryLimit(t *testing.T) {
	dir := initRepo(t)
	writeRepoFile(t, dir, "a.txt", "1\n")
	commitAll(t, dir, "one")
	writeRepoFile(t, dir, "a.txt", "2\n")
	c2 := commitAll(t, dir, "two")
	ctx := context.Background()
	repo, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	tree, err := repo.LoadTree(ctx, c2)
	if err != nil {
		t.Fatal(err)
	}
	h, err := repo.LoadHistory(ctx, c2, 1, tree)
	if err != nil || len(h.Commits) != 1 || h.Commits[0].Hash != c2 {
		t.Errorf("limited history = %+v, %v", h, err)
	}
}

func TestDisplayName(t *testing.T) {
	if got := DisplayName("ünïcode"); got != "ünïcode" {
		t.Errorf("DisplayName valid = %q", got)
	}
	if got := DisplayName("bad\xffx"); got != "bad%FFx" {
		t.Errorf("DisplayName invalid = %q", got)
	}
}

func TestDateParsingUTCNotRequired(t *testing.T) {
	dir := initRepo(t)
	writeRepoFile(t, dir, "a.txt", "a")
	commitAll(t, dir, "initial")
	ctx := context.Background()
	repo, _ := Open(ctx, dir)
	defer repo.Close()
	res, _ := repo.Resolve(ctx, "")
	tree, _ := repo.LoadTree(ctx, res.Commit)
	h, err := repo.LoadHistory(ctx, res.Commit, 0, tree)
	if err != nil {
		t.Fatal(err)
	}
	if h.Commits[0].Date.Location() == time.UTC && h.Commits[0].Date.Hour() == 0 {
		t.Logf("date = %v", h.Commits[0].Date)
	}
	if h.Commits[0].Author != "Test Author" || h.Commits[0].Email != "author@example.invalid" {
		t.Errorf("author fields = %+v", h.Commits[0])
	}
}
