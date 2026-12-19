//go:build linux

package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestKeepRoomForReceipts(t *testing.T) {
	// A crash may repeat grants without adding a pause. Leave space for intent,
	// one failure receipt, sync and proof even after the last permitted grant.
	for _, limit := range []int{64, maxEvents} {
		for _, remaining := range []int{0, 1, 2, 3, 4, 5, 6} {
			for _, kind := range []string{"pause", "continue", "grant", "cancel", "verified"} {
				want := remaining >= 1
				switch kind {
				case "grant":
					want = remaining >= 5
				case "pause", "continue":
					want = remaining >= 6
				}
				expect(t, hasRoom(limit-remaining, limit, kind) == want)
			}
		}
	}
}
func TestReplayAfterResolve(t *testing.T) {
	s := env(t)
	v := startSample(t, s)
	var previous []byte
	first := wireFunc(func(ctx context.Context, r turnRequest) ([]byte, error) {
		previous, _ = scripted{}.Next(ctx, r)
		return nil, context.DeadlineExceeded
	})
	expect(t, drive(bg, s, v.ID, v.Head, first) != nil)
	w := current(t, s, v.ID)
	must(t, resolve(s, w.ID, w.Head))
	w = current(t, s, v.ID)
	replay := wireFunc(func(context.Context, turnRequest) ([]byte, error) { return previous, nil })
	expect(t, drive(bg, s, w.ID, w.Head, replay) != nil)
	w = current(t, s, v.ID)
	expect(t, w.Loop.Calls == 2 && w.Loop.Abandoned == 1 && len(w.Loop.Trace) == 0)
}
func TestStopWithNoHistory(t *testing.T) {
	s := env(t)
	_, e := s.db.Exec("PRAGMA query_only=ON")
	must(t, e)
	_, e = beginLoop(s, "frame-index", []string{"absent.go"})
	expect(t, e != nil)
	must(t, s.root.WriteFile("a.go", []byte(brokenFrame), 0600))
	_, e = beginLoop(s, "frame-index", []string{"a.go"})
	expect(t, e != nil)
	_, e = s.db.Exec("PRAGMA query_only=OFF")
	must(t, e)
	n, e := s.audit()
	must(t, e)
	expect(t, n == 0)
}
func TestNoDirectoryScan(t *testing.T) {
	s := env(t)
	// A file outside the explicit scope cannot block a valid request.
	must(t, s.root.WriteFile("unlisted.go", []byte(strings.Repeat("!", maxBytes+1)), 0600))
	v := startSample(t, s)
	end := turn(t, s, v)
	expect(t, len(end.Loop.Inputs) == 1 && end.Loop.Lines[0] == 2)
	_, e := beginLoop(s, "frame-index", []string{"unlisted.go"})
	expect(t, e != nil)
	_, e = s.root.Stat(output(v.ID))
	expect(t, errors.Is(e, os.ErrNotExist))
}
func TestNoHiddenTarget(t *testing.T) {
	for _, body := range []string{"//line x.go:63\n", "// 模拟\n"} {
		pos, err := locate([]byte(body+brokenFrame), "ms / 1000 * 25")
		must(t, err)
		expect(t, pos == 3)
	}
}
