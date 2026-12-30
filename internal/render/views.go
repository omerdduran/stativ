package render

import (
	"html/template"
	"time"
)

// Options controls rendering and is immutable for a build.
type Options struct {
	Site           string
	Owner          string
	Home           string
	Base           string
	SiteURL        string
	Description    string
	Footer         template.HTML
	Star           bool
	NoRaw          bool
	NoArchive      bool
	NoHistory      bool
	NoRemoteImages bool
	ShowEmail      bool
	TagArchives    bool
	FileHistory    bool
	MaxHighlight   int64
	MaxPreview     int64
	MaxReadme      int64
	MaxDiff        int64
	CommitPageSize int
	MaxCommits     int
	Jobs           int
	// GeneratedAt is the site generation timestamp (SOURCE_DATE_EPOCH or the
	// build session start time). It is deliberately independent from the
	// binary's own compilation date.
	GeneratedAt   time.Time
	CustomCSS     []byte
	RenderVersion string
}

// PageMeta is embedded by every page view.
type PageMeta struct {
	Title        string
	Site         string
	Owner        string
	Description  string
	Canonical    string
	SiteURL      string
	AssetsPrefix string
	Home         string
	Footer       template.HTML
	Star         bool
	BuildDate    string
	BuildDateISO string
	ShowUpdated  bool
	HasCustomCSS bool
	Generator    string
	FilesURL     string
}

// Crumb is one breadcrumb entry.
type Crumb struct {
	Name    string
	URL     string
	Current bool
}

// BranchMenuItem is one entry in the repo branch picker.
type BranchMenuItem struct {
	Name      string
	URL       string
	Note      string
	Generated bool
	Current   bool
}

// RepoNav carries tabs and branch navigation shared by repository pages.
type RepoNav struct {
	FilesURL     string
	CommitsURL   string
	TagsURL      string
	BranchesURL  string
	Active       string
	ShowCommits  bool
	ShowTags     bool
	ShowBranches bool
	Branch       string
	Branches     []BranchMenuItem
}

// FileRow is one directory listing row.
type FileRow struct {
	Name        string
	DisplayName string
	URL         string
	Kind        string // dir, file, symlink, submodule
	Size        string
	Msg         string
	When        string
	WhenISO     string
	LastHash    string
	LastURL     string
}

// RepoCard is one entry on the homepage.
type RepoCard struct {
	Name          string
	Desc          string
	URL           string
	Lang          string
	License       string
	CommitShort   string
	CommitDate    string
	CommitDateISO string
	CommitSubject string
	FileCount     int
	Search        string
}

// IndexView is the homepage.
type IndexView struct {
	PageMeta
	Repos []RepoCard
}

// RepoView is the repository overview page.
type RepoView struct {
	PageMeta
	Crumbs          []Crumb
	RepoName        string
	Desc            string
	BranchName      string
	CommitHash      string
	CommitShort     string
	CommitURL       string
	CommitDate      string
	CommitDateISO   string
	CommitSubject   string
	FileCount       int
	License         string
	Lang            string
	CloneURL        string
	CloneCommand    string
	ZipURL          string
	HasArchive      bool
	ShowHistory     bool
	Entries         []FileRow
	Empty           bool
	HasReadme       bool
	ReadmeName      string
	ReadmeURL       string
	Readme          template.HTML
	ReadmeTruncated bool
	Nav             RepoNav
	FilesURL        string
}

// TreeView is a directory listing page.
type TreeView struct {
	PageMeta
	RepoName        string
	BranchName      string
	Dir             string
	DirTitle        string
	ParentURL       string
	Crumbs          []Crumb
	Nav             RepoNav
	Entries         []FileRow
	Empty           bool
	HasReadme       bool
	ReadmeName      string
	ReadmeURL       string
	Readme          template.HTML
	ReadmeTruncated bool
	FilesURL        string
}

// BlobView is a file page.
type BlobView struct {
	PageMeta
	RepoName      string
	BranchName    string
	Path          string
	DisplayPath   string
	Crumbs        []Crumb
	Nav           RepoNav
	Lines         int
	LinesKnown    bool
	Size          string
	RawURL        string
	RawEnabled    bool
	Binary        bool
	Symlink       bool
	Submodule     bool
	SymlinkTarget string
	SubmoduleHash string
	Code          template.HTML
	Markdown      template.HTML
	MarkdownTrunc bool
	IsMarkdown    bool
	IsImage       bool
	ImageURL      string
	ImageTooLarge bool
	TooLarge      bool
	PreviewLimit  string
	Highlighted   bool
	HasCode       bool
	LastDate      string
	LastDateISO   string
	LastSubject   string
	LastHash      string
	LastShort     string
	LastURL       string
	HistoryURL    string
	FilesURL      string
	CopyPath      string
}

// FileHistoryView is the optional per-file commit history page.
type FileHistoryView struct {
	PageMeta
	RepoName    string
	BranchName  string
	DisplayPath string
	Path        string
	Crumbs      []Crumb
	Nav         RepoNav
	Commits     []CommitRow
	FileURL     string
	FilesURL    string
}

// CommitRow is one commit list entry.
type CommitRow struct {
	Subject string
	Short   string
	URL     string
	Date    string
	DateISO string
	Author  string
}

// LogView is a paginated commit history page.
type LogView struct {
	PageMeta
	RepoName       string
	BranchName     string
	Crumbs         []Crumb
	Nav            RepoNav
	Commits        []CommitRow
	Page           int
	TotalPages     int
	PrevURL        string
	NextURL        string
	PageSummary    string
	TruncatedByMax bool
	MaxCommits     int
	FilesURL       string
	Empty          bool
}

// DiffLineView is one diff line ready for templates.
type DiffLineView struct {
	Kind string
	Sign string
	Old  string
	New  string
	Text string
}

// HunkView is one diff hunk.
type HunkView struct {
	Header string
	Lines  []DiffLineView
}

// DiffFileView is one changed file in a commit.
type DiffFileView struct {
	Path        string
	OldPath     string
	DisplayPath string
	Status      string
	StatusLabel string
	Adds        int
	Dels        int
	Binary      bool
	Renamed     bool
	Copied      bool
	Truncated   bool
	Hunks       []HunkView
}

// ParentLink is one parent commit reference.
type ParentLink struct {
	Hash  string
	Short string
	URL   string
}

// CommitView is a commit diff page.
type CommitView struct {
	PageMeta
	RepoName      string
	BranchName    string
	Crumbs        []Crumb
	Nav           RepoNav
	Hash          string
	Short         string
	Subject       string
	Body          string
	Author        string
	Email         string
	ShowEmail     bool
	Date          string
	DateISO       string
	Adds          int
	Dels          int
	ModeOnly      int
	Files         []DiffFileView
	DiffTruncated bool
	HasDiff       bool
	Parents       []ParentLink
}

// TagRow is one tag row.
type TagRow struct {
	Name       string
	Commit     string
	Short      string
	CommitURL  string
	Annotated  bool
	Date       string
	DateISO    string
	Subject    string
	ArchiveURL string
}

// TagsView is the tag listing page.
type TagsView struct {
	PageMeta
	RepoName string
	Crumbs   []Crumb
	Nav      RepoNav
	Tags     []TagRow
	Empty    bool
}

// BranchRow is one branch row.
type BranchRow struct {
	Name      string
	Commit    string
	Short     string
	CommitURL string
	RootURL   string
	Date      string
	DateISO   string
	Subject   string
	Generated bool
	Current   bool
}

// BranchesView is the branch listing page.
type BranchesView struct {
	PageMeta
	RepoName      string
	CurrentBranch string
	Crumbs        []Crumb
	Nav           RepoNav
	Branches      []BranchRow
	Empty         bool
}
