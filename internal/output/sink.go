package output

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
)

// Sink wraps a Writer with page-level incremental reuse. A cached file is
// reused only when its cache key matches, the old path is a regular file with
// no symlink components inside the previous output, and its size and SHA-256
// digest match the manifest. Reused files are copied, never hardlinked, so a
// write during staging can never modify the previous published website.
type Sink struct {
	Writer     *Writer
	OldRoot    string
	OldEntries map[string]Entry

	mu       sync.Mutex
	new      map[string]Entry
	reused   atomic.Int64
	rendered atomic.Int64
}

// NewSink creates an incremental sink. When incremental is false or oldRoot is
// empty, no cache entries are consulted.
func NewSink(w *Writer, oldRoot string, oldEntries map[string]Entry, incremental bool) *Sink {
	if !incremental || oldRoot == "" || oldEntries == nil {
		oldRoot = ""
		oldEntries = nil
	}
	return &Sink{Writer: w, OldRoot: oldRoot, OldEntries: oldEntries, new: map[string]Entry{}}
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// Reusable reports whether rel with key can be copied safely from the old
// output under the manifest integrity model.
func (s *Sink) Reusable(rel, key string) bool {
	if key == "" || s.OldRoot == "" || s.OldEntries == nil {
		return false
	}
	old, ok := s.OldEntries[rel]
	if !ok || old.Key != key || old.SHA256 == "" || old.Size < 0 {
		return false
	}
	clean, err := CleanRel(rel)
	if err != nil {
		return false
	}
	oldAbs, err := safeOldFile(s.OldRoot, clean)
	if err != nil {
		return false
	}
	st, err := os.Lstat(oldAbs)
	if err != nil || !st.Mode().IsRegular() || st.Size() != old.Size {
		return false
	}
	sum, _, err := hashFile(oldAbs)
	if err != nil {
		return false
	}
	return sum == old.SHA256
}

// Render writes a file. If the cache key and digest match an existing regular
// file, the callback is not invoked and the old file is copied.
func (s *Sink) Render(rel, key string, fn func() ([]byte, error)) error {
	if s.Reusable(rel, key) {
		if err := s.Writer.CopyFile(s.OldRoot, rel); err != nil {
			if os.IsNotExist(err) {
				goto render
			}
			return err
		}
		s.record(rel, s.OldEntries[rel], true)
		return nil
	}
render:
	b, err := fn()
	if err != nil {
		return err
	}
	if err := s.Writer.WriteFile(rel, b); err != nil {
		return err
	}
	s.record(rel, Entry{Key: key, SHA256: contentDigest(b), Size: int64(len(b))}, false)
	return nil
}

func contentDigest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type hashingWriter struct {
	w io.Writer
	h interface {
		io.Writer
		Sum([]byte) []byte
	}
	n int64
}

func (hw *hashingWriter) Write(p []byte) (int, error) {
	n, err := hw.w.Write(p)
	if n > 0 {
		_, _ = hw.h.Write(p[:n])
		hw.n += int64(n)
	}
	return n, err
}

func (hw *hashingWriter) digest() string { return hex.EncodeToString(hw.h.Sum(nil)) }

// RenderTo streams a file, reusing it when possible.
func (s *Sink) RenderTo(rel, key string, fn func(io.Writer) error) error {
	if s.Reusable(rel, key) {
		if err := s.Writer.CopyFile(s.OldRoot, rel); err != nil {
			if os.IsNotExist(err) {
				goto render
			}
			return err
		}
		s.record(rel, s.OldEntries[rel], true)
		return nil
	}
render:
	f, err := s.Writer.Create(rel)
	if err != nil {
		return err
	}
	hw := &hashingWriter{w: f, h: sha256.New()}
	if err := fn(hw); err != nil {
		f.Close()
		return fmt.Errorf("write %s: %w", rel, err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	s.record(rel, Entry{Key: key, SHA256: hw.digest(), Size: hw.n}, false)
	return nil
}

func (s *Sink) record(rel string, entry Entry, reused bool) {
	s.mu.Lock()
	s.new[rel] = entry
	s.mu.Unlock()
	if reused {
		s.reused.Add(1)
	} else {
		s.rendered.Add(1)
	}
}

// Entries returns a copy of the new manifest entries.
func (s *Sink) Entries() map[string]Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]Entry, len(s.new))
	for k, v := range s.new {
		out[k] = v
	}
	return out
}

// Reused returns the number of reused files.
func (s *Sink) Reused() int64 { return s.reused.Load() }

// Rendered returns the number of newly rendered files.
func (s *Sink) Rendered() int64 { return s.rendered.Load() }
