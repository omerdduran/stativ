package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func runAtEpoch(t *testing.T, args []string, epoch string) (int, string, string) {
	t.Helper()
	old, had := os.LookupEnv("SOURCE_DATE_EPOCH")
	defer func() {
		if had {
			os.Setenv("SOURCE_DATE_EPOCH", old)
		} else {
			os.Unsetenv("SOURCE_DATE_EPOCH")
		}
	}()
	if epoch == "" {
		os.Unsetenv("SOURCE_DATE_EPOCH")
	} else {
		os.Setenv("SOURCE_DATE_EPOCH", epoch)
	}
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &out, &errb, testInfo())
	return code, out.String(), errb.String()
}

func TestBuildDateSemanticsAndIncrementalReuse(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	repo := makeSmallFixtureRepo(t, root, "date", map[string]string{
		"README.md": "# Date\n\nBody.\n",
		"main.go":   "package main\n",
	})
	out := filepath.Join(root, "out")

	const day1 = "1704164645" // 2024-01-02T03:04:05Z
	const day1Later = "1704168245"
	const day2 = "1704251045" // 2024-01-03T03:04:05Z

	code, stdout, stderr := runAtEpoch(t, []string{repo, "-out", out, "--incremental"}, day1)
	if code != 0 {
		t.Fatalf("day1 build failed: %s %s", stdout, stderr)
	}
	idx1, _ := os.ReadFile(filepath.Join(out, "index.html"))
	repo1, _ := os.ReadFile(filepath.Join(out, "date/index.html"))
	if !strings.Contains(string(idx1), "Updated") || !strings.Contains(string(idx1), "2 Jan 2024") {
		t.Errorf("index missing generation date: %s", idx1)
	}
	if strings.Contains(string(repo1), `class="foot-updated"`) {
		t.Errorf("subpage footer should not repeat generation date: %s", repo1)
	}
	// Same-day rebuild with a different time reuses everything (displayed
	// date is unchanged and not part of the global key).
	code, stdout, stderr = runAtEpoch(t, []string{repo, "-out", out, "--incremental"}, day1Later)
	if code != 0 {
		t.Fatalf("same-day rebuild failed: %s %s", stdout, stderr)
	}
	m := regexp.MustCompile(`incremental: reused (\d+) of (\d+)`).FindStringSubmatch(stdout)
	if len(m) != 3 || m[1] != m[2] {
		t.Errorf("same-day rebuild did not reuse all files: %s", stdout)
	}
	// Next-day rebuild must update the index generation date while reusing
	// other unchanged pages; it must equal a clean build from the same inputs.
	code, stdout, stderr = runAtEpoch(t, []string{repo, "-out", out, "--incremental"}, day2)
	if code != 0 {
		t.Fatalf("day2 rebuild failed: %s %s", stdout, stderr)
	}
	idx2, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if !strings.Contains(string(idx2), `class="foot-updated">Updated <time datetime="2024-01-03">3 Jan 2024</time>`) {
		t.Errorf("next-day index footer date not updated: %s", idx2)
	}
	m = regexp.MustCompile(`incremental: reused (\d+) of (\d+)`).FindStringSubmatch(stdout)
	if len(m) != 3 {
		t.Fatalf("missing incremental counts: %s", stdout)
	}
	if m[1] == m[2] {
		t.Errorf("next-day rebuild reused all files; index should regenerate: %s", stdout)
	}
	repo2, _ := os.ReadFile(filepath.Join(out, "date/index.html"))
	if !strings.Contains(string(repo2), "Date") {
		t.Errorf("repo page damaged on next-day reuse")
	}
	clean := filepath.Join(root, "clean")
	code, stdout, stderr = runAtEpoch(t, []string{repo, "-out", clean}, day2)
	if code != 0 {
		t.Fatalf("clean day2 build failed: %s %s", stdout, stderr)
	}
	cmp := compareTrees(t, clean, out)
	if len(cmp.missing)+len(cmp.stale)+len(cmp.contentDiffs) != 0 {
		t.Errorf("next-day incremental differs from clean: %+v", cmp)
	}
	// Two clean builds under the same SOURCE_DATE_EPOCH are byte-identical
	// (apart from documented archive metadata, if any).
	clean2 := filepath.Join(root, "clean2")
	code, stdout, stderr = runAtEpoch(t, []string{repo, "-out", clean2}, day2)
	if code != 0 {
		t.Fatalf("second clean build failed: %s %s", stdout, stderr)
	}
	cmp = compareTrees(t, clean, clean2)
	if len(cmp.missing)+len(cmp.stale)+len(cmp.contentDiffs) != 0 {
		t.Errorf("deterministic clean builds differ: %+v", cmp)
	}
}

func TestReleaseCompilationDateIsNotSiteGenerationDate(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	repo := makeSmallFixtureRepo(t, root, "release", map[string]string{"a.txt": "a\n"})
	out := filepath.Join(root, "out")
	old, had := os.LookupEnv("SOURCE_DATE_EPOCH")
	defer func() {
		if had {
			os.Setenv("SOURCE_DATE_EPOCH", old)
		} else {
			os.Unsetenv("SOURCE_DATE_EPOCH")
		}
	}()
	os.Unsetenv("SOURCE_DATE_EPOCH")
	before := time.Now().UTC()
	info := testInfo()
	info.Date = "1999-01-01T00:00:00Z" // embedded binary compilation date
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{repo, "-out", out}, &stdout, &stderr, info)
	after := time.Now().UTC()
	if code != 0 {
		t.Fatalf("build failed: %s %s", stdout.String(), stderr.String())
	}
	idx, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if strings.Contains(string(idx), "1999") {
		t.Errorf("binary compilation date leaked into generation date: %s", idx)
	}
	d1 := before.Format("2 Jan 2006")
	d2 := after.Format("2 Jan 2006")
	if !strings.Contains(string(idx), d1) && !strings.Contains(string(idx), d2) {
		t.Errorf("index does not display current generation date (want %q or %q)", d1, d2)
	}
	// Version output still reports the embedded binary metadata independently.
	code, verOut, _ := runCLI(t, "--version")
	if code != 0 || !strings.Contains(verOut, "v0.1.0-test") || !strings.Contains(verOut, "2024-01-02T03:04:05Z") {
		t.Errorf("version output = %q (code %d)", verOut, code)
	}
}
