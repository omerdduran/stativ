package render

import (
	"context"
	"path"
	"time"

	"github.com/omerdduran/stativ/internal/git"
	"github.com/omerdduran/stativ/internal/output"
)

func (s *repoSession) renderFileHistory(ctx context.Context, sink *output.Sink, branch *BranchData, p string, hist []git.CommitRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	publicURL, rel := s.r.urls.History(s.data.Name, branch.Name, p)
	fileURL, _ := s.r.urls.Blob(s.data.Name, branch.Name, p)
	dir := path.Dir(p)
	if dir == "." {
		dir = ""
	}
	crumbs := s.crumbs(branch, dir)
	crumbs = append(crumbs,
		Crumb{Name: git.DisplayName(path.Base(p)), URL: fileURL},
		Crumb{Name: "History", URL: publicURL, Current: true},
	)
	rows := make([]CommitRow, 0, len(hist))
	for _, ref := range hist {
		u := ""
		if s.commitSet[ref.Hash] && !s.r.opts.NoHistory {
			u, _ = s.r.urls.Commit(s.data.Name, ref.Hash)
		}
		rows = append(rows, CommitRow{
			Subject: ref.Subject, Short: shortHash(ref.Hash), URL: u,
			Date: formatDate(ref.Date), DateISO: formatISO(ref.Date),
		})
	}
	filesURL, _ := s.r.urls.FilesIndex(s.data.Name, branch.Name, branch == s.data.Primary)
	v := FileHistoryView{
		PageMeta:    s.r.meta(s.r.title("History: "+p+" — "+s.data.Name), s.data.Desc, publicURL),
		RepoName:    s.data.Name,
		BranchName:  s.branchDisplayName(branch),
		DisplayPath: git.DisplayName(p),
		Path:        p,
		Crumbs:      crumbs,
		Nav:         s.nav(branch, "files"),
		Commits:     rows,
		FileURL:     fileURL,
		FilesURL:    filesURL,
	}
	key := s.r.viewKey("history", v)
	lastMod := time.Time{}
	if len(hist) > 0 {
		lastMod = hist[0].Date
	}
	if err := sink.Render(rel, key, func() ([]byte, error) {
		return s.r.execute("history", v)
	}); err != nil {
		return err
	}
	s.addPage(publicURL, lastMod)
	return nil
}
