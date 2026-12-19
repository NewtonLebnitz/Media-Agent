//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

var bg = context.Background()

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func expect(t *testing.T, v bool) {
	t.Helper()
	if !v {
		t.Fatal("assertion failed")
	}
}
func env(t *testing.T) *store {
	t.Helper()
	d := t.TempDir()
	root, e := os.OpenRoot(d)
	must(t, e)
	t.Cleanup(func() { root.Close() })
	must(t, initialize(root))
	s, e := openStore(root, true)
	must(t, e)
	t.Cleanup(s.close)
	return s
}
func demo(t *testing.T, s *store, kind string) state {
	t.Helper()
	f, _ := example(kind)
	p, e := prepare(bg, s.root, s.project, "", kind, exact{f.old, f.new})
	must(t, e)
	v, e := s.append(p.Run, "", event{Kind: "plan", Plan: &p})
	must(t, e)
	return v
}
func current(t *testing.T, s *store, id string) state {
	t.Helper()
	v, e := s.get(id)
	must(t, e)
	return v
}
func control(t *testing.T, s *store, v state, k string) state {
	t.Helper()
	w, e := s.append(v.ID, "", event{Kind: k})
	must(t, e)
	return w
}
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "__check" {
		if worker(os.Args[2]) != nil {
			os.Exit(2)
		}
		os.Exit(0)
	}
	if len(os.Args) == 5 && os.Args[1] == "__exit-test" {
		root, e := os.OpenRoot(".")
		if e != nil {
			panic(e)
		}
		s, e := openStore(root, true)
		if e != nil {
			panic(e)
		}
		r := newRunner(s)
		r.hook = func(point string) {
			if point == os.Args[4] {
				os.Exit(41)
			}
		}
		s.beforeCommit = func(kind string) { r.hook("txn-" + kind) }
		check := r.check
		r.check = func(ctx context.Context, k string, b []byte) (Evidence, error) {
			r.hook("checking")
			return check(ctx, k, b)
		}
		if e = r.run(bg, os.Args[2], os.Args[3], false); e != nil {
			panic(e)
		}
		os.Exit(1)
	}
	os.Exit(m.Run())
}
func TestProcessExits(t *testing.T) {
	for _, at := range []string{"txn-grant", "after-grant", "txn-intent", "before-create", "after-create", "partial", "after-write", "after-close", "after-sync", "txn-synced", "before-check", "checking", "after-check", "txn-verified", "complete"} {
		t.Run(at, func(t *testing.T) {
			s := env(t)
			v := demo(t, s, clip)
			exe, e := os.Executable()
			must(t, e)
			ctx, cancel := context.WithTimeout(bg, 12*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, "__exit-test", v.ID, v.Head, at)
			cmd.Dir = s.root.Name()
			out, err := cmd.CombinedOutput()
			if err == nil || cmd.ProcessState.ExitCode() != 41 {
				t.Fatalf("expected crash at %s: %v %s", at, err, out)
			}
			path := output(v.ID)
			before, readErr := s.root.ReadFile(path)
			pre, statErr := s.root.Stat(path)
			err = newRunner(s).run(bg, v.ID, "", true)
			after, e := s.root.ReadFile(path)
			switch at {
			case "txn-grant", "after-grant", "txn-intent", "before-create":
				expect(t, err != nil && errors.Is(readErr, os.ErrNotExist) && errors.Is(e, os.ErrNotExist))
			case "after-create", "partial":
				expect(t, err != nil && readErr == nil && e == nil && string(before) == string(after))
			default:
				must(t, err)
				must(t, readErr)
				must(t, statErr)
				must(t, e)
				post, e := s.root.Stat(path)
				must(t, e)
				expect(t, pre.ModTime() == post.ModTime() && string(before) == string(after) && digest(after) == v.Plan.After)
				must(t, newRunner(s).run(bg, v.ID, "", true))
				w := current(t, s, v.ID)
				expect(t, w.Phase == "complete" && w.Seq == 5)
			}
			_, e = s.audit()
			must(t, e)
		})
	}
}
func TestDemo(t *testing.T) {
	for _, k := range []string{clip, overlap} {
		t.Run(k, func(t *testing.T) {
			s := env(t)
			v := demo(t, s, k)
			run := newRunner(s)
			must(t, run.run(bg, v.ID, v.Head, false))
			w := current(t, s, v.ID)
			expect(t, w.Proof.valid(k, w.Plan.After, false))
			expect(t, run.run(bg, v.ID, v.Head, false) != nil)
			n, e := s.audit()
			must(t, e)
			expect(t, n == 1)
			must(t, s.root.WriteFile(output(v.ID), []byte("later edit"), 0600))
			_, err := observe(s.root, w)
			expect(t, err != nil)
			expect(t, run.run(bg, v.ID, "", true) != nil)
		})
	}
}
func TestPauseReauthorize(t *testing.T) {
	s := env(t)
	v := demo(t, s, clip)
	run := newRunner(s)
	for i := 0; i < 6; i++ {
		last := v
		run.hook = func(point string) {
			if point == "after-grant" {
				control(t, s, last, "pause")
			}
		}
		expect(t, run.run(bg, last.ID, last.Head, false) != nil)
		expect(t, run.run(bg, last.ID, last.Head, false) != nil)
		v = current(t, s, last.ID)
		expect(t, v.Paused && v.Epoch == i+1)
		_, err := s.root.Stat(output(v.ID))
		expect(t, errors.Is(err, os.ErrNotExist))
	}
	must(t, newRunner(s).run(bg, v.ID, v.Head, false))
	w := current(t, s, v.ID)
	expect(t, w.Seq > 12 && w.Phase == "complete" && w.Proof != nil)
}
func TestControlWhileVerifying(t *testing.T) {
	for _, kind := range []string{"cancel", "pause"} {
		t.Run(kind, func(t *testing.T) {
			s := env(t)
			v := demo(t, s, clip)
			peer, e := openStore(s.root, true)
			must(t, e)
			defer peer.close()
			run := newRunner(s)
			ready := make(chan bool)
			run.check = func(ctx context.Context, k string, b []byte) (Evidence, error) {
				close(ready)
				<-ctx.Done()
				return Evidence{}, ctx.Err()
			}
			ctx, cancel := context.WithTimeout(bg, 4*time.Second)
			defer cancel()
			ch := make(chan error, 1)
			go func() { ch <- run.run(ctx, v.ID, v.Head, false) }()
			select {
			case <-ready:
			case err := <-ch:
				t.Fatal(err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			now := time.Now()
			control(t, peer, v, kind)
			select {
			case err := <-ch:
				expect(t, err != nil)
			case <-ctx.Done():
				t.Fatal("revocation not delivered")
			}
			t.Logf("control acknowledged and check stopped in %v", time.Since(now))
			w := current(t, s, v.ID)
			expect(t, w.Phase == "synced" && w.Proof == nil)
			err := newRunner(s).run(bg, v.ID, "", true)
			if kind == "cancel" {
				expect(t, w.Cancelled && err != nil)
			} else {
				must(t, err)
			}
		})
	}
}
func TestExclusiveWorker(t *testing.T) {
	s := env(t)
	unlock, err := s.acquire()
	must(t, err)
	defer unlock()
	peer, err := openStore(s.root, true)
	must(t, err)
	defer peer.close()
	duplicate, e := peer.acquire()
	if e == nil {
		duplicate()
		t.Fatal("two executors")
	}
}
func TestSyncFailure(t *testing.T) {
	for _, why := range []syscall.Errno{syscall.EIO, syscall.ENOSPC} {
		t.Run(fmt.Sprint(why), func(t *testing.T) {
			s := env(t)
			v := demo(t, s, overlap)
			run := newRunner(s)
			count := 0
			run.syncFile = func(f *os.File) error { count++; return why }
			expect(t, errors.Is(run.run(bg, v.ID, v.Head, false), why))
			expect(t, errors.Is(run.run(bg, v.ID, "", true), why))
			expect(t, count == 2 && current(t, s, v.ID).Phase == "pending")
			expect(t, current(t, s, v.ID).HadSyncFailure)
			must(t, newRunner(s).run(bg, v.ID, "", true))
			expect(t, current(t, s, v.ID).HadSyncFailure)
		})
	}
}
func TestMissingOrInvalidLedger(t *testing.T) {
	for _, mode := range []string{"missing", "empty", "damaged", "short"} {
		t.Run(mode, func(t *testing.T) {
			s := env(t)
			s.close()
			name := filepath.Join(s.root.Name(), dbName)
			var b []byte
			if mode == "missing" {
				must(t, os.Rename(name, name+".held"))
			} else {
				if mode == "damaged" {
					b = []byte(strings.Repeat("X", 400))
				}
				if mode == "short" {
					old, e := os.ReadFile(name)
					must(t, e)
					b = old[:136]
				}
				must(t, os.WriteFile(name, b, 0600))
			}
			_, e := openStore(s.root, false)
			expect(t, e != nil)
			a, e := os.ReadFile(name)
			if mode == "missing" {
				expect(t, errors.Is(e, os.ErrNotExist))
			} else {
				must(t, e)
				expect(t, string(a) == string(b))
			}
		})
	}
}
