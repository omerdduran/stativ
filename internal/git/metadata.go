package git

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2/lexers"
)

// IsBinary reports whether data looks binary. It checks a bounded prefix for
// NUL bytes and returns true for empty data as false.
func IsBinary(data []byte) bool {
	n := len(data)
	if n > 8000 {
		n = 8000
	}
	for _, b := range data[:n] {
		if b == 0 {
			return true
		}
	}
	return false
}

// CountLines counts lines correctly for files with no final newline. Empty
// data has zero lines.
func CountLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := 0
	for _, b := range data {
		if b == '\n' {
			n++
		}
	}
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

// HumanSize formats a byte count consistently.
func HumanSize(n int64) string {
	if n < 0 {
		return ""
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	f := float64(n)
	idx := -1
	for f >= 1024 && idx < len(units)-1 {
		f /= 1024
		idx++
	}
	if idx < 0 {
		return fmt.Sprintf("%d B", n)
	}
	if f < 10 {
		return fmt.Sprintf("%.1f %s", f, units[idx])
	}
	return fmt.Sprintf("%.0f %s", f, units[idx])
}

// LicenseOf detects the repository's root license files using the persistent
// blob reader. It is best-effort and returns an empty string when unsure.
func LicenseOf(ctx context.Context, r *Repo, tree *Tree) (string, error) {
	if tree == nil || len(tree.Files) == 0 {
		return "", nil
	}
	var files []TreeEntry
	for p, e := range tree.Files {
		if strings.Contains(p, "/") {
			continue
		}
		if !e.IsFile() {
			continue
		}
		if isLicenseFilename(p) {
			files = append(files, e)
		}
	}
	if len(files) == 0 {
		return "", nil
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	var ids []string
	seen := map[string]bool{}
	for _, e := range files {
		b, _, _, err := r.ReadBlob(ctx, e.Hash, 128*1024)
		if err != nil {
			return "", fmt.Errorf("read license file %q: %w", e.Path, err)
		}
		id := DetectSPDX(string(b))
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return strings.Join(ids, " + "), nil
}

func isLicenseFilename(name string) bool {
	l := strings.ToLower(name)
	for _, p := range []string{"license", "licence", "copying", "unlicense"} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}

// DetectSPDX conservatively maps license text to a common SPDX identifier.
func DetectSPDX(text string) string {
	t := strings.ToLower(text)
	// Collapse runs of whitespace so phrases survive line wrapping.
	t = strings.Join(strings.Fields(t), " ")
	has := func(sub string) bool { return strings.Contains(t, sub) }
	hasAll := func(subs ...string) bool {
		for _, s := range subs {
			if !strings.Contains(t, s) {
				return false
			}
		}
		return true
	}
	switch {
	case has("gnu affero general public license") && has("version 3"):
		return "AGPL-3.0"
	case has("gnu lesser general public license") && has("version 3"):
		return "LGPL-3.0"
	case has("gnu lesser general public license") && (has("version 2.1") || has("version 2")):
		return "LGPL-2.1"
	case has("gnu general public license") && has("version 3"):
		return "GPL-3.0"
	case has("gnu general public license") && has("version 2"):
		return "GPL-2.0"
	case has("apache license") && has("version 2.0"):
		return "Apache-2.0"
	case has("mozilla public license") && has("2.0"):
		return "MPL-2.0"
	case has("mozilla public license") && has("1.1"):
		return "MPL-1.1"
	case has("eclipse public license") && has("2.0"):
		return "EPL-2.0"
	case has("boost software license") && has("1.0"):
		return "BSL-1.0"
	case has("zlib license") || hasAll("this software is provided 'as-is'", "altered source versions"):
		return "Zlib"
	case has("mit license") || hasAll("permission is hereby granted, free of charge", "to any person"):
		return "MIT"
	case hasAll("redistribution and use in source and binary forms", "redistributions of source code must retain", "neither the name of"):
		return "BSD-3-Clause"
	case hasAll("redistribution and use in source and binary forms", "redistributions of source code must retain"):
		return "BSD-2-Clause"
	case has("permission to use, copy, modify, and/or distribute this software for any purpose"):
		return "ISC"
	case has("this is free and unencumbered software released into the public domain") || has("the unlicense"):
		return "Unlicense"
	case has("cc0 1.0 universal") || has("creative commons legal code cc0"):
		return "CC0-1.0"
	case has("creative commons"):
		version := "4.0"
		if has("version 3.0") || has(" 3.0 ") || has("3.0 international") {
			version = "3.0"
		}
		nc := has("noncommercial") || has("non-commercial") || has("by-nc")
		sa := has("sharealike") || has("share-alike") || has("by-sa")
		nd := has("noderivatives") || has("no derivatives") || has("no-derivatives") || has("by-nd")
		by := has("attribution") || has("by-")
		if !by && !nc && !sa && !nd {
			return ""
		}
		parts := []string{"CC-BY"}
		if nc {
			parts = append(parts, "NC")
		}
		if sa {
			parts = append(parts, "SA")
		}
		if nd {
			parts = append(parts, "ND")
		}
		return strings.Join(parts, "-") + "-" + version
	}
	return ""
}

// LanguageOfPath returns Chroma's detected language name for highlighting and
// statistics, or "" if no lexer matches.
func LanguageOfPath(p string) string {
	l := lexers.Match(path.Base(p))
	if l == nil {
		l = lexers.Match(filepathBaseFallback(p))
	}
	if l == nil {
		return ""
	}
	name := l.Config().Name
	if name == "plaintext" || name == "Text only" {
		return ""
	}
	return name
}

// languageCacheKey groups ordinary files by extension and special filenames
// by their exact conventional name, avoiding hundreds of full Chroma registry
// scans for repositories with many files sharing an extension.
func languageCacheKey(p string) string {
	base := path.Base(p)
	lower := strings.ToLower(base)
	for _, special := range []string{"dockerfile", "makefile", "gnumakefile", "cmakelists.txt", "justfile", "rakefile", "gemfile", "go.mod", "go.sum", "cargo.toml", "cargo.lock", "package.json", "tsconfig.json"} {
		if lower == special || strings.HasPrefix(lower, special+".") || (special == "dockerfile" && strings.HasPrefix(lower, "dockerfile")) {
			return "name:" + lower
		}
	}
	if ext := strings.ToLower(path.Ext(base)); ext != "" {
		return "ext:" + ext
	}
	return "name:" + lower
}

func detectLanguageCached(p string, cache map[string]string) string {
	key := languageCacheKey(p)
	if v, ok := cache[key]; ok {
		return v
	}
	var name string
	if strings.HasPrefix(key, "ext:") {
		// Match a synthetic filename with the same extension so absolute or
		// unusual basenames cannot affect the result.
		name = LanguageOfPath("probe" + strings.TrimPrefix(key, "ext:"))
	} else {
		name = LanguageOfPath(path.Base(p))
	}
	cache[key] = name
	return name
}

func filepathBaseFallback(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

var ignoredLanguageDirs = map[string]bool{
	"vendor": true, "node_modules": true, "third_party": true, ".git": true,
	"dist": true, "target": true, "bower_components": true,
}

func ignoredForLanguageStats(p string) bool {
	parts := strings.Split(p, "/")
	for _, d := range parts[:len(parts)-1] {
		if ignoredLanguageDirs[d] {
			return true
		}
	}
	base := parts[len(parts)-1]
	lower := strings.ToLower(base)
	if strings.HasSuffix(lower, ".min.js") || strings.HasSuffix(lower, ".min.css") ||
		strings.HasSuffix(lower, ".lock") || lower == "package-lock.json" ||
		lower == "yarn.lock" || lower == "pnp.cjs" {
		return true
	}
	return false
}

// LanguagesByBytes calculates the repository's language breakdown by total
// byte size, excluding documentation/data languages and common vendored or
// generated directories. It returns the map and the dominant language (ties
// broken alphabetically).
func LanguagesByBytes(tree *Tree) (map[string]int64, string) {
	if tree == nil {
		return nil, ""
	}
	stats := map[string]int64{}
	cache := map[string]string{}
	for p, e := range tree.Files {
		if !e.IsFile() || e.Size <= 0 {
			continue
		}
		if ignoredForLanguageStats(p) {
			continue
		}
		name := detectLanguageCached(p, cache)
		if name == "" {
			continue
		}
		switch strings.ToLower(name) {
		case "markdown", "json", "yaml", "toml", "xml", "text only", "plaintext", "csv", "ini", "diff", "text":
			continue
		}
		stats[name] += e.Size
	}
	if len(stats) == 0 {
		return stats, ""
	}
	names := make([]string, 0, len(stats))
	for n := range stats {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if stats[names[i]] != stats[names[j]] {
			return stats[names[i]] > stats[names[j]]
		}
		return names[i] < names[j]
	})
	return stats, names[0]
}

// DisplayName makes a filename safe for HTML text while keeping ordinary
// Unicode names intact. Invalid UTF-8 bytes are rendered as reversible %XX
// escapes instead of replacement characters.
func DisplayName(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			fmt.Fprintf(&b, "%%%02X", s[i])
			i++
			continue
		}
		b.WriteString(s[i : i+size])
		i += size
	}
	return b.String()
}
