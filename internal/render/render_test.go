package render

import (
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/omerdduran/stativ/internal/git"
	"github.com/omerdduran/stativ/internal/output"
	"github.com/omerdduran/stativ/internal/paths"
)

func testTree() *git.Tree {
	return &git.Tree{
		Files: map[string]git.TreeEntry{
			"README.md":               {Path: "README.md", Type: "blob", Mode: "100644"},
			"logo.png":                {Path: "logo.png", Type: "blob", Mode: "100644"},
			"docs/guide.md":           {Path: "docs/guide.md", Type: "blob", Mode: "100644"},
			"docs/img/диаграмма.png":  {Path: "docs/img/диаграмма.png", Type: "blob", Mode: "100644"},
			"dir with space/file.txt": {Path: "dir with space/file.txt", Type: "blob", Mode: "100644"},
		},
		Dirs: map[string][]git.TreeEntry{
			"":               {},
			"docs":           {},
			"docs/img":       {},
			"dir with space": {},
		},
	}
}

func testURLs(t *testing.T) URLs {
	t.Helper()
	s, err := paths.NewSite("/code")
	if err != nil {
		t.Fatal(err)
	}
	return URLs{Site: s}
}

func TestMarkdownLinksImagesAndSafety(t *testing.T) {
	md := `# Title

## Usage
## Usage
## Ünïcode heading!
## C++ & Go

[guide](docs/guide.md#usage)
[parent](docs/../docs/guide.md?raw=1#usage)
[encoded](dir%20with%20space/file.txt)
[root](/docs/guide.md)
[root site](/not-in-repo)
[external](https://example.com/x?y=1#z)
[mail](mailto:test@example.com)
[fragment](#usage)
[missing](missing.md)
[js](javascript:alert(1))
[data](data:text/html,hi)
[proto](//evil.example/x)
[unsafe](foo
bar)

![local](logo.png "Logo title")
![nested](docs/img/%D0%B4%D0%B8%D0%B0%D0%B3%D1%80%D0%B0%D0%BC%D0%BC%D0%B0.png)
![parent](../README.md)
![remote](https://example.com/x.png)
![jsimg](javascript:alert(1))

| A | B |
|---|---|
| 1 | 2 |

- [x] done

Footnote[^1].

[^1]: note

<script>alert(1)</script>

~~del~~
`
	out, err := renderMarkdown(md, testTree(), "demo", "main", "README.md", testURLs(t), true, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<h1 id="title">Title`,
		`id="usage"`,
		`id="usage-1"`,
		`id="ünïcode-heading"`,
		`id="c-go"`,
		`class="heading-anchor" href="#title"`,
		`href="/code/demo/blob/main/docs/guide.md/#usage"`,
		`href="/code/demo/blob/main/docs/guide.md/?raw=1#usage"`,
		`href="/code/demo/blob/main/dir%20with%20space/file.txt/"`,
		`href="/code/demo/blob/main/docs/guide.md/"`,
		`href="/not-in-repo"`,
		`href="https://example.com/x?y=1#z"`,
		`href="mailto:test@example.com"`,
		`href="#usage"`,
		`<span class="link-unresolved" title="Unresolved link">missing</span>`,
		`<span class="link-blocked" title="Unsafe link removed">js</span>`,
		`<span class="link-blocked" title="Unsafe link removed">data</span>`,
		`<span class="link-blocked" title="Unsafe link removed">proto</span>`,
		`<img src="/code/demo/raw/main/logo.png" alt="local" title="Logo title" loading="lazy" decoding="async">`,
		`src="/code/demo/raw/main/docs/img/%D0%B4%D0%B8%D0%B0%D0%B3%D1%80%D0%B0%D0%BC%D0%BC%D0%B0.png"`,
		`<span class="img-blocked" role="img" aria-label="parent (image not found)">`,
		`src="https://example.com/x.png"`,
		`<span class="img-blocked" role="img" aria-label="jsimg (unsafe image removed)">`,
		`<div class="table-wrap"><table>`,
		`type="checkbox"`,
		`class="footnote-ref"`,
		`<del>del</del>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown output missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "<script>") {
		t.Error("raw HTML script rendered")
	}
	if strings.Contains(out, "href=\"javascript") || strings.Contains(out, "src=\"javascript") {
		t.Error("unsafe javascript URL emitted")
	}
	// First H1 must not be removed.
	if !strings.Contains(out, "<h1") {
		t.Error("first H1 removed")
	}
}

func TestMarkdownRemoteAndRawDisabled(t *testing.T) {
	md := `![local](logo.png)
![remote](https://example.com/x.png)
[guide](docs/guide.md)
`
	out, err := renderMarkdown(md, testTree(), "demo", "main", "README.md", testURLs(t), false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "raw files disabled") {
		t.Errorf("local image not blocked with raw disabled: %s", out)
	}
	if !strings.Contains(out, "remote image disabled") {
		t.Errorf("remote image not blocked: %s", out)
	}
	if strings.Contains(out, "<img") {
		t.Errorf("img emitted while disabled: %s", out)
	}
	if !strings.Contains(out, `href="/code/demo/blob/main/docs/guide.md/"`) {
		t.Errorf("file links should still work without raw: %s", out)
	}
}

func TestMarkdownNestedDirectoryResolution(t *testing.T) {
	md := `[root](../README.md)
[guide](guide.md#usage)
![sibling image](img/диаграмма.png)
[escape](../../outside.md)
![root-relative image](/logo.png)
`
	out, err := renderMarkdown(md, testTree(), "demo", "main", "docs/README.md", testURLs(t), true, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`href="/code/demo/blob/main/README.md/"`,
		`href="/code/demo/blob/main/docs/guide.md/#usage"`,
		`src="/code/demo/raw/main/docs/img/%D0%B4%D0%B8%D0%B0%D0%B3%D1%80%D0%B0%D0%BC%D0%BC%D0%B0.png"`,
		`<span class="link-unresolved"`,
		`src="/code/demo/raw/main/logo.png"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("nested markdown missing %q\n%s", want, out)
		}
	}
}

func TestHighlightFileLineAnchors(t *testing.T) {
	html := HighlightFile("main.go", "", "package main\nfunc main() {}", true)
	for _, want := range []string{
		`<span class="line" id="L1">`,
		`href="#L1" data-line="1"`,
		`<span class="line" id="L2">`,
		`href="#L2" data-line="2"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("highlight missing %q: %s", want, html)
		}
	}
	if strings.Contains(html, `id="L3"`) {
		t.Error("extra line generated for file without final newline")
	}
	html = HighlightFile("x.txt", "", "a<script>\nline2\n", false)
	if strings.Contains(html, "<script>") || !strings.Contains(html, "&lt;script&gt;") {
		t.Errorf("plain code not escaped: %s", html)
	}
	if !strings.Contains(html, `id="L2"`) {
		t.Errorf("trailing newline should not create extra line: %s", html)
	}
	empty := HighlightFile("empty.txt", "", "", false)
	if !strings.Contains(empty, `data-code`) {
		t.Errorf("empty file render = %s", empty)
	}
}

func TestURLs(t *testing.T) {
	u := testURLs(t)
	tests := []struct {
		got, want string
	}{
		{urlOf(u.Root()), "/code/"},
		{urlOf(u.RepoRoot("demo")), "/code/demo/"},
		{urlOf(u.Tree("demo", "main", "")), "/code/demo/tree/main/"},
		{urlOf(u.Tree("demo", "feature/x", "dir with space")), "/code/demo/tree/feature%252Fx/dir%20with%20space/"},
		{urlOf(u.Blob("demo", "main", "hello world.txt")), "/code/demo/blob/main/hello%20world.txt/"},
		{urlOf(u.Raw("demo", "main", "hello world.txt")), "/code/demo/raw/main/hello%20world.txt"},
		{urlOf(u.Log("demo", "main", true)), "/code/demo/log/"},
		{urlOf(u.LogPage("demo", "main", true, 2)), "/code/demo/log/page/2/"},
		{urlOf(u.LogPage("demo", "feature/x", false, 2)), "/code/demo/log/feature%252Fx/page/2/"},
		{urlOf(u.Commit("demo", "abc123")), "/code/demo/commit/abc123/"},
		{urlOf(u.BranchArchive("demo", "main")), "/code/demo/archive/demo-main.zip"},
		{urlOf(u.TagArchive("demo", "v1.0")), "/code/demo/archive/tags/demo-v1.0.zip"},
		{urlOf(u.FilesIndex("demo", "main", true)), "/code/demo/files.json"},
		{urlOf(u.Tags("demo")), "/code/demo/tags/"},
		{urlOf(u.Branches("demo")), "/code/demo/branches/"},
	}
	for i, tc := range tests {
		if tc.got != tc.want {
			t.Errorf("url case %d = %q, want %q", i, tc.got, tc.want)
		}
	}
	// filesystem paths stay unescaped mapped segments
	_, rel := u.Blob("demo", "main", "hello world.txt")
	if rel != "demo/blob/main/hello world.txt/index.html" {
		t.Errorf("blob rel = %q", rel)
	}
	_, rel = u.Tree("demo", "feature/x", "")
	if rel != "demo/tree/feature%2Fx/index.html" {
		t.Errorf("branch slash rel = %q", rel)
	}
}

func urlOf(a, _ string) string { return a }

func TestSyntaxCSSHasBothThemes(t *testing.T) {
	b, err := syntaxCSS()
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	for _, want := range []string{`.chroma`, `:root[data-theme="light"] .chroma`, `@media (prefers-color-scheme: light)`} {
		if !strings.Contains(css, want) {
			t.Errorf("syntax CSS missing %q", want)
		}
	}
}

func TestRenderExtrasXML(t *testing.T) {
	dir := t.TempDir()
	w, err := output.NewWriter(dir)
	if err != nil {
		t.Fatal(err)
	}
	sink := output.NewSink(w, "", nil, false)
	opts := Options{Site: "Code", Base: "/code", SiteURL: "https://example.com/code", GeneratedAt: testTime(), RenderVersion: SchemaVersion}
	r, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	c := git.Commit{Hash: strings.Repeat("a", 40), Subject: "hello <world> & friends", Author: "A & B", Date: testTime()}
	in := ExtrasInput{
		IndexURL: "/code/",
		Pages: []PageRef{
			{URL: "/code/demo/"},
			{URL: "/code/demo/commit/" + c.Hash + "/"},
			{URL: "/code/demo/log/page/2/"},
			{URL: "/code/demo/blob/main/a b.txt/"},
		},
		Repos: []FeedRepo{{Name: "demo", Branch: "main", Commit: c.Hash, Commits: []git.Commit{c}}},
	}
	if err := r.RenderExtras(context.Background(), sink, in); err != nil {
		t.Fatal(err)
	}
	sm, err := os.ReadFile(filepath.Join(dir, "sitemap.xml"))
	if err != nil {
		t.Fatal(err)
	}
	var sitemap struct {
		URLs []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(sm, &sitemap); err != nil {
		t.Fatalf("invalid sitemap XML: %v\n%s", err, sm)
	}
	if len(sitemap.URLs) != 3 {
		t.Errorf("sitemap URLs = %+v", sitemap.URLs)
	}
	for _, u := range sitemap.URLs {
		if strings.HasPrefix(u.Loc, "https://example.com/code/code/") {
			t.Errorf("double base in sitemap: %s", u.Loc)
		}
		if strings.Contains(u.Loc, "/commit/") || strings.Contains(u.Loc, "/log/page/") {
			t.Errorf("sitemap includes excluded page: %s", u.Loc)
		}
	}
	feed, err := os.ReadFile(filepath.Join(dir, "demo", "feed.xml"))
	if err != nil {
		t.Fatal(err)
	}
	var atom struct {
		XMLName xml.Name `xml:"feed"`
		Title   string   `xml:"title"`
		Entries []struct {
			Title string `xml:"title"`
			ID    string `xml:"id"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(feed, &atom); err != nil {
		t.Fatalf("invalid Atom XML: %v\n%s", err, feed)
	}
	if len(atom.Entries) != 1 || !strings.Contains(atom.Entries[0].Title, "hello <world>") {
		t.Errorf("atom = %+v", atom)
	}
	if _, err := os.Stat(filepath.Join(dir, "feed.xml")); err != nil {
		t.Errorf("site feed missing: %v", err)
	}
}

func testTime() time.Time { return time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC) }
