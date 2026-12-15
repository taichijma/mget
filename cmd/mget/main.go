// Command mget writes Emby/Kodi NFO files and artwork from TMDB metadata.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/0xtaichim/mget/internal/cli"
)

// version is overridden at build time with -ldflags "-X main.version=...".
var version = "0.3.0-dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, os.Args[1:], cli.OSEnv(version))
	stop()
	os.Exit(code)
}
