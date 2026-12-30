package render

import (
	"bytes"
	"html"
	"net/url"
	"path"
	"strings"
	"unicode"

	chhtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/omerdduran/stativ/internal/git"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// markdownContext carries the repository tree and URL context needed to
// resolve links and images in one Markdown document.
type markdownContext struct {
	repoName       string
	branch         string
	tree           *git.Tree
	urls           URLs
	rawEnabled     bool
	noRemoteImages bool
	currentPath    string
}

func (m *markdownContext) resolveLink(dest string) (href string, allowed bool, reason string) {
	return m.resolve(dest, false)
}

func (m *markdownContext) resolveImage(dest string) (href string, allowed bool, reason string) {
	return m.resolve(dest, true)
}

// resolve implements safe URL validation and repository-aware rewriting.
// reason values are internal: "unsafe", "unresolved", "remote-disabled",
// "raw-disabled".
func (m *markdownContext) resolve(dest string, isImage bool) (string, bool, string) {
	if dest == "" {
		if isImage {
			return "", false, "unresolved"
		}
		return "", true, ""
	}
	if hasUnsafeControl(dest) {
		return "", false, "unsafe"
	}
	pathPart, suffix := splitURLSuffix(dest)
	if strings.HasPrefix(pathPart, "//") {
		return "", false, "unsafe"
	}
	if strings.HasPrefix(pathPart, "#") {
		if isImage {
			return "", false, "unresolved"
		}
		return dest, true, ""
	}
	// Scheme detection: any colon in the first path segment is either a valid
	// scheme or an unsafe oddity; never silently treat it as a relative path.
	if scheme, ok := urlScheme(pathPart); ok {
		if scheme == "" {
			return "", false, "unsafe"
		}
		switch scheme {
		case "http", "https":
			if isImage && m.noRemoteImages {
				return "", false, "remote-disabled"
			}
			if !validHTTPURL(dest) {
				return "", false, "unsafe"
			}
			return dest, true, ""
		case "mailto":
			if isImage {
				return "", false, "unsafe"
			}
			if len(pathPart) <= len("mailto:") {
				return "", false, "unsafe"
			}
			return dest, true, ""
		default:
			return "", false, "unsafe"
		}
	}
	decoded, err := url.PathUnescape(pathPart)
	if err != nil || hasUnsafeControl(decoded) || strings.ContainsRune(decoded, '\\') {
		return "", false, "unsafe"
	}
	rootRelative := strings.HasPrefix(decoded, "/")
	rel := decoded
	if rootRelative {
		rel = strings.TrimPrefix(rel, "/")
		// A directory URL such as "/docs/" should resolve to docs.
		rel = strings.TrimSuffix(rel, "/")
	}
	if rel == "" && !rootRelative {
		// Query-only or empty relative reference: preserve it.
		if isImage {
			return "", false, "unresolved"
		}
		if suffix == "" {
			return "", true, ""
		}
		return suffix, true, ""
	}
	baseDir := ""
	if m.mdPath() != "" {
		d := path.Dir(m.mdPath())
		if d != "." {
			baseDir = d
		}
	}
	var target string
	if rootRelative {
		target = path.Clean(rel)
		if target == "." {
			target = ""
		}
	} else {
		target = path.Clean(path.Join(baseDir, rel))
		if target == "." {
			target = ""
		}
		if target == ".." || strings.HasPrefix(target, "../") {
			return "", false, "unresolved"
		}
	}
	if m.tree != nil {
		if _, ok := m.tree.Files[target]; ok {
			if isImage {
				if !m.rawEnabled {
					return "", false, "raw-disabled"
				}
				href, _ := m.urls.Raw(m.repoName, m.branch, target)
				return href + suffix, true, ""
			}
			href, _ := m.urls.Blob(m.repoName, m.branch, target)
			return href + suffix, true, ""
		}
		if _, ok := m.tree.Dirs[target]; ok && !isImage {
			href, _ := m.urls.Tree(m.repoName, m.branch, target)
			return href + suffix, true, ""
		}
	}
	if rootRelative && !isImage {
		// A root-relative URL not present in the repository is preserved as a
		// site-root URL; this is deliberate and documented.
		return dest, true, ""
	}
	return "", false, "unresolved"
}

func (m *markdownContext) mdPath() string { return m.currentPath }

func hasUnsafeControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func splitURLSuffix(dest string) (pathPart, suffix string) {
	if i := strings.IndexByte(dest, '#'); i >= 0 {
		suffix = dest[i:]
		dest = dest[:i]
	}
	if i := strings.IndexByte(dest, '?'); i >= 0 {
		suffix = dest[i:] + suffix
		dest = dest[:i]
	}
	return dest, suffix
}

// urlScheme returns (scheme, true) if pathPart begins with a valid scheme or
// an invalid colon-prefixed token. It returns ("", false) for relative and
// root-relative paths.
func urlScheme(s string) (string, bool) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ':' {
			if i == 0 {
				return "", true
			}
			for j := 0; j < i; j++ {
				ch := s[j]
				ok := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
					(j > 0 && ((ch >= '0' && ch <= '9') || ch == '+' || ch == '-' || ch == '.'))
				if !ok {
					return "", true
				}
			}
			return strings.ToLower(s[:i]), true
		}
		if c == '/' || c == '?' || c == '#' {
			return "", false
		}
	}
	return "", false
}

func validHTTPURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	if u.Host == "" {
		return false
	}
	if strings.ContainsAny(u.Host, " \t\r\n") {
		return false
	}
	return true
}

type markdownRenderer struct {
	ctx *markdownContext
}

func (r *markdownRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHeading, r.renderHeading)
	reg.Register(ast.KindLink, r.renderLink)
	reg.Register(ast.KindImage, r.renderImage)
	reg.Register(extast.KindTaskCheckBox, r.renderTaskCheckBox)
}

func (r *markdownRenderer) renderTaskCheckBox(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*extast.TaskCheckBox)
	if n.IsChecked {
		_, _ = w.WriteString(`<input checked="" disabled="" type="checkbox" aria-label="Completed task">`)
	} else {
		_, _ = w.WriteString(`<input disabled="" type="checkbox" aria-label="Incomplete task">`)
	}
	return ast.WalkSkipChildren, nil
}

func headingIDValue(n ast.Node) string {
	v, ok := n.AttributeString("id")
	if !ok {
		return ""
	}
	switch x := v.(type) {
	case []byte:
		return string(x)
	case string:
		return x
	}
	return ""
}

func (r *markdownRenderer) renderHeading(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Heading)
	id := headingIDValue(n)
	if entering {
		_, _ = w.WriteString("<h")
		_, _ = w.WriteString(itoa(n.Level))
		if id != "" {
			_, _ = w.WriteString(` id="`)
			_, _ = w.WriteString(html.EscapeString(id))
			_, _ = w.WriteString(`"`)
		}
		_, _ = w.WriteString(">")
		return ast.WalkContinue, nil
	}
	if id != "" {
		_, _ = w.WriteString(`<a class="heading-anchor" href="#`)
		_, _ = w.WriteString(html.EscapeString(id))
		_, _ = w.WriteString(`" aria-label="Permalink to this heading">#</a>`)
	}
	_, _ = w.WriteString("</h")
	_, _ = w.WriteString(itoa(n.Level))
	_, _ = w.WriteString(">")
	return ast.WalkContinue, nil
}

func (r *markdownRenderer) renderLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Link)
	dest := string(n.Destination)
	href, ok, reason := r.ctx.resolveLink(dest)
	if entering {
		if ok {
			_, _ = w.WriteString(`<a href="`)
			_, _ = w.WriteString(html.EscapeString(href))
			_, _ = w.WriteString(`"`)
			if n.Title != nil {
				_, _ = w.WriteString(` title="`)
				_, _ = w.WriteString(html.EscapeString(string(n.Title)))
				_, _ = w.WriteString(`"`)
			}
			_, _ = w.WriteString(">")
		} else {
			cls := "link-unresolved"
			title := "Unresolved link"
			if reason == "unsafe" {
				cls = "link-blocked"
				title = "Unsafe link removed"
			}
			_, _ = w.WriteString(`<span class="`)
			_, _ = w.WriteString(cls)
			_, _ = w.WriteString(`" title="`)
			_, _ = w.WriteString(html.EscapeString(title))
			_, _ = w.WriteString(`">`)
		}
		return ast.WalkContinue, nil
	}
	_, ok, _ = r.ctx.resolveLink(dest)
	if ok {
		_, _ = w.WriteString("</a>")
	} else {
		_, _ = w.WriteString("</span>")
	}
	return ast.WalkContinue, nil
}

func (r *markdownRenderer) renderImage(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	n := node.(*ast.Image)
	dest := string(n.Destination)
	alt := nodePlainText(n, source)
	href, ok, reason := r.ctx.resolveImage(dest)
	if ok {
		_, _ = w.WriteString(`<img src="`)
		_, _ = w.WriteString(html.EscapeString(href))
		_, _ = w.WriteString(`" alt="`)
		_, _ = w.WriteString(html.EscapeString(alt))
		_, _ = w.WriteString(`"`)
		if n.Title != nil {
			_, _ = w.WriteString(` title="`)
			_, _ = w.WriteString(html.EscapeString(string(n.Title)))
			_, _ = w.WriteString(`"`)
		}
		_, _ = w.WriteString(` loading="lazy" decoding="async">`)
		return ast.WalkSkipChildren, nil
	}
	label := alt
	if label == "" {
		label = "image"
	}
	note := "image unavailable"
	switch reason {
	case "remote-disabled":
		note = "remote image disabled"
	case "raw-disabled":
		note = "raw files disabled"
	case "unsafe":
		note = "unsafe image removed"
	case "unresolved":
		note = "image not found"
	}
	_, _ = w.WriteString(`<span class="img-blocked" role="img" aria-label="`)
	_, _ = w.WriteString(html.EscapeString(label + " (" + note + ")"))
	_, _ = w.WriteString(`">`)
	_, _ = w.WriteString(html.EscapeString(alt))
	_, _ = w.WriteString(` <span class="img-note">(`)
	_, _ = w.WriteString(html.EscapeString(note))
	_, _ = w.WriteString(`)</span></span>`)
	return ast.WalkSkipChildren, nil
}

func nodePlainText(n ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(child ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || child == n {
			return ast.WalkContinue, nil
		}
		switch x := child.(type) {
		case *ast.Text:
			b.Write(x.Segment.Value(source))
			if x.SoftLineBreak() || x.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(x.Value)
		case *ast.CodeSpan:
			b.WriteString(nodePlainText(x, source))
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

func slugify(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_':
			b.WriteRune(r)
			lastDash = false
		case unicode.IsMark(r):
			b.WriteRune(r)
			lastDash = false
		case r == ' ' || r == '-' || r == '\t' || r == '\n':
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		default:
			// punctuation and symbols are removed, matching GitHub-style anchors
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "section"
	}
	return out
}

func assignHeadingIDs(doc ast.Node, source []byte) {
	counts := map[string]int{}
	usedIDs := map[string]bool{}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		h, ok := n.(*ast.Heading)
		if !ok {
			return ast.WalkContinue, nil
		}
		text := nodePlainText(h, source)
		base := slugify(text)
		id := base
		count := counts[base]
		for usedIDs[id] {
			count++
			id = base + "-" + itoa(count)
		}
		counts[base] = count
		usedIDs[id] = true
		h.SetAttributeString("id", id)
		return ast.WalkContinue, nil
	})
}

// renderMarkdown converts a Markdown document to safe HTML with resolved
// repository links, heading anchors and table wrappers.
func renderMarkdown(src string, tree *git.Tree, repoName, branch, mdPath string, urls URLs, rawEnabled, noRemoteImages bool) (string, error) {
	mctx := &markdownContext{
		repoName: repoName, branch: branch, tree: tree, urls: urls,
		rawEnabled: rawEnabled, noRemoteImages: noRemoteImages,
		currentPath: mdPath,
	}
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			extension.Footnote,
			highlighting.NewHighlighting(highlighting.WithFormatOptions(chhtml.WithClasses(true))),
		),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(
			util.Prioritized(&markdownRenderer{ctx: mctx}, 100),
		)),
	)
	source := []byte(strings.ToValidUTF8(src, "\uFFFD"))
	doc := md.Parser().Parse(text.NewReader(source))
	assignHeadingIDs(doc, source)
	var buf bytes.Buffer
	if err := md.Renderer().Render(&buf, source, doc); err != nil {
		return "", err
	}
	out := buf.String()
	out = strings.ReplaceAll(out, "<table>", `<div class="table-wrap"><table>`)
	out = strings.ReplaceAll(out, "</table>", `</table></div>`)
	return out, nil
}

// MarkdownHeadingID exposes slugification for tests.
func MarkdownHeadingID(s string) string { return slugify(s) }
