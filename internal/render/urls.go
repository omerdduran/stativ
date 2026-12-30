package render

import (
	"path"
	"strings"

	"github.com/omerdduran/stativ/internal/paths"
)

// URLs derives both public URL paths and output filesystem paths. The two are
// intentionally computed separately: URLs percent-escape mapped segments,
// filesystem paths use the mapped segments directly.
type URLs struct {
	Site paths.Site
}

func mapSeg(s string) string {
	m, err := paths.Segment(s)
	if err != nil {
		return s
	}
	return m
}

func mapRef(s string) string {
	m, err := paths.MapRef(s)
	if err != nil {
		return s
	}
	return m
}

func mapPath(p string) string {
	m, err := paths.MapPath(p)
	if err != nil {
		return p
	}
	return m
}

func (u URLs) publicURL(mappedSegs []string, trailing bool) string {
	var b strings.Builder
	for _, s := range mappedSegs {
		for _, part := range strings.Split(s, "/") {
			if part == "" {
				continue
			}
			b.WriteByte('/')
			b.WriteString(paths.EscapeMapped(part))
		}
	}
	if trailing && !strings.HasSuffix(b.String(), "/") {
		b.WriteByte('/')
	}
	if b.Len() == 0 {
		b.WriteByte('/')
	}
	return u.Site.Prefix(b.String())
}

func fileRel(parts ...string) string {
	var all []string
	for _, p := range parts {
		for _, seg := range strings.Split(p, "/") {
			if seg != "" {
				all = append(all, seg)
			}
		}
	}
	return path.Join(all...)
}

func (u URLs) Root() (url, rel string) {
	return u.Site.Prefix("/"), "index.html"
}

func (u URLs) RepoRoot(repo string) (url, rel string) {
	r := mapSeg(repo)
	return u.publicURL([]string{r}, true), fileRel(r, "index.html")
}

func (u URLs) Tree(repo, branch, dir string) (url, rel string) {
	r, b := mapSeg(repo), mapRef(branch)
	segs := []string{r, "tree", b}
	relParts := []string{r, "tree", b}
	if dir != "" {
		mp := mapPath(dir)
		segs = append(segs, mp)
		relParts = append(relParts, mp)
	}
	return u.publicURL(segs, true), fileRel(append(relParts, "index.html")...)
}

func (u URLs) Blob(repo, branch, p string) (url, rel string) {
	r, b := mapSeg(repo), mapRef(branch)
	mp := mapPath(p)
	return u.publicURL([]string{r, "blob", b, mp}, true), fileRel(r, "blob", b, mp, "index.html")
}

func (u URLs) Raw(repo, branch, p string) (url, rel string) {
	r, b := mapSeg(repo), mapRef(branch)
	mp := mapPath(p)
	return u.publicURL([]string{r, "raw", b, mp}, false), fileRel(r, "raw", b, mp)
}

func (u URLs) Log(repo, branch string, primary bool) (url, rel string) {
	r := mapSeg(repo)
	if primary {
		return u.publicURL([]string{r, "log"}, true), fileRel(r, "log", "index.html")
	}
	b := mapRef(branch)
	return u.publicURL([]string{r, "log", b}, true), fileRel(r, "log", b, "index.html")
}

func (u URLs) LogPage(repo, branch string, primary bool, page int) (url, rel string) {
	if page <= 1 {
		return u.Log(repo, branch, primary)
	}
	r := mapSeg(repo)
	parts := []string{r, "log"}
	relParts := []string{r, "log"}
	if !primary {
		b := mapRef(branch)
		parts = append(parts, b)
		relParts = append(relParts, b)
	}
	ps := "page"
	ns := itoa(page)
	parts = append(parts, ps, ns)
	relParts = append(relParts, ps, ns)
	return u.publicURL(parts, true), fileRel(append(relParts, "index.html")...)
}

func (u URLs) Commit(repo, sha string) (url, rel string) {
	r := mapSeg(repo)
	return u.publicURL([]string{r, "commit", sha}, true), fileRel(r, "commit", sha, "index.html")
}

func (u URLs) BranchArchive(repo, branch string) (url, rel string) {
	r, b := mapSeg(repo), mapRef(branch)
	name := r + "-" + b + ".zip"
	return u.publicURL([]string{r, "archive", name}, false), fileRel(r, "archive", name)
}

func (u URLs) TagArchive(repo, tag string) (url, rel string) {
	r, t := mapSeg(repo), mapRef(tag)
	name := r + "-" + t + ".zip"
	return u.publicURL([]string{r, "archive", "tags", name}, false), fileRel(r, "archive", "tags", name)
}

func (u URLs) History(repo, branch, p string) (url, rel string) {
	r, b := mapSeg(repo), mapRef(branch)
	mp := mapPath(p)
	return u.publicURL([]string{r, "history", b, mp}, true), fileRel(r, "history", b, mp, "index.html")
}

func (u URLs) FilesIndex(repo, branch string, primary bool) (url, rel string) {
	r := mapSeg(repo)
	if primary {
		return u.publicURL([]string{r, "files.json"}, false), fileRel(r, "files.json")
	}
	b := mapRef(branch)
	name := b + ".json"
	return u.publicURL([]string{r, "files", name}, false), fileRel(r, "files", name)
}

func (u URLs) Tags(repo string) (url, rel string) {
	r := mapSeg(repo)
	return u.publicURL([]string{r, "tags"}, true), fileRel(r, "tags", "index.html")
}

func (u URLs) Branches(repo string) (url, rel string) {
	r := mapSeg(repo)
	return u.publicURL([]string{r, "branches"}, true), fileRel(r, "branches", "index.html")
}

func (u URLs) RepoFeed(repo string) (url, rel string) {
	r := mapSeg(repo)
	return u.publicURL([]string{r, "feed.xml"}, false), fileRel(r, "feed.xml")
}

func (u URLs) SiteFeed() (url, rel string) {
	return u.Site.Prefix("/feed.xml"), "feed.xml"
}

func (u URLs) Sitemap() (url, rel string) {
	return u.Site.Prefix("/sitemap.xml"), "sitemap.xml"
}

func (u URLs) Asset(name string) string {
	return u.Site.Prefix("/assets/" + name)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
