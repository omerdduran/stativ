package render

import (
	"strings"
	"testing"

	"github.com/omerdduran/stativ/internal/git"
)

func FuzzMarkdownRender(f *testing.F) {
	f.Add("# Hi\n\n[a](b.md#x) ![i](i.png)\n")
	f.Add("[x](javascript:alert(1))\n\n<script>alert(1)</script>\n")
	f.Add("| a | b |\n|---|---|\n| 1 | 2 |\n")
	tree := &git.Tree{
		Files: map[string]git.TreeEntry{
			"b.md":  {Path: "b.md", Type: "blob", Mode: "100644"},
			"i.png": {Path: "i.png", Type: "blob", Mode: "100644"},
		},
		Dirs: map[string][]git.TreeEntry{"": {}},
	}
	u := URLs{}
	f.Fuzz(func(t *testing.T, src string) {
		out, err := renderMarkdown(src, tree, "repo", "main", "README.md", u, true, false)
		if err != nil {
			return
		}
		low := strings.ToLower(out)
		if strings.Contains(low, `href="javascript:`) || strings.Contains(low, `src="javascript:`) ||
			strings.Contains(low, `href="data:`) || strings.Contains(low, `src="data:`) ||
			strings.Contains(low, `href="vbscript:`) || strings.Contains(low, `src="vbscript:`) {
			t.Errorf("unsafe URL survived markdown render: %s", out)
		}
		if strings.Contains(low, "<script>") {
			t.Errorf("raw script survived: %s", out)
		}
	})
}

func FuzzHighlightFile(f *testing.F) {
	f.Add("main.go", "package main\nfunc main() {}\n")
	f.Add("", "")
	f.Add("x.txt", "<script>\x00\xff\n")
	f.Fuzz(func(t *testing.T, name, src string) {
		out := HighlightFile(name, "", src, true)
		if strings.Contains(out, "<script>") {
			t.Errorf("unescaped script in highlight output")
		}
	})
}

func FuzzSegmentInputs(f *testing.F) {
	f.Add("hello world.txt")
	f.Add("ünïcode")
	f.Add("CON")
	f.Fuzz(func(t *testing.T, name string) {
		_ = mapSeg(name)
		u := URLs{}
		_, _ = u.Blob("repo", "main", name)
	})
}
