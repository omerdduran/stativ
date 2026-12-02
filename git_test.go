package main

import "testing"

func TestPageURL(t *testing.T) {
	cases := []struct {
		repo, kind, ref, p, want string
	}{
		{"demo", "root", "", "", "/demo/"},
		{"demo", "log", "", "", "/demo/log/"},
		{"demo", "commit", "", "abc123", "/demo/commit/abc123/"},
		{"demo", "tree", "main", "src", "/demo/tree/main/src/"},
		{"demo", "blob", "main", "src/main.go", "/demo/blob/main/src/main.go/"},
		{"demo", "raw", "main", "src/main.go", "/demo/raw/main/src/main.go"},
		{"demo", "tree", "main", "", "/demo/tree/main/"},
	}
	for _, c := range cases {
		if got := pageURL(c.repo, c.kind, c.ref, c.p); got != c.want {
			t.Errorf("pageURL(%q,%q,%q,%q) = %q, want %q", c.repo, c.kind, c.ref, c.p, got, c.want)
		}
	}
}

func TestSpdxOf(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"mit", "MIT License\n\nPermission is hereby granted, free of charge, ...", "MIT"},
		{"mit clause only", "Permission is hereby granted, free of charge, to any person", "MIT"},
		{"agpl", "GNU AFFERO GENERAL PUBLIC LICENSE\nVersion 3", "AGPL-3.0"},
		{"gpl3", "GNU GENERAL PUBLIC LICENSE\nVersion 3, 29 June 2007", "GPL-3.0"},
		{"gpl2", "GNU GENERAL PUBLIC LICENSE\nVersion 2, June 1991", "GPL-2.0"},
		{"apache", "Apache License\nVersion 2.0, January 2004", "Apache-2.0"},
		{"cc", "Creative Commons Attribution-NonCommercial 4.0 International", "CC BY-NC 4.0"},
		{"unknown", "All rights reserved.", ""},
	}
	for _, c := range cases {
		if got := spdxOf(c.text); got != c.want {
			t.Errorf("%s: spdxOf = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParseHunkStart(t *testing.T) {
	old, new := parseHunkStart("@@ -15,8 +17,9 @@ func runBasicComparison() {")
	if old != 15 || new != 17 {
		t.Fatalf("parseHunkStart = %d,%d, want 15,17", old, new)
	}
}

func TestParsePatch(t *testing.T) {
	patch := `diff --git a/a.txt b/a.txt
new file mode 100644
--- /dev/null
+++ b/a.txt
@@ -0,0 +1,2 @@
+hello
+world
diff --git a/run.sh b/run.sh
old mode 100644
new mode 100755
diff --git a/b.go b/b.go
--- a/b.go
+++ b/b.go
@@ -1,2 +1,2 @@
 package main
-x
+y
`
	files := parsePatch(patch)
	if len(files) != 3 {
		t.Fatalf("parsed %d files, want 3", len(files))
	}

	a := files[0]
	if a.Status != "added" || a.Adds != 2 || a.Dels != 0 {
		t.Errorf("a.txt: status=%q adds=%d dels=%d", a.Status, a.Adds, a.Dels)
	}
	if a.Hunks[0].Lines[0].Kind != '+' || a.Hunks[0].Lines[0].New != 1 {
		t.Errorf("a.txt first line: %+v", a.Hunks[0].Lines[0])
	}

	run := files[1]
	if run.OldMode != "100644" || run.NewMode != "100755" || len(run.Hunks) != 0 {
		t.Errorf("run.sh: %+v", run)
	}

	b := files[2]
	if b.Adds != 1 || b.Dels != 1 || len(b.Hunks) != 1 {
		t.Errorf("b.go: adds=%d dels=%d hunks=%d", b.Adds, b.Dels, len(b.Hunks))
	}
	lines := b.Hunks[0].Lines
	if lines[0].Old != 1 || lines[0].New != 1 {
		t.Errorf("context line numbers = %d,%d, want 1,1", lines[0].Old, lines[0].New)
	}
	if lines[1].Kind != '-' || lines[1].Old != 2 || lines[1].New != 0 {
		t.Errorf("deleted line = %+v", lines[1])
	}
	if lines[2].Kind != '+' || lines[2].New != 2 || lines[2].Old != 0 {
		t.Errorf("added line = %+v", lines[2])
	}
}

func TestURLBase(t *testing.T) {
	old := urlBase
	defer func() { urlBase = old }()

	urlBase = normalizeBase("code/")
	if got := pageURL("demo", "root", "", ""); got != "/code/demo/" {
		t.Errorf("root URL = %q, want /code/demo/", got)
	}
	if got := pageURL("demo", "raw", "main", "a.txt"); got != "/code/demo/raw/main/a.txt" {
		t.Errorf("raw URL = %q", got)
	}
	if got := withBase("/"); got != "/code/" {
		t.Errorf("withBase(/) = %q", got)
	}

	urlBase = normalizeBase("")
	if got := pageURL("demo", "log", "", ""); got != "/demo/log/" {
		t.Errorf("unprefixed URL = %q", got)
	}
}
