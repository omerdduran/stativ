// Package paths separates Git paths, output filesystem paths and public URLs.
//
// A Git path is an arbitrary, slash-separated sequence of UTF-8 (or even
// non-UTF-8) filenames. The filesystem path on which a static site is written
// must be valid on every supported host. The public URL must point at that
// filesystem path through a normal static web server, which decodes URL
// percent-escapes exactly once.
//
// To keep those two worlds apart, every Git path component is first mapped to a
// portable filesystem component with MapSegment, and that mapped component is
// then percent-escaped for URLs with url.PathEscape. The mapping is injective:
// percent signs in the original name are themselves mapped, and characters
// that are invalid on Windows or hostile in a URL are mapped to %XX. A mapped
// name is therefore never ambiguous with an unmapped one.
package paths

import (
	"fmt"
	"net/url"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MappingVersion changes whenever the reversible Git-path/filesystem mapping
// or public URL mapping changes in a way that can affect cache validity.
const MappingVersion = "v1"

// Site holds a validated public URL prefix (for example "/code").
type Site struct {
	Base string
}

// NormalizeBase validates and normalizes a -base value. An empty value or "/"
// means the site is served at the domain root.
func NormalizeBase(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "/" {
		return "", nil
	}
	if strings.ContainsAny(s, "\x00\r\n\t\\?#") {
		return "", fmt.Errorf("invalid base URL prefix %q: must be a plain URL path", s)
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	s = strings.TrimRight(s, "/")
	if s == "" {
		return "", nil
	}
	if strings.HasPrefix(s, "//") {
		return "", fmt.Errorf("invalid base URL prefix %q: must not be protocol-relative", s)
	}
	for _, seg := range strings.Split(strings.TrimPrefix(s, "/"), "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("invalid base URL prefix %q: empty or dot path component", s)
		}
		for _, r := range seg {
			if unicode.IsControl(r) || unicode.IsSpace(r) {
				return "", fmt.Errorf("invalid base URL prefix %q: whitespace or control character", s)
			}
		}
	}
	return s, nil
}

// NewSite builds a Site from an already-normalized or raw base prefix.
func NewSite(base string) (Site, error) {
	b, err := NormalizeBase(base)
	if err != nil {
		return Site{}, err
	}
	return Site{Base: b}, nil
}

// Prefix prepends the site base to an absolute, root-relative path.
func (s Site) Prefix(p string) string {
	if p == "" {
		p = "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return s.Base + p
}

// URL returns an absolute URL under the configured public site URL, if any.
func (s Site) URL(siteURL, p string) string {
	if siteURL == "" {
		return s.Prefix(p)
	}
	return strings.TrimRight(siteURL, "/") + s.Prefix(p)
}

// Segment maps one Git path component to a portable output filesystem
// component. It is deterministic and reversible. It returns an error for
// empty components, "." / "..", invalid UTF-8 and components that remain too
// long after escaping.
func Segment(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("empty path component")
	}
	if name == "." || name == ".." {
		return "", fmt.Errorf("unsafe path component %q", name)
	}
	if !utf8.ValidString(name) {
		// Encode invalid bytes deterministically rather than dropping them.
		// Git can store non-UTF-8 filenames; a byte-wise mapping keeps them
		// addressable without trusting the terminal encoding.
		return mapBytes([]byte(name)), nil
	}

	var b strings.Builder
	for i := 0; i < len(name); {
		r, size := utf8.DecodeRuneInString(name[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteString(mapBytes([]byte(name[i : i+1])))
			i++
			continue
		}
		if !safeRune(r) || r == '%' {
			writeEscapedRune(&b, r)
		} else {
			b.WriteString(name[i : i+size])
		}
		i += size
	}
	out := b.String()
	if out == "" {
		out = "%00"
	}
	// Windows ignores trailing dots and spaces. Encode them explicitly.
	if strings.HasSuffix(out, ".") {
		out = out[:len(out)-1] + "%2E"
	}
	if strings.HasSuffix(out, " ") {
		out = out[:len(out)-1] + "%20"
	}
	// Windows reserves device names, even with an extension.
	base := out
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	if isReservedWindows(base) {
		out += "%00"
	}
	if len(out) > 240 {
		return "", fmt.Errorf("path component %q is too long after safe encoding (%d bytes)", name, len(out))
	}
	return out, nil
}

func mapBytes(bs []byte) string {
	var b strings.Builder
	for _, c := range bs {
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

func writeEscapedRune(b *strings.Builder, r rune) {
	var buf [utf8.UTFMax]byte
	n := utf8.EncodeRune(buf[:], r)
	for _, c := range buf[:n] {
		fmt.Fprintf(b, "%%%02X", c)
	}
}

func safeRune(r rune) bool {
	if r < 0x20 || r == 0x7f {
		return false
	}
	if r >= 0x80 {
		return !unicode.IsControl(r) && r != utf8.RuneError
	}
	switch r {
	case '<', '>', ':', '"', '/', '\\', '|', '?', '*', '%':
		return false
	}
	return true
}

func isReservedWindows(name string) bool {
	u := strings.ToUpper(name)
	switch u {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(u) == 4 && (strings.HasPrefix(u, "COM") || strings.HasPrefix(u, "LPT")) {
		return u[3] >= '1' && u[3] <= '9'
	}
	return false
}

// MapPath maps a slash-separated Git path to a portable relative filesystem
// path using '/' separators. The empty path maps to the empty string.
func MapPath(gitPath string) (string, error) {
	if gitPath == "" {
		return "", nil
	}
	if strings.HasPrefix(gitPath, "/") || strings.HasSuffix(gitPath, "/") || strings.Contains(gitPath, "//") {
		return "", fmt.Errorf("invalid Git path %q", gitPath)
	}
	segs := strings.Split(gitPath, "/")
	out := make([]string, len(segs))
	for i, seg := range segs {
		m, err := Segment(seg)
		if err != nil {
			return "", fmt.Errorf("git path %q: %w", gitPath, err)
		}
		out[i] = m
	}
	return strings.Join(out, "/"), nil
}

// MapRef maps a branch, tag or other revision name to one filesystem
// component. Slashes in branch names are encoded as %2F, so a branch name can
// never introduce extra directory levels or collide with a route.
func MapRef(ref string) (string, error) {
	if ref == "" {
		return "", fmt.Errorf("empty revision name")
	}
	return Segment(ref)
}

// EscapeMapped percent-escapes one already-mapped filesystem component for
// use as one URL path segment.
func EscapeMapped(seg string) string {
	return url.PathEscape(seg)
}

// EscapeMappedPath percent-escapes every component of an already-mapped path.
func EscapeMappedPath(mapped string) string {
	if mapped == "" {
		return ""
	}
	segs := strings.Split(mapped, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

// EscapeGitPath maps and URL-escapes a slash-separated Git path.
func EscapeGitPath(gitPath string) (string, error) {
	m, err := MapPath(gitPath)
	if err != nil {
		return "", err
	}
	return EscapeMappedPath(m), nil
}

// FileRel returns the filesystem path for a directory-style page route. Each
// segment in parts may itself contain a mapped path (for file paths use
// FileRelForPath instead).
func FileRel(parts ...string) string {
	all := make([]string, 0, len(parts))
	for _, p := range parts {
		for _, seg := range strings.Split(p, "/") {
			if seg != "" {
				all = append(all, seg)
			}
		}
	}
	return path.Join(all...)
}

// FileRelForPath joins a mapped file path into a page directory.
func FileRelForPath(prefix ...string) string {
	return path.Join(prefix...)
}
