// Package cli implements stativ's command-line interface.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/omerdduran/stativ/internal/build"
	"github.com/omerdduran/stativ/internal/config"
	"github.com/omerdduran/stativ/internal/git"
)

const usageText = `stativ — turn local Git repositories into a static website.

Usage:
  stativ [flags] [repository-path]
  stativ --scan DIR [flags]
  stativ -repos repos.tsv -out www [flags]

Repositories:
  With no path/--scan, repositories come from the TSV file (-repos).
  A positional path renders one repository directly.
  --scan DIR discovers immediate non-hidden subdirectories that are Git
  repositories; it does not recurse into nested repositories.

Repository list format (TAB separated, # comments):
  name<TAB>path<TAB>description<TAB>ref<TAB>extra-branches

Core flags:
  -out DIR                 output directory (default "www")
  -repos FILE              repository TSV (default "repos.tsv")
  -site TITLE              site title (default "Code")
  -owner NAME              appended to titles as " — NAME"
  -home URL                Home link: path (under -base) or http(s) URL; empty hides
  -footer FILE             trusted HTML footer fragment
  -star                    render the Sirius ASCII mark in the footer
  -clone TEMPLATE          clone URL template; {repo} is replaced by repo name
  -base PREFIX             public URL prefix, e.g. /code
  --scan DIR               discover repositories in immediate child directories
  --include GLOBS          comma-separated repository name globs to include
  --exclude GLOBS          comma-separated repository name globs to exclude
  --branch REF             primary revision override for configured repos
  --extra-branches LIST    comma-separated additional branches to generate

Output and content:
  --check                  validate configuration, repositories and output path
  --dry-run                validate and print the planned build without writing
  --no-raw                 do not publish raw repository files
  --no-archive             do not generate ZIP archives
  --no-history             omit commit log and diff pages
  --no-remote-images       block remote http(s) images in Markdown
  --show-email             include commit author email addresses (off by default)
  --incremental            reuse unchanged generated files from the previous build
  --force                  force a full rebuild even with --incremental
  --jobs N                 bounded worker concurrency (default: CPUs, max 8)
  --max-commits N          limit rendered commits per branch; 0 is unlimited
  --commit-page-size N     commits per log page (default 50)
  --max-highlight-bytes N  syntax-highlighting threshold (default 262144)
  --max-preview-bytes N    text preview limit (default 1048576)
  --max-readme-bytes N     README rendering limit (default 524288)
  --max-diff-bytes N       per-commit rendered diff limit (default 1048576)
  --tag-archives           also generate ZIP archives for tags
  --file-history           generate an optional per-file commit history page
  --custom-css FILE        extra operator-provided CSS file

Discovery metadata:
  --site-url URL           public absolute http(s) URL; enables canonical links,
                           Open Graph, sitemap.xml and Atom feeds
  --description TEXT       site description for descriptions and metadata

Other:
  --verbose                print per-repository details
  --quiet                  suppress normal output (warnings/errors still print)
  --version                print version and exit
  -h, --help               show this help

Exit status: 0 success, 1 build/validation failure, 2 usage error,
130 interrupted.
`

// Run executes the CLI and returns a process exit code. It is used by main and
// by tests.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, info build.VersionInfo) int {
	opts := config.DefaultOptions()
	fs := flag.NewFlagSet("stativ", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		versionFlag bool
		showEmail   bool
		noRemoteImg bool
		tagArchives bool
		fileHistory bool
		include     string
		exclude     string
		extra       string
		branch      string
		description string
		siteURL     string
		customCSS   string
		scanDir     string
	)
	fs.StringVar(&opts.Out, "out", opts.Out, "output directory")
	fs.StringVar(&opts.ReposFile, "repos", opts.ReposFile, "repository TSV file")
	fs.StringVar(&opts.Site, "site", opts.Site, "site title")
	fs.StringVar(&opts.Owner, "owner", opts.Owner, "owner name appended to titles")
	fs.StringVar(&opts.Home, "home", opts.Home, "Home link URL or path")
	fs.StringVar(&opts.Footer, "footer", opts.Footer, "footer HTML fragment path")
	fs.BoolVar(&opts.Star, "star", opts.Star, "render the star mark")
	fs.StringVar(&opts.Clone, "clone", opts.Clone, "clone URL template")
	fs.StringVar(&opts.Base, "base", opts.Base, "public URL prefix")
	fs.BoolVar(&opts.Check, "check", false, "validate only")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "validate and print plan without writing")
	fs.BoolVar(&opts.Verbose, "verbose", false, "verbose output")
	fs.BoolVar(&opts.Quiet, "quiet", false, "quiet output")
	fs.BoolVar(&opts.NoArchive, "no-archive", false, "disable ZIP archives")
	fs.BoolVar(&opts.NoRaw, "no-raw", false, "disable raw files")
	fs.BoolVar(&opts.NoHistory, "no-history", false, "disable commit history pages")
	fs.BoolVar(&opts.Incremental, "incremental", false, "reuse unchanged output")
	fs.BoolVar(&opts.Force, "force", false, "force full rebuild")
	fs.BoolVar(&noRemoteImg, "no-remote-images", false, "block remote Markdown images")
	fs.BoolVar(&showEmail, "show-email", false, "show commit author emails")
	fs.BoolVar(&tagArchives, "tag-archives", false, "generate tag archives")
	fs.BoolVar(&fileHistory, "file-history", false, "generate optional per-file history pages")
	fs.IntVar(&opts.Jobs, "jobs", opts.Jobs, "worker concurrency")
	fs.IntVar(&opts.MaxCommits, "max-commits", opts.MaxCommits, "max rendered commits per branch, 0 unlimited")
	fs.IntVar(&opts.CommitPage, "commit-page-size", opts.CommitPage, "commits per log page")
	fs.Int64Var(&opts.MaxHighlight, "max-highlight-bytes", opts.MaxHighlight, "highlight limit")
	fs.Int64Var(&opts.MaxPreview, "max-preview-bytes", opts.MaxPreview, "preview limit")
	fs.Int64Var(&opts.MaxReadme, "max-readme-bytes", opts.MaxReadme, "README limit")
	fs.Int64Var(&opts.MaxDiff, "max-diff-bytes", opts.MaxDiff, "diff limit")
	fs.StringVar(&scanDir, "scan", "", "scan directory for repositories")
	fs.StringVar(&include, "include", "", "include name globs")
	fs.StringVar(&exclude, "exclude", "", "exclude name globs")
	fs.StringVar(&branch, "branch", "", "primary revision override")
	fs.StringVar(&extra, "extra-branches", "", "extra branches to generate")
	fs.StringVar(&siteURL, "site-url", "", "public site URL")
	fs.StringVar(&description, "description", "", "site description")
	fs.StringVar(&customCSS, "custom-css", "", "custom CSS path")
	fs.BoolVar(&versionFlag, "version", false, "print version")

	fs.Usage = func() {}
	flagArgs, pos := splitInterspersed(fs, args)
	if err := fs.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usageText)
			return 0
		}
		fmt.Fprintf(stderr, "stativ: %v\nHint: run stativ --help for usage.\n", err)
		return 2
	}
	if versionFlag {
		fmt.Fprintf(stdout, "stativ %s (commit %s, built %s)\n", valueOr(info.Version, "dev"), valueOr(info.Commit, "none"), valueOr(info.Date, "unknown"))
		return 0
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "stativ: expected at most one repository path, got %d\n", len(pos))
		return 2
	}
	if set["scan"] && scanDir == "" {
		fmt.Fprintln(stderr, "stativ: --scan requires a directory")
		return 2
	}
	if scanDir != "" && set["repos"] {
		fmt.Fprintln(stderr, "stativ: --scan and -repos cannot be used together")
		return 2
	}
	if len(pos) == 1 {
		if scanDir != "" {
			fmt.Fprintln(stderr, "stativ: a repository path and --scan cannot be used together")
			return 2
		}
		if set["repos"] {
			fmt.Fprintln(stderr, "stativ: a repository path and -repos cannot be used together")
			return 2
		}
		opts.Positional = pos[0]
	}
	opts.ScanDir = scanDir
	opts.Include = include
	opts.Exclude = exclude
	opts.Branch = branch
	opts.Extra = extra
	opts.SiteURL = siteURL
	opts.Description = description
	opts.CustomCSS = customCSS
	opts.NoRemoteImg = noRemoteImg
	opts.ShowEmail = showEmail
	opts.TagArchives = tagArchives
	opts.FileHistory = fileHistory

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "stativ: get working directory: %v\n", err)
		return 1
	}
	cfg, err := config.Load(opts, cwd)
	if err != nil {
		fmt.Fprintf(stderr, "stativ: %v\n", err)
		return 1
	}
	if opts.Verbose && !opts.Quiet {
		for _, w := range cfg.Warnings {
			fmt.Fprintf(stderr, "stativ: warning: %s\n", w)
		}
	}
	if cfg.Options.ScanDir != "" && !opts.Quiet {
		for _, r := range cfg.Repos {
			fmt.Fprintf(stdout, "discovered %s\t%s\n", r.Name, cleanDisplayPath(r.Path, cwd))
		}
	}

	if opts.Check && !opts.DryRun {
		plan, err := build.Inspect(ctx, cfg)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				fmt.Fprintln(stderr, "stativ: interrupted")
				return 130
			}
			fmt.Fprintf(stderr, "stativ: check failed: %v\n", err)
			return 1
		}
		printWarnings(stderr, plan.Warnings)
		if !opts.Quiet {
			var files, commits int
			for _, r := range plan.Repos {
				files += r.Files
				commits += r.Commits
			}
			fmt.Fprintf(stdout, "ok: %d repositories, %d files, %d commits\n", len(plan.Repos), files, commits)
		}
		return 0
	}
	if opts.DryRun {
		plan, err := build.Inspect(ctx, cfg)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				fmt.Fprintln(stderr, "stativ: interrupted")
				return 130
			}
			fmt.Fprintf(stderr, "stativ: dry run failed: %v\n", err)
			return 1
		}
		printWarnings(stderr, plan.Warnings)
		if !opts.Quiet {
			var files, commits int
			for _, r := range plan.Repos {
				files += r.Files
				commits += r.Commits
				branch := r.Branch
				if branch == "" {
					branch = "HEAD"
				}
				fmt.Fprintf(stdout, "would render %s (%s): %d files, %d commits\n", r.Name, branch, r.Files, r.Commits)
			}
			fmt.Fprintf(stdout, "dry run: %d repositories, %d files, %d commits; output %s\n", len(plan.Repos), files, commits, cfg.Options.Out)
		}
		return 0
	}

	result, err := build.Run(ctx, cfg, info)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			fmt.Fprintln(stderr, "stativ: interrupted")
			return 130
		}
		fmt.Fprintf(stderr, "stativ: %v\n", err)
		return 1
	}
	printWarnings(stderr, result.Warnings)
	if !opts.Quiet {
		if opts.Verbose {
			for _, r := range result.Repos {
				fmt.Fprintf(stdout, "rendered %s (%s): %d files, %d pages\n", r.Name, r.Branch, r.Files, r.Pages)
			}
		}
		fmt.Fprintf(stdout, "rendered %d repositories, %d files, %d commits, %s in %s\n",
			len(result.Repos), result.SourceFiles, result.Commits,
			git.HumanSize(result.OutputSize), formatDuration(result.Duration))
		if result.Incremental {
			if result.Reused > 0 {
				fmt.Fprintf(stdout, "incremental: reused %d of %d output files\n", result.Reused, result.OutputFiles)
			} else {
				fmt.Fprintf(stdout, "incremental: no reusable files found; full render\n")
			}
		}
		if opts.Verbose {
			fmt.Fprintf(stdout, "output: %s (%d files)\n", cfg.Options.Out, result.OutputFiles)
		}
	}
	return 0
}

// splitInterspersed accepts flags before or after a positional repository
// path, unlike flag.FlagSet's default stop-at-first-positional behavior.
func splitInterspersed(fs *flag.FlagSet, args []string) (flagArgs, positional []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' || a == "-" {
			positional = append(positional, a)
			continue
		}
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") {
			flagArgs = append(flagArgs, a)
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			flagArgs = append(flagArgs, a)
			continue
		}
		flagArgs = append(flagArgs, a)
		isBool := false
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			isBool = true
		}
		if !isBool && i+1 < len(args) {
			i++
			flagArgs = append(flagArgs, args[i])
		}
	}
	return flagArgs, positional
}

func valueOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func printWarnings(stderr io.Writer, warnings []string) {
	for _, w := range warnings {
		fmt.Fprintf(stderr, "stativ: warning: %s\n", w)
	}
}

func formatDuration(d time.Duration) string {
	if d < time.Second {
		return d.Round(time.Millisecond).String()
	}
	return d.Round(10 * time.Millisecond).String()
}

func cleanDisplayPath(p, cwd string) string {
	if rel, err := filepath.Rel(cwd, p); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		return rel
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
