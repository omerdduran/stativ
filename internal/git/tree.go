package git

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
)

// ResolvedRef is an immutable commit resolution.
type ResolvedRef struct {
	Branch   string
	Commit   string
	Detached bool
	Empty    bool
}

// Resolve resolves the default HEAD or an explicit revision to an immutable
// commit hash. It never silently falls back to a different revision.
func (r *Repo) Resolve(ctx context.Context, ref string) (ResolvedRef, error) {
	if ref != "" {
		out, code, err := r.runExit(ctx, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
		if err != nil {
			if code == 1 {
				return ResolvedRef{}, fmt.Errorf("revision %q not found", ref)
			}
			return ResolvedRef{}, err
		}
		commit := strings.TrimSpace(string(out))
		if !isHexObjectName(commit) {
			return ResolvedRef{}, fmt.Errorf("revision %q did not resolve to a commit", ref)
		}
		return ResolvedRef{Branch: ref, Commit: commit}, nil
	}
	branch := ""
	if out, code, err := r.runExit(ctx, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil && code == 0 {
		branch = strings.TrimSpace(string(out))
	} else if err != nil && code != 1 {
		return ResolvedRef{}, err
	}
	out, code, err := r.runExit(ctx, "rev-parse", "--verify", "--quiet", "--end-of-options", "HEAD^{commit}")
	if err == nil && code == 0 {
		commit := strings.TrimSpace(string(out))
		if !isHexObjectName(commit) {
			return ResolvedRef{}, fmt.Errorf("HEAD did not resolve to a commit")
		}
		detached := branch == ""
		if branch == "" {
			branch = "HEAD"
		}
		return ResolvedRef{Branch: branch, Commit: commit, Detached: detached}, nil
	}
	if err != nil && code != 1 {
		return ResolvedRef{}, err
	}
	// Unborn HEAD: distinguish a truly empty repository from a broken one.
	revs, code2, err2 := r.runExit(ctx, "rev-list", "--all", "--max-count=1")
	if err2 != nil && code2 != 0 {
		return ResolvedRef{}, err2
	}
	if strings.TrimSpace(string(revs)) == "" {
		if branch == "" {
			branch = "HEAD"
		}
		return ResolvedRef{Branch: branch, Empty: true}, nil
	}
	return ResolvedRef{}, fmt.Errorf("HEAD does not resolve to a commit; repository is not empty but has no valid HEAD")
}

func isHexObjectName(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// TreeEntry is one entry from a recursive git ls-tree listing.
type TreeEntry struct {
	Mode string
	Type string // blob, tree or commit (submodule)
	Hash string
	Size int64
	Path string // full path from repository root
	Name string // base name
}

func (e TreeEntry) IsDir() bool       { return e.Type == "tree" }
func (e TreeEntry) IsSymlink() bool   { return e.Mode == "120000" }
func (e TreeEntry) IsSubmodule() bool { return e.Type == "commit" || e.Mode == "160000" }
func (e TreeEntry) IsExecutable() bool {
	return e.Mode == "100755"
}
func (e TreeEntry) IsFile() bool {
	return e.Type == "blob" && !e.IsSymlink()
}

// Tree is a snapshot of one commit's tree.
type Tree struct {
	Commit   string
	Entries  []TreeEntry
	Files    map[string]TreeEntry
	Dirs     map[string][]TreeEntry // directory path ("" for root) -> sorted direct children
	DirList  []string
	FileList []string
}

// LoadTree reads the complete tree in one ls-tree invocation using NUL
// delimiters and literal paths.
func (r *Repo) LoadTree(ctx context.Context, commit string) (*Tree, error) {
	out, err := r.run(ctx, "ls-tree", "-r", "-t", "-l", "-z", commit)
	if err != nil {
		return nil, err
	}
	t := &Tree{
		Commit: commit,
		Files:  map[string]TreeEntry{},
		Dirs:   map[string][]TreeEntry{"": {}},
	}
	records := bytes.Split(out, []byte{0})
	for _, rec := range records {
		if len(rec) == 0 {
			continue
		}
		tab := bytes.IndexByte(rec, '\t')
		if tab < 0 {
			return nil, fmt.Errorf("unexpected ls-tree record %q", rec)
		}
		meta := strings.Fields(string(rec[:tab]))
		if len(meta) < 4 {
			return nil, fmt.Errorf("unexpected ls-tree metadata %q", rec[:tab])
		}
		size := int64(0)
		if meta[3] != "-" {
			n, err := strconv.ParseInt(meta[3], 10, 64)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("invalid ls-tree size %q", meta[3])
			}
			size = n
		}
		p := string(rec[tab+1:])
		if err := validateGitPath(p); err != nil {
			return nil, err
		}
		e := TreeEntry{Mode: meta[0], Type: meta[1], Hash: meta[2], Size: size, Path: p, Name: path.Base(p)}
		t.Entries = append(t.Entries, e)
		switch e.Type {
		case "tree":
			if _, ok := t.Dirs[p]; !ok {
				t.Dirs[p] = []TreeEntry{}
			}
			t.DirList = append(t.DirList, p)
		case "blob", "commit":
			t.Files[p] = e
			t.FileList = append(t.FileList, p)
		default:
			return nil, fmt.Errorf("unsupported Git tree entry type %q at %q", e.Type, p)
		}
		parent := path.Dir(p)
		if parent == "." {
			parent = ""
		}
		t.Dirs[parent] = append(t.Dirs[parent], e)
	}
	// Some ls-tree modes list directories only implicitly when empty; ensure
	// every parent directory exists even if it has no direct entries.
	for _, d := range t.DirList {
		if _, ok := t.Dirs[d]; !ok {
			t.Dirs[d] = []TreeEntry{}
		}
	}
	sortTree(t)
	t.DirList = sortedKeys(t.Dirs)
	sort.Strings(t.DirList)
	sort.Strings(t.FileList)
	return t, nil
}

func sortTree(t *Tree) {
	for k, entries := range t.Dirs {
		sort.Slice(entries, func(i, j int) bool {
			a, b := entries[i], entries[j]
			if (a.Type == "tree") != (b.Type == "tree") {
				return a.Type == "tree"
			}
			return a.Name < b.Name
		})
		t.Dirs[k] = entries
	}
}

func sortedKeys(m map[string][]TreeEntry) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k == "" {
			continue
		}
		out = append(out, k)
	}
	return out
}

func validateGitPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") || strings.Contains(p, "//") {
		return fmt.Errorf("unsafe Git path %q", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsRune(seg, '\x00') {
			return fmt.Errorf("unsafe Git path %q", p)
		}
	}
	return nil
}
