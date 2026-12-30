package render

import (
	"bytes"
	"html"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	chhtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
)

// syntaxCSS builds one stylesheet with dark rules active by default and light
// rules scoped to the resolved theme attributes set by the inline boot script.
func syntaxCSS() ([]byte, error) {
	dark := styles.Get("github-dark")
	if dark == nil {
		dark = styles.Fallback
	}
	light := styles.Get("github")
	if light == nil {
		light = styles.Fallback
	}
	f := chhtml.New(chhtml.WithClasses(true), chhtml.WithCSSComments(false))
	var db, lb bytes.Buffer
	if err := f.WriteCSS(&db, dark); err != nil {
		return nil, err
	}
	if err := f.WriteCSS(&lb, light); err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("/* Chroma token colours: github-dark (default), github (light) */\n")
	b.WriteString(scopeCSS(db.String(), ""))
	lightScoped := scopeCSS(lb.String(), `:root[data-theme="light"]`)
	b.WriteString(lightScoped)
	b.WriteString("@media (prefers-color-scheme: light) {\n")
	b.WriteString(scopeCSS(lb.String(), `:root:not([data-theme])`))
	b.WriteString("}\n")
	return []byte(b.String()), nil
}

func scopeCSS(css, prefix string) string {
	var out strings.Builder
	for _, line := range strings.Split(css, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		if prefix == "" {
			out.WriteString(line)
			out.WriteString("\n")
			continue
		}
		if i := strings.Index(line, "{"); i >= 0 {
			sel := strings.TrimSpace(line[:i])
			rest := line[i:]
			if strings.HasPrefix(sel, ".chroma") || strings.HasPrefix(sel, ".bg") {
				out.WriteString(prefix)
				out.WriteString(" ")
				out.WriteString(sel)
				out.WriteString(" ")
				out.WriteString(rest)
				out.WriteString("\n")
				continue
			}
		}
		out.WriteString(line)
		out.WriteString("\n")
	}
	return out.String()
}

type lexerCache struct {
	mu    sync.Mutex
	items map[string]chroma.Lexer
	known map[string]bool
}

func newLexerCache() *lexerCache {
	return &lexerCache{items: map[string]chroma.Lexer{}, known: map[string]bool{}}
}

func lexerKey(filename string) string {
	base := path.Base(filename)
	lower := strings.ToLower(base)
	for _, special := range []string{"dockerfile", "makefile", "gnumakefile", "cmakelists.txt", "justfile", "rakefile", "gemfile", "go.mod", "go.sum", "cargo.toml", "cargo.lock"} {
		if lower == special || strings.HasPrefix(lower, special+".") {
			return "name:" + lower
		}
	}
	if ext := strings.ToLower(path.Ext(base)); ext != "" {
		return "ext:" + ext
	}
	return "name:" + lower
}

func (c *lexerCache) lexerFor(filename, language string) chroma.Lexer {
	if language != "" {
		if l := lexers.Get(language); l != nil {
			return l
		}
	}
	if c == nil {
		if l := lexers.Match(filename); l != nil {
			return l
		}
		return nil
	}
	key := lexerKey(filename)
	c.mu.Lock()
	if c.known[key] {
		l := c.items[key]
		c.mu.Unlock()
		return l
	}
	c.mu.Unlock()
	var l chroma.Lexer
	if strings.HasPrefix(key, "ext:") {
		l = lexers.Match("probe" + strings.TrimPrefix(key, "ext:"))
	} else {
		l = lexers.Match(path.Base(filename))
	}
	c.mu.Lock()
	c.items[key] = l
	c.known[key] = true
	c.mu.Unlock()
	return l
}

// HighlightFile renders line-addressable, safe HTML for source code. It uses
// Chroma token classes when highlight is true and falls back to escaped plain
// text if lexing fails.
func HighlightFile(filename, language, src string, highlight bool) string {
	return highlightFileWithCache(nil, filename, language, src, highlight)
}

func highlightFileWithCache(cache *lexerCache, filename, language, src string, highlight bool) string {
	if src == "" {
		return `<pre class="code-block"><code class="chroma" data-code></code></pre>`
	}
	clean := strings.ToValidUTF8(src, "\uFFFD")
	var lines [][]chroma.Token
	if highlight {
		if l := cache.lexerFor(filename, language); l != nil {
			l = chroma.Coalesce(l)
			if it, err := l.Tokenise(nil, clean); err == nil && it != nil {
				lines = chroma.SplitTokensIntoLines(it.Tokens())
			}
		}
	}
	if lines == nil {
		lines = plainTokenLines(clean)
	}
	var b strings.Builder
	b.WriteString(`<pre class="code-block" tabindex="0"><code class="chroma" data-code>`)
	for i, line := range lines {
		n := i + 1
		b.WriteString(`<span class="line" id="L`)
		b.WriteString(strconv.Itoa(n))
		b.WriteString(`"><a class="ln" href="#L`)
		b.WriteString(strconv.Itoa(n))
		b.WriteString(`" data-line="`)
		b.WriteString(strconv.Itoa(n))
		b.WriteString(`" aria-label="Line `)
		b.WriteString(strconv.Itoa(n))
		b.WriteString(`">`)
		b.WriteString(strconv.Itoa(n))
		b.WriteString(`</a><span class="cl">`)
		for ti, tok := range line {
			val := tok.Value
			if ti == len(line)-1 {
				val = strings.TrimSuffix(val, "\n")
				val = strings.TrimSuffix(val, "\r")
			}
			if val == "" {
				continue
			}
			cls := ""
			if highlight {
				cls = chromaClass(tok.Type)
			}
			if cls != "" {
				b.WriteString(`<span class="`)
				b.WriteString(cls)
				b.WriteString(`">`)
				b.WriteString(html.EscapeString(val))
				b.WriteString(`</span>`)
			} else {
				b.WriteString(html.EscapeString(val))
			}
		}
		b.WriteString(`</span></span>`)
	}
	b.WriteString(`</code></pre>`)
	return b.String()
}

func chromaClass(t chroma.TokenType) string {
	for t != 0 {
		if cls, ok := chroma.StandardTypes[t]; ok {
			return cls
		}
		t = t.Parent()
	}
	return ""
}

func plainTokenLines(s string) [][]chroma.Token {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	parts := strings.Split(s, "\n")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	out := make([][]chroma.Token, 0, len(parts))
	for _, p := range parts {
		out = append(out, []chroma.Token{{Type: chroma.Text, Value: p + "\n"}})
	}
	return out
}

// CodeLineCount returns the number of lines in source as rendered.
func CodeLineCount(src string) int {
	if src == "" {
		return 0
	}
	n := strings.Count(src, "\n")
	if !strings.HasSuffix(src, "\n") {
		n++
	}
	return n
}

// EscapePlainCode renders a plain code block without highlighting.
func EscapePlainCode(src string) string {
	return HighlightFile("", "", src, false)
}
