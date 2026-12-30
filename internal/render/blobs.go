package render

import (
	"context"
	"html/template"
	"io"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/omerdduran/stativ/internal/git"
	"github.com/omerdduran/stativ/internal/output"
)

const maxImagePreviewBytes = 16 << 20

func isRasterImage(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	}
	return false
}

func isMarkdownPath(p string) bool {
	l := strings.ToLower(path.Ext(p))
	if l == ".md" || l == ".markdown" || l == ".mdown" {
		return true
	}
	base := strings.ToLower(path.Base(p))
	return base == "readme" || base == "readme.txt"
}

func (s *repoSession) renderAllBlobs(ctx context.Context, sink *output.Sink, branch *BranchData) error {
	if branch.Tree == nil {
		return nil
	}
	jobs := s.r.opts.Jobs
	if jobs < 1 {
		jobs = 1
	}
	sem := make(chan struct{}, jobs)
	taskCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var once sync.Once
	var firstErr error
	setErr := func(err error) {
		once.Do(func() {
			firstErr = err
			cancel()
		})
	}
loop:
	for _, p := range branch.Tree.FileList {
		if taskCtx.Err() != nil {
			break
		}
		e := branch.Tree.Files[p]
		select {
		case sem <- struct{}{}:
		case <-taskCtx.Done():
			break loop
		}
		wg.Add(1)
		go func(p string, e git.TreeEntry) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := s.renderBlob(taskCtx, sink, branch, p, e); err != nil {
				setErr(err)
			}
		}(p, e)
	}
	wg.Wait()
	return firstErr
}

func (s *repoSession) renderBlob(ctx context.Context, sink *output.Sink, branch *BranchData, p string, e git.TreeEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	publicURL, rel := s.r.urls.Blob(s.data.Name, branch.Name, p)
	rawURL, rawRel := s.r.urls.Raw(s.data.Name, branch.Name, p)
	rawEnabled := !s.r.opts.NoRaw && !e.IsSubmodule()
	rawKey := "raw:" + fingerprint(struct {
		OID string `json:"oid"`
	}{e.Hash})

	var lastRef git.CommitRef
	hasLast := false
	if branch.History != nil {
		if ref, ok := branch.History.LastByPath[p]; ok {
			lastRef = ref
			hasLast = true
		}
	}
	tooLarge := !e.IsSubmodule() && e.Size > s.r.opts.MaxPreview

	var historyURL string
	if s.r.opts.FileHistory && !s.r.opts.NoHistory && branch.History != nil {
		if hist := branch.History.FileHistory[p]; len(hist) > 0 {
			if err := s.renderFileHistory(ctx, sink, branch, p, hist); err != nil {
				return err
			}
			historyURL, _ = s.r.urls.History(s.data.Name, branch.Name, p)
		}
	}

	dir := path.Dir(p)
	if dir == "." {
		dir = ""
	}
	crumbs := s.crumbs(branch, dir)
	crumbs = append(crumbs, Crumb{Name: git.DisplayName(path.Base(p)), Current: true})
	filesURL, _ := s.r.urls.FilesIndex(s.data.Name, branch.Name, branch == s.data.Primary)
	base := BlobView{
		PageMeta:    s.r.meta(s.r.title(p+" — "+s.data.Name), s.data.Desc, publicURL),
		RepoName:    s.data.Name,
		BranchName:  s.branchDisplayName(branch),
		Path:        p,
		DisplayPath: git.DisplayName(p),
		Crumbs:      crumbs,
		Nav:         s.nav(branch, "files"),
		Size:        git.HumanSize(e.Size),
		RawEnabled:  rawEnabled,
		TooLarge:    tooLarge,
		CopyPath:    p,
		HistoryURL:  historyURL,
		FilesURL:    filesURL,
	}
	if tooLarge {
		base.PreviewLimit = git.HumanSize(s.r.opts.MaxPreview)
	}
	if rawEnabled {
		base.RawURL = rawURL
	}
	if hasLast {
		base.LastHash = lastRef.Hash
		base.LastShort = shortHash(lastRef.Hash)
		base.LastDate = formatDate(lastRef.Date)
		base.LastDateISO = formatISO(lastRef.Date)
		base.LastSubject = lastRef.Subject
		if s.commitSet[lastRef.Hash] && !s.r.opts.NoHistory {
			base.LastURL, _ = s.r.urls.Commit(s.data.Name, lastRef.Hash)
		}
	}
	switch {
	case e.IsSubmodule():
		base.Submodule = true
		base.SubmoduleHash = e.Hash
	case e.IsSymlink():
		base.Symlink = true
	case isRasterImage(p):
		base.IsImage = true
		if rawEnabled {
			base.ImageURL = rawURL
		}
		base.ImageTooLarge = e.Size > maxImagePreviewBytes
		base.Binary = true
	}

	markdown := isMarkdownPath(p) && !e.IsSymlink() && !e.IsSubmodule()
	treeLinks := ""
	noRemote := false
	if markdown {
		treeLinks = s.linkFingerprints[branch]
		noRemote = s.r.opts.NoRemoteImages
	}
	pageKey := s.r.typedKey("blob", struct {
		View            BlobView `json:"view"`
		Mode            string   `json:"mode"`
		Type            string   `json:"type"`
		OID             string   `json:"oid"`
		Size            int64    `json:"size"`
		TreeLinks       string   `json:"tree_links"`
		HighlightOK     bool     `json:"highlight_ok"`
		NoRemoteImages  bool     `json:"no_remote_images"`
		NoRaw           bool     `json:"no_raw"`
		MaxPreview      int64    `json:"max_preview"`
		MarkdownPreview bool     `json:"markdown_preview"`
	}{
		View: base, Mode: e.Mode, Type: e.Type, OID: e.Hash, Size: e.Size,
		TreeLinks: treeLinks, HighlightOK: e.Size <= s.r.opts.MaxHighlight,
		NoRemoteImages: noRemote, NoRaw: s.r.opts.NoRaw,
		MaxPreview: s.r.opts.MaxPreview, MarkdownPreview: markdown,
	})
	needPage := !sink.Reusable(rel, pageKey)
	needPreview := needPage && !e.IsSubmodule() && !tooLarge

	var preview []byte
	previewRead := false
	previewTruncated := false

	if rawEnabled {
		// Always call RenderTo so a cache hit is copied into the new staging
		// directory; its closure only runs when the raw file is not reusable.
		if err := sink.RenderTo(rawRel, rawKey, func(w io.Writer) error {
			capture := int64(0)
			if needPreview {
				capture = s.r.opts.MaxPreview
			}
			b, _, trunc, err := s.repo.CopyBlobTo(ctx, e.Hash, w, capture)
			if err != nil {
				return err
			}
			if needPreview {
				preview = b
				previewRead = true
				previewTruncated = trunc
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if needPreview && !previewRead {
		b, _, trunc, err := s.repo.ReadBlob(ctx, e.Hash, s.r.opts.MaxPreview)
		if err != nil {
			return err
		}
		preview = b
		previewRead = true
		previewTruncated = trunc
	}

	lastMod := time.Time{}
	if hasLast {
		lastMod = lastRef.Date
	}

	err := sink.Render(rel, pageKey, func() ([]byte, error) {
		v := base
		switch {
		case e.IsSubmodule():
			// Static fields are already populated in base.
		case e.IsSymlink():
			target := string(preview)
			if previewTruncated {
				target += "…"
			}
			v.SymlinkTarget = git.DisplayName(target)
		case isRasterImage(p):
			if previewRead {
				v.Lines = 0
				v.LinesKnown = false
			}
		case tooLarge:
			v.Binary = false
		default:
			binary := previewRead && git.IsBinary(preview)
			v.Binary = binary
			if binary {
				v.LinesKnown = false
			} else if previewRead {
				v.Lines = git.CountLines(preview)
				v.LinesKnown = true
				if isMarkdownPath(p) && !e.IsSymlink() {
					md, err := renderMarkdown(string(preview), branch.Tree, s.data.Name, branch.Name, p, s.r.urls, rawEnabled, s.r.opts.NoRemoteImages)
					if err != nil {
						return nil, err
					}
					v.Markdown = template.HTML(md)
					v.IsMarkdown = true
					v.MarkdownTrunc = previewTruncated
				} else {
					highlight := int64(len(preview)) <= s.r.opts.MaxHighlight && !previewTruncated
					v.Code = template.HTML(highlightFileWithCache(s.r.lexers, p, "", string(preview), highlight))
					v.Highlighted = highlight
					v.HasCode = true
				}
			}
		}
		return s.r.execute("blob", v)
	})
	if err != nil {
		return err
	}
	s.addPage(publicURL, lastMod)
	return nil
}
