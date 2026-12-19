//go:build ignore

// Cross-build the same loop with a terminal-only public credential prompt.
// This entry point has no workspace loader, shell or SQLite dependency.
package main

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/term"
	"os"
	"os/signal"
	"strings"
)

func terminalAgent() (deepSeek, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return deepSeek{}, errors.New("a private terminal is required")
	}
	fmt.Fprint(os.Stderr, "DeepSeek key (hidden, one public task, up to 8 requests). Press Enter: ")
	b, e := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	defer clear(b)
	if e != nil || len(b) > 256 {
		return deepSeek{}, errSession
	}
	return deepSeek{key: strings.TrimSpace(string(b))}, nil
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if e := agentCLI(ctx, os.Args[1:], terminalAgent, os.Stdout, os.Stderr); e != nil {
		fmt.Fprintln(os.Stderr, "Stopped:", e)
		os.Exit(2)
	}
}
