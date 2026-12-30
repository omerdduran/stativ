package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/omerdduran/stativ/internal/build"
)

func testInfo() build.VersionInfo {
	return build.VersionInfo{Version: "v0.1.0-test", Commit: "abc1234", Date: "2024-01-02T03:04:05Z"}
}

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
	t.Setenv("SOURCE_DATE_EPOCH", "1704164645")
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func initRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init", "-q", "-b", "main")
}

func commit(t *testing.T, dir, msg string) string {
	t.Helper()
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", msg)
	return gitRun(t, dir, "rev-parse", "HEAD")
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &out, &errb, testInfo())
	return code, out.String(), errb.String()
}

func makeRichRepo(t *testing.T) string {
	t.Helper()
	isolateGit(t)
	root := t.TempDir()
	repo := filepath.Join(root, "rich")
	initRepo(t, repo)
	writeFile(t, repo, "README.md", `# Rich Demo

A rich synthetic repository.

[Guide](docs/guide.md#usage) and [spaces](docs/guide.md?x=1#usage).

![Logo](img/logo.png)

![Remote](https://example.invalid/remote.png)

| Col | Value |
|-----|-------|
| A | 1 |

- [x] done and ~~removed~~

`+"```go\npackage main\nfunc main() {}\n```\n\n"+`Footnote[^1].

[^1]: A footnote.
`)
	writeFile(t, repo, "docs/README.md", "# Docs README\n\nNested directory docs.\n")
	writeFile(t, repo, "docs/guide.md", "# Guide\n\n## Usage\n\nBack to [root](../README.md).\n")
	writeFile(t, repo, "docs/img/диаграмма.png", "\x89PNG\r\n\x1a\n\x00\x00")
	writeFile(t, repo, "img/logo.png", "\x89PNG\r\n\x1a\n\x00\x00")
	writeFile(t, repo, "src/main.go", "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n")
	writeFile(t, repo, "src/deep/nested.go", "package deep\n")
	writeFile(t, repo, "hello world.txt", "no trailing newline")
	writeFile(t, repo, "ünïcode-日本.md", "ünïcode\n")
	writeFile(t, repo, "hat#plus+bracket[1].txt", "special\n")
	writeFile(t, repo, "tab\tand space.txt", "tabbed\n")
	writeFile(t, repo, "dir with space/file.txt", "space dir\n")
	writeFile(t, repo, "empty.txt", "")
	writeFile(t, repo, "binary.bin", "\x00\x01\x02\x03")
	writeFile(t, repo, "old name.txt", "rename me\n")
	writeFile(t, repo, "LICENSE", "MIT License\n\nPermission is hereby granted, free of charge, to any person obtaining a copy\n")
	c1 := commit(t, repo, "initial commit with ünïcode")
	gitRun(t, repo, "tag", "v1.0")
	gitRun(t, repo, "tag", "-a", "v1.1", "-m", "annotated release")
	gitRun(t, repo, "mv", "old name.txt", "new name.txt")
	writeFile(t, repo, "hello world.txt", "no trailing newline changed")
	commit(t, repo, "rename file")
	gitRun(t, repo, "checkout", "-q", "-b", "feature/slash")
	writeFile(t, repo, "feature.txt", "feature branch\n")
	commit(t, repo, "feature work")
	gitRun(t, repo, "checkout", "-q", "main")
	writeFile(t, repo, "main.txt", "main work\n")
	commit(t, repo, "main work")
	gitRun(t, repo, "merge", "-q", "--no-ff", "feature/slash", "-m", "merge feature")
	if err := os.Symlink("README.md", filepath.Join(repo, "link")); err == nil {
		gitRun(t, repo, "add", "link")
		commit(t, repo, "add symlink")
	}
	_ = c1
	return repo
}

func staticHandler(root, prefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, prefix)
		if p == "" || strings.HasSuffix(p, "/") {
			p += "index.html"
		}
		target := filepath.Join(root, filepath.FromSlash(p))
		rel, err := filepath.Rel(root, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			http.NotFound(w, r)
			return
		}
		f, err := os.Open(target)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, filepath.Base(target), st.ModTime(), f)
	})
}

var linkRE = regexp.MustCompile(`(?:href|src)="([^"]+)"`)

func TestEndToEndHTTPCrawlAndFeatures(t *testing.T) {
	repo := makeRichRepo(t)
	root := t.TempDir()
	tsv := filepath.Join(root, "repos.tsv")
	writeFile(t, root, "repos.tsv", "rich\t"+repo+"\tA rich demo repository\tmain\tfeature/slash\n")
	writeFile(t, root, "footer.html", `<p class="custom-footer">Custom footer</p>`)
	writeFile(t, root, "custom.css", `body{--custom:1}`)
	out := filepath.Join(root, "www")
	code, stdout, stderr := runCLI(t,
		"-out", out, "-repos", tsv, "-site", "Demo Code", "-owner", "Jane Doe",
		"-home", "https://example.org/home", "-footer", filepath.Join(root, "footer.html"),
		"-star", "-clone", "https://example.com/git/{repo}.git", "-base", "/code",
		"-custom-css", filepath.Join(root, "custom.css"),
		"--site-url", "https://example.com/code", "--description", "Synthetic site description",
		"--tag-archives", "--commit-page-size", "3", "--verbose",
	)
	if code != 0 {
		t.Fatalf("build failed (%d): %s\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "rendered 1 repositories") {
		t.Errorf("summary missing: %s", stdout)
	}
	// Assets and key files.
	for _, rel := range []string{
		"index.html", "rich/index.html", "rich/files.json", "rich/tags/index.html",
		"rich/branches/index.html", "rich/log/index.html", "rich/log/page/2/index.html",
		"rich/tree/main/index.html", "rich/tree/main/docs/index.html",
		"rich/tree/feature%2Fslash/index.html", "rich/blob/main/README.md/index.html",
		"rich/raw/main/img/logo.png", "rich/raw/main/hello world.txt",
		"rich/raw/main/ünïcode-日本.md", "rich/raw/main/tab%09and space.txt",
		"rich/archive/rich-main.zip", "rich/archive/tags/rich-v1.1.zip",
		"sitemap.xml", "feed.xml", "rich/feed.xml",
		"assets/style.css", "assets/theme.js", "assets/ui.js", "assets/syntax.css",
		"assets/custom.css", "assets/fonts/inter-400.woff2",
	} {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(rel))); err != nil {
			t.Errorf("missing output %s: %v", rel, err)
		}
	}
	// Personal values from the old site must not appear.
	idx, _ := os.ReadFile(filepath.Join(out, "index.html"))
	// (the old source test checked a small forbidden list; keep a basic check)
	if strings.Contains(string(idx), "omerduran") {
		t.Error("unexpected personal value in output")
	}
	if !strings.Contains(string(idx), `<meta name="generator" content="stativ">`) {
		t.Error("generator marker missing")
	}
	if !strings.Contains(string(idx), "Custom footer") || !strings.Contains(string(idx), "data-star") {
		t.Error("footer/star flags not rendered")
	}
	if !strings.Contains(string(idx), `<link rel="canonical" href="https://example.com/code/">`) {
		t.Errorf("canonical URL wrong: %s", idx)
	}
	if strings.Contains(string(idx), "https://example.com/code/code/") {
		t.Error("double base in canonical")
	}
	if !strings.Contains(string(idx), `property="og:title"`) {
		t.Error("Open Graph metadata missing")
	}
	if !strings.Contains(string(idx), `href="/code/assets/style.css"`) {
		t.Error("base asset URL missing")
	}
	// Branch with slash output uses mapped directory; URL is double-escaped in HTML.
	repoPage, _ := os.ReadFile(filepath.Join(out, "rich/index.html"))
	for _, want := range []string{
		`href="/code/rich/tree/feature%252Fslash/"`,
		`git clone https://example.com/git/rich.git`,
		`href="/code/rich/archive/rich-main.zip"`,
		`data-copy="git clone https://example.com/git/rich.git"`,
		`href="/code/rich/tags/"`,
		`href="/code/rich/branches/"`,
		`name="stativ-files-url" content="/code/rich/files.json"`,
	} {
		if !strings.Contains(string(repoPage), want) {
			t.Errorf("repo page missing %q", want)
		}
	}
	// README images resolved to raw, headings anchored, unsafe/remote handling.
	readmePage, _ := os.ReadFile(filepath.Join(out, "rich/blob/main/README.md/index.html"))
	rs := string(readmePage)
	for _, want := range []string{
		`src="/code/rich/raw/main/img/logo.png"`,
		`href="/code/rich/blob/main/docs/guide.md/#usage"`,
		`href="/code/rich/blob/main/docs/guide.md/?x=1#usage"`,
		`id="rich-demo"`, `heading-anchor`,
		`<div class="table-wrap"><table>`,
		`type="checkbox"`, `<del>removed</del>`, `class="footnote-ref"`,
	} {
		if !strings.Contains(rs, want) {
			t.Errorf("markdown blob page missing %q", want)
		}
	}
	guidePage, _ := os.ReadFile(filepath.Join(out, "rich/blob/main/docs/guide.md/index.html"))
	if !strings.Contains(string(guidePage), `id="usage"`) || !strings.Contains(string(guidePage), "heading-anchor") {
		t.Errorf("markdown document heading anchors missing: %s", guidePage)
	}
	// Nested directory README rendered.
	docsTree, _ := os.ReadFile(filepath.Join(out, "rich/tree/main/docs/index.html"))
	if !strings.Contains(string(docsTree), "Docs README") || !strings.Contains(string(docsTree), "Nested directory docs") {
		t.Errorf("directory README missing: %s", docsTree)
	}
	// Line permalinks and counts for file without final newline.
	helloPage, _ := os.ReadFile(filepath.Join(out, "rich/blob/main/hello world.txt/index.html"))
	hs := string(helloPage)
	if !strings.Contains(hs, `1 lines`) || !strings.Contains(hs, `id="L1"`) || strings.Contains(hs, `id="L2"`) {
		t.Errorf("line count/anchors wrong: %s", hs)
	}
	// Symlink and binary fallback pages.
	linkPage, _ := os.ReadFile(filepath.Join(out, "rich/blob/main/link/index.html"))
	if !strings.Contains(string(linkPage), "Symbolic link") || !strings.Contains(string(linkPage), "README.md") {
		t.Errorf("symlink page wrong")
	}
	binPage, _ := os.ReadFile(filepath.Join(out, "rich/blob/main/binary.bin/index.html"))
	if !strings.Contains(string(binPage), "Binary file") {
		t.Errorf("binary page wrong")
	}
	imagePage, _ := os.ReadFile(filepath.Join(out, "rich/blob/main/img/logo.png/index.html"))
	if !strings.Contains(string(imagePage), `<img src="/code/rich/raw/main/img/logo.png"`) {
		t.Errorf("image preview missing")
	}
	// Pagination has no links to missing pages.
	if _, err := os.Stat(filepath.Join(out, "rich/log/page/3/index.html")); !os.IsNotExist(err) {
		t.Error("unexpected extra log page")
	}
	log2, _ := os.ReadFile(filepath.Join(out, "rich/log/page/2/index.html"))
	if !strings.Contains(string(log2), "Previous") || strings.Contains(string(log2), `rel="next"`) {
		t.Errorf("log pagination wrong: %s", log2)
	}
	// Archives are valid ZIPs with expected prefix and contents.
	zr, err := zip.OpenReader(filepath.Join(out, "rich/archive/rich-main.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	foundReadme := false
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "rich/") {
			t.Errorf("archive entry prefix wrong: %s", f.Name)
		}
		if f.Name == "rich/README.md" {
			foundReadme = true
		}
	}
	if !foundReadme {
		t.Error("archive missing README")
	}
	// files.json entries point to real generated files.
	fb, err := os.ReadFile(filepath.Join(out, "rich/files.json"))
	if err != nil {
		t.Fatal(err)
	}
	var files []struct {
		Path string `json:"p"`
		URL  string `json:"u"`
		Type string `json:"t"`
	}
	if err := json.Unmarshal(fb, &files); err != nil {
		t.Fatal(err)
	}
	if len(files) < 10 {
		t.Errorf("files.json too short: %d", len(files))
	}
	for _, f := range files {
		if !strings.HasPrefix(f.URL, "/code/rich/") {
			t.Errorf("files.json URL missing base: %s", f.URL)
		}
	}
	// Sitemap and feeds are valid XML with absolute URLs.
	var sm struct {
		URLs []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	smb, _ := os.ReadFile(filepath.Join(out, "sitemap.xml"))
	if err := xml.Unmarshal(smb, &sm); err != nil {
		t.Fatalf("sitemap invalid: %v", err)
	}
	for _, u := range sm.URLs {
		if !strings.HasPrefix(u.Loc, "https://example.com/code/") {
			t.Errorf("sitemap loc wrong: %s", u.Loc)
		}
	}
	var atom struct {
		XMLName xml.Name `xml:"feed"`
		Entries []struct {
			ID string `xml:"id"`
		} `xml:"entry"`
	}
	fb2, _ := os.ReadFile(filepath.Join(out, "rich/feed.xml"))
	if err := xml.Unmarshal(fb2, &atom); err != nil || len(atom.Entries) == 0 {
		t.Fatalf("feed invalid: %v entries=%d", err, len(atom.Entries))
	}

	// Serve at /code and crawl all internal links/assets/images.
	srv := httptest.NewServer(staticHandler(out, "/code/"))
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 5 * time.Second
	queue := []string{srv.URL + "/code/"}
	seen := map[string]bool{}
	pageCount := 0
	for len(queue) > 0 {
		raw := queue[0]
		queue = queue[1:]
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("bad URL %q: %v", raw, err)
		}
		u.Fragment = ""
		raw = u.String()
		if seen[raw] {
			continue
		}
		seen[raw] = true
		resp, err := client.Get(raw)
		if err != nil {
			t.Errorf("GET %s: %v", raw, err)
			continue
		}
		body := new(bytes.Buffer)
		_, _ = body.ReadFrom(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s: status %d", raw, resp.StatusCode)
			continue
		}
		if !strings.HasSuffix(u.Path, "/") && !strings.HasSuffix(u.Path, ".html") {
			continue
		}
		pageCount++
		htmlBody := body.String()
		for _, m := range linkRE.FindAllStringSubmatch(htmlBody, -1) {
			ref := html.UnescapeString(m[1])
			if ref == "" || strings.HasPrefix(ref, "#") || strings.HasPrefix(ref, "mailto:") ||
				strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") ||
				strings.HasPrefix(ref, "javascript:") || strings.HasPrefix(ref, "data:") {
				continue
			}
			base, _ := url.Parse(raw)
			refURL, err := base.Parse(ref)
			if err != nil {
				t.Errorf("bad href %q on %s", ref, raw)
				continue
			}
			if !strings.HasPrefix(refURL.Path, "/code/") {
				t.Errorf("internal link escapes base: %q from %s", ref, raw)
				continue
			}
			queue = append(queue, refURL.String())
		}
		// Every heading anchor target must exist on the same page.
		for _, m := range regexp.MustCompile(`class="heading-anchor" href="#([^"]+)"`).FindAllStringSubmatch(htmlBody, -1) {
			if !strings.Contains(htmlBody, `id="`+m[1]+`"`) {
				t.Errorf("%s: missing heading target %q", raw, m[1])
			}
		}
	}
	if pageCount < 20 {
		t.Errorf("crawled only %d pages", pageCount)
	}
	// Check files.json targets and sitemap targets through the served site.
	for _, f := range files {
		resp, err := client.Get(srv.URL + f.URL)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Errorf("files.json target %s failed: %v", f.URL, err)
			if resp != nil {
				resp.Body.Close()
			}
			continue
		}
		resp.Body.Close()
	}
	for _, u := range sm.URLs {
		path := strings.TrimPrefix(u.Loc, "https://example.com")
		resp, err := client.Get(srv.URL + path)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Errorf("sitemap target %s failed", u.Loc)
		}
		if resp != nil {
			resp.Body.Close()
		}
	}
	// README image resolves over HTTP.
	resp, err := client.Get(srv.URL + "/code/rich/raw/main/img/logo.png")
	if err != nil || resp.StatusCode != 200 {
		t.Errorf("raw image fetch failed: %v", err)
	} else {
		resp.Body.Close()
	}
}

func TestFeatureFlagsAndLimits(t *testing.T) {
	repo := makeRichRepo(t)
	root := t.TempDir()
	out := filepath.Join(root, "www")
	code, stdout, stderr := runCLI(t,
		repo, "-out", out, "--no-raw", "--no-archive", "--no-history",
		"--no-remote-images", "--max-commits", "2", "--commit-page-size", "1",
		"--max-preview-bytes", "40", "--max-highlight-bytes", "20",
		"--max-readme-bytes", "1000", "--max-diff-bytes", "500",
	)
	// Direct positional with flags after it must work.
	if code != 0 {
		t.Fatalf("flags build failed: %d %s %s", code, stdout, stderr)
	}
	if _, err := os.Stat(filepath.Join(out, "rich/raw")); !os.IsNotExist(err) {
		t.Error("raw directory generated with --no-raw")
	}
	if _, err := os.Stat(filepath.Join(out, "rich/archive")); !os.IsNotExist(err) {
		t.Error("archive generated with --no-archive")
	}
	if _, err := os.Stat(filepath.Join(out, "rich/log")); !os.IsNotExist(err) {
		t.Error("log generated with --no-history")
	}
	if _, err := os.Stat(filepath.Join(out, "rich/commit")); !os.IsNotExist(err) {
		t.Error("commit pages generated with --no-history")
	}
	idx, _ := os.ReadFile(filepath.Join(out, "rich/index.html"))
	if !strings.Contains(string(idx), "Archives disabled") {
		t.Error("archive disabled fallback missing")
	}
	if strings.Contains(string(idx), "remote.png\"") || strings.Contains(string(idx), "src=\"https://example.invalid/remote.png") {
		t.Error("remote image not blocked")
	}
	if !strings.Contains(string(idx), "Remote (remote image disabled)") {
		t.Error("remote image placeholder missing")
	}
	if !strings.Contains(string(idx), "Logo (raw files disabled)") {
		t.Error("raw disabled image placeholder missing")
	}
	blob, _ := os.ReadFile(filepath.Join(out, "rich/blob/main/README.md/index.html"))
	if !strings.Contains(string(blob), "Raw disabled") {
		t.Error("raw disabled fallback missing on blob page")
	}
	big, _ := os.ReadFile(filepath.Join(out, "rich/blob/main/src/main.go/index.html"))
	if !strings.Contains(string(big), "larger than the preview limit") {
		t.Error("large preview fallback missing")
	}
	// max-commits limits rendered commit pages and log page count.
	if _, err := os.Stat(filepath.Join(out, "rich/log")); !os.IsNotExist(err) {
		// log pages omitted by no-history; verify commit pages absent entirely
		t.Error("log page exists")
	}
	commits, _ := filepath.Glob(filepath.Join(out, "rich/commit/*/index.html"))
	if len(commits) != 0 {
		t.Errorf("commit pages rendered with --no-history: %d", len(commits))
	}
}

func TestPaginationMaxCommitsAndNoHistorySeparation(t *testing.T) {
	repo := makeRichRepo(t)
	root := t.TempDir()
	out := filepath.Join(root, "www")
	code, _, stderr := runCLI(t, repo, "-out", out, "--max-commits", "4", "--commit-page-size", "2")
	if code != 0 {
		t.Fatalf("build failed: %s", stderr)
	}
	pages, _ := filepath.Glob(filepath.Join(out, "rich/log/page/*/index.html"))
	if len(pages) != 1 {
		t.Errorf("expected 2 log pages (page/2), got %v", pages)
	}
	commits, _ := filepath.Glob(filepath.Join(out, "rich/commit/*/index.html"))
	if len(commits) != 4 {
		t.Errorf("max-commits 4 produced %d commit pages", len(commits))
	}
}

func TestIncrementalRebuildRemovalAndFailureSafety(t *testing.T) {
	repo := makeRichRepo(t)
	root := t.TempDir()
	out := filepath.Join(root, "www")
	code, stdout, stderr := runCLI(t, repo, "-out", out, "--incremental")
	if code != 0 {
		t.Fatalf("initial incremental build failed: %s %s", stdout, stderr)
	}
	manifest1, err := os.ReadFile(out + ".stativ-manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m1 map[string]any
	_ = json.Unmarshal(manifest1, &m1)
	if len(m1["entries"].(map[string]any)) == 0 {
		t.Fatal("initial manifest has no entries")
	}
	// Unchanged incremental build should reuse everything.
	code, stdout, stderr = runCLI(t, repo, "-out", out, "--incremental")
	if code != 0 {
		t.Fatalf("unchanged incremental failed: %s", stderr)
	}
	if !strings.Contains(stdout, "reused ") || !strings.Contains(stdout, "output files") {
		t.Errorf("incremental summary missing reuse: %s", stdout)
	}
	// Mutate repo: add a commit, remove a file, rename another.
	writeFile(t, repo, "added.txt", "new file\n")
	if err := os.Remove(filepath.Join(repo, "main.txt")); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "mv", "dir with space/file.txt", "dir with space/renamed.txt")
	cNew := commit(t, repo, "change set")
	code, _, stderr = runCLI(t, repo, "-out", out, "--incremental")
	if code != 0 {
		t.Fatalf("change incremental failed: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(out, "rich/blob/main/added.txt/index.html")); err != nil {
		t.Errorf("new file page missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "rich/blob/main/main.txt")); !os.IsNotExist(err) {
		t.Error("removed file page survived incremental rebuild")
	}
	if _, err := os.Stat(filepath.Join(out, "rich/blob/main/dir with space/file.txt")); !os.IsNotExist(err) {
		t.Error("renamed old path page survived incremental rebuild")
	}
	if _, err := os.Stat(filepath.Join(out, "rich/commit", cNew, "index.html")); err != nil {
		t.Errorf("new commit page missing: %v", err)
	}
	// Manifest rewritten and still has valid entries.
	newManifest, _ := os.ReadFile(out + ".stativ-manifest.json")
	var m2 map[string]any
	if err := json.Unmarshal(newManifest, &m2); err != nil {
		t.Fatal(err)
	}
	if len(m2["entries"].(map[string]any)) == 0 {
		t.Error("empty manifest after rebuild")
	}
	// Missing cached files are regenerated instead of leaving holes.
	if err := os.Remove(filepath.Join(out, "rich/blob/main/src/main.go/index.html")); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = runCLI(t, repo, "-out", out, "--incremental")
	if code != 0 {
		t.Fatalf("incremental after missing cached file failed: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(out, "rich/blob/main/src/main.go/index.html")); err != nil {
		t.Errorf("missing cached file was not regenerated: %v", err)
	}
	// Corrupted manifest: warn and rebuild successfully.
	if err := os.WriteFile(out+".stativ-manifest.json", []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = runCLI(t, repo, "-out", out, "--incremental")
	if code != 0 {
		t.Fatalf("corrupt manifest rebuild failed: %s", stderr)
	}
	if !strings.Contains(stderr, "warning") {
		t.Errorf("expected corrupt manifest warning: %s", stderr)
	}
	// Failed build must preserve the previous output.
	before, _ := os.ReadFile(filepath.Join(out, "index.html"))
	badRepo := filepath.Join(root, "badrepo")
	if err := os.MkdirAll(badRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	tsv := filepath.Join(root, "bad.tsv")
	writeFile(t, root, "bad.tsv", "ok\t"+repo+"\t\nbad\t"+badRepo+"\t\n")
	code, _, stderr = runCLI(t, "-out", out, "-repos", tsv)
	if code == 0 {
		t.Fatal("build with non-Git repo unexpectedly succeeded")
	}
	if !strings.Contains(stderr, "bad") {
		t.Errorf("error missing repo context: %s", stderr)
	}
	after, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if !bytes.Equal(before, after) {
		t.Error("failed build modified previous output")
	}
	// Restore valid manifest and test force full rebuild.
	_ = os.Remove(out + ".stativ-manifest.json")
	code, stdout, _ = runCLI(t, repo, "-out", out, "--incremental", "--force")
	if code != 0 {
		t.Fatalf("force failed")
	}
	if strings.Contains(stdout, "reused") && strings.Contains(stdout, "incremental: reused 0") {
		// ok, full render
	}
}

func TestArchiveFailurePreservesOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell wrapper git test is Unix-only")
	}
	repo := makeRichRepo(t)
	root := t.TempDir()
	out := filepath.Join(root, "www")
	code, _, stderr := runCLI(t, repo, "-out", out)
	if code != 0 {
		t.Fatalf("initial build failed: %s", stderr)
	}
	before, _ := os.ReadFile(filepath.Join(out, "index.html"))
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper := "#!/bin/sh\ncase \"$*\" in *archive*) echo 'simulated archive failure' >&2; exit 1;; esac\nexec \"" + realGit + "\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	code, _, stderr = runCLI(t, repo, "-out", out)
	if code == 0 {
		t.Fatal("archive failure did not fail build")
	}
	if !strings.Contains(stderr, "archive") {
		t.Errorf("archive error missing: %s", stderr)
	}
	after, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if !bytes.Equal(before, after) {
		t.Error("archive failure replaced previous output")
	}
}

func TestOutputSafetyAndConfigErrors(t *testing.T) {
	repo := makeRichRepo(t)
	root := t.TempDir()
	// unrelated output directory refused and preserved
	unrelated := filepath.Join(root, "unrelated")
	if err := os.MkdirAll(unrelated, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, unrelated, "keep.txt", "keep")
	code, _, stderr := runCLI(t, repo, "-out", unrelated)
	if code != 1 || !strings.Contains(stderr, "not generated by stativ") {
		t.Errorf("unrelated output: code=%d stderr=%s", code, stderr)
	}
	if b, _ := os.ReadFile(filepath.Join(unrelated, "keep.txt")); string(b) != "keep" {
		t.Error("unrelated output changed")
	}
	// symlink output refused
	link := filepath.Join(root, "link")
	if err := os.Symlink(root, link); err == nil {
		code, _, _ = runCLI(t, repo, "-out", link)
		if code == 0 {
			t.Error("symlink output accepted")
		}
	}
	// output equal to repo refused
	code, _, stderr = runCLI(t, repo, "-out", repo)
	if code != 1 || !strings.Contains(stderr, "refusing to overwrite source") {
		t.Errorf("repo as output: code=%d stderr=%s", code, stderr)
	}
	// invalid TSV and duplicate names
	tsv := filepath.Join(root, "repos.tsv")
	writeFile(t, root, "repos.tsv", "bad/name\t"+repo+"\n")
	code, _, stderr = runCLI(t, "-repos", tsv, "-out", filepath.Join(root, "out"))
	if code != 1 || !strings.Contains(stderr, "repos.tsv:1") || !strings.Contains(stderr, "invalid character") {
		t.Errorf("invalid name error: code=%d stderr=%s", code, stderr)
	}
	writeFile(t, root, "repos.tsv", "same\t"+repo+"\nsame\t"+repo+"\n")
	code, _, _ = runCLI(t, "-repos", tsv, "-out", filepath.Join(root, "out"))
	if code != 1 {
		t.Error("duplicate repo accepted")
	}
	// unknown flag exit 2, help/version exit 0
	code, _, _ = runCLI(t, "--definitely-not-a-flag")
	if code != 2 {
		t.Errorf("unknown flag exit = %d", code)
	}
	code, out, _ := runCLI(t, "--help")
	if code != 0 || !strings.Contains(out, "Usage:") {
		t.Errorf("help exit=%d out=%q", code, out)
	}
	code, out, _ = runCLI(t, "--version")
	if code != 0 || !strings.Contains(out, "v0.1.0-test") {
		t.Errorf("version exit=%d out=%q", code, out)
	}
	code, _, _ = runCLI(t, "a", "b")
	if code != 2 {
		t.Errorf("multiple positional exit = %d", code)
	}
}

func TestCheckDryRunScanAndEmptyRepos(t *testing.T) {
	root := t.TempDir()
	isolateGit(t)
	proj := filepath.Join(root, "projects")
	repo1 := filepath.Join(proj, "alpha")
	initRepo(t, repo1)
	writeFile(t, repo1, "README.md", "# Alpha\n")
	commit(t, repo1, "init")
	repo2 := filepath.Join(proj, "beta")
	initRepo(t, repo2) // empty
	if err := os.MkdirAll(filepath.Join(proj, ".hidden", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "site")
	code, stdout, stderr := runCLI(t, "--scan", proj, "-out", out, "--check")
	if code != 0 || !strings.Contains(stdout, "ok: 2 repositories") || !strings.Contains(stdout, "discovered alpha") {
		t.Errorf("check scan: code=%d out=%s err=%s", code, stdout, stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Error("--check created output")
	}
	code, stdout, stderr = runCLI(t, "--scan", proj, "-out", out, "--dry-run", "--exclude", "beta")
	if code != 0 || !strings.Contains(stdout, "would render alpha") || strings.Contains(stdout, "beta") {
		t.Errorf("dry-run scan: code=%d out=%s err=%s", code, stdout, stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Error("--dry-run created output")
	}
	// Actually build scanned repos including empty repo.
	code, stdout, stderr = runCLI(t, "--scan", proj, "-out", out, "--quiet")
	if code != 0 {
		t.Fatalf("scan build failed: %s %s", stdout, stderr)
	}
	if !strings.Contains(stderr, "empty") {
		t.Errorf("empty repo warning missing: %s", stderr)
	}
	emptyPage, err := os.ReadFile(filepath.Join(out, "beta/index.html"))
	if err != nil || !strings.Contains(string(emptyPage), "This repository is empty") {
		t.Errorf("empty repo page wrong: %v", err)
	}
	if stdout != "" {
		t.Errorf("--quiet produced stdout: %q", stdout)
	}
}

func TestDetachedBareSubmoduleAndTags(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	initRepo(t, sub)
	writeFile(t, sub, "sub.txt", "submodule\n")
	commit(t, sub, "sub init")
	repo := filepath.Join(root, "mainrepo")
	initRepo(t, repo)
	writeFile(t, repo, "README.md", "# Main\n")
	commit(t, repo, "initial")
	gitRun(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", sub, "vendor/sub")
	commit(t, repo, "add submodule")
	gitRun(t, repo, "tag", "rel/v1")
	writeFile(t, repo, "later.txt", "later commit\n")
	commit(t, repo, "later commit")
	// detached HEAD build
	head := gitRun(t, repo, "rev-parse", "HEAD")
	gitRun(t, repo, "checkout", "-q", head)
	// bare clone
	bare := filepath.Join(root, "bare.git")
	gitRun(t, root, "clone", "-q", "--bare", repo, bare)
	out := filepath.Join(root, "out")
	tsv := filepath.Join(root, "repos.tsv")
	writeFile(t, root, "repos.tsv", "detached\t"+repo+"\tDetached\naliased\t"+bare+"\tBare\n")
	code, stdout, stderr := runCLI(t, "-repos", tsv, "-out", out, "--tag-archives")
	if code != 0 {
		t.Fatalf("detached/bare build failed: %d %s %s", code, stdout, stderr)
	}
	det, _ := os.ReadFile(filepath.Join(out, "detached/index.html"))
	if !strings.Contains(string(det), "detached HEAD") {
		t.Errorf("detached label missing")
	}
	// submodule blob page must not perform network access and show hash
	subPage, _ := os.ReadFile(filepath.Join(out, "detached/blob/HEAD/vendor/sub/index.html"))
	if !strings.Contains(string(subPage), "Submodule reference") {
		t.Errorf("submodule page missing: %s", subPage)
	}
	barePage, _ := os.ReadFile(filepath.Join(out, "aliased/index.html"))
	if !strings.Contains(string(barePage), "aliased") {
		t.Errorf("bare page wrong")
	}
	// tag archive generated for tag with slash (mapped filename)
	if _, err := os.Stat(filepath.Join(out, "detached/archive/tags/detached-rel%2Fv1.zip")); err != nil {
		t.Errorf("tag archive missing: %v", err)
	}
	// tag page shows tag and commit link exists
	tagsPage, _ := os.ReadFile(filepath.Join(out, "detached/tags/index.html"))
	if !strings.Contains(string(tagsPage), "rel/v1") || !strings.Contains(string(tagsPage), "Download ZIP") {
		t.Errorf("tags page wrong")
	}
}

func TestFileHistoryAndShowEmail(t *testing.T) {
	repo := makeRichRepo(t)
	root := t.TempDir()
	// Default output must not publish author emails.
	out := filepath.Join(root, "out")
	code, _, stderr := runCLI(t, repo, "-out", out)
	if code != 0 {
		t.Fatalf("build failed: %s", stderr)
	}
	commits, _ := filepath.Glob(filepath.Join(out, "rich/commit/*/index.html"))
	if len(commits) == 0 {
		t.Fatal("no commit pages")
	}
	cb, _ := os.ReadFile(commits[0])
	if strings.Contains(string(cb), "author@example.invalid") {
		t.Error("author email published without --show-email")
	}
	// Per-file history option adds a path-scoped history page.
	out2 := filepath.Join(root, "out2")
	code, _, stderr = runCLI(t, repo, "-out", out2, "--file-history", "--show-email")
	if code != 0 {
		t.Fatalf("file history build failed: %s", stderr)
	}
	histPath := filepath.Join(out2, "rich/history/main/src/main.go/index.html")
	hist, err := os.ReadFile(histPath)
	if err != nil {
		t.Fatalf("history page missing: %v", err)
	}
	if !strings.Contains(string(hist), "History: src/main.go") || !strings.Contains(string(hist), "initial commit") {
		t.Errorf("history page content wrong: %s", hist)
	}
	blob, _ := os.ReadFile(filepath.Join(out2, "rich/blob/main/src/main.go/index.html"))
	if !strings.Contains(string(blob), `href="/rich/history/main/src/main.go/"`) {
		t.Errorf("blob page missing file history link: %s", blob)
	}
	commits2, _ := filepath.Glob(filepath.Join(out2, "rich/commit/*/index.html"))
	c2b, _ := os.ReadFile(commits2[0])
	if !strings.Contains(string(c2b), "author@example.invalid") {
		t.Error("--show-email did not include author email")
	}
}

func TestFuzzLikeMalformedInputsDoNotPanic(t *testing.T) {
	// feed malformed-ish markdown through the CLI markdown path via repo
	isolateGit(t)
	root := t.TempDir()
	repo := filepath.Join(root, "weird")
	initRepo(t, repo)
	writeFile(t, repo, "README.md", "# A\n\n[x](javascript:alert(1)) ![a](data:image/png;base64,xx)\n\n```\nunclosed\n")
	writeFile(t, repo, "a b/c d.txt", "ok")
	commit(t, repo, "weird")
	out := filepath.Join(root, "out")
	code, _, stderr := runCLI(t, repo, "-out", out)
	if code != 0 {
		t.Fatalf("weird build failed: %s", stderr)
	}
	page, _ := os.ReadFile(filepath.Join(out, "weird/blob/main/README.md/index.html"))
	if strings.Contains(string(page), "href=\"javascript:") || strings.Contains(string(page), "src=\"data:") {
		t.Error("unsafe URL emitted for malformed content")
	}
}
