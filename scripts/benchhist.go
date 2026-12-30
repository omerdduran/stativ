//go:build ignore

// benchhist writes a deterministic git fast-import stream containing many
// files and commits. It is used by scripts/bench.sh for history benchmarks.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
)

func main() {
	files := flag.Int("files", 500, "number of files in the first commit")
	commits := flag.Int("commits", 5000, "total number of commits")
	readme := flag.Bool("readme", false, "include README.md in the first commit")
	flag.Parse()
	if *files < 1 || *commits < 1 {
		fmt.Fprintln(os.Stderr, "files and commits must be positive")
		os.Exit(2)
	}
	w := bufio.NewWriterSize(os.Stdout, 256*1024)
	defer w.Flush()
	writeData := func(s string) {
		fmt.Fprintf(w, "data %d\n%s", len(s), s)
		if len(s) == 0 || s[len(s)-1] != '\n' {
			w.WriteByte('\n')
		}
	}
	const base int64 = 1704164645
	fmt.Fprintln(w, "commit refs/heads/main")
	fmt.Fprintln(w, "mark :1")
	fmt.Fprintf(w, "author Bench Author <bench@example.invalid> %d +0000\n", base)
	fmt.Fprintf(w, "committer Bench Author <bench@example.invalid> %d +0000\n", base)
	writeData("initial commit\n")
	for i := 0; i < *files; i++ {
		name := fmt.Sprintf("dir%02d/file%05d.go", i%20, i)
		body := fmt.Sprintf("package main\n\n// file %d\nfunc F%d() int { return %d }\n", i, i, i)
		fmt.Fprintf(w, "M 100644 inline %s\n", name)
		writeData(body)
	}
	if *readme {
		fmt.Fprintln(w, "M 100644 inline README.md")
		writeData("# Synthetic benchmark repository\n\nGenerated with fast-import.\n")
	}
	last := 1
	for c := 2; c <= *commits; c++ {
		fmt.Fprintln(w, "commit refs/heads/main")
		fmt.Fprintf(w, "mark :%d\n", c)
		ts := base + int64(c)
		fmt.Fprintf(w, "author Bench Author <bench@example.invalid> %d +0000\n", ts)
		fmt.Fprintf(w, "committer Bench Author <bench@example.invalid> %d +0000\n", ts)
		writeData(fmt.Sprintf("history commit %d\n", c))
		fmt.Fprintf(w, "from :%d\n", last)
		name := "dir00/file00000.go"
		fmt.Fprintf(w, "M 100644 inline %s\n", name)
		writeData(fmt.Sprintf("package main\n\n// change %d\nfunc F0() int { return %d }\n", c, c))
		last = c
	}
}
