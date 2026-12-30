package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/omerdduran/stativ/internal/output"
)

func TestManifestMatchesPublishedOutput(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	repo := makeSmallFixtureRepo(t, root, "manifest", map[string]string{
		"README.md":  "# Manifest\n\nChecksum test.\n",
		"main.go":    "package main\n",
		"docs/a.txt": "nested\n",
	})
	out := filepath.Join(root, "out")
	code, stdout, stderr := runCLI(t, repo, "-out", out)
	if code != 0 {
		t.Fatalf("build failed: %s %s", stdout, stderr)
	}
	m, err := output.LoadManifest(out + ".stativ-manifest.json")
	if err != nil || m == nil {
		t.Fatalf("manifest load: %v %v", m, err)
	}
	files := map[string]bool{}
	if err := filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(out, p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(m.Entries) != len(files) {
		t.Errorf("manifest entries %d != output files %d", len(m.Entries), len(files))
	}
	for rel, entry := range m.Entries {
		if !files[rel] {
			t.Errorf("manifest entry %q has no published file", rel)
			continue
		}
		b, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(rel)))
		if err != nil {
			t.Errorf("read output %q: %v", rel, err)
			continue
		}
		sum := sha256.Sum256(b)
		if entry.Key == "" {
			t.Errorf("manifest entry %q has empty key", rel)
		}
		if entry.SHA256 != hex.EncodeToString(sum[:]) {
			t.Errorf("manifest digest mismatch for %q", rel)
		}
		if entry.Size != int64(len(b)) {
			t.Errorf("manifest size mismatch for %q: %d != %d", rel, entry.Size, len(b))
		}
	}
	for rel := range files {
		if _, ok := m.Entries[rel]; !ok {
			t.Errorf("published file %q missing from manifest", rel)
		}
	}
	if m.Version != output.ManifestVersion || m.Generator != "stativ" ||
		m.TemplateFingerprint == "" || m.SchemaVersion == "" || m.OutputMappingVersion == "" {
		t.Errorf("manifest metadata incomplete: %+v", m)
	}
}
