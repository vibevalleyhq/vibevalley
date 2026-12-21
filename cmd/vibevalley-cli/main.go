// Command vibevalley-cli is the lightweight pure-Go CLI binary for VibeValley
// (zero GPU/UI/storesql dependencies; CGO_ENABLED=0).
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"vibevalley.dev/vibevalley/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(cli.Run(ctx, os.Args[1:], cli.DefaultRunOptions()))
}
