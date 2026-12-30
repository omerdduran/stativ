package output

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// ManifestVersion changes whenever manifest semantics change. Version 2 adds
// per-file content digests and explicit renderer/template/schema fingerprints.
const ManifestVersion = 2

// Entry records how one generated file can be reused safely. Reuse requires a
// matching cache key, a regular non-symlink old file, the recorded size, and a
// matching SHA-256 digest of the old file's contents.
type Entry struct {
	Key    string `json:"key"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Manifest is stored beside, not inside, the public output directory. It
// contains no local repository paths and is never published as part of the
// website.
type Manifest struct {
	Version              int                   `json:"version"`
	Generator            string                `json:"generator"`
	GeneratorVersion     string                `json:"generator_version,omitempty"`
	RenderVersion        string                `json:"render_version"`
	SchemaVersion        string                `json:"schema_version,omitempty"`
	OutputMappingVersion string                `json:"output_mapping_version,omitempty"`
	TemplateFingerprint  string                `json:"template_fingerprint,omitempty"`
	BuiltAt              string                `json:"built_at,omitempty"`
	ConfigFingerprint    string                `json:"config_fingerprint,omitempty"`
	AssetsFingerprint    string                `json:"assets_fingerprint,omitempty"`
	ResolvedRevisions    map[string]string     `json:"resolved_revisions,omitempty"`
	Entries              map[string]Entry      `json:"entries"`
	Repos                map[string]RepoRecord `json:"repos,omitempty"`
}

// RepoRecord stores non-sensitive public summary data for incremental builds.
type RepoRecord struct {
	State     string `json:"state"`
	Desc      string `json:"desc,omitempty"`
	Branch    string `json:"branch,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Lang      string `json:"lang,omitempty"`
	License   string `json:"license,omitempty"`
	FileCount int    `json:"file_count,omitempty"`
	CommitAt  string `json:"commit_at,omitempty"`
	Subject   string `json:"subject,omitempty"`
}

// ManifestPath returns the sidecar path for an output directory.
func ManifestPath(out string) (string, error) {
	abs, err := filepath.Abs(out)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	return abs + ".stativ-manifest.json", nil
}

// LoadManifest reads a manifest. A missing manifest is (nil, nil). A corrupt
// or incompatible manifest returns an error which callers treat as a cache
// miss after warning.
func LoadManifest(path string) (*Manifest, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("corrupt manifest: %w", err)
	}
	if m.Version != ManifestVersion {
		return nil, fmt.Errorf("unsupported manifest version %d (expected %d)", m.Version, ManifestVersion)
	}
	if m.Generator != "stativ" {
		return nil, fmt.Errorf("manifest is not a stativ manifest")
	}
	if m.Entries == nil {
		m.Entries = map[string]Entry{}
	}
	if m.Repos == nil {
		m.Repos = map[string]RepoRecord{}
	}
	return &m, nil
}
