package paths

import (
	"strings"
	"testing"
)

func TestNormalizeBase(t *testing.T) {
	cases := []struct {
		in, want string
		bad      bool
	}{
		{"", "", false},
		{"/", "", false},
		{"code", "/code", false},
		{"code/", "/code", false},
		{"/a/b/", "/a/b", false},
		{"//evil", "", true},
		{"/a//b", "", true},
		{"/a/../b", "", true},
		{"/a?b", "", true},
		{"/a#b", "", true},
		{"/a b", "", true},
	}
	for _, c := range cases {
		got, err := NormalizeBase(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("NormalizeBase(%q) = %q, want error", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("NormalizeBase(%q): %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("NormalizeBase(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSegment(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"hello world.txt", "hello world.txt"},
		{"ünïcode-日本-😀.md", "ünïcode-日本-😀.md"},
		{"hat#plus+bracket[1].txt", "hat#plus+bracket[1].txt"},
		{"quote's\"name", "quote's%22name"},
		{"tab\tname", "tab%09name"},
		{"line\nname", "line%0Aname"},
		{"percent%20name", "percent%2520name"},
		{"trailing.", "trailing%2E"},
		{"trailing ", "trailing%20"},
		{"CON", "CON%00"},
		{"con.txt", "con.txt%00"},
		{"aux", "aux%00"},
		{"a:b", "a%3Ab"},
		{"a\\b", "a%5Cb"},
		{"a/b", "a%2Fb"},
	}
	for _, c := range cases {
		got, err := Segment(c.in)
		if err != nil {
			t.Errorf("Segment(%q): %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("Segment(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	for _, bad := range []string{"", ".", ".."} {
		if _, err := Segment(bad); err == nil {
			t.Errorf("Segment(%q) succeeded, want error", bad)
		}
	}
	if _, err := Segment(strings.Repeat("a", 241)); err == nil {
		t.Error("Segment(long) succeeded, want error")
	}
}

func TestSegmentInjectivityAndInvalidUTF8(t *testing.T) {
	names := []string{"a", "a.", "a%2E", "a%252E", "CON", "CON%00", "?", "%3F", "%253F", "foo bar", "foo%20bar"}
	seen := map[string]string{}
	for _, n := range names {
		got, err := Segment(n)
		if err != nil {
			t.Fatal(err)
		}
		if prev, ok := seen[got]; ok {
			t.Errorf("collision: %q and %q both map to %q", prev, n, got)
		}
		seen[got] = n
	}
	got, err := Segment("bad\xffname")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "%FF") {
		t.Errorf("invalid UTF-8 not escaped: %q", got)
	}
}

func TestMapPathAndRef(t *testing.T) {
	got, err := MapPath("dir/hello world.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got != "dir/hello world.txt" {
		t.Errorf("MapPath = %q", got)
	}
	if _, err := MapPath("/abs"); err == nil {
		t.Error("absolute path accepted")
	}
	if _, err := MapPath("a//b"); err == nil {
		t.Error("empty component accepted")
	}
	if _, err := MapPath("../x"); err == nil {
		t.Error(".. accepted")
	}
	ref, err := MapRef("feature/ünicode")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ref, "/") {
		t.Errorf("MapRef left slash: %q", ref)
	}
	if ref != "feature%2Fünicode" {
		t.Errorf("MapRef = %q", ref)
	}
}

func TestEscapeMappedPath(t *testing.T) {
	m, err := MapPath("hello world/hat#plus+bracket[1].txt")
	if err != nil {
		t.Fatal(err)
	}
	esc := EscapeMappedPath(m)
	if strings.Contains(esc, " ") || strings.Contains(esc, "#") {
		t.Errorf("URL not escaped: %q", esc)
	}
	if !strings.Contains(esc, "hello%20world") {
		t.Errorf("space not escaped: %q", esc)
	}
	// A mapped name containing literal % must be escaped to %25 so a server
	// decoding once lands back on the mapped filesystem component.
	tricky, _ := MapPath("tab\tname.txt")
	if got := EscapeMappedPath(tricky); !strings.Contains(got, "%2509") {
		t.Errorf("mapped percent not escaped: %q", got)
	}
}

func TestSitePrefix(t *testing.T) {
	s, err := NewSite("/code/")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Prefix("/repo/"); got != "/code/repo/" {
		t.Errorf("Prefix = %q", got)
	}
	if got := s.Prefix("/"); got != "/code/" {
		t.Errorf("Prefix root = %q", got)
	}
	if got := s.URL("https://example.com", "/repo/"); got != "https://example.com/code/repo/" {
		t.Errorf("URL = %q", got)
	}
}
