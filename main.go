package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/omerdduran/stativ/internal/build"
	"github.com/omerdduran/stativ/internal/cli"
)

// Build-time metadata; set with -ldflags "-X main.version=...".
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), cli.InterruptSignals()...)
	defer stop()
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, build.VersionInfo{
		Version: version, Commit: commit, Date: date,
	})
	os.Exit(code)
}
