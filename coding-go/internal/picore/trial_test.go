package picore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrialScopeAndReceipt(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"explain", "repair", "feature"} {
		var preview bytes.Buffer
		if err := runTrial(context.Background(), home, name, nil, &preview); err != nil || !strings.Contains(preview.String(), "cue.go") {
			t.Fatal(err)
		}
		hits := 0
		fn := func(_ context.Context, b []byte, _ func(string)) (answer, error) {
			hits++
			if len(b) > requestMax || bytes.Contains(b, []byte(home)) || bytes.Contains(b, []byte("go test ./...")) || bytes.Contains(b, []byte("private-marker")) {
				t.Fatal("scope")
			}
			var r struct{ Tools []json.RawMessage }
			if json.Unmarshal(b, &r) != nil || len(r.Tools) != map[bool]int{true: 2, false: 4}[name == "explain"] {
				t.Fatal("permissions")
			}
			a := answer{Message: Message{Role: "assistant"}, Input: 26, Output: 12}
			if hits == 1 {
				a.Message.Calls = []Call{{"id", "function", Function{"write", `{"path":"sample.md","content":"Added"}`}}}
			} else {
				a.Message.Content = "Done"
			}
			return a, nil
		}
		if e := runTrial(context.Background(), home, name, fn, io.Discard); e != nil {
			t.Fatal(e)
		}
		if e := runTrial(context.Background(), home, name, fn, io.Discard); e == nil || hits != 2 {
			t.Fatal("duplicate send")
		}
		var r trialReport
		if loadState(filepath.Join(home, "trial-"+name, "receipt.json"), &r) != nil || !r.Completed || len(r.Requests) != 2 || r.Requests[0].Input != 26 || r.Snapshot != fingerprint(captionProject()) || (len(r.Changes) == 0) != (name == "explain") {
			t.Fatal("receipt")
		}
	}
}
func TestTrialStops(t *testing.T) {
	for _, name := range []string{"../outside", "repair"} {
		n := 0
		cb := func(context.Context, []byte, func(string)) (answer, error) {
			n++
			return answer{}, errors.New("disconnect")
		}
		if runTrial(context.Background(), t.TempDir(), name, cb, io.Discard) == nil || n != map[bool]int{true: 1, false: 0}[name == "repair"] {
			t.Fatal("retry or invalid task")
		}
	}
}
func TestTrialInvalidInputs(t *testing.T) {
	f := filepath.Join(t.TempDir(), "fake.dpapi")
	if os.WriteFile(f, []byte(strings.Repeat("a", 100)), 0600) != nil {
		t.Fatal("fixture")
	}
	if _, e := savedKey(f); e == nil {
		t.Fatal("plaintext accepted")
	}
	for _, args := range [][]string{{"--trial", "repair", "-c"}, {"--key-file", f}, {"--trial", "explain", "--live"}, {"--trial", "repair", "--demo"}, {"--trial", "explain", "-p", "ask"}, {"--trial", "repair", "--live", "--home", t.TempDir(), "--key-file", f}} {
		if Run(context.Background(), args) == nil {
			t.Fatal(args)
		}
	}
}
