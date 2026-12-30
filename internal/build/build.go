// Package build orchestrates snapshot loading, rendering and safe publication.
package build

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/omerdduran/stativ/internal/config"
	"github.com/omerdduran/stativ/internal/git"
	"github.com/omerdduran/stativ/internal/output"
	"github.com/omerdduran/stativ/internal/paths"
	"github.com/omerdduran/stativ/internal/render"
)

// VersionInfo is build-time metadata.
type VersionInfo struct {
	Version string
	Commit  string
	Date    string
}

// RepoResult is the summary for one rendered repository.
type RepoResult struct {
	Name    string
	Branch  string
	Commit  string
	Desc    string
	Files   int
	Commits int
	Pages   int
	Reused  int64
	Empty   bool
}

// Result is the complete build result.
type Result struct {
	Repos        []RepoResult
	SourceFiles  int
	Commits      int
	OutputFiles  int
	OutputSize   int64
	Duration     time.Duration
	Reused       int64
	Rendered     int64
	Incremental  bool
	ManifestPath string
	Warnings     []string
}

// PlanResult is returned by Check/DryRun.
type PlanResult struct {
	Repos    []RepoResult
	Warnings []string
}

func renderOptions(cfg *config.Config, generatedAt time.Time) render.Options {
	opts := cfg.Options
	return render.Options{
		Site: opts.Site, Owner: opts.Owner, Home: cfg.HomeHref, Base: cfg.Base,
		SiteURL: opts.SiteURL, Description: opts.Description,
		Footer:         renderTrustedHTML(cfg.Footer),
		Star:           opts.Star,
		NoRaw:          opts.NoRaw,
		NoArchive:      opts.NoArchive,
		NoHistory:      opts.NoHistory,
		NoRemoteImages: opts.NoRemoteImg,
		ShowEmail:      opts.ShowEmail,
		TagArchives:    opts.TagArchives,
		FileHistory:    opts.FileHistory,
		MaxHighlight:   opts.MaxHighlight,
		MaxPreview:     opts.MaxPreview,
		MaxReadme:      opts.MaxReadme,
		MaxDiff:        opts.MaxDiff,
		CommitPageSize: opts.CommitPage,
		MaxCommits:     opts.MaxCommits,
		Jobs:           opts.Jobs,
		GeneratedAt:    generatedAt,
		CustomCSS:      cfg.CustomCSS,
		RenderVersion:  render.SchemaVersion,
	}
}

func loadRepoData(ctx context.Context, spec config.RepoSpec, cfg *config.Config) (*render.RepoData, *git.Repo, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	repo, err := git.Open(ctx, spec.Path)
	if err != nil {
		return nil, nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = repo.Close()
		}
	}()
	opts := cfg.Options
	loadBranch := func(ref string, extra bool) (*render.BranchData, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		resolved, err := repo.Resolve(ctx, ref)
		if err != nil {
			if ref == "" {
				return nil, fmt.Errorf("resolve HEAD: %w", err)
			}
			return nil, fmt.Errorf("resolve revision %q: %w", ref, err)
		}
		bd := &render.BranchData{
			Name: resolved.Branch, Commit: resolved.Commit,
			Detached: resolved.Detached, Empty: resolved.Empty, Extra: extra,
		}
		if resolved.Empty {
			return bd, nil
		}
		tree, err := repo.LoadTree(ctx, resolved.Commit)
		if err != nil {
			return nil, fmt.Errorf("load tree for %s: %w", resolved.Branch, err)
		}
		maxHist := opts.MaxCommits
		if opts.NoHistory {
			maxHist = 1
		}
		hist, err := repo.LoadHistoryWithFileHistory(ctx, resolved.Commit, maxHist, tree, cfg.Options.FileHistory && !cfg.Options.NoHistory)
		if err != nil {
			return nil, fmt.Errorf("load history for %s: %w", resolved.Branch, err)
		}
		bd.Tree = tree
		bd.History = hist
		return bd, nil
	}
	primary, err := loadBranch(spec.Ref, false)
	if err != nil {
		return nil, nil, err
	}
	branches := []*render.BranchData{primary}
	seenNames := map[string]bool{primary.Name: true}
	for _, ex := range spec.ExtraBranches {
		b, err := loadBranch(ex, true)
		if err != nil {
			return nil, nil, err
		}
		if b.Empty {
			return nil, nil, fmt.Errorf("extra branch %q resolves to an empty repository", ex)
		}
		if seenNames[b.Name] {
			return nil, nil, fmt.Errorf("extra branch %q duplicates generated branch %q", ex, b.Name)
		}
		seenNames[b.Name] = true
		branches = append(branches, b)
	}
	localBranches, tags, err := repo.Refs(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list references: %w", err)
	}
	data := &render.RepoData{
		Name: spec.Name, Desc: spec.Desc,
		CloneURL:      strings.ReplaceAll(opts.Clone, "{repo}", spec.Name),
		Primary:       primary,
		Branches:      branches,
		LocalBranches: localBranches,
		Tags:          tags,
		Languages:     map[string]int64{},
	}
	if !primary.Empty && primary.Tree != nil {
		lic, err := git.LicenseOf(ctx, repo, primary.Tree)
		if err != nil {
			return nil, nil, err
		}
		data.License = lic
		data.Languages, data.Lang = git.LanguagesByBytes(primary.Tree)
	}
	ok = true
	return data, repo, nil
}

func summarizeData(data *render.RepoData) RepoResult {
	res := RepoResult{Name: data.Name, Branch: data.Primary.Name, Commit: data.Primary.Commit, Desc: data.Desc, Empty: data.Primary.Empty}
	if data.Primary.Tree != nil {
		res.Files = len(data.Primary.Tree.Files)
	}
	if data.Primary.History != nil {
		res.Commits = len(data.Primary.History.Commits)
	}
	return res
}

// Inspect validates repositories and returns a plan without writing anything.
func Inspect(ctx context.Context, cfg *config.Config) (*PlanResult, error) {
	if err := output.ValidateDestination(cfg.Options.Out); err != nil {
		return nil, err
	}
	plan := &PlanResult{Warnings: append([]string{}, cfg.Warnings...)}
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := cfg.Options.Jobs
	if jobs < 1 {
		jobs = 1
	}
	if jobs > len(cfg.Repos) {
		jobs = len(cfg.Repos)
	}
	idxCh := make(chan int)
	var firstErr error
	var errOnce sync.Once
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for w := 0; w < jobs; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idxCh {
				if cctx.Err() != nil {
					return
				}
				data, repo, err := loadRepoData(cctx, cfg.Repos[i], cfg)
				if err != nil {
					errOnce.Do(func() { firstErr = fmt.Errorf("%s: %w", cfg.Repos[i].Name, err) })
					cancel()
					return
				}
				res := summarizeData(data)
				if repo.Close() != nil {
					// Closing a batch reader is best effort in inspect mode.
				}
				mu.Lock()
				plan.Repos = append(plan.Repos, res)
				if res.Empty {
					plan.Warnings = append(plan.Warnings, fmt.Sprintf("repository %q is empty", res.Name))
				}
				mu.Unlock()
			}
		}()
	}
sendInspect:
	for i := range cfg.Repos {
		select {
		case idxCh <- i:
		case <-cctx.Done():
			break sendInspect
		}
	}
	close(idxCh)
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	sort.Slice(plan.Repos, func(i, j int) bool { return plan.Repos[i].Name < plan.Repos[j].Name })
	return plan, nil
}

// Run builds and safely publishes the site.
func Run(ctx context.Context, cfg *config.Config, info VersionInfo) (*Result, error) {
	start := time.Now().UTC()
	generatedAt := resolveGenerationTime(start)
	ro := renderOptions(cfg, generatedAt)
	r, err := render.New(ro)
	if err != nil {
		return nil, err
	}
	if err := output.ValidateDestination(cfg.Options.Out); err != nil {
		return nil, err
	}
	warnings := append([]string{}, cfg.Warnings...)

	var oldManifest *output.Manifest
	reuse := false
	var oldEntries map[string]output.Entry
	oldRoot := ""
	if cfg.Options.Incremental && !cfg.Options.Force {
		mp, err := output.ManifestPath(cfg.Options.Out)
		if err != nil {
			return nil, err
		}
		m, err := output.LoadManifest(mp)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("ignoring previous build manifest: %v", err))
		} else if m != nil {
			oldManifest = m
			if generated, _ := output.IsGeneratedDir(cfg.Options.Out); generated {
				oldRoot, _ = filepath.Abs(cfg.Options.Out)
				oldEntries = m.Entries
				reuse = true
			}
		}
	}

	tx, err := output.Begin(cfg.Options.Out)
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			tx.Abort()
		}
	}()
	sink := output.NewSink(tx.Writer, oldRoot, oldEntries, reuse)
	if err := r.WriteAssets(ctx, sink); err != nil {
		return nil, err
	}

	type repoOutcome struct {
		indexSummary render.IndexSummary
		repoResult   RepoResult
		pages        []render.PageRef
		feedCommits  []git.Commit
		branchName   string
		err          error
	}
	outcomes := make([]repoOutcome, len(cfg.Repos))
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := cfg.Options.Jobs
	if jobs < 1 {
		jobs = 1
	}
	if jobs > len(cfg.Repos) {
		jobs = len(cfg.Repos)
	}
	tasks := make(chan int)
	for w := 0; w < jobs; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range tasks {
				if cctx.Err() != nil {
					outcomes[i].err = cctx.Err()
					return
				}
				spec := cfg.Repos[i]
				data, repo, err := loadRepoData(cctx, spec, cfg)
				if err != nil {
					outcomes[i].err = fmt.Errorf("%s: %w", spec.Name, err)
					errOnce.Do(func() { firstErr = outcomes[i].err })
					cancel()
					continue
				}
				rr, rerr := r.RenderRepo(cctx, sink, data, repo)
				cerr := repo.Close()
				if rerr != nil {
					outcomes[i].err = fmt.Errorf("%s: %w", spec.Name, rerr)
					errOnce.Do(func() { firstErr = outcomes[i].err })
					cancel()
					continue
				}
				if cerr != nil {
					outcomes[i].err = fmt.Errorf("%s: close git reader: %w", spec.Name, cerr)
					errOnce.Do(func() { firstErr = outcomes[i].err })
					cancel()
					continue
				}
				summary := summarizeData(data)
				summary.Pages = len(rr.Pages)
				outcomes[i] = repoOutcome{
					indexSummary: render.IndexSummary{
						Name: data.Name, Desc: data.Desc, Lang: data.Lang, License: data.License,
						FileCount: summary.Files, CommitHash: summary.Commit,
						CommitDate: commitDate(data), CommitSubj: commitSubject(data),
					},
					repoResult:  summary,
					pages:       rr.Pages,
					feedCommits: rr.LatestCommits,
					branchName:  rr.BranchName,
				}
				if data.Primary.Empty {
					// Record empty warnings after workers finish; guarded by lock
					// via outcome collection below.
				}
			}
		}()
	}
sendTasks:
	for i := range cfg.Repos {
		if cctx.Err() != nil {
			break
		}
		select {
		case tasks <- i:
		case <-cctx.Done():
			break sendTasks
		}
	}
	close(tasks)
	wg.Wait()
	for i := range cfg.Repos {
		if outcomes[i].err != nil && firstErr == nil {
			firstErr = outcomes[i].err
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}

	var summaries []render.IndexSummary
	result := &Result{Duration: 0, Incremental: reuse, Warnings: warnings}
	var sitePages []render.PageRef
	var feedRepos []render.FeedRepo
	resolvedRevs := map[string]string{}
	for i := range cfg.Repos {
		o := outcomes[i]
		summaries = append(summaries, o.indexSummary)
		rr := o.repoResult
		result.Repos = append(result.Repos, rr)
		result.SourceFiles += rr.Files
		result.Commits += rr.Commits
		sitePages = append(sitePages, o.pages...)
		resolvedRevs[rr.Name] = rr.Commit
		feedRepos = append(feedRepos, render.FeedRepo{
			Name: rr.Name, Desc: rr.Desc, Branch: o.branchName,
			Commit: rr.Commit, Commits: o.feedCommits,
		})
		if rr.Empty {
			warnings = append(warnings, fmt.Sprintf("repository %q is empty", rr.Name))
		}
	}
	sort.Slice(summaries, func(i, j int) bool { return summaries[i].Name < summaries[j].Name })
	sort.Slice(result.Repos, func(i, j int) bool { return result.Repos[i].Name < result.Repos[j].Name })
	sort.Slice(feedRepos, func(i, j int) bool { return feedRepos[i].Name < feedRepos[j].Name })

	indexURL, err := r.RenderIndex(ctx, sink, summaries)
	if err != nil {
		return nil, err
	}
	sitePages = append(sitePages, render.PageRef{URL: indexURL})
	if cfg.SiteURL != "" {
		if err := r.RenderExtras(ctx, sink, render.ExtrasInput{
			IndexURL: indexURL, Pages: sitePages, Repos: feedRepos,
			SiteURL: cfg.SiteURL, SiteName: cfg.Options.Site,
		}); err != nil {
			return nil, err
		}
	}

	entries := sink.Entries()
	builtAt := generatedAt.Format(time.RFC3339)
	manifest := &output.Manifest{
		GeneratorVersion:     info.Version,
		RenderVersion:        ro.RenderVersion,
		SchemaVersion:        render.SchemaVersion,
		OutputMappingVersion: paths.MappingVersion,
		TemplateFingerprint:  r.TemplateFingerprint(),
		BuiltAt:              builtAt,
		ConfigFingerprint:    r.GlobalKey(),
		AssetsFingerprint:    r.AssetsFingerprint(),
		ResolvedRevisions:    resolvedRevs,
		Entries:              entries,
	}
	if oldManifest != nil && reuse {
		// Repos record is intentionally conservative; entries are authoritative.
		manifest.Repos = oldManifest.Repos
	}
	if err := tx.Commit(ctx, manifest); err != nil {
		return nil, err
	}
	committed = true
	result.OutputFiles = len(entries)
	result.Reused = sink.Reused()
	result.Rendered = sink.Rendered()
	result.ManifestPath = tx.ManifestPath
	result.OutputSize = dirSize(tx.Out)
	result.Duration = time.Since(start)
	result.Warnings = warnings
	return result, nil
}

func commitDate(data *render.RepoData) time.Time {
	if data.Primary.History != nil && len(data.Primary.History.Commits) > 0 {
		return data.Primary.History.Commits[0].Date
	}
	return time.Time{}
}

func commitSubject(data *render.RepoData) string {
	if data.Primary.History != nil && len(data.Primary.History.Commits) > 0 {
		return data.Primary.History.Commits[0].Subject
	}
	return ""
}

func dirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
