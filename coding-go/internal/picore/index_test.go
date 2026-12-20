package picore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIndexedLifecycle(t *testing.T) {
	w, dir, _ := fixture(t)
	w.indexed = true
	for i := 0; i < 530; i++ {
		if e := os.WriteFile(filepath.Join(dir, fmt.Sprintf("n%03d.txt", i)), []byte(strings.Repeat("a", 8200)), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if _, _, e := snapshot(dir); e == nil {
		t.Fatal("fixture fits legacy snapshot")
	}
	if e := w.start("", false); e != nil {
		t.Fatal(e)
	}
	if len(w.View) != 0 || len(w.names()) != 531 {
		t.Fatal("eager data")
	}
	ctx := context.Background()
	if s, e := w.local(ctx, "/grep base", true); e != nil || !strings.Contains(s, "x.md:1") {
		t.Fatal(e, s)
	}
	if s, e := w.shell(ctx, w.View, "cat x.md"); e != nil || !strings.Contains(s, "base") {
		t.Fatal(e, s)
	}
	if _, e := w.local(ctx, "/write n002.txt :: hide", true); e == nil {
		t.Fatal("overwrote original")
	}
	if _, e := w.local(ctx, "/edit x.md :: base :: after", true); e == nil {
		t.Fatal("unread edit")
	}
	for _, c := range []string{"/read x.md", "/edit x.md :: base :: after", "/write new.txt :: next"} {
		if _, e := w.local(ctx, c, true); e != nil {
			t.Fatal(c, e)
		}
	}
	if st, e := os.Stat(filepath.Join(w.folder, w.ID+".json")); e != nil || st.Size() > 16384 {
		t.Fatal(st, e)
	}
	if e := w.start(w.ID, false); e != nil || len(w.Base) != 1 || w.View["x.md"] != "after" {
		t.Fatal(e)
	}
	if _, e := w.diff(nil); e != nil {
		t.Fatal(e)
	}
	if _, e := w.apply(); e != nil {
		t.Fatal(e)
	}
	if e := w.start(w.ID, false); e != nil {
		t.Fatal(e)
	}
	if _, e := w.rollback(""); e != nil {
		t.Fatal(e)
	}
	if _, e := w.rollback(w.LastApply); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(filepath.Join(dir, "x.md")); e != nil || string(b) != "base" {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(dir, "new.txt")); !os.IsNotExist(e) {
		t.Fatal("creation not reverted")
	}
}
func TestIndexDrift(t *testing.T) {
	w, dir, _ := fixture(t)
	w.indexed = true
	ctx := context.Background()
	if e := w.start("", false); e != nil {
		t.Fatal(e)
	}
	if _, e := w.local(ctx, "/read x.md", true); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, "x.md"), []byte("user"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := w.local(ctx, "/edit x.md :: base :: after", true); !errors.Is(e, conflict) {
		t.Fatal(e)
	}
	if e := w.start(w.ID, false); !errors.Is(e, conflict) {
		t.Fatal(e)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, _, e := w.index.scan(cancelCtx, dir, new(GoOmissions)); e != context.Canceled {
		t.Fatal(e)
	}
}

func TestIndexedDelta(t *testing.T) {
	w, dir, _ := fixture(t)
	w.indexed = true
	if e := os.WriteFile(filepath.Join(dir, "m_test.go"), []byte("package m"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := w.start("", false); e != nil {
		t.Fatal(e)
	}
	c := sshProfile{Delta: true, Project: w.dir, Base: w.IndexID, Host: "example.org", User: "worker", Port: 22, Directory: "/tmp/check", Python: "/usr/bin/python3", Digest: strings.Repeat("c", 64)}
	if !w.acceptsProfile(c) {
		t.Fatal("pin")
	}
	r := &sshRunner{index: w.index, config: c}
	v := files{"x.md": "base", "new.go": "package m"}
	data, e := r.request(v, fullTest)
	if e != nil || strings.Contains(string(data), "x.md") || !strings.Contains(string(data), "new.go") {
		t.Fatal(e, string(data))
	}
	v["m_test.go"] = "changed"
	if _, e = r.request(v, fullTest); e == nil {
		t.Fatal("test mutation")
	}
	c.Base = strings.Repeat("e", 64)
	if w.acceptsProfile(c) {
		t.Fatal("stale pin")
	}
}
func TestWorkerQueue(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "worker.lock")
	first, e := leaseWorker(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	defer first.Close()
	wait, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancel()
	if f, e := leaseWorker(wait, path); !errors.Is(e, context.DeadlineExceeded) {
		if f != nil {
			f.Close()
		}
		t.Fatal(e)
	}
	first.Close()
	next, e := leaseWorker(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	next.Close()
}
func TestDeltaReceipt(t *testing.T) {
	r := sshRunner{config: sshProfile{Delta: true}}
	raw := []byte("request")
	receipt := "verified " + hash(raw) + "\n"
	for _, v := range []string{"", "verified " + hash(nil) + "\n", receipt[:len(receipt)-1]} {
		if _, e := r.report(raw, 0, []byte(v), nil, fullTest, nil, false); e == nil {
			t.Fatal(v)
		}
	}
	if _, e := r.report(raw, 125, []byte(receipt), nil, fullTest, nil, false); e == nil {
		t.Fatal("worker failed")
	}
	if out, e := r.report(raw, 0, []byte(receipt), nil, "go build .", nil, false); e != nil || !out.Pass {
		t.Fatal(out, e)
	}
}
func TestIndexRechecksChangedBytes(t *testing.T) {
	w, dir, _ := fixture(t)
	w.indexed = true
	ctx := context.Background()
	write := func(n, b string) {
		t.Helper()
		if e := os.WriteFile(filepath.Join(dir, n), []byte(b), 0600); e != nil {
			t.Fatal(e)
		}
	}
	bad := "token=" + string('"') + "synthetic check" + string('"')
	good := strings.Repeat("x", len(bad))
	write("a.txt", good)
	write("b.txt", good)
	if e := w.start("", false); e != nil {
		t.Fatal(e)
	}
	write("a.txt", bad)
	if _, e := w.body("a.txt"); !errors.Is(e, conflict) {
		t.Fatal("changed indexed file escaped", e)
	}
	if e := w.verifyIndex(ctx); !errors.Is(e, conflict) {
		t.Fatal("missing drift", e)
	}
	write("c.txt", bad)
	write("d.txt", "a\x00b")
	var gaps GoOmissions
	m, _, skip, e := w.index.scan(ctx, dir, &gaps)
	if e != nil || skip != 3 || len(m.names) != 2 || m.hashes["b.txt"] != hash([]byte(good)) || m.hashes["x.md"] == "" {
		t.Fatal(e, skip, m)
	}
	write("a.txt", good)
	newer, _, skip, e := m.scan(ctx, dir, new(GoOmissions))
	if e != nil || skip != 2 || newer.hashes["a.txt"] != m.hashes["b.txt"] {
		t.Fatal(e, skip)
	}
}
