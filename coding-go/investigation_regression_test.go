//go:build linux

package main

import (
	"context"
	"fmt"
	"os"
	"syscall"
	"testing"
	"time"
)

func localFiles(t *testing.T, s *store, n int) state {
	t.Helper()
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("local%d.go", i)
		must(t, s.root.WriteFile(names[i], []byte(brokenFrame), 0600))
	}
	v, e := startInvestigation(s, "inspect", names, false)
	must(t, e)
	return v
}

func TestRejectedLocalAction(t *testing.T) {
	s := env(t)
	v := localFiles(t, s, 8)
	for i := range 3 {
		must(t, researchTurn(bg, s, v.ID, v.Head, &readAction{Name: "search_text", Query: fmt.Sprint(i)}, nil, ""))
		v = current(t, s, v.ID)
	}
	expect(t, v.Research.Tools == 24 && v.Research.Calls == 3)
	expect(t, researchTurn(bg, s, v.ID, v.Head, &readAction{Name: "search_text", Query: "extra"}, nil, "") != nil)
	peer, e := openStore(s.root, true)
	must(t, e)
	defer peer.close()
	after := current(t, peer, v.ID)
	t.Logf("rejected search: tools=%d calls=%d pending=%t head_changed=%t", after.Research.Tools, after.Research.Calls, after.Research.Pending != "", after.Head != v.Head)
	expect(t, after.Head == v.Head && after.Seq == v.Seq && after.Research.Pending == "" && after.Research.Calls == 3 && after.Research.Tools == 24)
	must(t, researchTurn(bg, peer, v.ID, v.Head, &readAction{Name: "read_file", File: 1, Start: 1, Count: 1}, nil, ""))
}

func TestReplyDoesNotBlockWorkspace(t *testing.T) {
	s := env(t)
	v := localFiles(t, s, 1)
	must(t, researchTurn(bg, s, v.ID, v.Head, &readAction{Name: "ask_user", Text: "Which unit?"}, nil, ""))
	v = current(t, s, v.ID)
	peer, e := openStore(s.root, true)
	must(t, e)
	defer peer.close()
	r, w, e := os.Pipe()
	must(t, e)
	defer r.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old }()
	_, e = w.WriteString("seconds")
	must(t, e)
	fd := int(r.Fd())
	done := make(chan error, 1)
	go func() { done <- researchCLI(bg, s, "reply", []string{v.ID, v.Head}) }()
	// The reader consumed our bytes but cannot see EOF until we close the writer.
	defer func() {
		w.Close()
		if <-done == nil {
			t.Error("accepted obsolete reply")
		}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var fds syscall.FdSet
		fds.Bits[fd/64] |= 1 << uint(fd%64)
		n, e := syscall.Select(fd+1, &fds, nil, nil, &syscall.Timeval{})
		if e == syscall.EINTR {
			continue
		}
		must(t, e)
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("reader never consumed input")
		}
		time.Sleep(time.Millisecond)
	}
	_, other := startInvestigation(peer, "another question", []string{"local0.go"}, false)
	t.Logf("second task during reply: %v", other)
	control(t, peer, v, "cancel")
	must(t, other)
}
func TestLocalAtomicity(t *testing.T) {
	s := env(t)
	v := localFiles(t, s, 6)
	step := func(a readAction) error { return researchTurn(bg, s, v.ID, v.Head, &a, nil, "") }
	expect(t, step(readAction{Name: "read_file", File: 1, Start: 500, Count: 1}) != nil)
	_, e := s.db.Exec("CREATE TRIGGER refuse_second BEFORE INSERT ON events WHEN NEW.seq=3 BEGIN SELECT RAISE(ABORT,'full'); END")
	must(t, e)
	expect(t, step(readAction{Name: "list_files"}) != nil)
	expect(t, current(t, s, v.ID).Head == v.Head)
	_, e = s.db.Exec("DROP TRIGGER refuse_second")
	must(t, e)
	for i := range 5 {
		a := readAction{Name: "search_text", Query: fmt.Sprint(i)}
		must(t, step(a))
		v = current(t, s, v.ID)
		expect(t, step(a) != nil && current(t, s, v.ID).Head == v.Head)
	}
	expect(t, v.Research.Tools == toolLimit && v.Research.Pending == "")
}
func TestPromptPipeLimits(t *testing.T) {
	old := os.Stdin
	defer func() { os.Stdin = old }()
	for _, data := range []string{"ok", "toolong", "\xff", ""} {
		r, w, e := os.Pipe()
		must(t, e)
		os.Stdin = r
		_, e = w.WriteString(data)
		must(t, e)
		if data != "" {
			w.Close()
		}
		ctx, cancel := context.WithTimeout(bg, 150*time.Millisecond)
		got, e := readPrompt(ctx, 2)
		if data == "ok" {
			expect(t, e == nil && got == "ok")
		} else if data == "" {
			expect(t, e == context.DeadlineExceeded)
		} else {
			expect(t, e != nil)
		}
		cancel()
		w.Close()
		r.Close()
	}
}
