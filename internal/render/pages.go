package render

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/omerdduran/stativ/internal/git"
	"github.com/omerdduran/stativ/internal/output"
	"github.com/omerdduran/stativ/internal/paths"
)

type readmeResult struct {
	html      template.HTML
	name      string
	path      string
	url       string
	truncated bool
	found     bool
	err       error
}

type readmeCandidate struct {
	rank int
	name string
	e    git.TreeEntry
}

type readmeCandidateDep struct {
	Rank int    `json:"rank"`
	Name string `json:"name"`
	Path string `json:"path"`
	OID  string `json:"oid"`
	Size int64  `json:"size"`
}

type readmeDep struct {
	Candidates      []readmeCandidateDep `json:"candidates,omitempty"`
	LinkFingerprint string               `json:"link_fingerprint"`
	NoRaw           bool                 `json:"no_raw"`
	NoRemoteImages  bool                 `json:"no_remote_images"`
	MaxReadme       int64                `json:"max_readme"`
}

func readmeCandidates(branch *BranchData, dir string) []readmeCandidate {
	if branch == nil || branch.Tree == nil {
		return nil
	}
	entries := branch.Tree.Dirs[dir]
	var cands []readmeCandidate
	for _, e := range entries {
		if !e.IsFile() {
			continue
		}
		rank := -1
		switch strings.ToLower(e.Name) {
		case "readme.md":
			rank = 0
		case "readme.markdown":
			rank = 1
		case "readme.mdown":
			rank = 2
		case "readme":
			rank = 3
		case "readme.txt":
			rank = 4
		}
		if rank >= 0 {
			cands = append(cands, readmeCandidate{rank: rank, name: e.Name, e: e})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].rank != cands[j].rank {
			return cands[i].rank < cands[j].rank
		}
		return cands[i].name < cands[j].name
	})
	return cands
}

func treeLinkFingerprint(tree *git.Tree) string {
	if tree == nil {
		return fingerprint(struct {
			Files []string `json:"files"`
			Dirs  []string `json:"dirs"`
		}{})
	}
	files := append([]string(nil), tree.FileList...)
	dirs := append([]string(nil), tree.DirList...)
	sort.Strings(files)
	sort.Strings(dirs)
	return fingerprint(struct {
		Files []string `json:"files"`
		Dirs  []string `json:"dirs"`
	}{Files: files, Dirs: dirs})
}

type repoSession struct {
	r    *Renderer
	data *RepoData
	repo *git.Repo

	primary   *BranchData
	branches  []*BranchData
	byBranch  map[string]*BranchData
	commits   map[string]*git.Commit
	commitSet map[string]bool

	readmeMu    sync.Mutex
	readmeCache map[string]readmeResult

	pagesMu sync.Mutex
	pages   []PageRef

	tagArchiveURLs map[string]string
	branchArchives map[string]string

	generatedBranches map[string]bool
	linkFingerprints  map[*BranchData]string
}

// RenderRepo renders all pages for one repository.
func (r *Renderer) RenderRepo(ctx context.Context, sink *output.Sink, data *RepoData, repo *git.Repo) (*RepoRenderResult, error) {
	if err := validateRepoData(data); err != nil {
		return nil, err
	}
	if data.Primary == nil {
		return nil, fmt.Errorf("repository %q has no primary branch", data.Name)
	}
	s := &repoSession{
		r: r, data: data, repo: repo,
		primary:           data.Primary,
		branches:          data.Branches,
		byBranch:          map[string]*BranchData{},
		commits:           map[string]*git.Commit{},
		commitSet:         map[string]bool{},
		readmeCache:       map[string]readmeResult{},
		tagArchiveURLs:    map[string]string{},
		branchArchives:    map[string]string{},
		generatedBranches: map[string]bool{},
		linkFingerprints:  map[*BranchData]string{},
	}
	if len(s.branches) == 0 {
		s.branches = []*BranchData{data.Primary}
	}
	for _, b := range s.branches {
		if b == nil {
			continue
		}
		s.byBranch[b.Name] = b
		s.generatedBranches[b.Name] = true
		if b.Tree != nil {
			s.linkFingerprints[b] = treeLinkFingerprint(b.Tree)
		}
	}
	if !r.opts.NoHistory {
		for _, b := range s.branches {
			if b.History == nil {
				continue
			}
			for i := range b.History.Commits {
				c := &b.History.Commits[i]
				if _, ok := s.commits[c.Hash]; !ok {
					s.commits[c.Hash] = c
				}
				s.commitSet[c.Hash] = true
			}
		}
	}

	result := &RepoRenderResult{BranchName: data.Primary.Name}

	if !data.Primary.Empty {
		// Tree and blob pages for every generated branch.
		for _, b := range s.branches {
			if b == nil || b.Empty || b.Tree == nil {
				continue
			}
			if err := s.renderAllTrees(ctx, sink, b); err != nil {
				return nil, fmt.Errorf("tree pages: %w", err)
			}
			if err := s.renderAllBlobs(ctx, sink, b); err != nil {
				return nil, fmt.Errorf("file pages: %w", err)
			}
			if !r.opts.NoHistory {
				if err := s.renderLogPages(ctx, sink, b); err != nil {
					return nil, fmt.Errorf("commit history: %w", err)
				}
			}
			if !r.opts.NoArchive {
				if err := s.renderBranchArchive(ctx, sink, b); err != nil {
					return nil, fmt.Errorf("archive: %w", err)
				}
			}
			if err := s.renderFilesIndex(ctx, sink, b); err != nil {
				return nil, fmt.Errorf("file index: %w", err)
			}
		}
		if r.opts.TagArchives && !r.opts.NoArchive {
			if err := s.renderTagArchives(ctx, sink); err != nil {
				return nil, fmt.Errorf("tag archives: %w", err)
			}
		}
		if err := s.renderRepoPage(ctx, sink); err != nil {
			return nil, fmt.Errorf("repository page: %w", err)
		}
		if err := s.renderTagsPage(ctx, sink); err != nil {
			return nil, fmt.Errorf("tags page: %w", err)
		}
		if err := s.renderBranchesPage(ctx, sink); err != nil {
			return nil, fmt.Errorf("branches page: %w", err)
		}
	} else {
		if err := s.renderRepoPage(ctx, sink); err != nil {
			return nil, fmt.Errorf("repository page: %w", err)
		}
	}

	if !r.opts.NoHistory && len(s.commits) > 0 {
		if err := s.renderCommitPages(ctx, sink); err != nil {
			return nil, fmt.Errorf("commit pages: %w", err)
		}
	}

	result.Pages = s.takePages()
	if data.Primary.Tree != nil {
		result.FileCount = len(data.Primary.Tree.Files)
	}
	if data.Primary.History != nil {
		result.CommitCount = len(data.Primary.History.Commits)
		n := len(data.Primary.History.Commits)
		if n > 50 {
			n = 50
		}
		result.LatestCommits = data.Primary.History.Commits[:n]
	}
	return result, nil
}

func validateRepoData(data *RepoData) error {
	if data == nil {
		return fmt.Errorf("nil repository data")
	}
	if _, err := paths.Segment(data.Name); err != nil {
		return fmt.Errorf("repository %q: %w", data.Name, err)
	}
	for _, b := range data.Branches {
		if b == nil {
			continue
		}
		if _, err := paths.MapRef(b.Name); err != nil {
			return fmt.Errorf("repository %q: branch %q: %w", data.Name, b.Name, err)
		}
		if b.Tree == nil {
			continue
		}
		for p := range b.Tree.Files {
			if _, err := paths.MapPath(p); err != nil {
				return fmt.Errorf("repository %q: %w", data.Name, err)
			}
		}
		for p := range b.Tree.Dirs {
			if p == "" {
				continue
			}
			if _, err := paths.MapPath(p); err != nil {
				return fmt.Errorf("repository %q: %w", data.Name, err)
			}
		}
	}
	return nil
}

func (s *repoSession) addPage(publicURL string, lastMod time.Time) {
	s.pagesMu.Lock()
	s.pages = append(s.pages, PageRef{URL: publicURL, LastMod: lastMod})
	s.pagesMu.Unlock()
}

func (s *repoSession) takePages() []PageRef {
	s.pagesMu.Lock()
	defer s.pagesMu.Unlock()
	out := s.pages
	s.pages = nil
	return out
}

func (s *repoSession) branchDisplayName(b *BranchData) string {
	if b.Detached || b.Name == "HEAD" {
		return "detached HEAD"
	}
	return b.Name
}

func (s *repoSession) nav(branch *BranchData, active string) RepoNav {
	nav := RepoNav{Active: active}
	if branch == nil {
		branch = s.primary
	}
	nav.Branch = s.branchDisplayName(branch)
	nav.FilesURL, _ = s.r.urls.RepoRoot(s.data.Name)
	if branch != nil && branch.Tree != nil {
		nav.FilesURL, _ = s.r.urls.Tree(s.data.Name, branch.Name, "")
	}
	nav.ShowCommits = !s.r.opts.NoHistory && branch != nil && !branch.Empty && branch.History != nil && len(branch.History.Commits) > 0
	if nav.ShowCommits {
		nav.CommitsURL, _ = s.r.urls.Log(s.data.Name, branch.Name, branch == s.primary)
	}
	nav.ShowTags = !s.primary.Empty
	nav.ShowBranches = !s.primary.Empty
	if nav.ShowTags {
		nav.TagsURL, _ = s.r.urls.Tags(s.data.Name)
	}
	if nav.ShowBranches {
		nav.BranchesURL, _ = s.r.urls.Branches(s.data.Name)
	}
	// Build deterministic branch picker: local branches plus any generated
	// revision not in refs/heads (detached HEAD, explicit tag/ref).
	nameSet := map[string]bool{}
	var names []string
	for _, b := range s.data.LocalBranches {
		if !nameSet[b.Name] {
			nameSet[b.Name] = true
			names = append(names, b.Name)
		}
	}
	for _, b := range s.branches {
		if b == nil {
			continue
		}
		if !nameSet[b.Name] {
			nameSet[b.Name] = true
			names = append(names, b.Name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		gb := s.byBranch[name]
		item := BranchMenuItem{Name: name, Generated: gb != nil, Current: branch != nil && name == branch.Name}
		if gb != nil {
			item.URL, _ = s.r.urls.Tree(s.data.Name, name, "")
			if gb.Detached || name == "HEAD" {
				item.Name = "detached HEAD"
			}
		} else {
			item.Note = "not generated"
		}
		nav.Branches = append(nav.Branches, item)
	}
	return nav
}

func (s *repoSession) crumbs(branch *BranchData, dir string, extra ...Crumb) []Crumb {
	rootURL, _ := s.r.urls.Root()
	repoURL, _ := s.r.urls.RepoRoot(s.data.Name)
	cs := []Crumb{
		{Name: s.r.opts.Site, URL: rootURL},
		{Name: s.data.Name, URL: repoURL},
	}
	if dir != "" {
		parts := strings.Split(dir, "/")
		for i, part := range parts {
			prefix := strings.Join(parts[:i+1], "/")
			last := i == len(parts)-1 && len(extra) == 0
			u, _ := s.r.urls.Tree(s.data.Name, branch.Name, prefix)
			cs = append(cs, Crumb{Name: git.DisplayName(part), URL: u, Current: last})
		}
	}
	cs = append(cs, extra...)
	return cs
}

func (s *repoSession) fileRows(branch *BranchData, dir string) []FileRow {
	if branch.Tree == nil {
		return nil
	}
	entries := branch.Tree.Dirs[dir]
	rows := make([]FileRow, 0, len(entries))
	for _, e := range entries {
		row := FileRow{Name: e.Path, DisplayName: git.DisplayName(e.Name)}
		if e.IsDir() {
			row.Kind = "dir"
			row.URL, _ = s.r.urls.Tree(s.data.Name, branch.Name, e.Path)
		} else {
			row.URL, _ = s.r.urls.Blob(s.data.Name, branch.Name, e.Path)
			switch {
			case e.IsSubmodule():
				row.Kind = "submodule"
			case e.IsSymlink():
				row.Kind = "symlink"
			default:
				row.Kind = "file"
				row.Size = git.HumanSize(e.Size)
			}
		}
		if branch.History != nil {
			if ref, ok := branch.History.LastByPath[e.Path]; ok {
				row.Msg = ref.Subject
				row.When = formatDate(ref.Date)
				row.WhenISO = formatISO(ref.Date)
				row.LastHash = ref.Hash
				if s.commitSet[ref.Hash] && !s.r.opts.NoHistory {
					row.LastURL, _ = s.r.urls.Commit(s.data.Name, ref.Hash)
				}
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func (s *repoSession) renderAllTrees(ctx context.Context, sink *output.Sink, branch *BranchData) error {
	dirs := append([]string{""}, branch.Tree.DirList...)
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.renderTreePage(ctx, sink, branch, dir); err != nil {
			return fmt.Errorf("directory %q: %w", dir, err)
		}
	}
	return nil
}

func (s *repoSession) renderTreePage(ctx context.Context, sink *output.Sink, branch *BranchData, dir string) error {
	if branch.Tree == nil {
		return nil
	}
	title := "/"
	if dir != "" {
		title = "/" + dir
	} else {
		title = s.data.Name + " /"
	}
	if s.branchDisplayName(branch) != s.data.Primary.Name && dir == "" {
		title = s.data.Name + " @ " + s.branchDisplayName(branch)
	}
	publicURL, rel := s.r.urls.Tree(s.data.Name, branch.Name, dir)
	entries := s.fileRows(branch, dir)
	parentURL := ""
	if dir != "" {
		if i := strings.LastIndexByte(dir, '/'); i >= 0 {
			parentURL, _ = s.r.urls.Tree(s.data.Name, branch.Name, dir[:i])
		} else {
			parentURL, _ = s.r.urls.Tree(s.data.Name, branch.Name, "")
		}
	}
	crumbs := s.crumbs(branch, dir)
	// Mark the last directory crumb current.
	if len(crumbs) > 2 && len(crumbs) > 0 && dir != "" {
		crumbs[len(crumbs)-1].Current = false
	}
	filesURL, _ := s.r.urls.FilesIndex(s.data.Name, branch.Name, branch == s.data.Primary)
	v := TreeView{
		PageMeta: s.r.meta(s.r.title(title+" — "+s.data.Name), s.data.Desc, publicURL),
		RepoName: s.data.Name, BranchName: s.branchDisplayName(branch), Dir: dir, DirTitle: title,
		ParentURL: parentURL, Crumbs: crumbs, Nav: s.nav(branch, "files"),
		Entries: entries, Empty: len(entries) == 0,
		FilesURL: filesURL,
	}
	rdep := s.readmeDependency(branch, dir)
	key := s.r.typedKey("tree", struct {
		View   TreeView  `json:"view"`
		Readme readmeDep `json:"readme"`
	}{v, rdep})
	if !sink.Reusable(rel, key) {
		rd, err := s.readme(ctx, branch, dir)
		if err != nil {
			return err
		}
		if rd.found {
			v.HasReadme = true
			v.ReadmeName = git.DisplayName(rd.path)
			v.ReadmeURL = rd.url
			v.Readme = rd.html
			v.ReadmeTruncated = rd.truncated
		}
	}
	lastMod := time.Time{}
	if branch.History != nil && len(branch.History.Commits) > 0 {
		lastMod = branch.History.Commits[0].Date
	}
	if err := sink.Render(rel, key, func() ([]byte, error) {
		return s.r.execute("tree", v)
	}); err != nil {
		return err
	}
	s.addPage(publicURL, lastMod)
	return nil
}

func (s *repoSession) renderRepoPage(ctx context.Context, sink *output.Sink) error {
	branch := s.primary
	publicURL, rel := s.r.urls.RepoRoot(s.data.Name)
	zipURL := ""
	hasArchive := false
	if !s.r.opts.NoArchive && !branch.Empty && branch.Tree != nil {
		zipURL, _ = s.r.urls.BranchArchive(s.data.Name, branch.Name)
		hasArchive = true
	}
	entries := s.fileRows(branch, "")
	filesURL, _ := s.r.urls.FilesIndex(s.data.Name, branch.Name, true)
	v := RepoView{
		PageMeta: s.r.meta(s.r.title(s.data.Name), s.data.Desc, publicURL),
		Crumbs:   s.crumbs(branch, ""),
		RepoName: s.data.Name, Desc: s.data.Desc, BranchName: s.branchDisplayName(branch),
		License: s.data.License, Lang: s.data.Lang, CloneURL: s.data.CloneURL,
		ZipURL: zipURL, HasArchive: hasArchive,
		ShowHistory: !s.r.opts.NoHistory && !branch.Empty,
		Entries:     entries, Empty: branch.Empty,
		Nav: s.nav(branch, "files"), FilesURL: filesURL,
	}
	if branch.Tree != nil {
		v.FileCount = len(branch.Tree.Files)
	}
	if branch.History != nil && len(branch.History.Commits) > 0 {
		c := branch.History.Commits[0]
		v.CommitHash = c.Hash
		v.CommitShort = shortHash(c.Hash)
		v.CommitDate = formatDate(c.Date)
		v.CommitDateISO = formatISO(c.Date)
		v.CommitSubject = c.Subject
		if s.commitSet[c.Hash] && !s.r.opts.NoHistory {
			v.CommitURL, _ = s.r.urls.Commit(s.data.Name, c.Hash)
		}
	}
	if s.data.CloneURL != "" {
		v.CloneCommand = "git clone " + s.data.CloneURL
	}
	rdep := s.readmeDependency(branch, "")
	key := s.r.typedKey("repo", struct {
		View   RepoView  `json:"view"`
		Readme readmeDep `json:"readme"`
	}{v, rdep})
	if !sink.Reusable(rel, key) {
		rd, err := s.readme(ctx, branch, "")
		if err != nil {
			return err
		}
		if rd.found {
			v.HasReadme = true
			v.ReadmeName = git.DisplayName(rd.path)
			v.ReadmeURL = rd.url
			v.Readme = rd.html
			v.ReadmeTruncated = rd.truncated
		}
	}
	lastMod := time.Time{}
	if branch.History != nil && len(branch.History.Commits) > 0 {
		lastMod = branch.History.Commits[0].Date
	}
	if err := sink.Render(rel, key, func() ([]byte, error) {
		return s.r.execute("repo", v)
	}); err != nil {
		return err
	}
	s.addPage(publicURL, lastMod)
	return nil
}

func (s *repoSession) readme(ctx context.Context, branch *BranchData, dir string) (readmeResult, error) {
	if branch == nil || branch.Tree == nil {
		return readmeResult{}, nil
	}
	cacheKey := branch.Name + "\x00" + dir
	s.readmeMu.Lock()
	if res, ok := s.readmeCache[cacheKey]; ok {
		s.readmeMu.Unlock()
		return res, res.err
	}
	s.readmeMu.Unlock()

	res := s.loadReadme(ctx, branch, dir)
	s.readmeMu.Lock()
	s.readmeCache[cacheKey] = res
	s.readmeMu.Unlock()
	return res, res.err
}

func (s *repoSession) readmeDependency(branch *BranchData, dir string) readmeDep {
	dep := readmeDep{
		LinkFingerprint: s.linkFingerprints[branch],
		NoRaw:           s.r.opts.NoRaw,
		NoRemoteImages:  s.r.opts.NoRemoteImages,
		MaxReadme:       s.r.opts.MaxReadme,
	}
	for _, c := range readmeCandidates(branch, dir) {
		dep.Candidates = append(dep.Candidates, readmeCandidateDep{
			Rank: c.rank, Name: c.name, Path: c.e.Path, OID: c.e.Hash, Size: c.e.Size,
		})
	}
	return dep
}

func (s *repoSession) loadReadme(ctx context.Context, branch *BranchData, dir string) readmeResult {
	for _, c := range readmeCandidates(branch, dir) {
		b, fullSize, truncated, err := s.repo.ReadBlob(ctx, c.e.Hash, s.r.opts.MaxReadme)
		if err != nil {
			return readmeResult{err: err}
		}
		if git.IsBinary(b) {
			continue
		}
		fullPath := c.e.Path
		md, err := renderMarkdown(string(b), branch.Tree, s.data.Name, branch.Name, fullPath, s.r.urls, !s.r.opts.NoRaw, s.r.opts.NoRemoteImages)
		if err != nil {
			return readmeResult{err: err}
		}
		u, _ := s.r.urls.Blob(s.data.Name, branch.Name, fullPath)
		return readmeResult{
			html: template.HTML(md), name: c.name, path: fullPath, url: u,
			truncated: truncated || fullSize > s.r.opts.MaxReadme, found: true,
		}
	}
	return readmeResult{}
}

func (s *repoSession) renderFilesIndex(ctx context.Context, sink *output.Sink, branch *BranchData) error {
	if branch.Tree == nil {
		return nil
	}
	_, rel := s.r.urls.FilesIndex(s.data.Name, branch.Name, branch == s.data.Primary)
	type item struct {
		Path string `json:"p"`
		URL  string `json:"u"`
		Type string `json:"t"`
	}
	var items []item
	for _, p := range branch.Tree.FileList {
		e := branch.Tree.Files[p]
		u, _ := s.r.urls.Blob(s.data.Name, branch.Name, p)
		t := "file"
		if e.IsSymlink() {
			t = "symlink"
		} else if e.IsSubmodule() {
			t = "submodule"
		}
		items = append(items, item{Path: p, URL: u, Type: t})
	}
	for _, d := range branch.Tree.DirList {
		if d == "" {
			continue
		}
		u, _ := s.r.urls.Tree(s.data.Name, branch.Name, d)
		items = append(items, item{Path: d + "/", URL: u, Type: "dir"})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Path != items[j].Path {
			return items[i].Path < items[j].Path
		}
		return items[i].Type < items[j].Type
	})
	key := s.r.typedKey("files-index", struct {
		Repo    string `json:"repo"`
		Branch  string `json:"branch"`
		Primary bool   `json:"primary"`
		Items   []item `json:"items"`
	}{s.data.Name, branch.Name, branch == s.data.Primary, items})
	return sink.Render(rel, key, func() ([]byte, error) {
		b, err := json.Marshal(items)
		if err != nil {
			return nil, err
		}
		return append(b, '\n'), nil
	})
}

const archiveSchemaVersion = "git-archive-v1"

func archiveCacheKey(repoName, commit string) string {
	return "archive:" + fingerprint(struct {
		Schema  string `json:"schema"`
		Mapping string `json:"mapping"`
		Archive string `json:"archive"`
		Repo    string `json:"repo"`
		Commit  string `json:"commit"`
	}{SchemaVersion, paths.MappingVersion, archiveSchemaVersion, repoName, commit})
}

func (s *repoSession) renderBranchArchive(ctx context.Context, sink *output.Sink, branch *BranchData) error {
	if branch.Empty || branch.Commit == "" {
		return nil
	}
	publicURL, rel := s.r.urls.BranchArchive(s.data.Name, branch.Name)
	key := archiveCacheKey(s.data.Name, branch.Commit)
	if err := sink.RenderTo(rel, key, func(w io.Writer) error {
		return s.repo.Archive(ctx, branch.Commit, s.data.Name, w)
	}); err != nil {
		return err
	}
	s.branchArchives[branch.Name] = publicURL
	return nil
}

func (s *repoSession) renderLogPages(ctx context.Context, sink *output.Sink, branch *BranchData) error {
	if branch.History == nil || len(branch.History.Commits) == 0 || branch.Empty {
		return nil
	}
	commits := branch.History.Commits
	pageSize := s.r.opts.CommitPageSize
	if pageSize <= 0 {
		pageSize = 50
	}
	totalPages := (len(commits) + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}
	for page := 1; page <= totalPages; page++ {
		start := (page - 1) * pageSize
		end := start + pageSize
		if end > len(commits) {
			end = len(commits)
		}
		publicURL, rel := s.r.urls.LogPage(s.data.Name, branch.Name, branch == s.data.Primary, page)
		rows := make([]CommitRow, 0, end-start)
		for _, c := range commits[start:end] {
			u, _ := s.r.urls.Commit(s.data.Name, c.Hash)
			rows = append(rows, CommitRow{
				Subject: c.Subject, Short: shortHash(c.Hash), URL: u,
				Date: formatDate(c.Date), DateISO: formatISO(c.Date), Author: c.Author,
			})
		}
		prevURL, nextURL := "", ""
		if page > 1 {
			prevURL, _ = s.r.urls.LogPage(s.data.Name, branch.Name, branch == s.data.Primary, page-1)
		}
		if page < totalPages {
			nextURL, _ = s.r.urls.LogPage(s.data.Name, branch.Name, branch == s.data.Primary, page+1)
		}
		summary := fmt.Sprintf("%d commits", len(commits))
		if s.r.opts.MaxCommits > 0 && len(commits) >= s.r.opts.MaxCommits {
			summary = fmt.Sprintf("latest %d commits (limit)", len(commits))
		}
		v := LogView{
			PageMeta:   s.r.meta(s.r.title("Commits — "+s.data.Name), s.data.Desc, publicURL),
			RepoName:   s.data.Name,
			BranchName: s.branchDisplayName(branch),
			Crumbs:     s.crumbs(branch, "", Crumb{Name: "Commits", URL: publicURL, Current: page == 1}),
			Nav:        s.nav(branch, "commits"),
			Commits:    rows, Page: page, TotalPages: totalPages,
			PrevURL: prevURL, NextURL: nextURL, PageSummary: summary,
			TruncatedByMax: s.r.opts.MaxCommits > 0 && len(commits) >= s.r.opts.MaxCommits,
			MaxCommits:     s.r.opts.MaxCommits,
		}
		v.FilesURL, _ = s.r.urls.FilesIndex(s.data.Name, branch.Name, branch == s.data.Primary)
		key := s.r.viewKey("log", v)
		lastMod := commits[0].Date
		if err := sink.Render(rel, key, func() ([]byte, error) {
			return s.r.execute("log", v)
		}); err != nil {
			return err
		}
		s.addPage(publicURL, lastMod)
	}
	return nil
}

func (s *repoSession) renderTagArchives(ctx context.Context, sink *output.Sink) error {
	for _, t := range s.data.Tags {
		if t.Commit == "" {
			continue
		}
		// Reuse the branch archive when the tag points at a generated branch tip.
		reused := ""
		for _, b := range s.branches {
			if b != nil && b.Commit == t.Commit {
				if u, ok := s.branchArchives[b.Name]; ok {
					reused = u
					break
				}
			}
		}
		if reused != "" {
			s.tagArchiveURLs[t.Name] = reused
			continue
		}
		publicURL, rel := s.r.urls.TagArchive(s.data.Name, t.Name)
		key := archiveCacheKey(s.data.Name, t.Commit)
		if err := sink.RenderTo(rel, key, func(w io.Writer) error {
			return s.repo.Archive(ctx, t.Commit, s.data.Name, w)
		}); err != nil {
			return err
		}
		s.tagArchiveURLs[t.Name] = publicURL
	}
	return nil
}

func (s *repoSession) renderTagsPage(ctx context.Context, sink *output.Sink) error {
	publicURL, rel := s.r.urls.Tags(s.data.Name)
	rows := make([]TagRow, 0, len(s.data.Tags))
	for _, t := range s.data.Tags {
		row := TagRow{Name: t.Name, Commit: t.Commit, Annotated: t.Annotated,
			Date: formatDate(t.Date), DateISO: formatISO(t.Date), Subject: t.Subject}
		if t.Commit != "" {
			row.Short = shortHash(t.Commit)
			if s.commitSet[t.Commit] && !s.r.opts.NoHistory {
				row.CommitURL, _ = s.r.urls.Commit(s.data.Name, t.Commit)
			}
			if u, ok := s.tagArchiveURLs[t.Name]; ok {
				row.ArchiveURL = u
			}
		}
		rows = append(rows, row)
	}
	v := TagsView{
		PageMeta: s.r.meta(s.r.title("Tags — "+s.data.Name), s.data.Desc, publicURL),
		RepoName: s.data.Name,
		Crumbs:   s.crumbs(s.primary, "", Crumb{Name: "Tags", URL: publicURL, Current: true}),
		Nav:      s.nav(s.primary, "tags"), Tags: rows, Empty: len(rows) == 0,
	}
	key := s.r.viewKey("tags", v)
	lastMod := time.Time{}
	if s.data.Primary.History != nil && len(s.data.Primary.History.Commits) > 0 {
		lastMod = s.data.Primary.History.Commits[0].Date
	}
	if err := sink.Render(rel, key, func() ([]byte, error) {
		return s.r.execute("tags", v)
	}); err != nil {
		return err
	}
	s.addPage(publicURL, lastMod)
	return nil
}

func (s *repoSession) renderBranchesPage(ctx context.Context, sink *output.Sink) error {
	publicURL, rel := s.r.urls.Branches(s.data.Name)
	local := s.data.LocalBranches
	rows := make([]BranchRow, 0, len(local)+1)
	seen := map[string]bool{}
	addRow := func(name, commitHash string, date time.Time, subject string, generated bool) {
		if seen[name] {
			return
		}
		seen[name] = true
		row := BranchRow{Name: name, Commit: commitHash, Short: shortHash(commitHash),
			Date: formatDate(date), DateISO: formatISO(date), Subject: subject,
			Generated: generated, Current: name == s.data.Primary.Name}
		if s.commitSet[commitHash] && !s.r.opts.NoHistory {
			row.CommitURL, _ = s.r.urls.Commit(s.data.Name, commitHash)
		}
		if generated {
			row.RootURL, _ = s.r.urls.Tree(s.data.Name, name, "")
		}
		rows = append(rows, row)
	}
	if s.data.Primary.Detached || s.data.Primary.Name == "HEAD" {
		var date time.Time
		var subj string
		if s.data.Primary.History != nil && len(s.data.Primary.History.Commits) > 0 {
			date = s.data.Primary.History.Commits[0].Date
			subj = s.data.Primary.History.Commits[0].Subject
		}
		addRow("detached HEAD", s.data.Primary.Commit, date, subj, true)
	}
	for _, b := range local {
		addRow(b.Name, b.Commit, b.Date, b.Subject, s.generatedBranches[b.Name])
	}
	for _, b := range s.branches {
		if b == nil || seen[b.Name] {
			continue
		}
		name := s.branchDisplayName(b)
		var date time.Time
		var subj string
		if b.History != nil && len(b.History.Commits) > 0 {
			date = b.History.Commits[0].Date
			subj = b.History.Commits[0].Subject
		}
		row := BranchRow{Name: name, Commit: b.Commit, Short: shortHash(b.Commit),
			Date: formatDate(date), DateISO: formatISO(date), Subject: subj,
			Generated: true, Current: b == s.primary}
		row.RootURL, _ = s.r.urls.Tree(s.data.Name, b.Name, "")
		if s.commitSet[b.Commit] && !s.r.opts.NoHistory {
			row.CommitURL, _ = s.r.urls.Commit(s.data.Name, b.Commit)
		}
		seen[b.Name] = true
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Current != rows[j].Current {
			return rows[i].Current
		}
		return rows[i].Name < rows[j].Name
	})
	v := BranchesView{
		PageMeta: s.r.meta(s.r.title("Branches — "+s.data.Name), s.data.Desc, publicURL),
		RepoName: s.data.Name, CurrentBranch: s.branchDisplayName(s.primary),
		Crumbs: s.crumbs(s.primary, "", Crumb{Name: "Branches", URL: publicURL, Current: true}),
		Nav:    s.nav(s.primary, "branches"), Branches: rows, Empty: len(rows) == 0,
	}
	key := s.r.viewKey("branches", v)
	lastMod := time.Time{}
	if s.data.Primary.History != nil && len(s.data.Primary.History.Commits) > 0 {
		lastMod = s.data.Primary.History.Commits[0].Date
	}
	if err := sink.Render(rel, key, func() ([]byte, error) {
		return s.r.execute("branches", v)
	}); err != nil {
		return err
	}
	s.addPage(publicURL, lastMod)
	return nil
}
