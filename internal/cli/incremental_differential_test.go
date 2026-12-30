package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type diffEnv struct {
	root      string
	reposDir  string
	atlas     string
	notes     string
	tsv       string
	out       string
	cleanOut  string
	customCSS string
	footer    string
	args      []string
	epoch     string
}

type diffScenario struct {
	name           string
	setup          func(t *testing.T, e *diffEnv)
	baselineMutate func(t *testing.T, e *diffEnv)
	mutate         func(t *testing.T, e *diffEnv)
	expectWarning  string
}

type diffResult struct {
	name        string
	status      string
	reused      int
	total       int
	missing     []string
	stale       []string
	contentDiff []string
	notes       []string
	detail      string
}

func writeDiffTSV(t *testing.T, e *diffEnv, names ...string) {
	t.Helper()
	var b strings.Builder
	for _, n := range names {
		switch n {
		case "atlas":
			fmt.Fprintf(&b, "atlas\t%s\tAtlas demo repository\t\t\n", e.atlas)
		case "notes":
			fmt.Fprintf(&b, "notes\t%s\tNotes demo repository\t\t\n", e.notes)
		}
	}
	if err := os.WriteFile(e.tsv, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func initDiffFixture(t *testing.T, e *diffEnv) {
	t.Helper()
	isolateGit(t)
	if err := os.MkdirAll(e.reposDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// atlas has two commits, a lightweight tag at the first commit, a local
	// branch at the first commit, a README with local/remote images and a
	// nested Markdown document, and a second local branch at HEAD.
	e.atlas = filepath.Join(e.reposDir, "atlas")
	initRepo(t, e.atlas)
	writeFile(t, e.atlas, "README.md", "# Atlas\n\nLocal image: ![local](img/pic.png)\n\nRemote image: ![remote](https://example.invalid/remote.png)\n\n[Guide](docs/guide.md#usage)\n\n- [x] task\n")
	writeFile(t, e.atlas, "docs/guide.md", "# Guide\n\n## Usage\n\nBack to [root](../README.md).\n")
	writeFile(t, e.atlas, "docs/README.md", "# Docs README\n\nNested documentation.\n")
	writeFile(t, e.atlas, "img/pic.png", "\x89PNG\r\n\x1a\n\x00\x00")
	writeFile(t, e.atlas, "src/main.go", "package main\n\nfunc main() {\n\tprintln(\"atlas\")\n}\n")
	writeFile(t, e.atlas, "notes.txt", "initial notes\n")
	writeFile(t, e.atlas, "old-name.txt", "rename candidate\n")
	c1 := commit(t, e.atlas, "initial atlas")
	gitRun(t, e.atlas, "tag", "v1", c1)
	gitRun(t, e.atlas, "branch", "feature/base", c1)
	writeFile(t, e.atlas, "notes.txt", "second notes\n")
	commit(t, e.atlas, "second atlas commit")
	gitRun(t, e.atlas, "branch", "other", "HEAD")
	// notes is a second small repository.
	e.notes = filepath.Join(e.reposDir, "notes")
	initRepo(t, e.notes)
	writeFile(t, e.notes, "README.md", "# Notes\n\nSmall notes repository.\n")
	writeFile(t, e.notes, "note.txt", "note\n")
	commit(t, e.notes, "initial notes")
	gitRun(t, e.notes, "branch", "feature/base", "HEAD")
	e.tsv = filepath.Join(e.root, "repos.tsv")
	writeDiffTSV(t, e, "atlas", "notes")
	e.customCSS = filepath.Join(e.root, "custom.css")
	if err := os.WriteFile(e.customCSS, []byte("body{--custom-color:#111}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.footer = filepath.Join(e.root, "footer.html")
	if err := os.WriteFile(e.footer, []byte("<p>Footer one</p>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.out = filepath.Join(e.root, "site")
	e.cleanOut = filepath.Join(e.root, "clean")
	e.epoch = "1704164645"
	e.args = []string{
		"-repos", e.tsv,
		"--incremental",
		"--site-url", "https://example.com",
		"--base", "/code",
		"--clone", "https://one.test/{repo}",
		"--tag-archives",
		"--file-history",
		"--commit-page-size", "1",
		"--custom-css", e.customCSS,
		"-footer", e.footer,
	}
}

func replaceArg(args []string, flag, value string) []string {
	out := append([]string(nil), args...)
	for i := 0; i < len(out)-1; i++ {
		if out[i] == flag {
			out[i+1] = value
			return out
		}
	}
	return append(out, flag, value)
}

func removeArg(args []string, flag string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		if args[i] == flag {
			i++ // skip value
			continue
		}
		out = append(out, args[i])
	}
	return out
}

func removeBoolFlag(args []string, flag string) []string {
	var out []string
	for _, a := range args {
		if a == flag {
			continue
		}
		out = append(out, a)
	}
	return out
}

func runDiffBuild(t *testing.T, args []string, outPath, epoch string) (string, string) {
	t.Helper()
	oldEpoch := os.Getenv("SOURCE_DATE_EPOCH")
	if err := os.Setenv("SOURCE_DATE_EPOCH", epoch); err != nil {
		t.Fatal(err)
	}
	defer os.Setenv("SOURCE_DATE_EPOCH", oldEpoch)
	var stdout, stderr bytes.Buffer
	full := append([]string{"-out", outPath}, args...)
	code := Run(context.Background(), full, &stdout, &stderr, testInfo())
	if code != 0 {
		t.Fatalf("build %v failed (%d):\nstdout: %s\nstderr: %s", full, code, stdout.String(), stderr.String())
	}
	return stdout.String(), stderr.String()
}

func parseIncrementalCounts(stdout string) (reused, total int, ok bool) {
	m := regexp.MustCompile(`incremental: reused (\d+) of (\d+) output files`).FindStringSubmatch(stdout)
	if len(m) == 3 {
		fmt.Sscanf(m[1], "%d", &reused)
		fmt.Sscanf(m[2], "%d", &total)
		return reused, total, true
	}
	if strings.Contains(stdout, "no reusable files found") {
		return 0, 0, true
	}
	return 0, 0, false
}

type treeCompare struct {
	missing      []string
	stale        []string
	contentDiffs []string
	notes        []string
}

func collectFiles(root string) (map[string]string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = p
		return nil
	})
	return files, err
}

func zipEntries(path string) (map[string][]byte, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		out[f.Name] = b
	}
	return out, nil
}

func compareTrees(t *testing.T, expectedClean, actualIncremental string) treeCompare {
	t.Helper()
	var res treeCompare
	clean, err := collectFiles(expectedClean)
	if err != nil {
		t.Fatal(err)
	}
	inc, err := collectFiles(actualIncremental)
	if err != nil {
		t.Fatal(err)
	}
	for rel := range clean {
		if _, ok := inc[rel]; !ok {
			res.missing = append(res.missing, rel)
		}
	}
	for rel := range inc {
		if _, ok := clean[rel]; !ok {
			res.stale = append(res.stale, rel)
		}
	}
	common := make([]string, 0)
	for rel := range clean {
		if _, ok := inc[rel]; ok {
			common = append(common, rel)
		}
	}
	sort.Strings(common)
	for _, rel := range common {
		cb, err := os.ReadFile(clean[rel])
		if err != nil {
			t.Fatal(err)
		}
		ib, err := os.ReadFile(inc[rel])
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(cb, ib) {
			continue
		}
		if strings.HasSuffix(rel, ".zip") {
			ce, err1 := zipEntries(clean[rel])
			ie, err2 := zipEntries(inc[rel])
			if err1 == nil && err2 == nil && zipContentEqual(ce, ie) {
				res.notes = append(res.notes, rel+": zip metadata/timestamps differ; entry content identical")
				continue
			}
		}
		res.contentDiffs = append(res.contentDiffs, rel)
	}
	sort.Strings(res.missing)
	sort.Strings(res.stale)
	sort.Strings(res.contentDiffs)
	sort.Strings(res.notes)
	return res
}

func zipContentEqual(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for name, ab := range a {
		bb, ok := b[name]
		if !ok || !bytes.Equal(ab, bb) {
			return false
		}
	}
	return true
}

func runDiffScenario(t *testing.T, sc diffScenario) diffResult {
	t.Helper()
	res := diffResult{name: sc.name, status: "PASS"}
	root := t.TempDir()
	e := &diffEnv{root: root, reposDir: filepath.Join(root, "repos")}
	initDiffFixture(t, e)
	if sc.setup != nil {
		sc.setup(t, e)
	}
	if sc.baselineMutate != nil {
		sc.baselineMutate(t, e)
	}
	// Baseline build.
	runDiffBuild(t, e.args, e.out, e.epoch)
	if sc.mutate != nil {
		sc.mutate(t, e)
	}
	// Incremental build against the baseline output.
	incStdout, incStderr := runDiffBuild(t, e.args, e.out, e.epoch)
	if sc.expectWarning != "" && !strings.Contains(incStderr, sc.expectWarning) {
		t.Errorf("%s: expected warning containing %q, got %q", sc.name, sc.expectWarning, incStderr)
		res.status = "FAIL"
		res.detail = "missing expected warning"
	}
	if reused, total, ok := parseIncrementalCounts(incStdout); ok {
		res.reused, res.total = reused, total
	}
	// Clean build from identical final inputs into a fresh directory.
	runDiffBuild(t, e.args, e.cleanOut, e.epoch)
	cmp := compareTrees(t, e.cleanOut, e.out)
	res.missing, res.stale, res.contentDiff = cmp.missing, cmp.stale, cmp.contentDiffs
	res.notes = cmp.notes
	if len(res.missing) > 0 || len(res.stale) > 0 || len(res.contentDiff) > 0 {
		res.status = "FAIL"
		t.Errorf("%s: clean/incremental mismatch: missing=%v stale=%v content=%v", sc.name, res.missing, res.stale, res.contentDiff)
	}
	if sc.name == "unchanged-rebuild" && res.total > 0 && res.reused != res.total {
		res.status = "FAIL"
		t.Errorf("%s: expected all %d files reused on unchanged rebuild, got %d", sc.name, res.total, res.reused)
	}
	if sc.name == "changed-build-date" && res.total > 0 && res.reused == res.total {
		res.status = "FAIL"
		t.Errorf("%s: build date change reused all files; index should update", sc.name)
	}
	return res
}

func diffScenarios() []diffScenario {
	commitChange := func(msg string, files map[string]string, remove []string) func(t *testing.T, e *diffEnv) {
		return func(t *testing.T, e *diffEnv) {
			for p, body := range files {
				writeFile(t, e.atlas, p, body)
			}
			for _, p := range remove {
				if err := os.Remove(filepath.Join(e.atlas, p)); err != nil {
					t.Fatal(err)
				}
			}
			commit(t, e.atlas, msg)
		}
	}
	return []diffScenario{
		{name: "unchanged-rebuild"},
		{name: "clone-url-changed", mutate: func(t *testing.T, e *diffEnv) {
			e.args = replaceArg(e.args, "--clone", "https://two.test/{repo}")
		}},
		{name: "clone-url-removed", mutate: func(t *testing.T, e *diffEnv) {
			e.args = removeArg(e.args, "--clone")
		}},
		{name: "description-changed", mutate: func(t *testing.T, e *diffEnv) {
			writeFile(t, e.root, "repos.tsv", fmt.Sprintf("atlas\t%s\tChanged description details\t\t\nnotes\t%s\tNotes demo repository\t\t\n", e.atlas, e.notes))
		}},
		{name: "repository-name-changed", mutate: func(t *testing.T, e *diffEnv) {
			writeFile(t, e.root, "repos.tsv", fmt.Sprintf("atlas-renamed\t%s\tAtlas demo repository\t\t\nnotes\t%s\tNotes demo repository\t\t\n", e.atlas, e.notes))
		}},
		{name: "new-tag", mutate: func(t *testing.T, e *diffEnv) {
			gitRun(t, e.atlas, "tag", "v2", "HEAD")
		}},
		{name: "deleted-tag", mutate: func(t *testing.T, e *diffEnv) {
			gitRun(t, e.atlas, "tag", "-d", "v1")
		}},
		{name: "moved-tag", mutate: func(t *testing.T, e *diffEnv) {
			gitRun(t, e.atlas, "tag", "-f", "v1", "HEAD")
		}},
		{name: "new-annotated-tag", mutate: func(t *testing.T, e *diffEnv) {
			gitRun(t, e.atlas, "tag", "-a", "v-annotated", "-m", "Annotated tag message")
		}},
		{name: "new-branch", mutate: func(t *testing.T, e *diffEnv) {
			gitRun(t, e.atlas, "branch", "feature/new", "HEAD")
		}},
		{name: "deleted-branch", mutate: func(t *testing.T, e *diffEnv) {
			gitRun(t, e.atlas, "branch", "-D", "feature/base")
		}},
		{name: "moved-branch", mutate: func(t *testing.T, e *diffEnv) {
			gitRun(t, e.atlas, "branch", "-f", "feature/base", "HEAD")
		}},
		{name: "changed-default-branch", mutate: func(t *testing.T, e *diffEnv) {
			gitRun(t, e.atlas, "checkout", "-q", "other")
		}},
		{name: "changed-selected-extra-branches", mutate: func(t *testing.T, e *diffEnv) {
			e.args = append(e.args, "--extra-branches", "feature/base")
		}},
		{name: "new-commit", mutate: commitChange("new file commit", map[string]string{"new-file.txt": "new\n"}, nil)},
		{name: "rewritten-history", mutate: func(t *testing.T, e *diffEnv) {
			gitRun(t, e.atlas, "commit", "--amend", "-q", "-m", "rewritten history")
		}},
		{name: "changed-file", mutate: commitChange("changed file", map[string]string{"notes.txt": "changed notes\n"}, nil)},
		{name: "deleted-file", mutate: commitChange("deleted file", nil, []string{"old-name.txt"})},
		{name: "renamed-file", mutate: func(t *testing.T, e *diffEnv) {
			gitRun(t, e.atlas, "mv", "old-name.txt", "renamed-name.txt")
			commit(t, e.atlas, "renamed file")
		}},
		{name: "changed-readme", mutate: commitChange("changed readme", map[string]string{"README.md": "# Atlas\n\nChanged [Guide](docs/guide.md#usage) and ![local](img/pic.png).\n"}, nil)},
		{name: "added-readme", baselineMutate: func(t *testing.T, e *diffEnv) {
			_ = os.Remove(filepath.Join(e.atlas, "README.md"))
			commit(t, e.atlas, "remove readme for baseline")
		}, mutate: commitChange("add readme", map[string]string{"README.md": "# Added README\n\nNow present.\n"}, nil)},
		{name: "removed-readme", mutate: func(t *testing.T, e *diffEnv) {
			_ = os.Remove(filepath.Join(e.atlas, "README.md"))
			commit(t, e.atlas, "remove readme")
		}},
		{name: "changed-raw-availability", mutate: func(t *testing.T, e *diffEnv) {
			e.args = append(e.args, "--no-raw")
		}},
		{name: "changed-archive-availability", mutate: func(t *testing.T, e *diffEnv) {
			e.args = append(e.args, "--no-archive")
		}},
		{name: "changed-file-history-availability", mutate: func(t *testing.T, e *diffEnv) {
			e.args = removeBoolFlag(e.args, "--file-history")
		}},
		{name: "changed-email-visibility", mutate: func(t *testing.T, e *diffEnv) {
			e.args = append(e.args, "--show-email")
		}},
		{name: "changed-remote-image-policy", mutate: func(t *testing.T, e *diffEnv) {
			e.args = append(e.args, "--no-remote-images")
		}},
		{name: "changed-base-url", mutate: func(t *testing.T, e *diffEnv) {
			e.args = replaceArg(e.args, "--base", "/docs")
		}},
		{name: "changed-site-url", mutate: func(t *testing.T, e *diffEnv) {
			e.args = replaceArg(e.args, "--site-url", "https://example.org")
		}},
		{name: "changed-custom-css", mutate: func(t *testing.T, e *diffEnv) {
			if err := os.WriteFile(e.customCSS, []byte("body{--custom-color:#222}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "changed-theme-assets", setup: func(t *testing.T, e *diffEnv) {
			e.args = removeArg(e.args, "--custom-css")
		}, mutate: func(t *testing.T, e *diffEnv) {
			// Adding an operator-provided theme asset changes the asset bundle
			// and the page stylesheet link. Embedded assets are immutable within
			// a binary and are covered by fingerprint unit tests.
			e.args = append(e.args, "--custom-css", e.customCSS)
		}},
		{name: "changed-footer-same-path", mutate: func(t *testing.T, e *diffEnv) {
			if err := os.WriteFile(e.footer, []byte("<p>Footer two</p>\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "changed-commit-page-size", mutate: func(t *testing.T, e *diffEnv) {
			e.args = replaceArg(e.args, "--commit-page-size", "2")
		}},
		{name: "changed-max-commit-count", mutate: func(t *testing.T, e *diffEnv) {
			e.args = append(e.args, "--max-commits", "1")
		}},
		{name: "missing-old-cached-file", mutate: func(t *testing.T, e *diffEnv) {
			if err := os.Remove(filepath.Join(e.out, "atlas", "index.html")); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "modified-old-cached-file", mutate: func(t *testing.T, e *diffEnv) {
			p := filepath.Join(e.out, "atlas", "blob", "main", "src", "main.go", "index.html")
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, append(b, []byte("\n<!-- corrupted cached file -->\n")...), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "corrupted-manifest", mutate: func(t *testing.T, e *diffEnv) {
			if err := os.WriteFile(e.out+".stativ-manifest.json", []byte("{broken manifest"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, expectWarning: "ignoring previous build manifest"},
		{name: "manifest-version-mismatch", mutate: func(t *testing.T, e *diffEnv) {
			p := e.out + ".stativ-manifest.json"
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			m["version"] = 999
			nb, _ := json.Marshal(m)
			if err := os.WriteFile(p, nb, 0o644); err != nil {
				t.Fatal(err)
			}
		}, expectWarning: "ignoring previous build manifest"},
		{name: "removed-repository", mutate: func(t *testing.T, e *diffEnv) {
			writeDiffTSV(t, e, "atlas")
		}},
		{name: "added-repository", setup: func(t *testing.T, e *diffEnv) {
			writeDiffTSV(t, e, "atlas")
		}, mutate: func(t *testing.T, e *diffEnv) {
			writeDiffTSV(t, e, "atlas", "notes")
		}},
		{name: "changed-build-date", mutate: func(t *testing.T, e *diffEnv) {
			e.epoch = "1704251045" // next UTC day
		}},
	}
}

func TestIncrementalDifferentialMatrix(t *testing.T) {
	scenarios := diffScenarios()
	var results []diffResult
	for _, sc := range scenarios {
		sc := sc
		t.Run(sc.name, func(t *testing.T) {
			res := runDiffScenario(t, sc)
			results = append(results, res)
		})
	}
	if reportPath := os.Getenv("STATIV_DIFF_REPORT"); reportPath != "" {
		var b strings.Builder
		b.WriteString("# Incremental Differential Verification\n\n")
		b.WriteString("Each scenario builds a baseline site, applies exactly one mutation, runs an incremental build, and compares the entire resulting output tree against a separate clean build from identical final inputs. ZIP archives are compared by entry names and entry contents (metadata/timestamps are noted separately).\n\n")
		b.WriteString("| Scenario | Result | Reused / Total | Missing | Stale | Content diffs | Notes |\n")
		b.WriteString("| --- | --- | ---: | ---: | ---: | ---: | --- |\n")
		fail := 0
		for _, r := range results {
			if r.status != "PASS" {
				fail++
			}
			notes := strings.Join(r.notes, "; ")
			if r.detail != "" {
				notes = strings.TrimSpace(notes + " " + r.detail)
			}
			fmt.Fprintf(&b, "| %s | %s | %d / %d | %d | %d | %d | %s |\n",
				r.name, r.status, r.reused, r.total,
				len(r.missing), len(r.stale), len(r.contentDiff), notes)
		}
		fmt.Fprintf(&b, "\nScenarios: %d, failures: %d\n", len(results), fail)
		if err := os.WriteFile(reportPath, []byte(b.String()), 0o644); err != nil {
			t.Fatalf("write differential report: %v", err)
		}
	}
	if len(results) == 0 {
		t.Fatal("no differential scenarios ran")
	}
}
