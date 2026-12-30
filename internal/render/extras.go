package render

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/omerdduran/stativ/internal/git"
	"github.com/omerdduran/stativ/internal/output"
)

// FeedRepo is the public feed input for one repository.
type FeedRepo struct {
	Name    string
	Desc    string
	Branch  string
	Commit  string
	Commits []git.Commit
}

// ExtrasInput carries information for sitemap and Atom feed generation.
type ExtrasInput struct {
	IndexURL string
	Pages    []PageRef
	Repos    []FeedRepo
	SiteURL  string
	SiteName string
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func atomFeed(title, id, selfURL, alternateURL, updated string, entries []atomEntry) []byte {
	if updated == "" {
		updated = time.Now().UTC().Format(time.RFC3339)
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	b.WriteString(`<feed xmlns="http://www.w3.org/2005/Atom">` + "\n")
	fmt.Fprintf(&b, "  <title>%s</title>\n", xmlEscape(title))
	fmt.Fprintf(&b, "  <id>%s</id>\n", xmlEscape(id))
	fmt.Fprintf(&b, "  <updated>%s</updated>\n", xmlEscape(updated))
	fmt.Fprintf(&b, `  <link href="%s" rel="alternate" type="text/html"/>`+"\n", xmlEscape(alternateURL))
	fmt.Fprintf(&b, `  <link href="%s" rel="self" type="application/atom+xml"/>`+"\n", xmlEscape(selfURL))
	for _, e := range entries {
		b.WriteString("  <entry>\n")
		fmt.Fprintf(&b, "    <title>%s</title>\n", xmlEscape(e.Title))
		fmt.Fprintf(&b, "    <id>%s</id>\n", xmlEscape(e.ID))
		fmt.Fprintf(&b, `    <link href="%s" rel="alternate" type="text/html"/>`+"\n", xmlEscape(e.Link))
		fmt.Fprintf(&b, "    <updated>%s</updated>\n", xmlEscape(e.Updated))
		if e.Author != "" {
			b.WriteString("    <author>\n")
			fmt.Fprintf(&b, "      <name>%s</name>\n", xmlEscape(e.Author))
			b.WriteString("    </author>\n")
		}
		if e.Summary != "" {
			fmt.Fprintf(&b, `    <summary type="text">%s</summary>`+"\n", xmlEscape(e.Summary))
		}
		b.WriteString("  </entry>\n")
	}
	b.WriteString("</feed>\n")
	return []byte(b.String())
}

type atomEntry struct {
	Title   string
	ID      string
	Link    string
	Updated string
	Author  string
	Summary string
}

// RenderExtras writes Atom feeds and a sitemap when a public site URL is set.
func (r *Renderer) RenderExtras(ctx context.Context, sink *output.Sink, in ExtrasInput) error {
	if r.opts.SiteURL == "" {
		return nil
	}
	// Sitemap: HTML pages excluding per-commit history pages and extra log
	// pagination; keep sitemaps compact.
	seen := map[string]bool{}
	var locs []string
	addLoc := func(p string, mod time.Time) {
		if p == "" {
			return
		}
		abs := r.absolute(p)
		if seen[abs] {
			return
		}
		if strings.Contains(p, "/commit/") {
			return
		}
		if strings.Contains(p, "/log/page/") {
			return
		}
		seen[abs] = true
		locs = append(locs, abs)
	}
	for _, pg := range in.Pages {
		addLoc(pg.URL, pg.LastMod)
	}
	addLoc(in.IndexURL, time.Time{})
	sort.Strings(locs)
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, loc := range locs {
		sb.WriteString("  <url>\n")
		fmt.Fprintf(&sb, "    <loc>%s</loc>\n", xmlEscape(loc))
		sb.WriteString("  </url>\n")
	}
	sb.WriteString("</urlset>\n")
	_, smRel := r.urls.Sitemap()
	smBody := []byte(sb.String())
	if err := sink.Render(smRel, contentKey("sitemap", smBody), func() ([]byte, error) {
		return smBody, nil
	}); err != nil {
		return err
	}

	if r.opts.NoHistory {
		return nil
	}
	// Per-repository feeds.
	for _, repo := range in.Repos {
		if len(repo.Commits) == 0 {
			continue
		}
		repoURL, _ := r.urls.RepoRoot(repo.Name)
		selfURL, rel := r.urls.RepoFeed(repo.Name)
		alternate := r.absolute(repoURL)
		id := alternate
		updated := formatISO(repo.Commits[0].Date)
		var entries []atomEntry
		for i := 0; i < len(repo.Commits) && i < 50; i++ {
			c := repo.Commits[i]
			cu, _ := r.urls.Commit(repo.Name, c.Hash)
			abs := r.absolute(cu)
			title := c.Subject
			if title == "" {
				title = "Commit " + shortHash(c.Hash)
			}
			summary := strings.TrimSpace(c.Body)
			if summary == "" {
				summary = c.Subject
			}
			entries = append(entries, atomEntry{
				Title: title, ID: abs, Link: abs,
				Updated: formatISO(c.Date), Author: c.Author, Summary: summary,
			})
		}
		body := atomFeed(r.opts.Site+" — "+repo.Name+" commits", id, r.absolute(selfURL), alternate, updated, entries)
		key := contentKey("feed", body)
		if err := sink.Render(rel, key, func() ([]byte, error) { return body, nil }); err != nil {
			return err
		}
	}
	// Overall site feed.
	type siteItem struct {
		repoName string
		commit   git.Commit
	}
	var items []siteItem
	for _, repo := range in.Repos {
		for _, c := range repo.Commits {
			items = append(items, siteItem{repoName: repo.Name, commit: c})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].commit.Date.After(items[j].commit.Date)
	})
	if len(items) > 50 {
		items = items[:50]
	}
	updated := formatISO(r.opts.GeneratedAt)
	if len(items) > 0 {
		updated = formatISO(items[0].commit.Date)
	}
	var entries []atomEntry
	for _, it := range items {
		cu, _ := r.urls.Commit(it.repoName, it.commit.Hash)
		abs := r.absolute(cu)
		title := it.repoName + ": " + it.commit.Subject
		if it.commit.Subject == "" {
			title = it.repoName + ": Commit " + shortHash(it.commit.Hash)
		}
		summary := strings.TrimSpace(it.commit.Body)
		if summary == "" {
			summary = it.commit.Subject
		}
		entries = append(entries, atomEntry{
			Title: title, ID: abs, Link: abs, Updated: formatISO(it.commit.Date),
			Author: it.commit.Author, Summary: summary,
		})
	}
	rootPublic := in.IndexURL
	if rootPublic == "" {
		rootPublic = "/"
	}
	selfURL, rel := r.urls.SiteFeed()
	body := atomFeed(r.opts.Site+" — site activity", r.absolute(rootPublic), r.absolute(selfURL), r.absolute(rootPublic), updated, entries)
	key := contentKey("feed-site", body)
	return sink.Render(rel, key, func() ([]byte, error) { return body, nil })
}
