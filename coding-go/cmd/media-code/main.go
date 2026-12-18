// Standalone terminal, without the Linux-only SQLite runtime.
package main

import (
	"context"
	"fmt"
	"media-agent/coding/internal/picore"
	"os"
	"os/signal"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := picore.Run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Stopped:", err)
		os.Exit(2)
	}
}
