// Package output owns safe filesystem writing, transactional publication and
// the local incremental-build manifest.
package output

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
)

// Writer writes files beneath a single root. Every path is validated to stay
// inside the root, and no symlink is ever followed while creating output.
type Writer struct {
	root string
	mu   sync.Mutex
	seen map[string]bool
}

// NewWriter creates a Writer rooted at root. The directory should be a fresh
// staging directory created by stativ.
func NewWriter(root string) (*Writer, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	st, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("output root %q is a symlink", root)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("output root %q is not a directory", root)
	}
	return &Writer{root: abs, seen: map[string]bool{}}, nil
}

// Root returns the absolute output root.
func (w *Writer) Root() string { return w.root }

// CleanRel validates a slash-separated output-relative path.
func CleanRel(rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("empty output path")
	}
	if strings.HasPrefix(rel, "/") || strings.ContainsRune(rel, '\x00') || strings.Contains(rel, "\\") {
		return "", fmt.Errorf("unsafe output path %q", rel)
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", fmt.Errorf("unsafe output path %q", rel)
		}
		for _, r := range p {
			if unicode.IsControl(r) && r != '\t' {
				return "", fmt.Errorf("unsafe output path %q: control character", rel)
			}
		}
	}
	return strings.Join(parts, "/"), nil
}

func (w *Writer) resolve(rel string) (string, error) {
	clean, err := CleanRel(rel)
	if err != nil {
		return "", err
	}
	abs := filepath.Join(w.root, filepath.FromSlash(clean))
	r, err := filepath.Rel(w.root, abs)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", fmt.Errorf("output path %q escapes output directory", rel)
	}
	return abs, nil
}

func (w *Writer) markSeen(rel string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seen[rel] {
		return fmt.Errorf("duplicate output path %q", rel)
	}
	w.seen[rel] = true
	return nil
}

// UnmarkSeen is used when a write fails before producing a file.
func (w *Writer) unmarkSeen(rel string) {
	w.mu.Lock()
	delete(w.seen, rel)
	w.mu.Unlock()
}

func (w *Writer) ensureDir(dir string) error {
	rel, err := filepath.Rel(w.root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("output directory escapes root")
	}
	if rel == "." {
		return nil
	}
	cur := w.root
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		cur = filepath.Join(cur, seg)
		st, err := os.Lstat(cur)
		if err == nil {
			if st.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to write through output symlink %q", cur)
			}
			if !st.IsDir() {
				return fmt.Errorf("output path component %q is not a directory", cur)
			}
			continue
		}
		if !os.IsNotExist(err) {
			return err
		}
		if err := os.Mkdir(cur, 0o755); err != nil {
			if os.IsExist(err) {
				st, serr := os.Lstat(cur)
				if serr == nil && st.IsDir() && st.Mode()&os.ModeSymlink == 0 {
					continue
				}
			}
			return err
		}
	}
	return nil
}

// WriteFile writes a complete file atomically within the staging directory.
func (w *Writer) WriteFile(rel string, data []byte) error {
	clean, err := CleanRel(rel)
	if err != nil {
		return err
	}
	if err := w.markSeen(clean); err != nil {
		return err
	}
	abs, err := w.resolve(clean)
	if err != nil {
		w.unmarkSeen(clean)
		return err
	}
	w.mu.Lock()
	err = w.ensureDir(filepath.Dir(abs))
	w.mu.Unlock()
	if err != nil {
		w.unmarkSeen(clean)
		return err
	}
	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		w.unmarkSeen(clean)
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// WriteString writes a UTF-8 string.
func (w *Writer) WriteString(rel, s string) error { return w.WriteFile(rel, []byte(s)) }

// Create opens a new file for streaming.
func (w *Writer) Create(rel string) (*os.File, error) {
	clean, err := CleanRel(rel)
	if err != nil {
		return nil, err
	}
	if err := w.markSeen(clean); err != nil {
		return nil, err
	}
	abs, err := w.resolve(clean)
	if err != nil {
		w.unmarkSeen(clean)
		return nil, err
	}
	w.mu.Lock()
	err = w.ensureDir(filepath.Dir(abs))
	w.mu.Unlock()
	if err != nil {
		w.unmarkSeen(clean)
		return nil, err
	}
	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		w.unmarkSeen(clean)
		return nil, err
	}
	return f, nil
}

// safeOldFile validates that every component of an old output path is a real
// directory (never a symlink) and the final component is a regular file.
func safeOldFile(oldRoot, clean string) (string, error) {
	rootAbs, err := filepath.Abs(oldRoot)
	if err != nil {
		return "", err
	}
	rst, err := os.Lstat(rootAbs)
	if err != nil {
		return "", err
	}
	if rst.Mode()&os.ModeSymlink != 0 || !rst.IsDir() {
		return "", fmt.Errorf("old output root %q is not a real directory", oldRoot)
	}
	cur := rootAbs
	parts := strings.Split(clean, "/")
	for i, part := range parts {
		cur = filepath.Join(cur, filepath.FromSlash(part))
		st, err := os.Lstat(cur)
		if err != nil {
			return "", err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("old output path %q contains a symlink", clean)
		}
		if i < len(parts)-1 {
			if !st.IsDir() {
				return "", fmt.Errorf("old output path %q has a non-directory component", clean)
			}
		} else if !st.Mode().IsRegular() {
			return "", fmt.Errorf("old output %q is not a regular file", clean)
		}
	}
	return cur, nil
}

// CopyFile copies a regular file from another owned root into this writer.
// Symlinks and non-regular files in the old output are rejected.
func (w *Writer) CopyFile(oldRoot, rel string) error {
	clean, err := CleanRel(rel)
	if err != nil {
		return err
	}
	oldAbs, err := safeOldFile(oldRoot, clean)
	if err != nil {
		return err
	}
	if err := w.markSeen(clean); err != nil {
		return err
	}
	dstAbs, err := w.resolve(clean)
	if err != nil {
		w.unmarkSeen(clean)
		return err
	}
	w.mu.Lock()
	err = w.ensureDir(filepath.Dir(dstAbs))
	w.mu.Unlock()
	if err != nil {
		w.unmarkSeen(clean)
		return err
	}
	// Always copy reused files. Hardlinks would share inodes between the old
	// published tree and the staging tree, so any accidental write during
	// staging (or a future writer bug) could mutate the previously published
	// website. Copying keeps the staging tree wholly independent.
	src, err := os.Open(oldAbs)
	if err != nil {
		w.unmarkSeen(clean)
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(dstAbs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		w.unmarkSeen(clean)
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}

// IsGeneratedDir reports whether dir contains a stativ-generated index page.
func IsGeneratedDir(dir string) (bool, error) {
	st, err := os.Lstat(dir)
	if err != nil {
		return false, err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return false, nil
	}
	if !st.IsDir() {
		return false, nil
	}
	idx := filepath.Join(dir, "index.html")
	ist, err := os.Lstat(idx)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if ist.Mode()&os.ModeSymlink != 0 || !ist.Mode().IsRegular() {
		return false, nil
	}
	b, err := os.ReadFile(idx)
	if err != nil {
		return false, err
	}
	return strings.Contains(string(b), `<meta name="generator" content="stativ">`), nil
}

// ValidateDestination checks that an existing output directory is either
// empty or stativ-generated, without creating or changing anything.
func ValidateDestination(out string) error {
	abs, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)
	st, err := os.Lstat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("output %q is a symbolic link; refusing to write through it", abs)
	}
	if !st.IsDir() {
		return fmt.Errorf("output %q exists and is not a directory", abs)
	}
	empty, err := dirIsEmpty(abs)
	if err != nil {
		return err
	}
	if empty {
		return nil
	}
	generated, err := IsGeneratedDir(abs)
	if err != nil {
		return err
	}
	if !generated {
		return fmt.Errorf("output %q is a non-empty directory that was not generated by stativ; refusing to replace it", abs)
	}
	return nil
}

func dirIsEmpty(dir string) (bool, error) {
	f, err := os.Open(dir)
	if err != nil {
		return false, err
	}
	defer f.Close()
	names, err := f.Readdirnames(1)
	if err == io.EOF {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return len(names) == 0, nil
}
