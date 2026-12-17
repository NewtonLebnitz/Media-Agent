//go:build linux

package main

import (
	"context"

	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

const brokenFrame = "package timeline\nfunc Frame(ms int) int {return ms / 1000 * 25}\n"

func startSample(t *testing.T, s *store) state {
	t.Helper()
	must(t, s.root.WriteFile("frame.go", []byte(brokenFrame), 0600))
	v, e := beginLoop(s, "frame-index", []string{"frame.go"})
	must(t, e)
	return v
}
func turn(t *testing.T, s *store, v state) state {
	t.Helper()
	must(t, drive(bg, s, v.ID, v.Head, scripted{}))
	return current(t, s, v.ID)
}
func TestLoopReview(t *testing.T) {
	s := env(t)
	v := startSample(t, s)
	expect(t, v.Seq == 1 && v.Loop.Calls == 0)
	wait := turn(t, s, v)
	expect(t, wait.Phase == "asking" && wait.Loop.Pending == "" && wait.Loop.Calls == 3)
	_, e := answer(s, wait.ID, v.Head, "1")
	expect(t, e != nil)
	choice, e := answer(s, wait.ID, wait.Head, "1")
	must(t, e)
	ready := turn(t, s, choice)
	expect(t, ready.Phase == "ready" && ready.Loop.Calls == 5)
	_, e = s.root.Stat(output(v.ID))
	expect(t, errors.Is(e, os.ErrNotExist))
	expect(t, newRunner(s).run(bg, v.ID, v.Head, false) != nil)
	must(t, newRunner(s).run(bg, v.ID, ready.Head, false))
	src, e := s.root.ReadFile("frame.go")
	must(t, e)
	expect(t, string(src) == brokenFrame)
	b, e := s.root.ReadFile(output(v.ID))
	must(t, e)
	expect(t, string(b) == strings.Replace(brokenFrame, "ms / 1000 * 25", "ms * 25 / 1000", 1))
	o, e := observe(s.root, current(t, s, v.ID))
	must(t, e)
	expect(t, o.Outcome == "syntax-only" && !o.BehaviorVerified)
}
func TestControllerDuringFirstRequest(t *testing.T) {
	for _, action := range []string{"pause", "cancel"} {
		t.Run(action, func(t *testing.T) {
			s := env(t)
			v := startSample(t, s)
			peer, e := openStore(s.root, true)
			must(t, e)
			defer peer.close()
			ctx, cancel := context.WithTimeout(bg, 4*time.Second)
			defer cancel()
			seen := make(chan struct{})
			done := make(chan error, 1)
			provider := wireFunc(func(ctx context.Context, r turnRequest) ([]byte, error) {
				close(seen)
				<-ctx.Done()
				return scripted{}.Next(context.Background(), r)
			})
			go func() { done <- drive(ctx, s, v.ID, v.Head, provider) }()
			select {
			case <-seen:
			case e := <-done:
				t.Fatal(e)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			mid := current(t, peer, v.ID)
			expect(t, mid.Loop.Pending != "" && mid.Loop.Calls == 1)
			control(t, peer, mid, action)
			select {
			case e = <-done:
				expect(t, e != nil)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			after := current(t, s, v.ID)
			expect(t, len(after.Loop.Trace) == 0 && (after.Cancelled || after.Paused))
			_, e = s.root.Stat(output(v.ID))
			expect(t, errors.Is(e, os.ErrNotExist))
		})
	}
}

type wireFunc func(context.Context, turnRequest) ([]byte, error)

func (f wireFunc) Next(ctx context.Context, r turnRequest) ([]byte, error) { return f(ctx, r) }
