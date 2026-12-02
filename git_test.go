package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPageURL(t *testing.T) {
	cases := []struct {
		repo, kind, ref, p, want string
	}{
		{"demo", "root", "", "", "/demo/"},
		{"demo", "log", "", "", "/demo/log/"},
		{"demo", "commit", "", "abc123", "/demo/commit/abc123/"},
		{"demo", "tree", "main", "src", "/demo/tree/main/src/"},
		{"demo", "blob", "main", "src/main.go", "/demo/blob/main/src/main.go/"},
		{"demo", "raw", "main", "src/main.go", "/demo/raw/main/src/main.go"},
		{"demo", "tree", "main", "", "/demo/tree/main/"},
	}
	for _, c := range cases {
		if got := pageURL(c.repo, c.kind, c.ref, c.p); got != c.want {
			t.Errorf("pageURL(%q,%q,%q,%q) = %q, want %q", c.repo, c.kind, c.ref, c.p, got, c.want)
		}
	}
}

func TestSpdxOf(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"mit", "MIT License\n\nPermission is hereby granted, free of charge, ...", "MIT"},
		{"mit clause only", "Permission is hereby granted, free of charge, to any person", "MIT"},
		{"agpl", "GNU AFFERO GENERAL PUBLIC LICENSE\nVersion 3", "AGPL-3.0"},
		{"gpl3", "GNU GENERAL PUBLIC LICENSE\nVersion 3, 29 June 2007", "GPL-3.0"},
		{"gpl2", "GNU GENERAL PUBLIC LICENSE\nVersion 2, June 1991", "GPL-2.0"},
		{"apache", "Apache License\nVersion 2.0, January 2004", "Apache-2.0"},
		{"cc", "Creative Commons Attribution-NonCommercial 4.0 International", "CC BY-NC 4.0"},
		{"unknown", "All rights reserved.", ""},
	}
	for _, c := range cases {
		if got := spdxOf(c.text); got != c.want {
			t.Errorf("%s: spdxOf = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParseHunkStart(t *testing.T) {
	old, new := parseHunkStart("@@ -15,8 +17,9 @@ func runBasicComparison() {")
	if old != 15 || new != 17 {
		t.Fatalf("parseHunkStart = %d,%d, want 15,17", old, new)
	}
}

func TestParsePatch(t *testing.T) {
	patch := `diff --git a/a.txt b/a.txt
new file mode 100644
--- /dev/null
+++ b/a.txt
@@ -0,0 +1,2 @@
+hello
+world
diff --git a/run.sh b/run.sh
old mode 100644
new mode 100755
diff --git a/b.go b/b.go
--- a/b.go
+++ b/b.go
@@ -1,2 +1,2 @@
 package main
-x
+y
`
	files := parsePatch(patch)
	if len(files) != 3 {
		t.Fatalf("parsed %d files, want 3", len(files))
	}

	a := files[0]
	if a.Status != "added" || a.Adds != 2 || a.Dels != 0 {
		t.Errorf("a.txt: status=%q adds=%d dels=%d", a.Status, a.Adds, a.Dels)
	}
	if a.Hunks[0].Lines[0].Kind != '+' || a.Hunks[0].Lines[0].New != 1 {
		t.Errorf("a.txt first line: %+v", a.Hunks[0].Lines[0])
	}

	run := files[1]
	if run.OldMode != "100644" || run.NewMode != "100755" || len(run.Hunks) != 0 {
		t.Errorf("run.sh: %+v", run)
	}

	b := files[2]
	if b.Adds != 1 || b.Dels != 1 || len(b.Hunks) != 1 {
		t.Errorf("b.go: adds=%d dels=%d hunks=%d", b.Adds, b.Dels, len(b.Hunks))
	}
	lines := b.Hunks[0].Lines
	if lines[0].Old != 1 || lines[0].New != 1 {
		t.Errorf("context line numbers = %d,%d, want 1,1", lines[0].Old, lines[0].New)
	}
	if lines[1].Kind != '-' || lines[1].Old != 2 || lines[1].New != 0 {
		t.Errorf("deleted line = %+v", lines[1])
	}
	if lines[2].Kind != '+' || lines[2].New != 2 || lines[2].Old != 0 {
		t.Errorf("added line = %+v", lines[2])
	}
}

func TestURLBase(t *testing.T) {
	old := urlBase
	defer func() { urlBase = old }()

	urlBase = normalizeBase("code/")
	if got := pageURL("demo", "root", "", ""); got != "/code/demo/" {
		t.Errorf("root URL = %q, want /code/demo/", got)
	}
	if got := pageURL("demo", "raw", "main", "a.txt"); got != "/code/demo/raw/main/a.txt" {
		t.Errorf("raw URL = %q", got)
	}
	if got := withBase("/"); got != "/code/" {
		t.Errorf("withBase(/) = %q", got)
	}

	urlBase = normalizeBase("")
	if got := pageURL("demo", "log", "", ""); got != "/demo/log/" {
		t.Errorf("unprefixed URL = %q", got)
	}
}

func newTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "# Demo\n\nA demo repository.\n")
	write("main.go", "package main\n\nfunc main() {}\n")

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
			"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z",
			"GIT_COMMITTER_DATE=2020-01-02T03:04:05Z",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	run("init", "-q", "-b", "main")
	run("add", "-A")
	run("-c", "commit.gpgsign=false", "commit", "-q", "-m", "initial")
	return dir
}

func renderTestSite(t *testing.T, r *Renderer, dir, clone string) string {
	t.Helper()
	branch := detectBranch(dir)
	repo := &Repo{Name: "demo", Path: dir, Branch: branch, Languages: map[string]int{}}
	if c := loadLog(dir, branch, 1); len(c) > 0 {
		repo.LastCommit = c[0]
	}
	repo.FileCount = commitStats(dir, branch)
	repo.License = licenseOf(dir)
	repo.CloneURL = strings.ReplaceAll(clone, "{repo}", repo.Name)
	r.repos = []*Repo{repo}
	r.byName = map[string]*Repo{repo.Name: repo}

	out := filepath.Join(t.TempDir(), "out")
	r.out = out
	if err := writeAssets(out); err != nil {
		t.Fatal(err)
	}
	if err := r.renderIndex(); err != nil {
		t.Fatal(err)
	}
	if err := r.renderAll(repo); err != nil {
		t.Fatal(err)
	}
	return out
}

func readPage(t *testing.T, out, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The default output must not carry the original site's personal values. The
// literals are assembled at run time so this test file itself stays free of
// them for a source grep.
func TestDefaultOutputHasNoPersonalValues(t *testing.T) {
	forbidden := []string{
		"omer" + "duran",
		"Ö" + "mer",
		"on" + "ion",
		"." + "i2p",
		"yggdra" + "sil",
	}
	out := renderTestSite(t, &Renderer{site: "Code", home: "/"}, newTestRepo(t), "")

	err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".html") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, s := range forbidden {
			if strings.Contains(string(b), s) {
				t.Errorf("%s contains %q", p, s)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	idx := readPage(t, out, "index.html")
	if !strings.Contains(idx, "<title>Code</title>") {
		t.Error("index title is not the site name")
	}
	if !strings.Contains(idx, "<p>Generated with stativ.</p>") {
		t.Error("default footer missing")
	}
	if strings.Contains(idx, "data-star") {
		t.Error("star rendered without -star")
	}

	repo := readPage(t, out, "demo/index.html")
	if strings.Contains(repo, "clonebox") {
		t.Error("clone box rendered with an empty -clone")
	}
	if !strings.Contains(repo, "Download ZIP") {
		t.Error("ZIP link missing")
	}
}

func TestSiteFlags(t *testing.T) {
	r := &Renderer{
		site:  "Code",
		owner: "Jane Doe",
		home:  siteHome("https://example.com/"),
		star:  true,
	}
	out := renderTestSite(t, r, newTestRepo(t), "https://example.com/git/{repo}.git")

	idx := readPage(t, out, "index.html")
	if !strings.Contains(idx, "<title>Code — Jane Doe</title>") {
		t.Error("index title does not append the owner")
	}
	if !strings.Contains(idx, `<a class="home" href="https://example.com/">&larr; Home</a>`) {
		t.Error("home link does not use -home")
	}
	if !strings.Contains(idx, "data-star") {
		t.Error("star missing with -star")
	}

	repo := readPage(t, out, "demo/index.html")
	if !strings.Contains(repo, "<title>demo — Jane Doe</title>") {
		t.Error("repo title does not append the owner")
	}
	if !strings.Contains(repo, `git clone https://example.com/git/demo.git`) {
		t.Error("clone box missing with -clone")
	}
}

func TestSiteHomeFollowsBase(t *testing.T) {
	old := urlBase
	defer func() { urlBase = old }()
	urlBase = normalizeBase("/code")
	if got := siteHome("/"); got != "/code/" {
		t.Errorf("siteHome(/) = %q, want /code/", got)
	}
	if got := siteHome("https://example.com"); got != "https://example.com" {
		t.Errorf("siteHome(absolute) = %q", got)
	}
}
