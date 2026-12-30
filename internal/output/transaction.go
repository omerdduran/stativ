package output

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Transaction stages a complete website and publishes it safely.
type Transaction struct {
	Out          string
	Stage        string
	ManifestPath string
	Writer       *Writer

	lockPath     string
	lockFile     *os.File
	parent       string
	base         string
	hadExisting  bool
	committed    bool
	manifestTemp string
	renameFn     func(oldpath, newpath string) error
}

func (tx *Transaction) renamePath(oldpath, newpath string) error {
	if tx.renameFn != nil {
		return tx.renameFn(oldpath, newpath)
	}
	return os.Rename(oldpath, newpath)
}

// Begin acquires the per-output lock, validates the existing output and
// creates a staging directory in the output's parent directory.
func Begin(out string) (*Transaction, error) {
	abs, err := filepath.Abs(out)
	if err != nil {
		return nil, err
	}
	abs = filepath.Clean(abs)
	if abs == string(filepath.Separator) || abs == filepath.VolumeName(abs)+string(filepath.Separator) {
		return nil, fmt.Errorf("refusing to use filesystem root as output")
	}
	parent := filepath.Dir(abs)
	base := filepath.Base(abs)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, fmt.Errorf("create output parent: %w", err)
	}
	tx := &Transaction{
		Out:          abs,
		parent:       parent,
		base:         base,
		ManifestPath: abs + ".stativ-manifest.json",
		lockPath:     filepath.Join(parent, "."+base+".stativ.lock"),
	}
	if err := tx.acquireLock(); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			tx.releaseLock()
		}
	}()

	if err := tx.recoverStale(); err != nil {
		return nil, err
	}
	if err := tx.inspectDestination(); err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(parent, "."+base+".stativ-tmp-")
	if err != nil {
		return nil, fmt.Errorf("create staging directory: %w", err)
	}
	if err := os.Chmod(stage, 0o755); err != nil {
		os.RemoveAll(stage)
		return nil, err
	}
	w, err := NewWriter(stage)
	if err != nil {
		os.RemoveAll(stage)
		return nil, err
	}
	tx.Stage = stage
	tx.Writer = w
	ok = true
	return tx, nil
}

func (tx *Transaction) acquireLock() error {
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(tx.lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			tx.lockFile = f
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			return nil
		}
		if !os.IsExist(err) {
			return fmt.Errorf("create build lock %q: %w", tx.lockPath, err)
		}
		b, rerr := os.ReadFile(tx.lockPath)
		if rerr != nil && !os.IsNotExist(rerr) {
			return fmt.Errorf("read build lock %q: %w", tx.lockPath, rerr)
		}
		if rerr == nil {
			pid, perr := strconv.Atoi(strings.TrimSpace(string(b)))
			if perr != nil {
				return fmt.Errorf("another build holds %q (lock file has unexpected contents); remove it if no build is running", tx.lockPath)
			}
			if pid > 0 && processAlive(pid) {
				return fmt.Errorf("another stativ build is already writing to %q (pid %d)", tx.Out, pid)
			}
			if err := os.Remove(tx.lockPath); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("remove stale lock %q: %w", tx.lockPath, err)
			}
			continue
		}
	}
	return fmt.Errorf("could not acquire build lock %q", tx.lockPath)
}

func (tx *Transaction) releaseLock() {
	if tx.lockFile != nil {
		tx.lockFile.Close()
		tx.lockFile = nil
	}
	_ = os.Remove(tx.lockPath)
}

func (tx *Transaction) recoverStale() error {
	entries, err := os.ReadDir(tx.parent)
	if err != nil {
		return err
	}
	tmpPrefix := "." + tx.base + ".stativ-tmp-"
	oldPrefix := "." + tx.base + ".stativ-old-"
	manPrefix := "." + tx.base + ".stativ-manifest-tmp-"
	var oldDirs []string
	for _, e := range entries {
		name := e.Name()
		switch {
		case strings.HasPrefix(name, tmpPrefix):
			_ = os.RemoveAll(filepath.Join(tx.parent, name))
		case strings.HasPrefix(name, manPrefix):
			_ = os.Remove(filepath.Join(tx.parent, name))
		case strings.HasPrefix(name, oldPrefix):
			oldDirs = append(oldDirs, filepath.Join(tx.parent, name))
		}
	}
	sort.Slice(oldDirs, func(i, j int) bool { return oldDirs[i] > oldDirs[j] })
	if _, err := os.Lstat(tx.Out); os.IsNotExist(err) && len(oldDirs) > 0 {
		// A previous process was interrupted between moving the old output
		// aside and moving the new output into place. Restore the backup.
		if generated, _ := IsGeneratedDir(oldDirs[0]); generated {
			if err := tx.renamePath(oldDirs[0], tx.Out); err == nil {
				oldDirs = oldDirs[1:]
			}
		}
	}
	for _, d := range oldDirs {
		if generated, _ := IsGeneratedDir(d); generated {
			_ = os.RemoveAll(d)
		}
	}
	return nil
}

func (tx *Transaction) inspectDestination() error {
	st, err := os.Lstat(tx.Out)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("output %q is a symbolic link; refusing to replace it", tx.Out)
	}
	if !st.IsDir() {
		return fmt.Errorf("output %q exists and is not a directory", tx.Out)
	}
	empty, err := dirIsEmpty(tx.Out)
	if err != nil {
		return err
	}
	if empty {
		tx.hadExisting = true
		return nil
	}
	generated, err := IsGeneratedDir(tx.Out)
	if err != nil {
		return err
	}
	if !generated {
		return fmt.Errorf("output %q is a non-empty directory that was not generated by stativ; refusing to replace it", tx.Out)
	}
	tx.hadExisting = true
	return nil
}

// Abort removes staging artifacts if Commit has not succeeded. It never
// removes the published output.
func (tx *Transaction) Abort() {
	if tx.committed {
		return
	}
	if tx.Stage != "" {
		_ = os.RemoveAll(tx.Stage)
	}
	if tx.manifestTemp != "" {
		_ = os.Remove(tx.manifestTemp)
	}
	tx.releaseLock()
}

// Commit publishes the staged site and writes the new manifest.
func (tx *Transaction) Commit(ctx context.Context, m *Manifest) error {
	if tx.Writer == nil {
		return fmt.Errorf("transaction is not active")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.Version = ManifestVersion
	m.Generator = "stativ"
	if m.Entries == nil {
		m.Entries = map[string]Entry{}
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	mf, err := os.CreateTemp(tx.parent, "."+tx.base+".stativ-manifest-tmp-")
	if err != nil {
		return fmt.Errorf("create manifest temp file: %w", err)
	}
	tx.manifestTemp = mf.Name()
	if _, err := mf.Write(b); err != nil {
		mf.Close()
		return err
	}
	if err := mf.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tx.manifestTemp, 0o644); err != nil {
		return err
	}
	// Stop the staging writer from being reused after publication.
	if err := ctx.Err(); err != nil {
		return err
	}

	var backup string
	if tx.hadExisting {
		backup = filepath.Join(tx.parent, "."+tx.base+".stativ-old-"+time.Now().UTC().Format("20060102150405.000000000"))
		if err := tx.renamePath(tx.Out, backup); err != nil {
			return fmt.Errorf("move existing output aside: %w", err)
		}
	}
	rollback := func() {
		if backup != "" {
			_ = os.RemoveAll(tx.Out)
			_ = tx.renamePath(backup, tx.Out)
			return
		}
		if tx.Stage == "" {
			_ = os.RemoveAll(tx.Out)
		}
	}
	if err := ctx.Err(); err != nil {
		rollback()
		return err
	}
	if err := tx.renamePath(tx.Stage, tx.Out); err != nil {
		rollback()
		return fmt.Errorf("publish staged site: %w", err)
	}
	tx.Stage = ""
	if err := ctx.Err(); err != nil {
		rollback()
		return err
	}
	var oldManifestBackup string
	if _, err := os.Lstat(tx.ManifestPath); err == nil {
		oldManifestBackup = tx.ManifestPath + ".old"
		_ = os.Remove(oldManifestBackup)
		if err := tx.renamePath(tx.ManifestPath, oldManifestBackup); err != nil {
			oldManifestBackup = ""
		}
	}
	if err := ctx.Err(); err != nil {
		if oldManifestBackup != "" {
			_ = tx.renamePath(oldManifestBackup, tx.ManifestPath)
		}
		rollback()
		return err
	}
	if err := tx.renamePath(tx.manifestTemp, tx.ManifestPath); err != nil {
		// Roll back both site and manifest so the previous complete build is
		// left in place.
		rollback()
		if oldManifestBackup != "" {
			_ = tx.renamePath(oldManifestBackup, tx.ManifestPath)
		}
		return fmt.Errorf("publish manifest: %w", err)
	}
	tx.manifestTemp = ""
	if oldManifestBackup != "" {
		_ = os.Remove(oldManifestBackup)
	}
	if backup != "" {
		if err := os.RemoveAll(backup); err != nil {
			// The new site is already published. Report the cleanup problem,
			// but do not pretend the build failed to publish.
			tx.committed = true
			tx.releaseLock()
			return fmt.Errorf("new site published, but removing old output backup failed: %w", err)
		}
	}
	tx.committed = true
	tx.releaseLock()
	return nil
}
