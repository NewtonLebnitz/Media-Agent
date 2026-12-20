//go:build ignore

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"golang.org/x/term"
)

func privateReviewTerminal() (deepSeek, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return deepSeek{}, errors.New("terminal required")
	}
	fmt.Fprint(os.Stderr, "DeepSeek key (hidden, selected Git snapshot, up to 8 requests). Press Enter: ")
	b, e := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	defer clear(b)
	if e != nil || len(b) > 256 {
		return deepSeek{}, errReviewState
	}
	return deepSeek{key: strings.TrimSpace(string(b))}, nil
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if e := reviewCLI(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, privateReviewTerminal); e != nil {
		fmt.Fprintln(os.Stderr, "Stopped:", e)
		os.Exit(2)
	}
}
