package picore

import (
	"context"
	"strings"
	"testing"
)

func TestCheckGuidance(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["new.go"] = "package a"
	w.Tested = fingerprint(w.View)
	w.currentPass = w.Tested
	w.Checks = []CheckRecord{{Snapshot: w.Tested, Command: fullTest, Status: "passed"}}
	w.Task = &TaskState{Status: "running"}
	for i, expect := range []string{"Full suite passed on this copy", "Full suite required"} {
		if i == 1 {
			w.View["new.go"] += "\n"
		}
		b, e := packet(w, Permit{true, true}, 2)
		if e != nil || !strings.Contains(string(b), expect) || !strings.Contains(string(b), "Reserve") {
			t.Errorf("missing %q %v", expect, e)
		}
	}
}
func TestActionableCommandErrors(t *testing.T) {
	w, _, _ := fixture(t)
	for cmd, hint := range map[string]string{"grep -rln foo .": "grep -rn", "git log": "snapshot", "go test ./x -run TestA|TestB": "one TestName", "go test . && go test ./...": "one TestName"} {
		_, err := w.execute(context.Background(), Call{Function: Function{"bash", `{"command":"` + cmd + `"}`}}, Permit{true, true})
		if err == nil || !strings.Contains(err.Error(), hint) {
			t.Errorf("%s: %v", cmd, err)
		}
	}
}

func TestReplayEvidence(t *testing.T) {
	const start = `{"Action":"start","Package":"a/x"}
{"Action":"run","Test":"TestNew","Package":"a/x"}
`
	const end = `{"Action":"fail","Test":"TestNew","Package":"a/x"}
{"Action":"fail","Package":"a/x"}`
	for name, data := range map[string]string{
		"ok":            start + end,
		"partial":       start + strings.Split(end, "\n")[0],
		"skipped":       start + strings.Replace(end, "fail", "skip", 1),
		"panic":         start + `{"Action":"output","Output":"panic: bad"}` + "\n" + end,
		"build":         start + `{"Action":"build-fail"}` + "\n" + end,
		"malformed":     start + "junk\n" + end,
		"wrong package": strings.ReplaceAll(start+end, "a/x", "a/y"),
		"no run":        strings.Split(start, "\n")[0] + "\n" + end,
	} {
		r := testReport([]byte(data), "go test ./x -run TestNew", false)
		if r.Pass || r.FailedKeys["a/x\x00TestNew"] != (name == "ok") {
			t.Errorf("%s: %+v", name, r)
		}
	}
}
func TestFinalRegressionReplay(t *testing.T) {
	for _, mode := range []string{"ok", "cancel", "wrong test", "build failure", "test weakened", "copy changed", "wrong package", "exit"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := fixture(t)
			w.Base = files{"go.mod": "module a\n", "x/a.go": "package x\nconst N=1"}
			w.View = w.Base.clone()
			w.View["x/a.go"] = "package x\nconst N=2"
			const final = "package x\nimport \"testing\"\nfunc TestNew(t *testing.T){if N!=2{t.Fatal(N)}}"
			w.View["x/new_test.go"] = final
			w.NeedsReplay = true
			calls := 0
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			const key = "a/x\x00TestNew"
			w.runner = &stubRunner{fn: func(_ context.Context, v files, cmd string) (Check, error) {
				calls++
				if cmd == fullTest {
					return Check{Pass: true, PassedTests: map[string]bool{key: true}}, nil
				}
				if cmd != "go test ./x -run TestNew" || v["x/a.go"] != w.Base["x/a.go"] || v["x/new_test.go"] != final {
					t.Fatal("invalid baseline")
				}
				failed := Check{Exit: 1, FailedKeys: map[string]bool{key: true}}
				switch mode {
				case "cancel":
					cancel()
				case "test weakened":
					return Check{Pass: true}, nil
				case "build failure":
					failed.FailedKeys = nil
				case "wrong test":
					failed.FailedKeys = map[string]bool{"a/x\x00TestOther": true}
				case "wrong package":
					failed.FailedKeys = map[string]bool{"a/y\x00TestNew": true}
				case "copy changed":
					v["x/a.go"] += "\n"
				case "exit":
					failed.Exit = 2
				}
				return failed, nil
			}}
			_, err := w.check(ctx, w.View, fullTest)
			want := mode == "ok"
			if calls != 2 || len(w.Base) != 2 || len(w.Checks) != 1 || (err == nil) != want || (w.Tested == fingerprint(w.View)) != want || w.Checks[0].Replay.Matched != want || (w.Checks[0].Status == "passed") != want {
				t.Fatal(err, w.Checks)
			}
			if !want {
				if _, err = w.diff(nil); err != nil {
					t.Fatal(err)
				}
				if _, err = w.apply(); err == nil {
					t.Fatal("unverified apply")
				}
			}
		})
	}
}
func TestStructuredOutcomes(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["x.md"] = "No matching files in the copy."
	var got []string
	w.events = func(e record) {
		if e["type"] == "tool_execution_end" {
			got = append(got, e["status"].(string))
		}
	}
	w.runner = &stubRunner{fn: func(_ context.Context, v files, cmd string) (Check, error) { return Check{Exit: 1}, nil }}
	tr := turn{w: w, permissions: Permit{true, true}, emit: func(string) {}}
	var calls []Call
	for _, cmd := range []string{"cat x.md", "grep -rn matching .", "git log", "go test ./..."} {
		calls = append(calls, Call{ID: nonce(), Type: "function", Function: Function{"bash", `{"command":"` + cmd + `"}`}})
	}
	_, err := tr.batch(context.Background(), calls)
	if err != nil || strings.Join(got, ",") != "completed,completed,tool_error,check_failed" {
		t.Fatal(err, got)
	}
}
func TestStrictResumeAndIsolation(t *testing.T) {
	w, dir, home := fixture(t)
	id := w.ID
	w.NeedsReplay = true
	w.History = []Message{{Role: "user", Content: "repair"}}
	w.Task = &TaskState{Start: 0, Status: "running"}
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	w.close()
	for _, target := range []string{t.TempDir(), dir} {
		other, err := openWorkspace(target, home)
		if err != nil {
			t.Fatal(err)
		}
		err = other.start(id, false)
		if target == dir {
			if err != nil || !other.NeedsReplay || other.Task.Status != "interrupted" || other.currentPass != "" {
				t.Fatal("resume", err)
			}
		} else if err == nil {
			t.Fatal("accepted foreign session")
		}
		other.close()
	}
}

func TestRecheckInvalidation(t *testing.T) {
	w, _, _ := fixture(t)
	calls := 0
	w.runner = &stubRunner{fn: func(_ context.Context, v files, cmd string) (Check, error) {
		calls++
		if cmd == "go build ./..." {
			return Check{Exit: 1}, nil
		}
		return Check{Pass: true}, nil
	}}
	for i, cmd := range []string{fullTest, "go test .", fullTest, "go build ./...", "go test ."} {
		if _, err := w.check(context.Background(), w.View, cmd); err != nil {
			t.Fatal(err)
		}
		if (w.Tested != "") != (i == 0 || i == 2) || calls != i+1 {
			t.Fatal("unexpected verification state", i, calls)
		}
	}
	id := w.ID
	if err := w.start(id, false); err != nil || w.Tested != "" {
		t.Fatal("stale on disk", err)
	}
}

func TestScopedDiffAndHostReport(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["x.md"] = "edit"
	w.View["other.md"] = "also edited"
	good, err := shellRead(w.View, w.Base, "git diff -- x.md")
	if err != nil || !strings.Contains(good, "edit") || strings.Contains(good, "other.md") {
		t.Fatal(err, good)
	}
	for _, s := range []string{"../x.md", "missing", "*.md", "x.md && cat other.md"} {
		if _, err := shellRead(w.View, w.Base, "git diff -- "+s); err == nil {
			t.Fatal(s)
		}
	}
	w.requestLimit = 1
	w.runner = &stubRunner{fn: func(_ context.Context, v files, cmd string) (Check, error) { return Check{Pass: true}, nil }}
	var report string
	w.events = func(e record) {
		if e["type"] == "agent_end" {
			report, _ = e["hostReport"].(string)
		}
	}
	tr := turn{w, Permit{true, true}, func(context.Context, []byte, func(string)) (answer, error) {
		return answer{Input: 2, Output: 3, Message: Message{Role: "assistant", Calls: []Call{{"one", "function", Function{"bash", `{"command":"go test ./..."}`}}}}}, nil
	}, func(string) {}, nil}
	if e := tr.run(context.Background(), "verify"); e != nil || !strings.Contains(report, "Nothing applied") || !strings.Contains(report, "other.md") || w.matching() || w.Requests != 1 || w.History[len(w.History)-1].Role != "tool" {
		t.Fatal(report, e)
	}
}
