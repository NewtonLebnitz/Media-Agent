package picore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Paired with the same provider decisions in the pinned Pi loop. Only the
// provider and command execution are simulated. The workspace is real.
func TestUpstreamDecisions(t *testing.T) {
	for _, tc := range []struct {
		name     string
		script   []string
		calls    int
		requests int
	}{
		{"one", []string{"read", "done"}, 1, 2},
		{"batch", []string{"read+edit+test", "done"}, 3, 2},
		{"retry", []string{"fail", "read+edit+test", "done"}, 4, 3},
		{"length", []string{"cut", "read+edit", "done"}, 4, 3},
		{"steer", []string{"done", "done"}, 0, 2},
		{"follow", []string{"done", "done"}, 0, 2},
		{"stop", []string{"stop"}, 0, 1},
		{"badTool", []string{"unknown", "done"}, 1, 2},
		{"abort", []string{"abort"}, 0, 1},
		{"ten", strings.Fields(strings.Repeat("read ", 9) + "done"), 9, 10},
		{"long", strings.Fields(strings.Repeat("read ", 9) + "done"), 8, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := fixture(t)
			steer := make(chan string, 1)
			if tc.name == "long" {
				w.requestLimit = 8
			}
			if tc.name == "follow" {
				follow := make(chan string, 1)
				follow <- "keep signature"
				w.follow = follow
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			runs, count := 0, 0
			w.runner = &stubRunner{fn: func(_ context.Context, f files, _ string) (Check, error) {
				runs++
				if tc.name == "retry" && runs == 1 {
					return Check{Exit: 1, Output: "test requires fixed"}, nil
				}
				if f["x.md"] != "fixed" {
					t.Fatal("tested old copy")
				}
				return Check{Pass: true, Output: "passed"}, nil
			}}
			r := turn{w, Permit{true, true}, func(_ context.Context, b []byte, _ func(string)) (answer, error) {
				var req struct{ Messages []Message }
				if json.Unmarshal(b, &req) != nil {
					t.Fatal("invalid packet")
				}
				step := tc.script[count]
				count++
				if count == 2 {
					switch tc.name {
					case "retry":
						if !strings.Contains(string(b), "test requires fixed") {
							t.Fatal("failure missing")
						}
					case "steer", "follow":
						if req.Messages[len(req.Messages)-1].Content != "keep signature" {
							t.Fatal("lost steering")
						}
					case "length":
						if !strings.Contains(string(b), "truncated") || len(w.View) != 1 {
							t.Fatal("truncated write")
						}
					case "badTool":
						if !strings.Contains(string(b), "refused") {
							t.Fatal("failure not delivered")
						}
					}
				}
				a := answer{Message: Message{Role: "assistant"}, Input: 20, Output: 12}
				if tc.name == "steer" && count == 1 {
					steer <- "keep signature"
				}
				switch step {
				case "stop":
					return a, broken
				case "abort":
					cancel()
					return a, nil
				case "done":
					a.Message.Content = "done"
					return a, nil
				case "cut":
					a.Message.Calls = []Call{{"x", "function", Function{"write", `{"path":"lost.md","content":"bad"}`}}, {"y", "function", Function{"bash", `{"command":"go test ./..."}`}}}
					return a, truncatedReply
				}
				for j, op := range strings.Split(step, "+") {
					f := Function{op, "{}"}
					switch op {
					case "read":
						f.Arguments = `{"path":"x.md"}`
					case "edit":
						f.Arguments = `{"path":"x.md","oldText":"base","newText":"fixed"}`
					case "fail", "test":
						f = Function{"bash", `{"command":"go test ./..."}`}
					}
					a.Message.Calls = append(a.Message.Calls, Call{fmt.Sprint(j), "function", f})
				}
				return a, nil
			}, func(string) {}, steer}
			err := r.run(ctx, "fix")
			expected := map[string]error{"long": errBudget, "abort": context.Canceled, "stop": broken, "length": errUnverified}[tc.name]
			if !errors.Is(err, expected) || count != tc.requests || w.Requests != tc.requests {
				t.Fatal(err, count, w.Requests)
			}
			got := 0
			for _, m := range w.History {
				if m.Role == "tool" {
					got++
				}
			}
			if got != tc.calls {
				t.Fatal("tool result count", got)
			}
			if tc.name == "length" && (runs != 0 || w.Task.Status != "unverified" || w.View["x.md"] != "fixed") {
				t.Fatal("truncated batch executed or missing retest counted as a pass")
			}
			if tc.name == "retry" && (runs != 2 || w.Tested != fingerprint(w.View)) {
				t.Fatal("repair not verified")
			}
		})
	}
}

func TestPacketBoundariesAndGuidance(t *testing.T) {
	w, _, _ := fixture(t)
	w.Task = &TaskState{Start: 0}
	goal := strings.Repeat("文", 986) + " keep signature"
	guide := "also test nested directories"
	w.History = []Message{{Role: "user", Content: goal}, {Role: "assistant", Calls: []Call{{"old", "function", Function{"read", "{}"}}}}, {Role: "tool", ID: "old"}, {Role: "user", Content: guide}, {Role: "assistant", Calls: []Call{{"1", "function", Function{"read", "{}"}}, {"2", "function", Function{"read", "{}"}}}}, {Role: "tool", ID: "1", Content: strings.Repeat("x", 3550)}, {Role: "tool", ID: "2", Content: strings.Repeat("y", 3550)}}
	w.recovering = true
	w.trialProfile = true
	w.outputLimit = 128
	init, e := packet(w, Permit{true, true}, 1)
	if e != nil {
		t.Fatal(e)
	}
	pad := trialBytes - len(init) - len(`,"content":""`)
	if pad <= 0 || pad > 4095 {
		t.Fatal("unexpected baseline size", pad)
	}
	for _, delta := range []int{-1, 0, 1, 50} {
		w.History[2].Content = strings.Repeat("X", pad+delta)
		before := fingerprint(w.History)
		b, e := packet(w, Permit{true, true}, 1)
		var req struct {
			Messages []Message
			Limit    int `json:"max_tokens"`
		}
		if e != nil || len(b) > trialBytes || json.Unmarshal(b, &req) != nil || req.Limit != 128 || fingerprint(w.History) != before {
			t.Fatal(delta, e, len(b))
		}
		if delta <= 0 && len(b) != trialBytes+delta {
			t.Fatal("unexpected size", len(b))
		}
		if !strings.Contains(string(b), goal) || !strings.Contains(string(b), guide) || !strings.Contains(string(b), "truncated") {
			t.Fatal("lost task")
		}
		n := len(req.Messages)
		if len(req.Messages[n-3].Calls) != 2 || req.Messages[n-2].ID != "1" || req.Messages[n-1].ID != "2" {
			t.Fatal("orphan")
		}
	}
	for i := 0; i < 5; i++ {
		w.History = append(w.History, Message{Role: "user", Content: goal})
	}
	if _, err := packet(w, Permit{}, 1); !errors.Is(err, contextFull) {
		t.Fatal("oversized instructions silently trimmed")
	}
}

func TestGuardedCommandChain(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["a.go"] = "package a\nfunc X() int{return 1}\n"
	ctx := context.Background()
	all := Permit{true, true}
	ran := 0
	w.runner = &stubRunner{fn: func(_ context.Context, f files, cmd string) (Check, error) {
		ran++
		if cmd != fullTest || !strings.Contains(f["a.go"], "return 1 }") {
			t.Fatal("wrong target")
		}
		return Check{Pass: true, Output: "pass"}, nil
	}}
	cmd := "gofmt -w a.go && go test ./..."
	old := fingerprint(w.View)
	for _, bad := range []string{cmd + " && echo bad", cmd + "; whoami", "gofmt -w a.go && go build ./...", "gofmt -w ../a.go && go test ./..."} {
		if _, e := w.formatAndCheck(ctx, bad, all); e == nil {
			t.Fatal(bad)
		}
	}
	for _, permit := range []Permit{{}, {Edit: true}, {Commands: true}} {
		if _, e := w.formatAndCheck(ctx, cmd, permit); e == nil {
			t.Fatal("permission")
		}
	}
	if ran != 0 || old != fingerprint(w.View) {
		t.Fatal("partial execution")
	}
	w.View["broken.go"] = "not go"
	if _, e := w.formatAndCheck(ctx, "gofmt -w broken.go && go test ./...", all); e == nil || ran != 0 {
		t.Fatal("prerequisite")
	}
	delete(w.View, "broken.go")
	if _, e := w.formatAndCheck(ctx, cmd, all); e != nil || ran != 1 || w.Tested != fingerprint(w.View) {
		t.Fatal(e)
	}
}

func TestGuideAndResume(t *testing.T) {
	w, _, _ := fixture(t)
	id := w.ID
	w.requestLimit = 1
	steer := make(chan string, 1)

	r := turn{w, Permit{Edit: true}, func(context.Context, []byte, func(string)) (answer, error) {
		steer <- "do not change interfaces"
		return answer{Message{Role: "assistant", Calls: []Call{{"1", "function", Function{"write", `{"path":"x.go","content":"package x"}`}}}}, 4, 5}, nil
	}, func(string) {}, steer}
	if !errors.Is(r.run(context.Background(), "repair module"), errBudget) || len(w.View) != 1 {
		t.Fatal("late guidance")
	}
	if w.start(id, false) != nil || w.Task.Status != "budget exhausted" {
		t.Fatal("resume")
	}
	r.provider = func(_ context.Context, b []byte, _ func(string)) (answer, error) {
		if !strings.Contains(string(b), "repair module") || !strings.Contains(string(b), "do not change interfaces") {
			t.Fatal("lost requirement")
		}
		return answer{Message{Role: "assistant", Content: "ok"}, 1, 1}, nil
	}
	if e := r.run(context.Background(), "/continue"); e != nil || w.Task.Start != 0 || w.Requests != 2 {
		t.Fatal(e)
	}
}

func TestNewRegressionProof(t *testing.T) {
	w, _, _ := fixture(t)
	w.Base = files{"go.mod": "module a.test/b\n", "x/old_test.go": "package x\nfunc TestOld(){}"}
	w.View = w.Base.clone()
	w.View["x/new_test.go"] = "package x\nfunc TestNew(){}"
	w.NeedsNewTest = true
	for _, key := range []string{"a.test/b/x\x00TestOld", "a.test/b/y\x00TestNew", "a.test/b/x\x00TestNew"} {
		w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) {
			return Check{Pass: true, PassedTests: map[string]bool{key: true}}, nil
		}}
		_, e := w.check(context.Background(), w.View, fullTest)
		expected := key == "a.test/b/x\x00TestNew"
		if (e == nil) != expected || (w.Tested != "") != expected {
			t.Fatalf("unexpected evidence %q", key)
		}
	}
	if w.Checks[2].NewTest != "x/new_test.go TestNew" {
		t.Fatal("evidence missing")
	}
}

func TestShortReadAndCRLF(t *testing.T) {
	v := files{"a.go": "package x\r\nvar A=1\r\nvar B=2\r\n"}
	files2, e := change(v, map[string]string{"a.go": hash([]byte(v["a.go"]))}, "edit", "a.go", "var A=1\nvar B=2", "var A=2\nvar B=1")
	if e != nil || files2["a.go"] != "package x\r\nvar A=2\r\nvar B=1\r\n" {
		t.Fatal(e)
	}
	if s, e := shellRead(v, v, "grep -rn \"var A\" ."); e != nil || !strings.Contains(s, "a.go:2") {
		t.Fatal(e, s)
	}
	v["long.md"] = strings.Repeat("x", 4051) + "\n" + strings.Repeat("y", 80)
	if s, e := read(v, "long.md", 1, 100); e != nil || !strings.Contains(safeNotice(s), "Next offset 2") {
		t.Fatal(e)
	}
}
