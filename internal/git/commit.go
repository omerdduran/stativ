package git

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Commit is one Git commit with optional parsed diff information.
type Commit struct {
	Hash          string
	Author        string
	Email         string
	Date          time.Time
	Parents       []string
	Subject       string
	Body          string
	Files         []ChangedFile
	Adds          int
	Dels          int
	ModeOnly      int
	DiffTruncated bool
}

// ChangedFile is one file entry in a commit diff.
type ChangedFile struct {
	Path      string
	OldPath   string
	Status    string
	Adds      int
	Dels      int
	Hunks     []Hunk
	Binary    bool
	Renamed   bool
	Copied    bool
	OldMode   string
	NewMode   string
	Truncated bool
	ModeOnly  bool
}

// Hunk is one unified-diff hunk.
type Hunk struct {
	Header string
	Lines  []DiffLine
}

// DiffLine is one line inside a hunk.
type DiffLine struct {
	Kind byte // ' ', '+', '-'
	Old  int
	New  int
	Text string
}

// CommitRef is lightweight metadata used for the "last commit" column.
type CommitRef struct {
	Hash    string
	Date    time.Time
	Subject string
}

// History is the parsed commit log for a branch.
type History struct {
	Commits     []Commit
	LastByPath  map[string]CommitRef
	FileHistory map[string][]CommitRef // optional; populated when requested
}

type pathChange struct {
	status  string
	oldPath string
	newPath string
}

// LoadHistory loads commit metadata and per-path change information in one
// streaming `git log --name-status -z` invocation. It also computes the most
// recent commit touching every file and directory in tree.
func (r *Repo) LoadHistory(ctx context.Context, commit string, max int, tree *Tree) (*History, error) {
	return r.LoadHistoryWithFileHistory(ctx, commit, max, tree, false)
}

// LoadHistoryWithFileHistory optionally collects per-path commit lists from
// the same git log stream (no additional Git subprocess). Rename history is
// literal-path history: the new path is recorded from the rename commit
// onward; old paths are not followed.
func (r *Repo) LoadHistoryWithFileHistory(ctx context.Context, commit string, max int, tree *Tree, collectFileHistory bool) (*History, error) {
	args := []string{
		"log", "-z",
		"--format=%x00%H%x00%P%x00%an%x00%ae%x00%aI%x00%s%x00%b",
		"--name-status", "--find-renames", "--no-color", "--no-ext-diff",
	}
	if max > 0 {
		args = append(args, "--max-count="+strconv.Itoa(max))
	}
	args = append(args, commit, "--")

	h := &History{LastByPath: map[string]CommitRef{}}
	if collectFileHistory {
		h.FileHistory = map[string][]CommitRef{}
	}
	err := r.stream(ctx, func(rd io.Reader) error {
		br := bufio.NewReaderSize(rd, 128*1024)
		next := func() (string, error) {
			b, err := br.ReadBytes(0)
			if len(b) > 0 && b[len(b)-1] == 0 {
				b = b[:len(b)-1]
				if err == io.EOF {
					err = nil
				}
			} else if err == io.EOF && len(b) == 0 {
				return "", io.EOF
			}
			return string(b), err
		}
		var pending string
		hasPending := false
		for {
			var hash string
			if hasPending {
				hash = pending
				hasPending = false
			} else {
				for {
					tok, err := next()
					if err == io.EOF {
						return nil
					}
					if err != nil {
						return err
					}
					if tok == "" {
						continue
					}
					hash = tok
					break
				}
			}
			if hash == "" {
				continue
			}
			fields := make([]string, 6)
			for i := range fields {
				tok, err := next()
				if err != nil {
					return fmt.Errorf("parse git log metadata: %w", err)
				}
				fields[i] = tok
			}
			date, _ := time.Parse(time.RFC3339, fields[3])
			c := Commit{
				Hash:    strings.TrimSpace(hash),
				Parents: strings.Fields(fields[0]),
				Author:  fields[1],
				Email:   fields[2],
				Date:    date,
				Subject: fields[4],
				Body:    strings.TrimSpace(fields[5]),
			}
			var changes []pathChange
			done := false
			for !done {
				tok, err := next()
				if err == io.EOF {
					done = true
					break
				}
				if err != nil {
					return err
				}
				// Git places a newline before the first --name-status record.
				st := strings.TrimLeft(tok, "\r\n")
				if st == "" {
					continue
				}
				if isStatusToken(st) {
					var oc pathChange
					oc.status = st
					switch st[0] {
					case 'R', 'C':
						oldp, err := next()
						if err != nil {
							return fmt.Errorf("parse rename path: %w", err)
						}
						newp, err := next()
						if err != nil {
							return fmt.Errorf("parse rename path: %w", err)
						}
						oc.oldPath = oldp
						oc.newPath = newp
					default:
						p, err := next()
						if err != nil {
							return fmt.Errorf("parse changed path: %w", err)
						}
						oc.newPath = p
					}
					changes = append(changes, oc)
					continue
				}
				// The next record starts with its 40/64-character hash.
				pending = st
				hasPending = true
				done = true
			}
			h.Commits = append(h.Commits, c)
			ref := CommitRef{Hash: c.Hash, Date: c.Date, Subject: c.Subject}
			recordedFile := map[string]bool{}
			for _, ch := range changes {
				if collectFileHistory && ch.newPath != "" && !recordedFile[ch.newPath] {
					if tree == nil {
						h.FileHistory[ch.newPath] = append(h.FileHistory[ch.newPath], ref)
					} else if _, ok := tree.Files[ch.newPath]; ok {
						h.FileHistory[ch.newPath] = append(h.FileHistory[ch.newPath], ref)
					}
					recordedFile[ch.newPath] = true
				}
				paths := []string{}
				if ch.newPath != "" {
					paths = append(paths, ch.newPath)
				}
				// A deletion changes its parent directory; the deleted file
				// itself is not in the current tree.
				if ch.oldPath != "" && ch.oldPath != ch.newPath {
					paths = append(paths, ch.oldPath)
				}
				for _, p := range paths {
					if tree != nil {
						if _, ok := tree.Files[p]; ok {
							if _, seen := h.LastByPath[p]; !seen {
								h.LastByPath[p] = ref
							}
						}
						for d := parentDir(p); d != ""; d = parentDir(d) {
							if _, ok := tree.Dirs[d]; ok {
								if _, seen := h.LastByPath[d]; !seen {
									h.LastByPath[d] = ref
								}
							}
						}
					}
				}
			}
		}
	}, args...)
	if err != nil {
		return nil, err
	}
	return h, nil
}

func parentDir(p string) string {
	i := strings.LastIndexByte(p, '/')
	if i < 0 {
		return ""
	}
	return p[:i]
}

func isStatusToken(s string) bool {
	if len(s) == 1 {
		switch s[0] {
		case 'A', 'M', 'D', 'T', 'U', 'X', 'B':
			return true
		}
		return false
	}
	if len(s) >= 2 && (s[0] == 'R' || s[0] == 'C') {
		for i := 1; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				return false
			}
		}
		return true
	}
	return false
}

// LoadPatches streams patch output for the given commits using a single Git
// process. The callback is invoked once per commit in the stream order.
func (r *Repo) LoadPatches(ctx context.Context, commits []*Commit, maxBytes int64, onPatch func(*Commit) error) error {
	if len(commits) == 0 {
		return nil
	}
	byHash := make(map[string]*Commit, len(commits))
	var input bytes.Buffer
	for _, c := range commits {
		if c == nil || c.Hash == "" {
			continue
		}
		byHash[c.Hash] = c
		input.WriteString(c.Hash)
		input.WriteByte('\n')
	}
	if len(byHash) == 0 {
		return nil
	}
	args := []string{
		"log", "--no-walk=unsorted", "--stdin",
		"--format=%x00%H%x00", "-p", "--root",
		"--diff-merges=first-parent", "--no-color", "--no-ext-diff",
		"--no-textconv", "--unified=3", "--find-renames",
	}
	cmd := gitCommand(ctx, r.Path, args...)
	cmd.Stdin = bytes.NewReader(input.Bytes())
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var errb limitedBuffer
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		return formatGitError(args, err, errb.Bytes(), ctx)
	}
	ferr := readPatchStream(stdout, maxBytes, func(hash string, patch []byte, truncated bool) error {
		c := byHash[hash]
		if c == nil {
			return nil
		}
		applyPatch(c, patch, truncated)
		return onPatch(c)
	})
	if ferr != nil {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	werr := cmd.Wait()
	if ferr != nil {
		return ferr
	}
	if werr != nil {
		return formatGitError(args, werr, errb.Bytes(), ctx)
	}
	return nil
}

func applyPatch(c *Commit, patch []byte, truncated bool) {
	files := ParsePatch(string(patch))
	c.Files = c.Files[:0]
	c.Adds, c.Dels, c.ModeOnly = 0, 0, 0
	c.DiffTruncated = truncated
	for i := range files {
		f := files[i]
		if truncated && i == len(files)-1 {
			f.Truncated = true
		}
		if f.ModeOnly {
			c.ModeOnly++
			continue
		}
		c.Files = append(c.Files, f)
		c.Adds += f.Adds
		c.Dels += f.Dels
	}
}

func readPatchStream(rd io.Reader, maxBytes int64, fn func(hash string, patch []byte, truncated bool) error) error {
	br := bufio.NewReaderSize(rd, 128*1024)
	// Skip any leading newlines; the format starts with a NUL byte.
	for {
		b, err := br.ReadByte()
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		if b == '\n' || b == '\r' {
			continue
		}
		if b != 0 {
			return fmt.Errorf("unexpected git log patch stream prefix %q", b)
		}
		break
	}
	readHash := func() (string, error) {
		tok, err := br.ReadString(0)
		if err != nil {
			return "", fmt.Errorf("read commit hash from patch stream: %w", err)
		}
		return strings.TrimSuffix(tok, "\x00"), nil
	}
	hash, err := readHash()
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	truncated := false
	appendBytes := func(p []byte) {
		if truncated {
			return
		}
		if maxBytes > 0 && int64(buf.Len()+len(p)) > maxBytes {
			room := maxBytes - int64(buf.Len())
			if room > 0 {
				buf.Write(p[:room])
			}
			truncated = true
			return
		}
		buf.Write(p)
	}
	finish := func() error {
		if err := fn(hash, buf.Bytes(), truncated); err != nil {
			return err
		}
		buf.Reset()
		truncated = false
		return nil
	}
	for {
		seg, err := br.ReadSlice(0)
		hadNUL := err == nil
		if hadNUL {
			seg = seg[:len(seg)-1]
		}
		if len(seg) > 0 {
			appendBytes(seg)
		}
		if hadNUL {
			// Check whether this NUL starts the next commit boundary:
			// NUL + hex object name + NUL.
			boundary := false
			nextHash := ""
			if peek, _ := br.Peek(41); len(peek) >= 41 && peek[40] == 0 && isHexBytes(peek[:40]) {
				nextHash = string(peek[:40])
				_, _ = br.Discard(41)
				boundary = true
			} else if peek, _ := br.Peek(65); len(peek) >= 65 && peek[64] == 0 && isHexBytes(peek[:64]) {
				nextHash = string(peek[:64])
				_, _ = br.Discard(65)
				boundary = true
			}
			if boundary {
				if err := finish(); err != nil {
					return err
				}
				hash = nextHash
				continue
			}
			appendBytes([]byte{0})
		}
		if err != nil {
			if err == io.EOF {
				return finish()
			}
			if err == bufio.ErrBufferFull {
				continue
			}
			return err
		}
	}
}

func isHexBytes(b []byte) bool {
	for _, c := range b {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return len(b) == 40 || len(b) == 64
}
