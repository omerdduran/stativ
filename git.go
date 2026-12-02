package main

import (
	"bytes"
	"fmt"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
)

type Repo struct {
	Name       string
	Path       string
	Desc       string
	Branch     string
	LastCommit Commit
	FileCount  int
	Languages  map[string]int
	Lang       string
	License    string
	ReadmeName string
	CloneURL   string
}

type Commit struct {
	Hash     string
	ModeOnly int
	Author   string
	Email    string
	Date     time.Time
	Subject  string
	Body     string
	Files    []ChangedFile
	Adds     int
	Dels     int
}

type ChangedFile struct {
	Path    string
	Status  string
	Adds    int
	Dels    int
	Hunks   []Hunk
	Binary  bool
	IsRenam bool
	OldMode string
	NewMode string
}

type Hunk struct {
	Header string
	Lines  []DiffLine
}

type DiffLine struct {
	Kind byte // ' ', '+', '-'
	Old  int
	New  int
	Text string
}

type TreeEntry struct {
	Mode string
	Type string
	Hash string
	Name string
	Size int64
}

func git(repo string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-c", "safe.directory=*", "-C", repo}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, errb.String())
	}
	return out.Bytes(), nil
}

func gitStr(repo string, args ...string) string {
	b, err := git(repo, args...)
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(b), "\n")
}

func detectBranch(repo string) string {
	if s := gitStr(repo, "symbolic-ref", "--short", "HEAD"); s != "" {
		return s
	}
	return "HEAD"
}

func loadLog(repo, ref string, limit int) []Commit {
	args := []string{"log", "--format=%H%x1f%an%x1f%ae%x1f%aI%x1f%s%x1f%b%x1e"}
	if limit > 0 {
		args = append(args, "-n", strconv.Itoa(limit))
	}
	args = append(args, ref)
	out, err := git(repo, args...)
	if err != nil {
		return nil
	}
	var commits []Commit
	for _, rec := range strings.Split(string(out), "\x1e") {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		f := strings.Split(rec, "\x1f")
		if len(f) < 5 {
			continue
		}
		t, _ := time.Parse(time.RFC3339, f[3])
		c := Commit{Hash: f[0], Author: f[1], Email: f[2], Date: t, Subject: f[4]}
		if len(f) > 5 {
			c.Body = strings.TrimSpace(f[5])
		}
		commits = append(commits, c)
	}
	return commits
}

func loadTree(repo, ref, dir string) []TreeEntry {
	args := []string{"ls-tree", "-l", ref}
	if dir != "" {
		args = []string{"ls-tree", "-l", ref + ":" + dir}
	}
	out, err := git(repo, args...)
	if err != nil {
		return nil
	}
	var entries []TreeEntry
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if line == "" {
			continue
		}
		// mode SP type SP hash SP size TAB name
		tab := strings.SplitN(line, "\t", 2)
		if len(tab) != 2 {
			continue
		}
		parts := strings.Fields(tab[0])
		if len(parts) < 4 {
			continue
		}
		size, _ := strconv.ParseInt(parts[3], 10, 64)
		name := tab[1]
		entries = append(entries, TreeEntry{
			Mode: parts[0], Type: parts[1], Hash: parts[2], Size: size, Name: name,
		})
	}
	// directories first, then files, both alphabetical
	var dirs, files []TreeEntry
	for _, e := range entries {
		if e.Type == "tree" {
			dirs = append(dirs, e)
		} else {
			files = append(files, e)
		}
	}
	return append(dirs, files...)
}

func lastCommitFor(repo, ref, p string) (short, when, subject string) {
	out := gitStr(repo, "log", "-1", "--format=%h%x1f%aI%x1f%s", ref, "--", p)
	f := strings.Split(out, "\x1f")
	if len(f) == 3 {
		t, _ := time.Parse(time.RFC3339, f[1])
		return f[0], relTime(t), f[2]
	}
	return "", "", ""
}

func loadCommit(repo, sha string) (Commit, error) {
	out, err := git(repo, "log", "-1", "--format=%H%x1f%an%x1f%ae%x1f%aI%x1f%s%x1f%b", sha)
	if err != nil {
		return Commit{}, err
	}
	f := strings.Split(strings.TrimRight(string(out), "\n"), "\x1f")
	if len(f) < 5 {
		return Commit{}, fmt.Errorf("bad commit %s", sha)
	}
	t, _ := time.Parse(time.RFC3339, f[3])
	c := Commit{Hash: f[0], Author: f[1], Email: f[2], Date: t, Subject: f[4]}
	if len(f) > 5 {
		c.Body = strings.TrimSpace(f[5])
	}
	patch, _ := git(repo, "show", "--format=", "--patch", "--no-color", "--no-ext-diff", "--unified=3", sha)
	all := parsePatch(string(patch))
	for _, cf := range all {
		if len(cf.Hunks) == 0 && cf.Adds == 0 && cf.Dels == 0 && !cf.Binary && !cf.IsRenam {
			if cf.OldMode != "" && cf.NewMode != "" {
				c.ModeOnly++
			}
			continue
		}
		c.Files = append(c.Files, cf)
		c.Adds += cf.Adds
		c.Dels += cf.Dels
	}
	return c, nil
}

func parsePatch(patch string) []ChangedFile {
	var files []ChangedFile
	var cur *ChangedFile
	var hunk *Hunk
	oldNo, newNo := 0, 0
	lines := strings.Split(patch, "\n")
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		switch {
		case strings.HasPrefix(l, "diff --git "):
			if cur != nil {
				files = append(files, *cur)
			}
			f := strings.Fields(l)
			p := ""
			if len(f) >= 4 {
				p = strings.TrimPrefix(f[3], "b/")
			}
			cur = &ChangedFile{Path: p, Status: "modified"}
			hunk = nil
		case cur == nil:
			continue
		case strings.HasPrefix(l, "new file mode"):
			cur.Status = "added"
		case strings.HasPrefix(l, "deleted file mode"):
			cur.Status = "deleted"
		case strings.HasPrefix(l, "rename from "):
			cur.Status = "renamed"
			cur.IsRenam = true
		case strings.HasPrefix(l, "rename to "):
			cur.Path = strings.TrimPrefix(l, "rename to ")
		case strings.HasPrefix(l, "Binary files"):
			cur.Binary = true
		case strings.HasPrefix(l, "old mode "):
			cur.OldMode = strings.TrimSpace(strings.TrimPrefix(l, "old mode "))
		case strings.HasPrefix(l, "new mode "):
			cur.NewMode = strings.TrimSpace(strings.TrimPrefix(l, "new mode "))
		case strings.HasPrefix(l, "@@"):
			cur.Hunks = append(cur.Hunks, Hunk{Header: l})
			hunk = &cur.Hunks[len(cur.Hunks)-1]
			oldNo, newNo = parseHunkStart(l)
			oldNo--
			newNo--
		case hunk != nil && (strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-") || strings.HasPrefix(l, " ")):
			kind := l[0]
			txt := ""
			if len(l) > 1 {
				txt = l[1:]
			}
			dl := DiffLine{Kind: kind, Text: txt}
			switch kind {
			case '+':
				cur.Adds++
				newNo++
				dl.New = newNo
			case '-':
				cur.Dels++
				oldNo++
				dl.Old = oldNo
			default:
				oldNo++
				newNo++
				dl.Old = oldNo
				dl.New = newNo
			}
			hunk.Lines = append(hunk.Lines, dl)
		}
	}
	if cur != nil {
		files = append(files, *cur)
	}
	return files
}

func parseHunkStart(h string) (int, int) {
	// @@ -15,8 +15,8 @@
	var a, b int
	if _, err := fmt.Sscanf(h, "@@ -%d", &a); err != nil {
		return 0, 0
	}
	if i := strings.Index(h, " +"); i >= 0 {
		fmt.Sscanf(h[i:], " +%d", &b)
	}
	return a, b
}

func licenseOf(repo string) string {
	ref := detectBranch(repo)
	var found []string
	seen := map[string]bool{}
	for _, name := range []string{"LICENSE", "LICENSE-CONTENT", "LICENSE.md", "LICENSE.txt", "COPYING", "COPYING.md", "LICENCE"} {
		b, err := readBlob(repo, ref, name)
		if err != nil || len(b) == 0 {
			continue
		}
		if id := spdxOf(string(b)); id != "" && !seen[id] {
			seen[id] = true
			found = append(found, id)
		}
	}
	return strings.Join(found, " + ")
}

func spdxOf(text string) string {
	t := strings.ToLower(text)
	head := t
	if len(head) > 400 {
		head = head[:400]
	}
	switch {
	case strings.Contains(head, "mit license"), strings.Contains(t, "permission is hereby granted, free of charge"):
		return "MIT"
	case strings.Contains(head, "gnu affero general public license"), strings.Contains(t, "gnu affero general public license"):
		return "AGPL-3.0"
	case strings.Contains(t, "gnu general public license") && strings.Contains(t, "version 3"):
		return "GPL-3.0"
	case strings.Contains(t, "gnu general public license") && strings.Contains(t, "version 2"):
		return "GPL-2.0"
	case strings.Contains(head, "apache license"), strings.Contains(t, "apache license"):
		return "Apache-2.0"
	case strings.Contains(t, "mozilla public license"):
		return "MPL-2.0"
	case strings.Contains(head, "creative commons"), strings.Contains(t, "attribution-noncommercial"):
		return "CC BY-NC 4.0"
	case strings.Contains(t, "bsd 3-clause"), strings.Contains(t, "neither the name of"):
		return "BSD-3-Clause"
	case strings.Contains(t, "the unlicense"):
		return "Unlicense"
	}
	return ""
}

func readBlob(repo, ref, p string) ([]byte, error) {
	return git(repo, "show", ref+":"+p)
}

func isBinary(b []byte) bool {
	n := len(b)
	if n > 8000 {
		n = 8000
	}
	return bytes.IndexByte(b[:n], 0) >= 0
}

func commitStats(repo, ref string) int {
	out := gitStr(repo, "ls-tree", "-r", "--name-only", ref)
	if out == "" {
		return 0
	}
	return len(strings.Split(out, "\n"))
}

func langOf(p string) string {
	ext := strings.ToLower(path.Ext(p))
	switch ext {
	case ".go":
		return "Go"
	case ".rs":
		return "Rust"
	case ".py":
		return "Python"
	case ".js", ".mjs":
		return "JavaScript"
	case ".ts":
		return "TypeScript"
	case ".vue":
		return "Vue"
	case ".astro":
		return "Astro"
	case ".css":
		return "CSS"
	case ".html":
		return "HTML"
	case ".md", ".markdown":
		return "Markdown"
	case ".sh", ".bash":
		return "Shell"
	case ".nix":
		return "Nix"
	case ".yml", ".yaml":
		return "YAML"
	case ".json":
		return "JSON"
	case ".toml":
		return "TOML"
	case ".c":
		return "C"
	case ".h":
		return "C"
	case ".sql":
		return "SQL"
	}
	return ""
}

func relTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < 2*time.Minute:
		return "1 minute ago"
	case d < time.Hour:
		return fmt.Sprintf("%d minutes ago", int(d.Minutes()))
	case d < 2*time.Hour:
		return "1 hour ago"
	case d < 24*time.Hour:
		return fmt.Sprintf("%d hours ago", int(d.Hours()))
	case d < 48*time.Hour:
		return "yesterday"
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	case d < 730*24*time.Hour:
		n := int(d.Hours() / 24 / 30)
		if n <= 1 {
			return "1 month ago"
		}
		return fmt.Sprintf("%d months ago", n)
	default:
		n := int(d.Hours() / 24 / 365)
		if n <= 1 {
			return "1 year ago"
		}
		return fmt.Sprintf("%d years ago", n)
	}
}
