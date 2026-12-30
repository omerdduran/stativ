package render

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/omerdduran/stativ/internal/git"
	"github.com/omerdduran/stativ/internal/output"
	"github.com/omerdduran/stativ/internal/paths"
)

//go:embed templates/*.html assets/*.css assets/*.js assets/*.svg assets/fonts/*
var embedded embed.FS

// BranchData is one rendered branch of a repository.
type BranchData struct {
	Name     string
	Commit   string
	Detached bool
	Empty    bool
	Tree     *git.Tree
	History  *git.History
	Extra    bool
}

// RepoData is everything the renderer needs for one repository.
type RepoData struct {
	Name          string
	Desc          string
	CloneURL      string
	Primary       *BranchData
	Branches      []*BranchData // primary first, followed by extra generated branches
	LocalBranches []git.Branch
	Tags          []git.Tag
	License       string
	Languages     map[string]int64
	Lang          string
}

// Renderer is immutable after construction and safe for concurrent use.
type Renderer struct {
	opts         Options
	urls         URLs
	tpl          *template.Template
	assets       map[string][]byte
	assetHashes  map[string]string
	assetFP      string
	templateFP   string
	globalKey    string
	starArt      string
	buildDateStr string
	buildDateISO string
	lexers       *lexerCache
}

const starPre = `                                   ..
                                   .:
                                   :-
                                   -=
                                   +*
                                   #%
                                   @@
                                  .@@.
                   .              =@@+              .
                    :=.           @@@@            =-
                      =#:        =@@@@=        :+#
                        #@*:    .@@@@@@.    :+@%.
                         =@@@*-:@@@@@@@@::*@@@=
                          :@@@@@@@@@@@@@@@@@@:
                           +@@@@@@@@@@@@@@@@+
                      .:=#@@@@@@@@@@@@@@@@@@@@%+:.
  ......:::---=+*#%@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@%#*+=---:::......
             ..::-=+*%@@@@@@@@@@@@@@@@@@@@@@@@@@@@%*+=-::..
                        .-#@@@@@@@@@@@@@@@@@@#=.
                           =@@@@@@@@@@@@@@@@+
                          +@@@@@@@@@@@@@@@@@@+
                         #@@*:  #@@@@@@%  :*@@%
                       -@*:      %@@@@@      :*@=
                     .#-         .@@@@:         -#:
                    -.            %@@%            .-
                                  -@@-
                                   @@.
                                   @@
                                   ##
                                   ++
                                   --
                                   ::
                                   ..
                                   .`

// New constructs a Renderer with embedded templates and assets.
func New(opts Options) (*Renderer, error) {
	if opts.CommitPageSize <= 0 {
		opts.CommitPageSize = 50
	}
	if opts.Jobs <= 0 {
		opts.Jobs = 1
	}
	if opts.MaxHighlight <= 0 {
		opts.MaxHighlight = 256 * 1024
	}
	if opts.MaxPreview <= 0 {
		opts.MaxPreview = 1024 * 1024
	}
	if opts.MaxReadme <= 0 {
		opts.MaxReadme = 512 * 1024
	}
	if opts.MaxDiff <= 0 {
		opts.MaxDiff = 1024 * 1024
	}
	if opts.RenderVersion == "" {
		opts.RenderVersion = "v1"
	}
	if opts.GeneratedAt.IsZero() {
		opts.GeneratedAt = time.Now().UTC()
	} else {
		opts.GeneratedAt = opts.GeneratedAt.UTC()
	}
	site, err := paths.NewSite(opts.Base)
	if err != nil {
		return nil, err
	}
	r := &Renderer{
		opts:         opts,
		urls:         URLs{Site: site},
		assets:       map[string][]byte{},
		assetHashes:  map[string]string{},
		starArt:      starPre,
		buildDateStr: opts.GeneratedAt.Format("2 Jan 2006"),
		buildDateISO: opts.GeneratedAt.Format("2006-01-02"),
		lexers:       newLexerCache(),
	}
	if err := r.loadAssets(); err != nil {
		return nil, err
	}
	if err := r.parseTemplates(); err != nil {
		return nil, err
	}
	r.computeKeys()
	return r, nil
}

func (r *Renderer) loadAssets() error {
	for _, rel := range []string{"theme.js", "style.css", "ui.js", "favicon.svg"} {
		b, err := embedded.ReadFile("assets/" + rel)
		if err != nil {
			return err
		}
		r.addAsset("assets/"+rel, b)
	}
	syn, err := syntaxCSS()
	if err != nil {
		return fmt.Errorf("syntax stylesheet: %w", err)
	}
	r.addAsset("assets/syntax.css", syn)
	if len(r.opts.CustomCSS) > 0 {
		r.addAsset("assets/custom.css", r.opts.CustomCSS)
	}
	entries, err := fs.ReadDir(embedded, "assets/fonts")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".woff2") {
			continue
		}
		b, err := embedded.ReadFile("assets/fonts/" + e.Name())
		if err != nil {
			return err
		}
		r.addAsset("assets/fonts/"+e.Name(), b)
	}
	return nil
}

func (r *Renderer) addAsset(rel string, b []byte) {
	r.assets[rel] = b
	sum := sha256.Sum256(b)
	r.assetHashes[rel] = hex.EncodeToString(sum[:])
}

func (r *Renderer) parseTemplates() error {
	funcs := template.FuncMap{
		"short":     shortHash,
		"humanSize": git.HumanSize,
		"starArt":   func() string { return r.starArt },
		"itoa":      itoa,
		"seq": func(from, to int) []int {
			if to < from {
				return nil
			}
			out := make([]int, 0, to-from+1)
			for i := from; i <= to; i++ {
				out = append(out, i)
			}
			return out
		},
	}
	tpl := template.New("stativ").Funcs(funcs)
	parsed, err := tpl.ParseFS(embedded, "templates/*.html")
	if err != nil {
		return err
	}
	r.tpl = parsed
	fp, err := fingerprintTemplates(embedded)
	if err != nil {
		return fmt.Errorf("fingerprint templates: %w", err)
	}
	r.templateFP = fp
	return nil
}

func (r *Renderer) computeKeys() {
	names := make([]string, 0, len(r.assets))
	for n := range r.assets {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%s:%s\n", n, r.assetHashes[n])
	}
	r.assetFP = hex.EncodeToString(h.Sum(nil))
	// Build a deterministic serialization of every rendering option that can
	// affect output. Site generation time is intentionally excluded so daily
	// incremental builds can reuse pages; only the homepage displays and keys
	// on the generation date. Assets are hashed separately by content.
	baseViewConfig := struct {
		Schema        string
		Mapping       string
		Template      string
		Site          string
		Owner         string
		Home          string
		Base          string
		SiteURL       string
		Description   string
		Footer        template.HTML
		Star          bool
		HasCustomCSS  bool
		RenderVersion string
	}{
		Schema: SchemaVersion, Mapping: paths.MappingVersion, Template: r.templateFP,
		Site: r.opts.Site, Owner: r.opts.Owner, Home: r.opts.Home, Base: r.opts.Base,
		SiteURL: r.opts.SiteURL, Description: r.opts.Description, Footer: r.opts.Footer,
		Star: r.opts.Star, HasCustomCSS: len(r.opts.CustomCSS) > 0, RenderVersion: r.opts.RenderVersion,
	}
	r.globalKey = "config:" + fingerprint(baseViewConfig)
}

func (r *Renderer) configFingerprint() string {
	payload := struct {
		Options  Options
		AssetsFP string
		Template string
		Schema   string
		Mapping  string
	}{
		Options: Options{
			Site: r.opts.Site, Owner: r.opts.Owner, Home: r.opts.Home, Base: r.opts.Base,
			SiteURL: r.opts.SiteURL, Description: r.opts.Description,
			Footer:         r.opts.Footer,
			Star:           r.opts.Star,
			NoRaw:          r.opts.NoRaw,
			NoArchive:      r.opts.NoArchive,
			NoHistory:      r.opts.NoHistory,
			NoRemoteImages: r.opts.NoRemoteImages,
			ShowEmail:      r.opts.ShowEmail,
			TagArchives:    r.opts.TagArchives,
			FileHistory:    r.opts.FileHistory,
			MaxHighlight:   r.opts.MaxHighlight,
			MaxPreview:     r.opts.MaxPreview,
			MaxReadme:      r.opts.MaxReadme,
			MaxDiff:        r.opts.MaxDiff,
			CommitPageSize: r.opts.CommitPageSize,
			MaxCommits:     r.opts.MaxCommits,
			CustomCSS:      r.opts.CustomCSS,
			RenderVersion:  r.opts.RenderVersion,
		},
		AssetsFP: r.assetFP, Template: r.templateFP,
		Schema: SchemaVersion, Mapping: paths.MappingVersion,
	}
	return "config-full:" + fingerprint(payload)
}

func shortHash(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

// GlobalKey returns a fingerprint of all rendering options, templates and
// assets for manifest metadata.
func (r *Renderer) GlobalKey() string { return r.configFingerprint() }

// AssetsFingerprint returns a fingerprint of all embedded and custom assets.
func (r *Renderer) AssetsFingerprint() string { return r.assetFP }

// TemplateFingerprint returns a fingerprint of all embedded templates.
func (r *Renderer) TemplateFingerprint() string { return r.templateFP }

// GeneratedAt returns the site generation timestamp.
func (r *Renderer) GeneratedAt() time.Time { return r.opts.GeneratedAt }

// WriteAssets writes every embedded/static asset through the incremental sink.
func (r *Renderer) WriteAssets(ctx context.Context, sink *output.Sink) error {
	names := make([]string, 0, len(r.assets))
	for n := range r.assets {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, rel := range names {
		name := rel
		data := r.assets[rel]
		key := "asset:" + name + ":" + r.assetHashes[rel]
		if err := sink.Render(rel, key, func() ([]byte, error) { return data, nil }); err != nil {
			return fmt.Errorf("write asset %s: %w", rel, err)
		}
	}
	return nil
}

func (r *Renderer) absolute(publicURL string) string {
	base := strings.TrimRight(r.opts.SiteURL, "/")
	// Accept either a site origin (https://example.com) or a site URL that
	// already includes the configured -base path, without duplicating it.
	if r.opts.Base != "" && strings.HasSuffix(base, r.opts.Base) {
		base = strings.TrimSuffix(base, r.opts.Base)
	}
	if publicURL == "" {
		publicURL = "/"
	}
	return base + publicURL
}

func (r *Renderer) meta(title, description, publicURL string) PageMeta {
	canonical := ""
	if r.opts.SiteURL != "" {
		canonical = r.absolute(publicURL)
	}
	if description == "" {
		description = r.opts.Description
	}
	return PageMeta{
		Title: title, Site: r.opts.Site, Owner: r.opts.Owner, Description: description,
		Canonical: canonical, SiteURL: r.opts.SiteURL,
		AssetsPrefix: r.urls.Site.Prefix("/assets"), Home: r.opts.Home,
		Footer: r.opts.Footer, Star: r.opts.Star,
		HasCustomCSS: len(r.opts.CustomCSS) > 0, Generator: "stativ",
	}
}

func (r *Renderer) title(name string) string {
	if r.opts.Owner == "" {
		return name
	}
	return name + " — " + r.opts.Owner
}

func (r *Renderer) execute(name string, data any) ([]byte, error) {
	var buf bytes.Buffer
	if err := r.tpl.ExecuteTemplate(&buf, name, data); err != nil {
		return nil, fmt.Errorf("template %s: %w", name, err)
	}
	return buf.Bytes(), nil
}

// IndexSummary is the public metadata needed by the homepage.
type IndexSummary struct {
	Name       string
	Desc       string
	Lang       string
	License    string
	FileCount  int
	CommitHash string
	CommitDate time.Time
	CommitSubj string
}

// RenderIndex renders the homepage and returns its public URL. The site
// generation date is displayed and keyed only on this page, so a new calendar
// day does not invalidate every other unchanged page.
func (r *Renderer) RenderIndex(ctx context.Context, sink *output.Sink, summaries []IndexSummary) (string, error) {
	url, rel := r.urls.Root()
	v := IndexView{PageMeta: r.meta(r.title(r.opts.Site), r.opts.Description, url)}
	v.BuildDate = r.buildDateStr
	v.BuildDateISO = r.buildDateISO
	v.ShowUpdated = true
	for _, s := range summaries {
		repoURL, _ := r.urls.RepoRoot(s.Name)
		card := RepoCard{
			Name: s.Name, Desc: s.Desc, URL: repoURL, Lang: s.Lang, License: s.License,
			FileCount:  s.FileCount,
			CommitDate: formatDate(s.CommitDate), CommitDateISO: formatISO(s.CommitDate),
			CommitSubject: s.CommitSubj,
			Search:        strings.ToLower(s.Name + " " + s.Desc + " " + s.Lang + " " + s.License),
		}
		if len(s.CommitHash) > 7 {
			card.CommitShort = s.CommitHash[:7]
		} else {
			card.CommitShort = s.CommitHash
		}
		v.Repos = append(v.Repos, card)
	}
	key := r.viewKey("index", v)
	return url, sink.Render(rel, key, func() ([]byte, error) {
		return r.execute("index", v)
	})
}

func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2 Jan 2006")
}

func formatDateTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2 Jan 2006 15:04 UTC")
}

func formatISO(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// PageRef records a generated HTML page for sitemap generation.
type PageRef struct {
	URL     string
	LastMod time.Time
}

// RepoRenderResult reports generated pages, stats and feed entries for a repo.
type RepoRenderResult struct {
	Pages         []PageRef
	LatestCommits []git.Commit
	BranchName    string
	FileCount     int
	CommitCount   int
}
