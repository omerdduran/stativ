// Package config loads and validates stativ's configuration.
package config

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Options are the command-line options after flag parsing but before
// repository discovery and validation.
type Options struct {
	Out        string
	ReposFile  string
	Site       string
	Owner      string
	Home       string
	Footer     string
	Star       bool
	Clone      string
	Base       string
	Positional string
	ScanDir    string
	Branch     string
	Extra      string
	Include    string
	Exclude    string

	Check        bool
	DryRun       bool
	Version      bool
	Verbose      bool
	Quiet        bool
	ShowEmail    bool
	NoArchive    bool
	NoRaw        bool
	NoHistory    bool
	Incremental  bool
	Force        bool
	NoRemoteImg  bool
	TagArchives  bool
	FileHistory  bool
	Jobs         int
	MaxCommits   int
	CommitPage   int
	SiteURL      string
	Description  string
	CustomCSS    string
	MaxHighlight int64
	MaxPreview   int64
	MaxReadme    int64
	MaxDiff      int64
}

// DefaultOptions returns the documented defaults.
func DefaultOptions() Options {
	jobs := runtime.NumCPU()
	if jobs < 1 {
		jobs = 1
	}
	if jobs > 8 {
		jobs = 8
	}
	return Options{
		Out:          "www",
		ReposFile:    "repos.tsv",
		Site:         "Code",
		Home:         "/",
		Jobs:         jobs,
		CommitPage:   50,
		MaxHighlight: 256 * 1024,
		MaxPreview:   1024 * 1024,
		MaxReadme:    512 * 1024,
		MaxDiff:      1024 * 1024,
	}
}

// RepoSpec is one validated repository entry.
type RepoSpec struct {
	Name          string
	Path          string
	Desc          string
	Ref           string
	ExtraBranches []string
	Source        string
}

// Config is a fully loaded, validated configuration.
type Config struct {
	Options   Options
	Repos     []RepoSpec
	HomeHref  string
	Base      string
	SiteURL   string
	Footer    []byte
	CustomCSS []byte
	Warnings  []string
}

// ReservedNames cannot be used as repository names because they collide with
// files or directories stativ generates at the site root.
var ReservedNames = map[string]bool{
	"assets":      true,
	"index.html":  true,
	"sitemap.xml": true,
	"feed.xml":    true,
	"robots.txt":  true,
	"favicon.ico": true,
}

// ValidateName checks a repository identifier. It deliberately rejects names
// that are not portable rather than silently changing them: a repository name
// is part of every public URL and should be unambiguous.
func ValidateName(name string) error {
	if name == "" {
		return fmt.Errorf("repository name is empty")
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("repository name is not valid UTF-8")
	}
	if strings.TrimSpace(name) != name || strings.TrimSpace(name) == "" {
		return fmt.Errorf("repository name %q has leading or trailing whitespace", name)
	}
	if name == "." || name == ".." {
		return fmt.Errorf("repository name %q is not allowed", name)
	}
	if strings.HasPrefix(name, ".") {
		return fmt.Errorf("repository name %q starts with a dot; hidden output names are reserved", name)
	}
	if len(name) > 100 {
		return fmt.Errorf("repository name %q is too long", name)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return fmt.Errorf("repository name %q contains a control character", name)
		}
		switch r {
		case '/', '\\', '<', '>', ':', '"', '|', '?', '*':
			return fmt.Errorf("repository name %q contains invalid character %q", name, r)
		}
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return fmt.Errorf("repository name %q ends with a dot or space", name)
	}
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("repository name %q must not start with a dash", name)
	}
	base := name
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	upper := strings.ToUpper(base)
	switch upper {
	case "CON", "PRN", "AUX", "NUL":
		return fmt.Errorf("repository name %q is a reserved Windows device name", name)
	}
	if len(upper) == 4 && (strings.HasPrefix(upper, "COM") || strings.HasPrefix(upper, "LPT")) && upper[3] >= '1' && upper[3] <= '9' {
		return fmt.Errorf("repository name %q is a reserved Windows device name", name)
	}
	if ReservedNames[strings.ToLower(name)] {
		return fmt.Errorf("repository name %q conflicts with a generated site path", name)
	}
	return nil
}

// ValidateRefName performs cheap, non-authoritative checks on a branch, tag or
// revision name. Git's own rev-parse remains authoritative.
func ValidateRefName(ref string) error {
	if ref == "" {
		return fmt.Errorf("revision is empty")
	}
	if strings.HasPrefix(ref, "-") {
		return fmt.Errorf("revision %q must not start with a dash", ref)
	}
	if strings.Contains(ref, "..") || strings.Contains(ref, "@{") || strings.HasSuffix(ref, "/") || strings.HasSuffix(ref, ".lock") {
		return fmt.Errorf("revision %q is not a valid Git reference name", ref)
	}
	for _, r := range ref {
		if unicode.IsControl(r) || unicode.IsSpace(r) || strings.ContainsRune("\\~^:?*[", r) {
			return fmt.Errorf("revision %q contains an invalid character", ref)
		}
	}
	if !utf8.ValidString(ref) {
		return fmt.Errorf("revision is not valid UTF-8")
	}
	return nil
}

// Load loads configuration from the selected source and validates all
// repositories before anything is written.
func Load(opts Options, cwd string) (*Config, error) {
	var warnings []string
	base, err := NormalizeBase(opts.Base)
	if err != nil {
		return nil, err
	}
	opts.Base = base
	if opts.SiteURL != "" {
		u, err := ValidateSiteURL(opts.SiteURL)
		if err != nil {
			return nil, err
		}
		opts.SiteURL = u
	}
	if opts.Jobs < 1 {
		return nil, fmt.Errorf("--jobs must be at least 1")
	}
	if opts.Jobs > 256 {
		return nil, fmt.Errorf("--jobs must not exceed 256")
	}
	if opts.MaxCommits < 0 {
		return nil, fmt.Errorf("--max-commits must be zero (unlimited) or positive")
	}
	if opts.CommitPage < 1 {
		return nil, fmt.Errorf("--commit-page-size must be at least 1")
	}
	for _, v := range []struct {
		name string
		val  int64
	}{
		{"--max-highlight-bytes", opts.MaxHighlight},
		{"--max-preview-bytes", opts.MaxPreview},
		{"--max-readme-bytes", opts.MaxReadme},
		{"--max-diff-bytes", opts.MaxDiff},
	} {
		if v.val < 1 {
			return nil, fmt.Errorf("%s must be positive", v.name)
		}
	}
	if opts.MaxPreview < opts.MaxHighlight {
		warnings = append(warnings, "--max-preview-bytes is smaller than --max-highlight-bytes; highlighting will be limited by the preview size")
	}
	home, err := NormalizeHome(opts.Home, base)
	if err != nil {
		return nil, err
	}
	if opts.Verbose && opts.Quiet {
		return nil, fmt.Errorf("--verbose and --quiet cannot be used together")
	}
	if opts.Positional != "" && opts.ScanDir != "" {
		return nil, fmt.Errorf("a repository path and --scan cannot be used together")
	}
	if opts.Branch != "" {
		if err := ValidateRefName(opts.Branch); err != nil {
			return nil, fmt.Errorf("--branch: %w", err)
		}
	}
	globalExtra, err := parseBranchList(opts.Extra)
	if err != nil {
		return nil, fmt.Errorf("--extra-branches: %w", err)
	}
	include, err := parsePatterns(opts.Include)
	if err != nil {
		return nil, fmt.Errorf("--include: %w", err)
	}
	exclude, err := parsePatterns(opts.Exclude)
	if err != nil {
		return nil, fmt.Errorf("--exclude: %w", err)
	}

	var repos []RepoSpec
	source := "repositories"
	switch {
	case opts.Positional != "":
		source = "argument"
		p := opts.Positional
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		p = filepath.Clean(p)
		st, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("repository %q: %w", opts.Positional, err)
		}
		if !st.IsDir() {
			return nil, fmt.Errorf("repository %q is not a directory", opts.Positional)
		}
		name := filepath.Base(p)
		repos = append(repos, RepoSpec{Name: name, Path: p, Source: source})
	case opts.ScanDir != "":
		source = "--scan"
		dir := opts.ScanDir
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(cwd, dir)
		}
		repos, err = scanRepos(dir, include, exclude)
		if err != nil {
			return nil, err
		}
	case true:
		source = opts.ReposFile
		file := opts.ReposFile
		if !filepath.IsAbs(file) {
			file = filepath.Join(cwd, file)
		}
		repos, err = loadTSV(file)
		if err != nil {
			return nil, err
		}
	}
	_ = source

	if len(repos) == 0 {
		return nil, fmt.Errorf("no repositories configured (%s)", source)
	}
	for i := range repos {
		r := &repos[i]
		if opts.Branch != "" && r.Ref == "" {
			r.Ref = opts.Branch
		}
		if r.Ref != "" {
			if err := ValidateRefName(r.Ref); err != nil {
				r.Ref = ""
				return nil, fmt.Errorf("%s: repository %q: %w", r.Source, r.Name, err)
			}
		}
		extra := append([]string{}, r.ExtraBranches...)
		extra = append(extra, globalExtra...)
		r.ExtraBranches = dedupeBranches(extra)
		for _, b := range r.ExtraBranches {
			if err := ValidateRefName(b); err != nil {
				return nil, fmt.Errorf("%s: repository %q: extra branch: %w", r.Source, r.Name, err)
			}
			if r.Ref != "" && b == r.Ref {
				return nil, fmt.Errorf("%s: repository %q: extra branch %q duplicates the primary revision", r.Source, r.Name, b)
			}
		}
	}

	if err := validateRepos(repos); err != nil {
		return nil, err
	}
	if err := CheckOutputPath(opts.Out, cwd, repos); err != nil {
		return nil, err
	}
	// Warn when output lives inside a repository working tree. It is allowed
	// (a fresh www/ directory is a common choice) but worth flagging.
	if inside, repoName := outputInsideRepo(opts.Out, cwd, repos); inside {
		warnings = append(warnings, fmt.Sprintf("output %q is inside repository %q; ensure it is excluded from Git", opts.Out, repoName))
	}

	cfg := &Config{
		Options:  opts,
		Repos:    repos,
		HomeHref: home,
		Base:     base,
		SiteURL:  opts.SiteURL,
		Warnings: warnings,
	}
	if opts.Footer != "" {
		p := opts.Footer
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("-footer: %w", err)
		}
		if len(b) > 1<<20 {
			return nil, fmt.Errorf("-footer: file is larger than 1 MiB")
		}
		cfg.Footer = b
	}
	if opts.CustomCSS != "" {
		p := opts.CustomCSS
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("--custom-css: %w", err)
		}
		if len(b) > 2<<20 {
			return nil, fmt.Errorf("--custom-css: file is larger than 2 MiB")
		}
		cfg.CustomCSS = b
	}
	return cfg, nil
}

// NormalizeBase is a convenience wrapper around paths.NormalizeBase.
func NormalizeBase(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "/" {
		return "", nil
	}
	if strings.ContainsAny(s, "\x00\r\n\t\\?#") {
		return "", fmt.Errorf("invalid -base %q: must be a plain URL path", s)
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	s = strings.TrimRight(s, "/")
	if strings.HasPrefix(s, "//") {
		return "", fmt.Errorf("invalid -base %q: must not be protocol-relative", s)
	}
	segs := strings.Split(strings.TrimPrefix(s, "/"), "/")
	for _, seg := range segs {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("invalid -base %q: empty or dot path component", s)
		}
		for _, r := range seg {
			if unicode.IsControl(r) || unicode.IsSpace(r) {
				return "", fmt.Errorf("invalid -base %q: whitespace or control character", s)
			}
		}
	}
	return s, nil
}

// NormalizeHome resolves a -home value. Paths are placed under base; absolute
// http(s) URLs are used as provided; empty hides the Home link.
func NormalizeHome(h, base string) (string, error) {
	h = strings.TrimSpace(h)
	if h == "" {
		return "", nil
	}
	for _, r := range h {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("-home contains a control character")
		}
	}
	if strings.HasPrefix(h, "http://") || strings.HasPrefix(h, "https://") {
		return h, nil
	}
	if strings.Contains(h, "://") || strings.Contains(h, ":") || strings.HasPrefix(h, "//") {
		return "", fmt.Errorf("-home must be a path or an http(s) URL")
	}
	if !strings.HasPrefix(h, "/") {
		h = "/" + h
	}
	return base + h, nil
}

// ValidateSiteURL checks a public site URL for canonical links, feeds and
// sitemaps.
func ValidateSiteURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	for _, r := range raw {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", fmt.Errorf("--site-url must not contain whitespace or control characters")
		}
	}
	if strings.ContainsAny(raw, "?#") {
		return "", fmt.Errorf("--site-url must not contain a query or fragment")
	}
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return "", fmt.Errorf("--site-url must be an absolute http:// or https:// URL")
	}
	rest := raw[strings.Index(raw, "://")+3:]
	if rest == "" || strings.HasPrefix(rest, "/") {
		return "", fmt.Errorf("--site-url must include a host name")
	}
	return strings.TrimRight(raw, "/"), nil
}

func loadTSV(file string) ([]RepoSpec, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if len(b) > 8<<20 {
		return nil, fmt.Errorf("%s: configuration file is larger than 8 MiB", file)
	}
	if strings.ContainsRune(string(b), '\x00') {
		return nil, fmt.Errorf("%s: configuration contains a NUL byte", file)
	}
	dir := filepath.Dir(file)
	var repos []RepoSpec
	lines := strings.Split(string(b), "\n")
	for i, line := range lines {
		lineNo := i + 1
		line = strings.TrimRight(line, "\r")
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		src := fmt.Sprintf("%s:%d", file, lineNo)
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			return nil, fmt.Errorf("%s: expected name<TAB>path[<TAB>description[<TAB>ref[<TAB>extra-branches]]]", src)
		}
		if len(fields) > 5 {
			return nil, fmt.Errorf("%s: too many tab-separated fields (%d)", src, len(fields))
		}
		name, p := fields[0], fields[1]
		if err := ValidateName(name); err != nil {
			return nil, fmt.Errorf("%s: %w", src, err)
		}
		if p == "" {
			return nil, fmt.Errorf("%s: repository path is empty", src)
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		p = filepath.Clean(p)
		st, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("%s: repository %q: %w", src, name, err)
		}
		if !st.IsDir() {
			return nil, fmt.Errorf("%s: repository %q path is not a directory", src, name)
		}
		repo := RepoSpec{Name: name, Path: p, Source: src}
		if len(fields) > 2 {
			repo.Desc = fields[2]
		}
		if len(fields) > 3 {
			repo.Ref = strings.TrimSpace(fields[3])
		}
		if len(fields) > 4 {
			extra, err := parseBranchList(fields[4])
			if err != nil {
				return nil, fmt.Errorf("%s: extra branches: %w", src, err)
			}
			repo.ExtraBranches = extra
		}
		repos = append(repos, repo)
	}
	if len(repos) == 0 {
		return nil, fmt.Errorf("%s: no repositories configured", file)
	}
	return repos, nil
}

func parseBranchList(s string) ([]string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("empty branch name in %q", s)
		}
		out = append(out, part)
	}
	return out, nil
}

func dedupeBranches(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, b := range in {
		if b == "" || seen[b] {
			continue
		}
		seen[b] = true
		out = append(out, b)
	}
	return out
}

func parsePatterns(s string) ([]string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, fmt.Errorf("empty pattern")
		}
		if _, err := path.Match(p, ""); err != nil {
			return nil, fmt.Errorf("invalid glob %q: %w", p, err)
		}
		out = append(out, p)
	}
	return out, nil
}

func scanRepos(dir string, include, exclude []string) ([]RepoSpec, error) {
	st, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("--scan: %w", err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("--scan: %q is not a directory", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("--scan: %w", err)
	}
	var repos []RepoSpec
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		// Do not follow symlinks while scanning: a stray link should not
		// silently publish an unrelated repository.
		if e.Type()&os.ModeSymlink != 0 || !e.IsDir() {
			continue
		}
		if len(include) > 0 && !matchAny(include, name) {
			continue
		}
		if matchAny(exclude, name) {
			continue
		}
		p := filepath.Join(dir, name)
		if !isGitDir(p) {
			continue
		}
		if err := ValidateName(name); err != nil {
			return nil, fmt.Errorf("--scan: %s: %w", p, err)
		}
		repos = append(repos, RepoSpec{Name: name, Path: p, Source: "--scan"})
	}
	sort.Slice(repos, func(i, j int) bool { return repos[i].Name < repos[j].Name })
	if len(repos) == 0 {
		return nil, fmt.Errorf("--scan: no Git repositories found in %q", dir)
	}
	return repos, nil
}

func matchAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}

func isGitDir(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return true
	}
	if st, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil && !st.IsDir() {
		if st2, err := os.Stat(filepath.Join(dir, "objects")); err == nil && st2.IsDir() {
			if st3, err := os.Stat(filepath.Join(dir, "refs")); err == nil && st3.IsDir() {
				return true
			}
		}
	}
	return false
}

func validateRepos(repos []RepoSpec) error {
	seen := map[string]string{}
	for _, r := range repos {
		if err := ValidateName(r.Name); err != nil {
			return fmt.Errorf("%s: %w", r.Source, err)
		}
		key := strings.ToLower(r.Name)
		if prev, ok := seen[key]; ok {
			if prev == r.Name {
				return fmt.Errorf("%s: duplicate repository name %q", r.Source, r.Name)
			}
			return fmt.Errorf("%s: repository name %q collides case-insensitively with %q", r.Source, r.Name, prev)
		}
		seen[key] = r.Name
	}
	return nil
}

// CheckOutputPath validates output path safety without creating anything.
func CheckOutputPath(out, cwd string, repos []RepoSpec) error {
	if strings.TrimSpace(out) == "" {
		return fmt.Errorf("-out must not be empty")
	}
	if strings.ContainsRune(out, '\x00') {
		return fmt.Errorf("-out contains a NUL byte")
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return fmt.Errorf("-out: %w", err)
	}
	abs = filepath.Clean(abs)
	if abs == string(filepath.Separator) || abs == filepath.VolumeName(abs)+string(filepath.Separator) {
		return fmt.Errorf("-out must not be the filesystem root")
	}
	if cwdAbs, err := filepath.Abs(cwd); err == nil && filepath.Clean(cwdAbs) == abs {
		return fmt.Errorf("-out must not be the current working directory")
	}
	if st, err := os.Lstat(abs); err == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("-out %q is a symbolic link; refusing to write through it", out)
		}
		if !st.IsDir() {
			return fmt.Errorf("-out %q exists and is not a directory", out)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("-out: %w", err)
	}
	canonOut := canonicalPath(abs)
	for _, r := range repos {
		canonRepo := canonicalPath(r.Path)
		if pathsEqual(canonOut, canonRepo) {
			return fmt.Errorf("-out %q is the repository %q; refusing to overwrite source", out, r.Name)
		}
		if isSubpath(canonOut, canonRepo) {
			return fmt.Errorf("-out %q contains repository %q; publishing would replace it", out, r.Name)
		}
		gitDir := filepath.Join(canonRepo, ".git")
		if isSubpath(gitDir, canonOut) {
			return fmt.Errorf("-out %q is inside the Git metadata of repository %q", out, r.Name)
		}
	}
	return nil
}

func outputInsideRepo(out, cwd string, repos []RepoSpec) (bool, string) {
	abs, err := filepath.Abs(out)
	if err != nil {
		return false, ""
	}
	canonOut := canonicalPath(abs)
	for _, r := range repos {
		if isSubpath(canonicalPath(r.Path), canonOut) {
			return true, r.Name
		}
	}
	return false, ""
}

// canonicalPath resolves symlinks in the longest existing prefix of p.
func canonicalPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	var tail []string
	cur := filepath.Clean(abs)
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return filepath.Clean(resolved)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func pathsEqual(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func isSubpath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		rel = strings.ToLower(rel)
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
