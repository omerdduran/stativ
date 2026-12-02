package main

import (
	"bytes"
	"flag"
	"fmt"
	"html/template"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
)

var buildDate = time.Now()

// urlBase prefixes every link the site emits. Empty for a site served at the
// domain root; "/code" for the copy mounted under an overlay path.
var urlBase string

func normalizeBase(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	return strings.TrimRight(s, "/")
}

func withBase(p string) string { return urlBase + p }

// siteHome resolves the -home value. A root-relative path is mounted under the
// same prefix as every other link; absolute URLs are used as given.
func siteHome(h string) string {
	if h == "" || strings.HasPrefix(h, "//") ||
		strings.HasPrefix(h, "http://") || strings.HasPrefix(h, "https://") {
		return h
	}
	if !strings.HasPrefix(h, "/") {
		h = "/" + h
	}
	return withBase(h)
}

func lexerName(p string) string {
	l := lexers.Match(filepath.Base(p))
	if l == nil {
		return ""
	}
	return l.Config().Name
}

func quickHighlight(lang, src string) (string, error) {
	var l chroma.Lexer
	if lang != "" {
		l = lexers.Get(lang)
	}
	if l == nil {
		l = lexers.Fallback
	}
	l = chroma.Coalesce(l)
	it, err := l.Tokenise(nil, src)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	f := html.New(html.WithClasses(true), html.WithLineNumbers(true), html.LineNumbersInTable(true))
	if err := f.Format(&buf, stylesGet(), it); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func main() {
	out := flag.String("out", "www", "output directory")
	cfg := flag.String("repos", "repos.tsv", "repo list: name<TAB>path<TAB>description")
	site := flag.String("site", "Code", "site title on the index page and in page titles")
	owner := flag.String("owner", "", "name appended to the index and repository titles, e.g. \"Jane Doe\"")
	home := flag.String("home", "/", "href for the Home breadcrumb; a path is placed under -base; empty hides it")
	footer := flag.String("footer", "", "path to an HTML fragment for the footer; empty renders \"Generated with stativ.\"")
	star := flag.Bool("star", false, "render the star mark in the footer")
	clone := flag.String("clone", "", "clone URL template, e.g. https://example.com/git/{repo}.git; empty hides the clone box")
	base := flag.String("base", "", "URL prefix for every generated link, e.g. /code")
	flag.Parse()
	urlBase = normalizeBase(*base)

	r := &Renderer{out: *out, site: *site, owner: *owner, home: siteHome(*home), star: *star, byName: map[string]*Repo{}}
	if *footer != "" {
		b, err := os.ReadFile(*footer)
		if err != nil {
			fmt.Fprintln(os.Stderr, "footer:", err)
			os.Exit(1)
		}
		r.footer = template.HTML(b)
	}
	b, err := os.ReadFile(*cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(1)
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 2 {
			continue
		}
		repo := &Repo{Name: f[0], Path: f[1]}
		if len(f) > 2 {
			repo.Desc = f[2]
		}
		repo.Branch = detectBranch(repo.Path)
		if c := loadLog(repo.Path, repo.Branch, 1); len(c) > 0 {
			repo.LastCommit = c[0]
		}
		repo.FileCount = commitStats(repo.Path, repo.Branch)
		repo.License = licenseOf(repo.Path)
		repo.Languages = map[string]int{}
		all := gitStr(repo.Path, "ls-tree", "-r", "--name-only", repo.Branch)
		counts := map[string]int{}
		for _, p := range strings.Split(all, "\n") {
			l := langOf(p)
			switch l {
			case "", "Markdown", "JSON", "YAML", "TOML":
				continue
			}
			counts[l]++
		}
		best, bestN := "", 0
		for l, n := range counts {
			if n > bestN {
				best, bestN = l, n
			}
		}
		repo.Lang = best
		r.repos = append(r.repos, repo)
		repo.CloneURL = strings.ReplaceAll(*clone, "{repo}", repo.Name)
		r.byName[repo.Name] = repo
	}
	sortRepos(r.repos)

	if err := writeAssets(*out); err != nil {
		fmt.Fprintln(os.Stderr, "assets:", err)
		os.Exit(1)
	}
	if err := r.renderIndex(); err != nil {
		fmt.Fprintln(os.Stderr, "index:", err)
		os.Exit(1)
	}
	for _, repo := range r.repos {
		if err := r.renderAll(repo); err != nil {
			fmt.Fprintln(os.Stderr, repo.Name+":", err)
			os.Exit(1)
		}
		fmt.Println("rendered", repo.Name, repo.Branch, repo.FileCount, "files")
	}
	_ = path.Join
}
