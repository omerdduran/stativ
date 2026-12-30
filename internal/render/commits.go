package render

import (
	"context"
	"sort"
	"strconv"

	"github.com/omerdduran/stativ/internal/git"
	"github.com/omerdduran/stativ/internal/output"
)

func (s *repoSession) renderCommitPages(ctx context.Context, sink *output.Sink) error {
	hashes := make([]string, 0, len(s.commits))
	for h := range s.commits {
		hashes = append(hashes, h)
	}
	sort.Strings(hashes)
	var reusable, missing []*git.Commit
	for _, h := range hashes {
		c := s.commits[h]
		_, rel := s.r.urls.Commit(s.data.Name, c.Hash)
		key := s.commitKey(c.Hash)
		if sink.Reusable(rel, key) {
			reusable = append(reusable, c)
		} else {
			missing = append(missing, c)
		}
	}
	for _, c := range reusable {
		if err := s.renderCommit(ctx, sink, c); err != nil {
			return err
		}
	}
	if len(missing) > 0 {
		err := s.repo.LoadPatches(ctx, missing, s.r.opts.MaxDiff, func(c *git.Commit) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := s.renderCommit(ctx, sink, c); err != nil {
				return err
			}
			// Release diff data promptly for long histories.
			c.Files = nil
			return nil
		})
		if err != nil {
			return err
		}
	}
	for _, h := range hashes {
		c := s.commits[h]
		u, _ := s.r.urls.Commit(s.data.Name, c.Hash)
		s.addPage(u, c.Date)
	}
	return nil
}

func (s *repoSession) commitKey(hash string) string {
	c := s.commits[hash]
	if c == nil {
		return ""
	}
	return s.r.typedKey("commit", struct {
		View    CommitView `json:"view"`
		MaxDiff int64      `json:"max_diff"`
	}{s.commitMetadataView(c), s.r.opts.MaxDiff})
}

func (s *repoSession) renderCommit(ctx context.Context, sink *output.Sink, c *git.Commit) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, rel := s.r.urls.Commit(s.data.Name, c.Hash)
	key := s.commitKey(c.Hash)
	return sink.Render(rel, key, func() ([]byte, error) {
		v := s.buildCommitView(c)
		return s.r.execute("commit", v)
	})
}

// commitMetadataView contains only metadata available before patch parsing.
// Together with the immutable commit hash, MaxDiff and render schema it fully
// determines the commit page output.
func (s *repoSession) commitMetadataView(c *git.Commit) CommitView {
	publicURL, _ := s.r.urls.Commit(s.data.Name, c.Hash)
	short := shortHash(c.Hash)
	title := c.Subject
	if title == "" {
		title = "Commit " + short
	}
	logURL, _ := s.r.urls.Log(s.data.Name, s.primary.Name, true)
	v := CommitView{
		PageMeta:   s.r.meta(s.r.title(title+" — "+s.data.Name), title, publicURL),
		RepoName:   s.data.Name,
		BranchName: s.branchDisplayName(s.primary),
		Crumbs: s.crumbs(s.primary, "",
			Crumb{Name: "Commits", URL: logURL},
			Crumb{Name: short, URL: publicURL, Current: true}),
		Hash: c.Hash, Short: short, Subject: c.Subject, Body: c.Body,
		Author: c.Author, ShowEmail: s.r.opts.ShowEmail,
		Date: formatDateTime(c.Date), DateISO: formatISO(c.Date),
	}
	if s.r.opts.ShowEmail {
		v.Email = c.Email
	}
	for _, p := range c.Parents {
		pl := ParentLink{Hash: p, Short: shortHash(p)}
		if s.commitSet[p] && !s.r.opts.NoHistory {
			pl.URL, _ = s.r.urls.Commit(s.data.Name, p)
		}
		v.Parents = append(v.Parents, pl)
	}
	return v
}

func (s *repoSession) buildCommitView(c *git.Commit) CommitView {
	v := s.commitMetadataView(c)
	v.Adds = c.Adds
	v.Dels = c.Dels
	v.ModeOnly = c.ModeOnly
	v.DiffTruncated = c.DiffTruncated
	for _, f := range c.Files {
		df := DiffFileView{
			Path: f.Path, OldPath: f.OldPath, Adds: f.Adds, Dels: f.Dels,
			Binary: f.Binary, Renamed: f.Renamed, Copied: f.Copied,
			Truncated: f.Truncated, Status: f.Status,
		}
		df.DisplayPath = f.Path
		if (f.Renamed || f.Copied) && f.OldPath != "" && f.OldPath != f.Path {
			df.DisplayPath = f.OldPath + " → " + f.Path
		}
		switch f.Status {
		case "added":
			df.StatusLabel = "added"
		case "deleted":
			df.StatusLabel = "deleted"
		case "renamed":
			df.StatusLabel = "renamed"
		case "copied":
			df.StatusLabel = "copied"
		default:
			df.StatusLabel = "modified"
		}
		for _, h := range f.Hunks {
			hv := HunkView{Header: h.Header}
			for _, ln := range h.Lines {
				kind := "ctx"
				sign := " "
				switch ln.Kind {
				case '+':
					kind, sign = "add", "+"
				case '-':
					kind, sign = "del", "−"
				}
				oldStr, newStr := "", ""
				if ln.Old > 0 {
					oldStr = strconv.Itoa(ln.Old)
				}
				if ln.New > 0 {
					newStr = strconv.Itoa(ln.New)
				}
				hv.Lines = append(hv.Lines, DiffLineView{Kind: kind, Sign: sign, Old: oldStr, New: newStr, Text: ln.Text})
			}
			df.Hunks = append(df.Hunks, hv)
		}
		v.Files = append(v.Files, df)
	}
	v.HasDiff = len(v.Files) > 0 || v.ModeOnly > 0
	return v
}
