package picore

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestSupplementalProof(t *testing.T) {
	for _, kind := range []string{"pass", "build", "cancel", "error", "failed", "stale", "base", "policy", "new turn", "no runner", "new view"} {
		t.Run(kind, func(t *testing.T) {
			w, _, _ := fixture(t)
			w.online = true
			w.Task = &TaskState{Requests: 1}
			w.View["x.md"] = "change"
			p := Permit{true, true}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			runner := &stubRunner{fn: func(_ context.Context, f files, cmd string) (Check, error) {
				if cmd != fullTest {
					var s Session
					if e := loadState(filepath.Join(w.folder, w.ID+".json"), &s); e != nil || s.Tested != "" || s.Task == nil || s.Task.Review != nil {
						t.Fatal("durable pass while running", e)
					}
					switch kind {
					case "cancel":
						cancel()
					case "stale":
						f["x.md"] = "stale"
					case "error":
						return Check{}, errors.New("runner stopped")
					case "failed":
						return Check{Exit: 1}, nil
					}
				}
				return Check{Pass: true}, nil
			}}
			w.runner = runner
			if _, e := w.check(ctx, w.View, fullTest); e != nil {
				t.Fatal(e)
			}
			w.reviewOutput(p, fullTest, "ok", true)
			before := w.currentReview()
			if before == nil || before.Delivered != 1 {
				t.Fatal("missing diff")
			}
			w.Task.Requests++
			cmd := "go test . -run TestOne"
			switch kind {
			case "build":
				cmd = "go build ./..."
			case "base":
				w.Base["x.md"] = "other"
			case "new view":
				w.View["x.md"] = "new"
			case "policy":
				w.NeedsNewTest = true
			case "new turn":
				w.currentPass = ""
			case "no runner":
				w.endCommands()
				w.runner = runner
			}
			_, err := w.check(ctx, w.View, cmd)
			keep := kind == "pass" || kind == "build"
			if keep {
				if err != nil || w.Tested != fingerprint(w.View) || w.currentReview() != before || w.verification(0).Status != "full suite passed" || !w.acknowledge("[review "+w.Tested[:12]+"]\nReviewed") {
					t.Fatal("lost proof", err, w.verification(0))
				}
				if w.verification(1).Status != "partial" {
					t.Fatal("partial history promoted")
				}
			} else if w.Tested != "" || w.currentPass != "" || w.Task.Review != nil {
				t.Fatal("stale evidence")
			}
		})
	}
}

func TestCreatedCopyEdit(t *testing.T) {
	w, _, _ := fixture(t)
	run := func(name, args string) error {
		_, e := w.execute(context.Background(), Call{"x", "function", Function{name, args}}, Permit{true, true})
		return e
	}
	if e := run("write", `{"path":"new.go","content":"package x"}`); e != nil {
		t.Fatal(e)
	}
	edit := `{"path":"new.go","oldText":"package x","newText":"package y"}`
	if e := run("edit", edit); e != nil || w.View["new.go"] != "package y" {
		t.Fatal(e)
	}
	if e := run("write", `{"path":"two.go","content":"package x"}`); e != nil {
		t.Fatal(e)
	}
	w.View["two.go"] = "package x // changed"
	if run("edit", strings.Replace(edit, "new.go", "two.go", 1)) == nil {
		t.Fatal("stale write")
	}
	if run("edit", `{"path":"x.md","oldText":"base","newText":"y"}`) == nil {
		t.Fatal("unread file")
	}
}

func TestFocusGuidance(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["pkg/x_test.go"] = "package x\nfunc TestQuotaHigh(t *testing.T){}\nfunc TestQuotaLow(t *testing.T){}"
	w.View["other/x_test.go"] = "package x\nfunc TestQuotaWrong(t *testing.T){}"
	const cmd = "go test ./pkg -run TestQuota"
	w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) {
		return testReport([]byte("{\"Action\":\"start\",\"Package\":\"pkg\"}\n{\"Action\":\"pass\",\"Package\":\"pkg\"}"), cmd, true), nil
	}}
	s, e := w.check(context.Background(), w.View, cmd)
	if e != nil || !strings.Contains(s, "TestQuotaHigh") || strings.Contains(s, "TestQuotaWrong") || !strings.Contains(s, "TestQuotaLow") || w.Checks[0].Status == "passed" {
		t.Fatal(s, e)
	}
}

func TestReservedHandoff(t *testing.T) {
	for _, complete := range []bool{true, false} {
		w, _, _ := fixture(t)
		w.online = true
		w.View["x.md"] = "edit"
		w.Task = &TaskState{Requests: 2}
		p := Permit{true, true}
		if complete {
			w.currentPass = fingerprint(w.View)
			w.Tested = w.currentPass
			w.Checks = []CheckRecord{{Command: fullTest, Status: "passed", Snapshot: w.Tested}}
			w.reviewOutput(p, fullTest, "ok", true)
		}
		for _, left := range []int{2, 1} {
			b, e := packet(w, p, left)
			var body struct{ Tools []any }
			if e != nil || json.Unmarshal(b, &body) != nil || (len(body.Tools) == 0) != (complete && left == 1) {
				t.Fatal(complete, left, e, len(body.Tools))
			}
		}
	}
}
func TestBuildBlocksApplyAcrossResume(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["x.md"] = "changed"
	w.runner = &stubRunner{fn: func(_ context.Context, _ files, cmd string) (Check, error) {
		if cmd == "go build ." {
			return Check{Exit: 1}, nil
		}
		return Check{Pass: true}, nil
	}}
	ctx := context.Background()
	if _, err := w.check(ctx, w.View, "go build ."); err != nil {
		t.Fatal(err)
	}
	if w.save() != nil || w.start(w.ID, false) != nil {
		t.Fatal("resume")
	}
	w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) { return Check{Pass: true}, nil }}
	for _, cmd := range []string{fullTest, "go build ./..."} {
		if _, e := w.check(ctx, w.View, cmd); e != nil {
			t.Fatal(e)
		}
	}
	if w.verification(1).Status == "full suite passed" {
		t.Fatal("forgot unresolved build")
	}
	if s, e := w.diff(nil); e != nil || !strings.Contains(s, "retry") {
		t.Fatal(s, e)
	}
	if _, e := w.apply(); e == nil || !strings.Contains(e.Error(), "build") {
		t.Fatal("applied despite build failure", e)
	}
	if _, e := w.check(ctx, w.View, "go build ."); e != nil || w.verification(1).Status != "full suite passed" {
		t.Fatal(e)
	}
	if _, e := w.apply(); e != nil {
		t.Fatal(e)
	}
}

func TestHandoffLoop(t *testing.T) {
	for _, refuse := range []bool{true, false} {
		w, _, _ := fixture(t)
		w.online = true
		w.requestLimit = 4
		w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) { return Check{Pass: true}, nil }}
		step := 0
		provider := func(_ context.Context, b []byte, _ func(string)) (answer, error) {
			step++
			m := Message{Role: "assistant"}
			switch step {
			case 1:
				m.Calls = []Call{{"w", "function", Function{"write", `{"path":"sample.go","content":"package sample\nfunc clean(s string) string{return strings.TrimSpace(s)}"}`}}}
			case 2:
				if !strings.Contains(string(b), "sample.go:2 strings.TrimSpace") {
					t.Fatal("missing lead before first test")
				}
				m.Calls = []Call{{"a", "function", Function{"bash", `{"command":"go test ./..."}`}}}
			case 3:
				m.Calls = []Call{{"b", "function", Function{"bash", `{"command":"go test ."}`}}}
			case 4:
				var req struct{ Tools []any }
				if json.Unmarshal(b, &req) != nil || len(req.Tools) != 0 {
					t.Fatal("last request not reserved")
				}
				if refuse {
					m.Calls = []Call{{"invalid", "function", Function{"write", `{"path":"unexpected.md","content":"unexpected"}`}}}
				} else {
					m.Content = "[review " + w.Tested[:12] + "]\nInspected changes and test results."
				}
			}
			return answer{m, 20, 5}, nil
		}
		tr := turn{w, Permit{true, true}, provider, func(string) {}, nil}
		err := tr.run(context.Background(), "change")
		if step != 4 || w.Task.Requests != 4 || w.View["unexpected.md"] != "" || len(w.Checks) != 2 {
			t.Fatal(err, step)
		}
		if refuse && !errors.Is(err, errReview) || !refuse && (err != nil || !w.Task.Review.Acknowledged) {
			t.Fatal(refuse, err)
		}
	}
}
func TestPressureEndsPaidLoop(t *testing.T)   { checkBlocked(t, errPressure) }
func TestSSHFailureEndsPaidLoop(t *testing.T) { checkBlocked(t, errSSHUnavailable) }
func checkBlocked(t *testing.T, blocked error) {
	w, _, _ := fixture(t)
	w.online = true
	w.View["x.md"] = "candidate"
	w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) { return Check{}, blocked }}
	sent := 0
	tr := turn{w, Permit{true, true}, func(context.Context, []byte, func(string)) (answer, error) {
		sent++
		if sent > 1 {
			t.Fatal("paid retry")
		}
		return answer{Message{Role: "assistant", Calls: []Call{
			{"t", "function", Function{"bash", `{"command":"go test ./..."}`}},
			{"w", "function", Function{"write", `{"path":"later.md","content":"no"}`}},
		}}, 20, 10}, nil
	}, func(string) {}, nil}
	err := tr.run(context.Background(), "check")
	if !errors.Is(err, blocked) || w.Task.Status != "unverified" || sent != 1 || len(w.Checks) != 1 || w.View["later.md"] != "" || w.Tested != "" {
		t.Fatal(err, w.Task.Status, sent)
	}
	if err := w.start(w.ID, false); err != nil || w.Pending || w.Unknown != 0 || w.View["x.md"] != "candidate" || w.runnerBlocked != nil || w.History[len(w.History)-1].ID != "w" {
		t.Fatal("bad recovery", err)
	}
}
func TestRPCContinueRecordedTask(t *testing.T) {
	for _, exists := range []bool{false, true} {
		w, _, _ := fixture(t)
		if exists {
			w.addPrompt("Unique previous goal", "")
			w.Task = &TaskState{Start: 0, Status: "unverified"}
		}
		calls := 0
		fn := func(_ context.Context, b []byte, _ func(string)) (answer, error) {
			calls++
			if !strings.Contains(string(b), "Unique previous goal") || !strings.Contains(string(b), "Continue the previous task") {
				t.Fatal("lost task")
			}
			return answer{Message{Role: "assistant", Content: "reviewed"}, 20, 3}, nil
		}
		out := new(strings.Builder)
		input := strings.NewReader(`{"type":"prompt","message":"/continue"}` + "\n")
		if e := wire(context.Background(), w, fn, Permit{}, "rpc", "", input, out); e != nil || exists != (calls == 1) || exists != strings.Contains(out.String(), `"success":true`) {
			t.Fatal(e, calls, out.String())
		}
	}
}
func TestBuildReminderAfterResume(t *testing.T) {
	w, _, _ := fixture(t)
	w.online = true
	w.View["x.md"] = "change"
	w.Checks = []CheckRecord{{Snapshot: fingerprint(w.View), Command: "go build ./...", Status: "failed"}}
	w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) { return Check{Pass: true}, nil }}
	step := 0
	provider := func(_ context.Context, b []byte, _ func(string)) (answer, error) {
		step++
		if step == 1 && !strings.Contains(string(b), "Delivery is blocked") {
			t.Fatal("missing prior build")
		}
		m := Message{Role: "assistant", Content: "done"}
		switch step {
		case 1:
			m.Calls = []Call{{"full", "function", Function{"bash", `{"command":"go test ./..."}`}}}
		case 2:
			if !strings.Contains(string(b), "Delivery blocked.") || w.verification(1).PendingBuild != "go build ./..." {
				t.Fatal("unreported blocker")
			}
		case 3:
			m.Calls = []Call{{"build", "function", Function{"bash", `{"command":"go build ./..."}`}}}
		case 4:
			m.Content = "[review " + w.Tested[:12] + "]\nBuild and tests passed."
		}
		return answer{m, 10, 5}, nil
	}
	tr := turn{w, Permit{true, true}, provider, func(string) {}, nil}
	if err := tr.run(context.Background(), "verify"); err != nil || step != 4 || w.verification(1).PendingBuild != "" || !w.Task.Review.Acknowledged {
		t.Fatal(err, step)
	}
}
func TestHandoffReminderReachesModel(t *testing.T) {
	w, _, _ := fixture(t)
	w.online = true
	p := Permit{true, true}
	w.View["x.md"] = strings.Repeat("a", 5100)
	w.Task = &TaskState{Requests: 2}
	w.currentPass = fingerprint(w.View)
	w.Tested = w.currentPass
	w.reviewOutput(p, fullTest, "pass", true)
	w.History = []Message{{Role: "user", Content: "change"}, {Role: "assistant", Content: "done"}}
	b, err := packet(w, p, 3)
	var body struct{ Messages []Message }
	if err != nil || json.Unmarshal(b, &body) != nil || len(body.Messages) != 4 || len(w.History) != 2 {
		t.Fatal(err, len(body.Messages))
	}
	note := body.Messages[3].Content
	if !strings.Contains(note, "Handoff rejected") || !strings.Contains(note, "git diff --page 2") {
		t.Fatal(note)
	}
	w.History = append(w.History, Message{Role: "user", Content: "new task"})
	b, err = packet(w, p, 2)
	if err != nil || strings.Contains(string(b), "Handoff rejected") {
		t.Fatal("stale message")
	}
}
