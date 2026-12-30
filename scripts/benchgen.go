//go:build ignore

// benchgen creates deterministic synthetic working trees for scripts/bench.sh.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	dir := flag.String("dir", "", "target directory")
	files := flag.Int("files", 0, "number of source files")
	dirs := flag.Int("dirs", 20, "spread files over this many directories")
	depth := flag.Int("depth", 0, "if >0, nest files this deep instead of flat dirs")
	binaryMB := flag.Int("binary-mb", 0, "add a binary file of this size")
	sourceMB := flag.Int("source-mb", 0, "add a large Go source file of this size")
	withReadme := flag.Bool("readme", true, "create README.md")
	flag.Parse()
	if *dir == "" {
		fmt.Fprintln(os.Stderr, "missing -dir")
		os.Exit(2)
	}
	must := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	must(os.MkdirAll(*dir, 0o755))
	if *withReadme {
		must(os.WriteFile(filepath.Join(*dir, "README.md"), []byte("# Synthetic benchmark repository\n\nGenerated for benchmarking.\n"), 0o644))
	}
	for i := 0; i < *files; i++ {
		var rel string
		if *depth > 0 {
			p := ""
			for d := 0; d < *depth; d++ {
				p = filepath.Join(p, fmt.Sprintf("d%02d", d))
			}
			rel = filepath.Join(p, fmt.Sprintf("file%05d.go", i))
		} else {
			rel = filepath.Join(fmt.Sprintf("dir%02d", i%*dirs), fmt.Sprintf("file%05d.go", i))
		}
		full := filepath.Join(*dir, rel)
		must(os.MkdirAll(filepath.Dir(full), 0o755))
		body := fmt.Sprintf("package main\n\n// synthetic file %d\nfunc F%d() int {\n\treturn %d\n}\n", i, i, i)
		must(os.WriteFile(full, []byte(body), 0o644))
	}
	if *binaryMB > 0 {
		b := make([]byte, *binaryMB*1024*1024)
		for i := range b {
			b[i] = byte(i % 251)
		}
		b[0] = 0
		must(os.WriteFile(filepath.Join(*dir, "assets.bin"), b, 0o644))
	}
	if *sourceMB > 0 {
		var b []byte
		b = append(b, "package main\n\n"...)
		line := "var x = \"synthetic large source line for preview limit testing\"\n"
		for len(b) < *sourceMB*1024*1024 {
			b = append(b, line...)
		}
		must(os.WriteFile(filepath.Join(*dir, "large_source.go"), b, 0o644))
	}
	for i := 0; i < *files; i++ {
		_ = i
	}
}
