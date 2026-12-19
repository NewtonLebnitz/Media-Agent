package picore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestControlModes(t *testing.T) {
	w, _, _ := fixture(t)
	input := []string{
		`{"type":"set_steering_mode","mode":"all"}`,
		`{"type":"set_follow_up_mode","mode":"all"}`,
		`{"type":"set_auto_compaction","enabled":false}`,
		`{"type":"set_auto_retry","enabled":false}`,
		`{"type":"abort_retry"}`, `{"type":"abort_bash"}`,
		`{"type":"set_auto_retry"}`, `{"type":"set_follow_up_mode","mode":"silent"}`}
	var b bytes.Buffer
	if e := wire(context.Background(), w, nil, Permit{}, "rpc", "", strings.NewReader(strings.Join(input, "\n")), &b); e != nil || strings.Count(b.String(), `"success":true`) != 6 {
		t.Fatal(e, b.String())
	}
	if !w.steerAll || !w.followAll || !w.noCompact || !w.noRetry {
		t.Fatal("options ignored")
	}
	q := make(chan string, 3)
	q <- "first"
	q <- "second"
	tr := turn{w: w, steer: q, emit: func(string) {}}
	if ok, e := tr.guide(); !ok || e != nil || len(q) != 0 || len(w.History) != 2 {
		t.Fatal("all")
	}
	q <- "third"
	q <- "fourth"
	w.steerAll = false
	if ok, e := tr.guide(); !ok || e != nil || len(q) != 1 || len(w.History) != 3 {
		t.Fatal("one")
	}
	ctx := context.WithValue(context.Background(), retrySettings{}, w)
	if e := waitToRetry(ctx, func(_ string) { t.Fatal("unexpected retry") }, Exchange{}); !errors.Is(e, errNotSent) {
		t.Fatal(e)
	}
	w.noRetry = false
	if e := waitToRetry(ctx, func(_ string) {
		if !w.abortRetry() || w.abortRetry() {
			t.Fatal("abort order")
		}
	}, Exchange{}); !errors.Is(e, errNotSent) {
		t.Fatal(e)
	}
}
func TestRPCShellPermissions(t *testing.T) {
	w, _, _ := fixture(t)
	run := func(cmd string, exclude bool) bool {
		var out bytes.Buffer
		line, _ := json.Marshal(record{"type": "bash", "command": cmd, "excludeFromContext": exclude})
		if e := wire(context.Background(), w, nil, Permit{}, "rpc", "", bytes.NewReader(line), &out); e != nil {
			t.Fatal(e)
		}
		return strings.Contains(out.String(), `"success":true`)
	}
	if run("ls", false) {
		t.Fatal("no permission")
	}
	w.rpcShell = true
	if !run("ls", true) || len(w.History) != 0 || !run("ls", false) || len(w.History) != 1 {
		t.Fatal("history")
	}
	for _, cmd := range []string{"!ls", "go test ./...", "gofmt -w main.go", "ls && rm file", "/apply", "ls\nls"} {
		if run(cmd, false) {
			t.Fatal(cmd)
		}
	}
	w.allowed = map[string]bool{}
	if run("ls", true) {
		t.Fatal("tool disabled")
	}
}

type blockedRunner struct{ started chan struct{} }

func (r blockedRunner) run(c context.Context, _ files, _ string) (Check, error) {
	close(r.started)
	<-c.Done()
	return Check{}, c.Err()
}
func (blockedRunner) close() {}
func TestRPCAbortBash(t *testing.T) {
	w, _, _ := fixture(t)
	w.rpcShell = true
	w.View["go.mod"] = "module sample\n\ngo 1.25\n"
	w.View["x.go"] = "package sample\n"
	w.Base = w.View.clone()
	ready := make(chan struct{})
	w.runner = blockedRunner{ready}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r, writer := io.Pipe()
	defer r.Close()
	defer writer.Close()
	var b bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- wire(ctx, w, nil, Permit{Edit: true, Commands: true}, "rpc", "", r, &b) }()
	io.WriteString(writer, `{"id":"run","type":"bash","command":"go test ./..."}`+"\n")
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("runner did not start")
	}
	io.WriteString(writer, `{"id":"stop","type":"abort_bash"}`+"\n")
	writer.Close()
	if e := <-done; e != nil || !strings.Contains(b.String(), `"cancelled":true`) || len(w.History) != 0 {
		t.Fatal(e, b.String())
	}
}
