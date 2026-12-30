package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func makeRepoDir(t *testing.T, root, name string) string {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Join(p, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestValidateName(t *testing.T) {
	good := []string{"demo", "my-repo_2", "ünïcode", "日本語", "repo.name"}
	for _, n := range good {
		if err := ValidateName(n); err != nil {
			t.Errorf("ValidateName(%q) = %v", n, err)
		}
	}
	bad := []string{"", ".", "..", ".hidden", "a/b", "a\\b", "a:b", "a?b", "a\nb", "trail.", "trail ", " lead", "CON", "nul.txt", "COM1", "assets", "Assets", "index.html", "sitemap.xml", "-dash"}
	for _, n := range bad {
		if err := ValidateName(n); err == nil {
			t.Errorf("ValidateName(%q) succeeded, want error", n)
		}
	}
}

func TestValidateRefName(t *testing.T) {
	for _, good := range []string{"main", "feature/slash", "v1.0.0", "tags/ü"} {
		if err := ValidateRefName(good); err != nil {
			t.Errorf("ValidateRefName(%q) = %v", good, err)
		}
	}
	for _, bad := range []string{"", "-x", "a..b", "a b", "a@{b", "bad\\ref", "x.lock", "a~b", "a^b", "a:b"} {
		if err := ValidateRefName(bad); err == nil {
			t.Errorf("ValidateRefName(%q) succeeded, want error", bad)
		}
	}
}

func TestNormalizeHomeAndSiteURL(t *testing.T) {
	h, err := NormalizeHome("/", "/code")
	if err != nil || h != "/code/" {
		t.Errorf("NormalizeHome(/) = %q, %v", h, err)
	}
	h, err = NormalizeHome("home", "/code")
	if err != nil || h != "/code/home" {
		t.Errorf("NormalizeHome(home) = %q, %v", h, err)
	}
	h, err = NormalizeHome("https://example.com/x", "/code")
	if err != nil || h != "https://example.com/x" {
		t.Errorf("NormalizeHome(abs) = %q, %v", h, err)
	}
	if _, err := NormalizeHome("javascript:alert(1)", ""); err == nil {
		t.Error("javascript home accepted")
	}
	if _, err := NormalizeHome("//evil.example/x", ""); err == nil {
		t.Error("protocol-relative home accepted")
	}
	u, err := ValidateSiteURL("https://example.com/")
	if err != nil || u != "https://example.com" {
		t.Errorf("ValidateSiteURL = %q, %v", u, err)
	}
	for _, bad := range []string{"example.com", "ftp://example.com", "https://", "https://example.com/?a=1", "javascript:alert(1)"} {
		if _, err := ValidateSiteURL(bad); err == nil {
			t.Errorf("ValidateSiteURL(%q) succeeded", bad)
		}
	}
}

func TestLoadTSVAndValidation(t *testing.T) {
	root := t.TempDir()
	repoA := makeRepoDir(t, root, "repos/a")
	repoB := makeRepoDir(t, root, "repos/b")
	tsv := filepath.Join(root, "configs", "repos.tsv")
	writeFile(t, tsv, "# comment\r\n\na\t../repos/a\tFirst repo\tmain\tfeature/x, feature/y\nb\t"+repoB+"\tSecond\n")
	opts := DefaultOptions()
	opts.ReposFile = tsv
	opts.Out = filepath.Join(root, "out")
	cfg, err := Load(opts, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Repos) != 2 {
		t.Fatalf("got %d repos", len(cfg.Repos))
	}
	if cfg.Repos[0].Path != repoA {
		t.Errorf("relative path resolved to %q, want %q", cfg.Repos[0].Path, repoA)
	}
	if cfg.Repos[0].Desc != "First repo" || cfg.Repos[0].Ref != "main" {
		t.Errorf("unexpected repo: %+v", cfg.Repos[0])
	}
	if len(cfg.Repos[0].ExtraBranches) != 2 {
		t.Errorf("extra branches: %v", cfg.Repos[0].ExtraBranches)
	}
	if cfg.Repos[1].Path != repoB {
		t.Errorf("abs path changed: %q", cfg.Repos[1].Path)
	}
}

func TestLoadTSVErrorsHaveFilenameLine(t *testing.T) {
	root := t.TempDir()
	makeRepoDir(t, root, "r")
	tsv := filepath.Join(root, "repos.tsv")
	writeFile(t, tsv, "# ok\n\nbadline\n")
	opts := DefaultOptions()
	opts.ReposFile = tsv
	opts.Out = filepath.Join(root, "out")
	_, err := Load(opts, root)
	if err == nil || !strings.Contains(err.Error(), "repos.tsv:3") {
		t.Fatalf("expected file:line error, got %v", err)
	}
	writeFile(t, tsv, "dup\t"+filepath.Join(root, "r")+"\nDUP\t"+filepath.Join(root, "r")+"\n")
	_, err = Load(opts, root)
	if err == nil || !strings.Contains(err.Error(), "collides case-insensitively") {
		t.Fatalf("expected case-insensitive collision error, got %v", err)
	}
	writeFile(t, tsv, "")
	if _, err := Load(opts, root); err == nil || !strings.Contains(err.Error(), "no repositories") {
		t.Fatalf("expected empty config error, got %v", err)
	}
}

func TestScanRepositories(t *testing.T) {
	root := t.TempDir()
	makeRepoDir(t, root, "projects/alpha")
	makeRepoDir(t, root, "projects/beta")
	makeRepoDir(t, root, "projects/.hidden")
	writeFile(t, filepath.Join(root, "projects/notrepo/README.md"), "x")
	// nested repository must not be discovered by immediate scan
	makeRepoDir(t, root, "projects/alpha/nested")
	// symlink to repository skipped
	if err := os.Symlink(filepath.Join(root, "projects/alpha"), filepath.Join(root, "projects/link")); err != nil {
		t.Skip("symlink unsupported")
	}
	opts := DefaultOptions()
	opts.ScanDir = filepath.Join(root, "projects")
	opts.Out = filepath.Join(root, "out")
	opts.Exclude = "beta"
	cfg, err := Load(opts, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Repos) != 1 || cfg.Repos[0].Name != "alpha" {
		t.Fatalf("scan result: %+v", cfg.Repos)
	}
	opts.Exclude = ""
	opts.Include = "b*"
	cfg, err = Load(opts, root)
	if err != nil || len(cfg.Repos) != 1 || cfg.Repos[0].Name != "beta" {
		t.Fatalf("include scan: %+v err=%v", cfg.Repos, err)
	}
}

func TestOutputPathSafety(t *testing.T) {
	root := t.TempDir()
	repo := makeRepoDir(t, root, "repo")
	specs := []RepoSpec{{Name: "r", Path: repo, Source: "test"}}
	if err := CheckOutputPath(repo, root, specs); err == nil {
		t.Error("output equal to repository accepted")
	}
	if err := CheckOutputPath(root, root, specs); err == nil {
		t.Error("output containing repository accepted")
	}
	if err := CheckOutputPath(filepath.Join(repo, ".git", "site"), root, specs); err == nil {
		t.Error("output inside .git accepted")
	}
	if err := CheckOutputPath(filepath.Join(repo, "www"), root, specs); err != nil {
		t.Errorf("output inside working tree rejected: %v", err)
	}
	if err := CheckOutputPath(filepath.Join(root, "out"), root, specs); err != nil {
		t.Errorf("safe output rejected: %v", err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Join(root, "elsewhere"), link); err == nil {
		if err := CheckOutputPath(link, root, specs); err == nil {
			t.Error("symlink output accepted")
		}
	}
	file := filepath.Join(root, "file")
	writeFile(t, file, "x")
	if err := CheckOutputPath(file, root, specs); err == nil {
		t.Error("file output accepted")
	}
}

func TestLoadFooterAndCustomCSS(t *testing.T) {
	root := t.TempDir()
	makeRepoDir(t, root, "repo")
	writeFile(t, filepath.Join(root, "footer.html"), "<p>foot</p>")
	writeFile(t, filepath.Join(root, "custom.css"), "body{color:red}")
	opts := DefaultOptions()
	opts.Positional = filepath.Join(root, "repo")
	opts.Out = filepath.Join(root, "out")
	opts.Footer = filepath.Join(root, "footer.html")
	opts.CustomCSS = filepath.Join(root, "custom.css")
	cfg, err := Load(opts, root)
	if err != nil {
		t.Fatal(err)
	}
	if string(cfg.Footer) != "<p>foot</p>" || string(cfg.CustomCSS) != "body{color:red}" {
		t.Errorf("footer/css not loaded")
	}
	opts.Footer = filepath.Join(root, "missing")
	if _, err := Load(opts, root); err == nil {
		t.Error("missing footer accepted")
	}
}

func TestConflictsAndOptionsValidation(t *testing.T) {
	root := t.TempDir()
	makeRepoDir(t, root, "repo")
	base := DefaultOptions()
	base.Positional = filepath.Join(root, "repo")
	base.Out = filepath.Join(root, "out")
	checks := []func(o *Options){
		func(o *Options) { o.Verbose, o.Quiet = true, true },
		func(o *Options) { o.Jobs = 0 },
		func(o *Options) { o.MaxCommits = -1 },
		func(o *Options) { o.CommitPage = 0 },
		func(o *Options) { o.MaxPreview = 0 },
		func(o *Options) { o.MaxPreview = 10; o.MaxHighlight = 20 },
	}
	for i, mut := range checks {
		o := base
		mut(&o)
		_, err := Load(o, root)
		if i == len(checks)-1 {
			if err != nil {
				t.Errorf("preview<highlight should warn not fail: %v", err)
			}
			continue
		}
		if err == nil {
			t.Errorf("check %d: expected error", i)
		}
	}
	o := base
	o.ScanDir = filepath.Join(root, "repo")
	_, err := Load(o, root)
	if err == nil {
		t.Error("positional + scan accepted")
	}
}
