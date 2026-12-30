package git

import "testing"

func FuzzParsePatch(f *testing.F) {
	f.Add([]byte("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-x\n+y\n"))
	f.Add([]byte("diff --git \"a/\\303\\274\" \"b/\\303\\274\"\nBinary files a/x and b/x differ\n"))
	f.Add([]byte("diff --git a/x b/x\nrename from x\nrename to y\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		files := ParsePatch(string(data))
		for _, fl := range files {
			if fl.OldPath < "" {
				t.Errorf("unreachable")
			}
			for _, h := range fl.Hunks {
				for _, l := range h.Lines {
					if l.Kind != ' ' && l.Kind != '+' && l.Kind != '-' {
						t.Errorf("unexpected diff line kind %q", l.Kind)
					}
				}
			}
		}
	})
}

func FuzzParseHunkHeader(f *testing.F) {
	f.Add("@@ -1,2 +3,4 @@")
	f.Add("@@ -0,0 +1 @@")
	f.Add("not a hunk")
	f.Fuzz(func(t *testing.T, header string) {
		os, oc, ns, nc, ok := ParseHunkHeader(header)
		if ok && (os < 0 || oc < 0 || ns < 0 || nc < 0) {
			t.Errorf("negative range: %d %d %d %d", os, oc, ns, nc)
		}
	})
}

func FuzzUnquoteGitPath(f *testing.F) {
	f.Add(`"a\tb"`)
	f.Add(`"\303\274"`)
	f.Add(`unterminated`)
	f.Fuzz(func(t *testing.T, s string) {
		_, _ = UnquoteGitPath(s)
	})
}

func FuzzCountLinesAndBinary(f *testing.F) {
	f.Add([]byte("a\nb"))
	f.Add([]byte{0, 1, 2})
	f.Fuzz(func(t *testing.T, data []byte) {
		if n := CountLines(data); n < 0 {
			t.Errorf("negative line count")
		}
		_ = IsBinary(data)
	})
}

func FuzzDetectSPDX(f *testing.F) {
	f.Add("MIT License")
	f.Add("GNU GENERAL PUBLIC LICENSE Version 3")
	f.Fuzz(func(t *testing.T, text string) {
		_ = DetectSPDX(text)
	})
}
