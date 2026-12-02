package main

import (
	"bytes"
	"fmt"
	"html"
	"html/template"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	chhtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

type Renderer struct {
	out    string
	site   string
	owner  string
	home   string
	footer template.HTML
	star   bool
	repos  []*Repo
	byName map[string]*Repo
}

// pageMeta carries the site-wide strings every page template needs.
type pageMeta struct {
	Site   string
	Home   string
	Footer template.HTML
	Star   bool
}

func (r *Renderer) meta() pageMeta {
	return pageMeta{Site: r.site, Home: r.home, Footer: r.footer, Star: r.star}
}

func (r *Renderer) title(name string) string {
	if r.owner == "" {
		return name
	}
	return name + " — " + r.owner
}

func escPath(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

func pageURL(repo, kind, ref, p string) string {
	base := urlBase + "/" + escPath(repo) + "/"
	switch kind {
	case "root":
		return base
	case "log":
		return base + "log/"
	case "raw":
		return base + "raw/" + escPath(ref) + "/" + escPath(p)
	case "tree":
		if p == "" {
			return base + "tree/" + escPath(ref) + "/"
		}
		return base + "tree/" + escPath(ref) + "/" + escPath(p) + "/"
	case "blob":
		return base + "blob/" + escPath(ref) + "/" + escPath(p) + "/"
	case "commit":
		return base + "commit/" + escPath(p) + "/"
	}
	return base
}

func humanSize(n int64) string {
	switch {
	case n == 0:
		return ""
	case n < 1024:
		return itoa(n) + " B"
	case n < 1024*1024:
		return itoa(n/1024) + " KB"
	default:
		return itoa(n/(1024*1024)) + " MB"
	}
}

func itoa(n int64) string {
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

func (r *Renderer) write(rel string, data []byte) error {
	p := filepath.Join(r.out, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

var tpl = template.Must(template.New("p").Funcs(template.FuncMap{
	"rel": relTime,
	"short": func(s string) string {
		if len(s) > 7 {
			return s[:7]
		}
		return s
	},
	"size": humanSize,
	"esc":  escPath,
	"url":  pageURL,
	"star": func() string { return starPre },
	"nourl": func(u string) string {
		u = strings.TrimPrefix(u, "https://")
		return strings.TrimPrefix(u, "http://")
	},
	"builddate": func() string {
		return buildDate.Format("2 Jan 2006")
	},
	"base": withBase,
	"join": func(a, b string) string {
		if a == "" {
			return b
		}
		return a + "/" + b
	},
}).Parse(`
{{define "head"}}<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow, noarchive">
<title>{{.Title}}</title>
<link rel="stylesheet" href="{{base "/assets/style.css"}}">
<link rel="stylesheet" href="{{base "/assets/syntax-dark.css"}}">
</head>
<body>
<main id="main-content">
<div class="container">
{{end}}

{{define "foot"}}
</div>
</main>
<footer>
  <div class="container">
    <div class="foot-copy">
      {{if .Footer}}{{.Footer}}{{else}}<p>Generated with stativ.</p>{{end}}
      <p class="foot-updated">Updated {{builddate}}</p>
    </div>
  </div>{{if .Star}}
  <div class="star-wrap">
    <div class="star" data-star role="img" aria-label="Sirius, the brightest star in the night sky">
      <pre class="star-art" data-star-art aria-hidden="true">{{star}}</pre>
    </div>
  </div>{{end}}
</footer>
<script src="{{base "/assets/ui.js"}}" defer></script>
</body>
</html>
{{end}}

{{define "crumbs"}}<div class="crumbs-row">
{{if .Home}}  <a class="home" href="{{.Home}}">&larr; Home</a>
  {{end}}{{range $i, $c := .Crumbs}}{{if or $i $.Home}}<span class="sep">/</span>{{end}}<a href="{{$c.URL}}">{{$c.Name}}</a>{{end}}
</div>{{end}}

{{define "index"}}{{template "head" .}}
<div class="crumbs-row">
{{if .Home}}  <a class="home" href="{{.Home}}">&larr; Home</a>
  <span class="sep">/</span>
  {{end}}<h1>{{.Site}}</h1>
</div>
<p class="lede">Selected repositories, rendered as plain static pages.</p>
<ul class="cards">
{{range .Repos}}
  <li>
    <a class="card" href="{{url .Name "root" "" ""}}">
      <div class="card-body">
        <div class="card-title">{{.Name}}</div>
        {{if .Desc}}<div class="card-desc">{{.Desc}}</div>{{end}}
        <div class="card-meta">{{if .Lang}}{{.Lang}} &middot; {{end}}{{if .License}}{{.License}} &middot; {{end}}{{rel .LastCommit.Date}}</div>
      </div>
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <line class="arrow-line" x1="5" y1="12" x2="19" y2="12"></line>
        <polyline class="arrow-head" points="12 5 19 12 12 19"></polyline>
      </svg>
    </a>
  </li>
{{end}}
</ul>
{{template "foot" .}}{{end}}

{{define "repo"}}{{template "head" .}}
{{template "crumbs" .}}
<div class="page-head">
  <div class="page-meta">
    <span>{{.Repo.Branch}}</span>
    {{if .Repo.License}}<span class="sep">&middot;</span><span class="lic">{{.Repo.License}}</span>{{end}}
    <span class="sep">&middot;</span>
    <a class="hash" href="{{url .Repo.Name "commit" "" .Repo.LastCommit.Hash}}">{{short .Repo.LastCommit.Hash}}</a>
    <span class="sep">&middot;</span>
    <span>{{rel .Repo.LastCommit.Date}}</span>
  </div>
  <h1 class="page-title">{{.Repo.Name}}</h1>
  {{if .Repo.Desc}}<p class="page-desc">{{.Repo.Desc}}</p>{{end}}
</div>
<div class="actions">
  {{if .Repo.CloneURL}}<button class="clonebox" type="button" data-clone="git clone {{.Repo.CloneURL}}" title="git clone {{.Repo.CloneURL}}">
    <span class="cmd">git clone {{nourl .Repo.CloneURL}}</span>
    <span class="act">Copy</span>
  </button>{{end}}
  <a class="btnzip" href="{{.ZipURL}}">Download ZIP</a>
</div>
<nav class="tabs">
  <a class="active" href="{{url .Repo.Name "root" "" ""}}">Files</a>
  <a href="{{url .Repo.Name "log" "" ""}}">Commits</a>
</nav>
<table class="files">
  <thead><tr><th>Name</th><th>Last commit</th><th class="th-when">Updated</th></tr></thead>
  <tbody>
  {{range .Entries}}
  <tr>
    <td class="fname"><a href="{{if eq .Type "tree"}}{{url $.Repo.Name "tree" $.Repo.Branch .Name}}{{else}}{{url $.Repo.Name "blob" $.Repo.Branch .Name}}{{end}}">{{.Name}}{{if eq .Type "tree"}}<span class="slash">/</span>{{end}}</a></td>
    <td class="fmsg">{{.Msg}}</td>
    <td class="fwhen">{{.When}}</td>
  </tr>
  {{end}}
  </tbody>
</table>
{{if .HasReadme}}<section class="readme">
  <p class="readme-label"><a href="{{url .Repo.Name "blob" .Repo.Branch .ReadmeName}}">{{.ReadmeName}}</a></p>
  {{.Readme}}
</section>{{end}}
{{template "foot" .}}{{end}}

{{define "tree"}}{{template "head" .}}
{{template "crumbs" .}}
<h1 class="page-title">{{.DirTitle}}</h1>
<nav class="tabs">
  <a class="active" href="{{url .Repo.Name "tree" .Repo.Branch .Dir}}">Files</a>
  <a href="{{url .Repo.Name "log" "" ""}}">Commits</a>
</nav>
<table class="files">
  <thead><tr><th>Name</th><th>Last commit</th><th class="th-when">Updated</th></tr></thead>
  <tbody>
  {{if .Parent}}
  <tr><td class="fname"><a class="muted" href="{{.Parent}}">..</a></td><td class="fmsg"></td><td class="fwhen"></td></tr>
  {{end}}
  {{range .Entries}}
  <tr>
    <td class="fname"><a href="{{if eq .Type "tree"}}{{url $.Repo.Name "tree" $.Repo.Branch (join $.Dir .Name)}}{{else}}{{url $.Repo.Name "blob" $.Repo.Branch (join $.Dir .Name)}}{{end}}">{{.Name}}{{if eq .Type "tree"}}<span class="slash">/</span>{{end}}</a></td>
    <td class="fmsg">{{.Msg}}</td>
    <td class="fwhen">{{.When}}</td>
  </tr>
  {{end}}
  </tbody>
</table>
{{template "foot" .}}{{end}}

{{define "blob"}}{{template "head" .}}
{{template "crumbs" .}}
<div class="blob-head">
  <h1 class="blob-title">{{.Path}}</h1>
  <div class="blob-meta">{{.Lines}} lines <span class="sep">&middot;</span> {{.Size}} <span class="sep">&middot;</span> <a href="{{url .Repo.Name "raw" .Repo.Branch .Path}}">Raw</a></div>
</div>
{{if .Binary}}<div class="diff-note">Binary file &mdash; <a href="{{url .Repo.Name "raw" .Repo.Branch .Path}}">download</a></div>{{else}}<div class="code-wrap">{{.Code}}</div>{{end}}
{{template "foot" .}}{{end}}

{{define "log"}}{{template "head" .}}
{{template "crumbs" .}}
<h1 class="page-title">Commits</h1>
<div class="page-meta"><span>{{.Repo.Branch}}</span><span class="sep">&middot;</span><span>{{len .Commits}} commits</span></div>
<ul class="commits">
{{range .Commits}}
  <li><a href="{{url $.Repo.Name "commit" "" .Hash}}">
    <span class="subject">{{.Subject}}</span>
    <span class="sha">{{short .Hash}}</span>
    <span class="when">{{rel .Date}}</span>
  </a></li>
{{end}}
</ul>
{{template "foot" .}}{{end}}

{{define "commit"}}{{template "head" .}}
{{template "crumbs" .}}
<h1 class="page-title">{{.Commit.Subject}}</h1>
{{if .Commit.Body}}<p class="commit-body">{{.Commit.Body}}</p>{{end}}
<div class="page-meta">
  <span>{{.Commit.Author}}</span>
  <span class="sep">&middot;</span>
  <span>{{.Commit.Date.Local.Format "2 Jan 2006 15:04"}}</span>
  <span class="sep">&middot;</span>
  <span class="hash" title="{{.Commit.Hash}}">{{short .Commit.Hash}}</span>
  <span class="sep">&middot;</span>
  <span class="add">+{{.Commit.Adds}}</span>
  <span class="del">&minus;{{.Commit.Dels}}</span>
</div>
{{if .Commit.ModeOnly}}<p class="diff-note">{{.Commit.ModeOnly}} file(s) changed permissions only.</p>{{end}}
{{range .Commit.Files}}
<section class="diff">
  <div class="diff-head"><span class="diff-path">{{.Path}}</span><span class="diff-stat"><span class="add">+{{.Adds}}</span> <span class="del">&minus;{{.Dels}}</span></span></div>
  {{if .Binary}}<div class="diff-note">Binary file</div>{{else}}
  <pre>{{range .Hunks}}<span class="dl hunk">{{.Header}}</span>{{range .Lines}}<span class="dl {{if eq .Kind 43}}add{{else if eq .Kind 45}}del{{else}}ctx{{end}}"><span class="ln">{{if .Old}}{{.Old}}{{end}}</span><span class="ln">{{if .New}}{{.New}}{{end}}</span><span class="sg">{{if eq .Kind 43}}+{{else if eq .Kind 45}}&minus;{{else}} {{end}}</span><span class="tx">{{.Text}}</span></span>{{end}}{{end}}</pre>
  {{end}}
</section>
{{end}}
{{template "foot" .}}{{end}}
`))

// ---------- page data ----------

type Crumb struct{ Name, URL string }

type repoView struct {
	pageMeta
	Title      string
	Crumbs     []Crumb
	Repo       *Repo
	Entries    []fileRow
	HasReadme  bool
	ReadmeName string
	Readme     template.HTML
	ZipURL     string
}

type fileRow struct {
	Name, Msg, When, Type string
	Size                  int64
}

type treeView struct {
	pageMeta
	Title         string
	Crumbs        []Crumb
	Repo          *Repo
	Dir, DirTitle string
	Parent        string
	Entries       []fileRow
}

type blobView struct {
	pageMeta
	Title  string
	Crumbs []Crumb
	Repo   *Repo
	Path   string
	Lines  int
	Size   string
	Code   template.HTML
	Binary bool
}

type logView struct {
	pageMeta
	Title   string
	Crumbs  []Crumb
	Repo    *Repo
	Commits []Commit
}

type commitView struct {
	pageMeta
	Title  string
	Crumbs []Crumb
	Repo   *Repo
	Commit Commit
}

type indexView struct {
	pageMeta
	Title string
	Repos []*Repo
}

func (r *Renderer) renderIndex() error {
	var buf bytes.Buffer
	v := indexView{pageMeta: r.meta(), Title: r.title(r.site), Repos: r.repos}
	if err := tpl.ExecuteTemplate(&buf, "index", v); err != nil {
		return err
	}
	return r.write("index.html", buf.Bytes())
}

func crumbsFor(repo, ref, dir string) []Crumb {
	var cs []Crumb
	if dir == "" || dir == "." {
		return cs
	}
	parts := strings.Split(dir, "/")
	for i := range parts {
		p := strings.Join(parts[:i+1], "/")
		cs = append(cs, Crumb{Name: parts[i], URL: pageURL(repo, "tree", ref, p)})
	}
	return cs
}

func (r *Renderer) writeArchive(repo *Repo) (string, error) {
	name := repo.Name + "-" + strings.ReplaceAll(repo.Branch, "/", "-") + ".zip"
	rel := path.Join(escPath(repo.Name), "archive", name)
	dst := filepath.Join(r.out, filepath.FromSlash(rel))
	if abs, err := filepath.Abs(dst); err == nil {
		dst = abs
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	cmd := exec.Command("git", "-c", "safe.directory=*", "-C", repo.Path, "archive",
		"--format=zip", "--prefix="+repo.Name+"/", "-o", dst, repo.Branch)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("archive: %v: %s", err, out)
	}
	return withBase("/" + rel), nil
}

func (r *Renderer) renderRepo(repo *Repo) error {
	entries := loadTree(repo.Path, repo.Branch, "")
	rows := make([]fileRow, 0, len(entries))
	for _, e := range entries {
		h, w, s := lastCommitFor(repo.Path, repo.Branch, e.Name)
		_ = h
		rows = append(rows, fileRow{Name: e.Name, Msg: s, When: w, Type: e.Type, Size: e.Size})
	}
	zipURL, err := r.writeArchive(repo)
	if err != nil {
		return err
	}
	rd, has := r.readmeHTML(repo, "")
	v := repoView{pageMeta: r.meta(), ZipURL: zipURL, Title: r.title(repo.Name), Crumbs: []Crumb{{Name: r.site, URL: withBase("/")}}, Repo: repo, Entries: rows, HasReadme: has, Readme: rd, ReadmeName: repo.ReadmeName}
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, "repo", v); err != nil {
		return err
	}
	return r.write(path.Join(escPath(repo.Name), "index.html"), buf.Bytes())
}

func (r *Renderer) renderTree(repo *Repo, dir string) error {
	entries := loadTree(repo.Path, repo.Branch, dir)
	rows := make([]fileRow, 0, len(entries))
	for _, e := range entries {
		p := e.Name
		if dir != "" {
			p = dir + "/" + e.Name
		}
		_, w, s := lastCommitFor(repo.Path, repo.Branch, p)
		rows = append(rows, fileRow{Name: e.Name, Msg: s, When: w, Type: e.Type, Size: e.Size})
	}
	v := treeView{pageMeta: r.meta(), Title: "/" + dir + " — " + repo.Name, Repo: repo, Dir: dir, DirTitle: "/" + dir,
		Crumbs:  append([]Crumb{{Name: r.site, URL: withBase("/")}, {Name: repo.Name, URL: pageURL(repo.Name, "root", "", "")}}, crumbsFor(repo.Name, repo.Branch, path.Dir(dir))...),
		Entries: rows}
	if dir != "" {
		parent := ""
		if i := strings.LastIndex(dir, "/"); i >= 0 {
			parent = pageURL(repo.Name, "tree", repo.Branch, dir[:i])
		} else {
			parent = pageURL(repo.Name, "root", "", "")
		}
		v.Parent = parent
	} else {
		v.DirTitle = repo.Name
	}
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, "tree", v); err != nil {
		return err
	}
	rel := path.Join(escPath(repo.Name), "tree", escPath(repo.Branch))
	if dir != "" {
		rel = path.Join(rel, escPath(dir))
	}
	return r.write(path.Join(rel, "index.html"), buf.Bytes())
}

func (r *Renderer) renderBlob(repo *Repo, p string) error {
	b, err := readBlob(repo.Path, repo.Branch, p)
	if err != nil {
		return err
	}
	rel := path.Join(escPath(repo.Name), "raw", escPath(repo.Branch), escPath(p))
	if err := r.write(rel, b); err != nil {
		return err
	}
	binary := isBinary(b)
	lines := strings.Count(string(b), "\n")
	code := highlightFile(p, string(b))
	dir := path.Dir(p)
	v := blobView{
		pageMeta: r.meta(),
		Title:    p + " — " + repo.Name, Repo: repo, Path: p, Crumbs: crumbsFor(repo.Name, repo.Branch, dir),
		Lines: lines, Size: humanSize(int64(len(b))), Code: code, Binary: binary,
	}
	if dir != "." {
		v.Crumbs = append([]Crumb{{Name: r.site, URL: withBase("/")}, {Name: repo.Name, URL: pageURL(repo.Name, "root", "", "")}}, crumbsFor(repo.Name, repo.Branch, dir)...)
	} else {
		v.Crumbs = []Crumb{{Name: r.site, URL: withBase("/")}, {Name: repo.Name, URL: pageURL(repo.Name, "root", "", "")}}
	}
	// rename last crumb to the file itself (not linked)
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, "blob", v); err != nil {
		return err
	}
	relPage := path.Join(escPath(repo.Name), "blob", escPath(repo.Branch), escPath(p))
	return r.write(path.Join(relPage, "index.html"), buf.Bytes())
}

func (r *Renderer) renderLog(repo *Repo) error {
	v := logView{pageMeta: r.meta(), Title: "Commits — " + repo.Name, Crumbs: []Crumb{{Name: r.site, URL: withBase("/")}, {Name: repo.Name, URL: pageURL(repo.Name, "root", "", "")}}, Repo: repo, Commits: loadLog(repo.Path, repo.Branch, 0)}
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, "log", v); err != nil {
		return err
	}
	return r.write(path.Join(escPath(repo.Name), "log", "index.html"), buf.Bytes())
}

func (r *Renderer) renderCommit(repo *Repo, sha string) error {
	c, err := loadCommit(repo.Path, sha)
	if err != nil {
		return err
	}
	v := commitView{pageMeta: r.meta(), Title: c.Subject + " — " + repo.Name, Crumbs: []Crumb{{Name: r.site, URL: withBase("/")}, {Name: repo.Name, URL: pageURL(repo.Name, "root", "", "")}, {Name: "Commits", URL: pageURL(repo.Name, "log", "", "")}}, Repo: repo, Commit: c}
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, "commit", v); err != nil {
		return err
	}
	return r.write(path.Join(escPath(repo.Name), "commit", sha, "index.html"), buf.Bytes())
}

func (r *Renderer) renderAll(repo *Repo) error {
	if err := r.renderRepo(repo); err != nil {
		return err
	}
	if err := r.renderLog(repo); err != nil {
		return err
	}
	// walk tree
	var walk func(dir string) error
	walk = func(dir string) error {
		if dir != "" {
			if err := r.renderTree(repo, dir); err != nil {
				return err
			}
		}
		for _, e := range loadTree(repo.Path, repo.Branch, dir) {
			p := e.Name
			if dir != "" {
				p = dir + "/" + e.Name
			}
			if e.Type == "tree" {
				if err := walk(p); err != nil {
					return err
				}
				continue
			}
			if err := r.renderBlob(repo, p); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return err
	}
	for _, c := range loadLog(repo.Path, repo.Branch, 0) {
		if err := r.renderCommit(repo, c.Hash); err != nil {
			return err
		}
	}
	return nil
}

// ---------- markdown ----------

type linkRewriter struct {
	repo  *Repo
	dir   string
	dirs  map[string]bool
	files map[string]bool
}

func (l *linkRewriter) rewrite(dest string) (string, bool) {
	if dest == "" || strings.HasPrefix(dest, "#") || strings.HasPrefix(dest, "http://") ||
		strings.HasPrefix(dest, "https://") || strings.HasPrefix(dest, "mailto:") ||
		strings.HasPrefix(dest, "//") || strings.HasPrefix(dest, "/") {
		return "", false
	}
	u := dest
	anchor := ""
	if i := strings.IndexByte(u, '#'); i >= 0 {
		anchor = u[i:]
		u = u[:i]
	}
	if u == "" {
		return "", false
	}
	target := path.Clean(path.Join(l.dir, u))
	if l.files[target] {
		return pageURL(l.repo.Name, "blob", l.repo.Branch, target) + anchor, true
	}
	clean := strings.TrimSuffix(target, "/")
	if l.dirs[clean] {
		return pageURL(l.repo.Name, "tree", l.repo.Branch, clean) + anchor, true
	}
	return "", false
}

type linkNodeRenderer struct{ rw *linkRewriter }

func (l *linkNodeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindLink, l.renderLink)
	reg.Register(ast.KindImage, l.renderImage)
}

func (l *linkNodeRenderer) renderLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		_, _ = w.WriteString("</a>")
		return ast.WalkContinue, nil
	}
	n := node.(*ast.Link)
	dest := string(n.Destination)
	if d, ok := l.rw.rewrite(dest); ok {
		dest = d
	}
	_, _ = w.WriteString(`<a href="` + html.EscapeString(dest) + `"`)
	if n.Title != nil {
		_, _ = w.WriteString(` title="` + html.EscapeString(string(n.Title)) + `"`)
	}
	_, _ = w.WriteString(`>`)
	return ast.WalkContinue, nil
}

func (l *linkNodeRenderer) renderImage(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Image)
	if !entering {
		return ast.WalkContinue, nil
	}
	dest := string(n.Destination)
	if d, ok := l.rw.rewrite(dest); ok {
		dest = d
	}
	_, _ = w.WriteString(`<img src="` + html.EscapeString(dest) + `" alt="` + html.EscapeString(string(n.Text(source))) + `">`)
	return ast.WalkSkipChildren, nil
}

func (r *Renderer) readmeHTML(repo *Repo, dir string) (template.HTML, bool) {
	var name string
	for _, c := range []string{"README.md", "README.markdown", "readme.md", "README"} {
		p := c
		if dir != "" {
			p = dir + "/" + c
		}
		if b, err := readBlob(repo.Path, repo.Branch, p); err == nil && !isBinary(b) {
			name = p
			_ = b
			break
		}
	}
	if name == "" {
		return "", false
	}
	repo.ReadmeName = name
	b, err := readBlob(repo.Path, repo.Branch, name)
	if err != nil {
		return "", false
	}
	dirs, files := map[string]bool{}, map[string]bool{}
	all := gitStr(repo.Path, "ls-tree", "-r", "--name-only", repo.Branch)
	for _, p := range strings.Split(all, "\n") {
		if p == "" {
			continue
		}
		files[p] = true
		for d := path.Dir(p); d != "." && d != "/"; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	rw := &linkRewriter{repo: repo, dir: dir, dirs: dirs, files: files}
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			extension.Footnote,
			highlighting.NewHighlighting(
				highlighting.WithFormatOptions(chhtml.WithClasses(true)),
			),
		),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(
			util.Prioritized(&linkNodeRenderer{rw: rw}, 100),
		)),
	)
	var buf bytes.Buffer
	if err := md.Convert(b, &buf); err != nil {
		return "", false
	}
	out := buf.String()
	if i := strings.Index(out, "</h1>"); i >= 0 && strings.HasPrefix(out, "<h1") {
		out = out[i+5:]
	}
	return template.HTML(out), true
}

// ---------- syntax highlighting ----------

func highlightFile(p, src string) template.HTML {
	lang := lexerName(p)
	s, err := quickHighlight(lang, src)
	if err != nil {
		return template.HTML("<pre class=\"plain\"><code>" + html.EscapeString(src) + "</code></pre>")
	}
	return template.HTML(s)
}

func writeSyntaxCSS(out string) error {
	for _, spec := range []struct{ file, style string }{
		{"syntax-light.css", "github"},
		{"syntax-dark.css", "github-dark"},
	} {
		st := styles.Get(spec.style)
		if st == nil {
			st = styles.Fallback
		}
		f := chhtml.New(chhtml.WithClasses(true))
		var buf bytes.Buffer
		if err := f.WriteCSS(&buf, st); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(out, "assets"), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, "assets", spec.file), buf.Bytes(), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func sortRepos(rs []*Repo) {
	sort.Slice(rs, func(i, j int) bool { return rs[i].Name < rs[j].Name })
}

var _ = time.Now
