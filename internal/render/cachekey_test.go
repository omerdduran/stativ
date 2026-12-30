package render

import (
	"testing"
	"testing/fstest"
)

func TestFingerprintTemplatesAutomatic(t *testing.T) {
	fs1 := fstest.MapFS{
		"templates/a.html": &fstest.MapFile{Data: []byte("<p>one</p>")},
		"templates/b.html": &fstest.MapFile{Data: []byte("<p>two</p>")},
	}
	fs2 := fstest.MapFS{
		"templates/a.html": &fstest.MapFile{Data: []byte("<p>ONE</p>")},
		"templates/b.html": &fstest.MapFile{Data: []byte("<p>two</p>")},
	}
	// Equivalent file system with different iteration order must hash equally.
	fs3 := fstest.MapFS{
		"templates/b.html": &fstest.MapFile{Data: []byte("<p>two</p>")},
		"templates/a.html": &fstest.MapFile{Data: []byte("<p>one</p>")},
	}
	f1, err := fingerprintTemplates(fs1)
	if err != nil {
		t.Fatal(err)
	}
	f3, err := fingerprintTemplates(fs3)
	if err != nil {
		t.Fatal(err)
	}
	f2, err := fingerprintTemplates(fs2)
	if err != nil {
		t.Fatal(err)
	}
	if f1 != f3 {
		t.Error("template fingerprint is not deterministic")
	}
	if f1 == f2 {
		t.Error("changed template content did not change fingerprint")
	}
	if _, err := fingerprintTemplates(fstest.MapFS{}); err == nil {
		t.Error("missing templates directory did not error")
	}
}

func TestRendererFingerprintsAndKeys(t *testing.T) {
	opts := Options{Site: "Code", GeneratedAt: testTime(), RenderVersion: SchemaVersion}
	r1, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	if r1.TemplateFingerprint() == "" || r1.AssetsFingerprint() == "" || r1.GlobalKey() == "" {
		t.Error("renderer fingerprints must not be empty")
	}
	if r1.renderSchemaKey() == "" || !contains(r1.renderSchemaKey(), r1.TemplateFingerprint()) {
		t.Error("render schema key must include template fingerprint")
	}
	// Custom CSS changes asset/config fingerprints but not the page HTML key
	// inputs unless the presence of custom CSS changes.
	opts2 := opts
	opts2.CustomCSS = []byte("body{color:red}")
	r2, err := New(opts2)
	if err != nil {
		t.Fatal(err)
	}
	if r2.AssetsFingerprint() == r1.AssetsFingerprint() {
		t.Error("custom CSS content did not change asset fingerprint")
	}
	if r2.GlobalKey() == r1.GlobalKey() {
		t.Error("custom CSS presence did not change config fingerprint")
	}
	// Custom CSS presence changes PageMeta.HasCustomCSS, which changes the
	// hash of views that embed it; custom CSS content alone does not change
	// HTML when the link markup is identical.
	v1 := struct{ HasCustomCSS bool }{false}
	v2 := struct{ HasCustomCSS bool }{true}
	if r1.viewKey("test", v1) == r2.viewKey("test", v2) {
		t.Error("different custom CSS presence should change view key")
	}
	// Typed keys are unambiguous for delimiter-containing values.
	ka := fingerprint([]string{"a:b", "c"})
	kb := fingerprint([]string{"a", "b:c"})
	if ka == kb {
		t.Error("ambiguous concatenated key collision")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
