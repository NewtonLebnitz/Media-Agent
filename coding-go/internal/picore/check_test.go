package picore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type stubRunner struct {
	fn     func(context.Context, files, string) (Check, error)
	closed bool
}

func (r *stubRunner) close()                                                  { r.closed = true }
func (r *stubRunner) run(c context.Context, f files, s string) (Check, error) { return r.fn(c, f, s) }

func TestChecksProtectEvidence(t *testing.T) {
	w, _, _ := fixture(t)
	w.Base = exercise("verify-frames")
	w.View = w.Base.clone()
	for _, name := range []string{"frames_test.go", "go.mod"} {
		w.seen[name] = hash([]byte(w.View[name]))
		if _, e := w.local(context.Background(), "/edit "+name+" :: t :: X", true); e == nil {
			t.Fatal("protected file")
		}
		changed := w.View.clone()
		changed[name] = "bypass"
		if protect(w.Base, changed) == nil {
			t.Fatal("tamper")
		}
		delete(changed, name)
		if protect(w.Base, changed) == nil {
			t.Fatal("deletion")
		}
	}
	if !protected(w.Base, "frames_test.go") || protected(w.Base, "new_test.go") {
		t.Fatal("protection policy")
	}
	w.runner = &stubRunner{fn: func(_ context.Context, v files, cmd string) (Check, error) {
		if strings.Contains(v["frames.go"], "ms / 1000") {
			return Check{Output: "failed", Exit: 1, FailedTest: "TestFrameCounts"}, nil
		}
		return Check{Output: "ok", Pass: true}, nil
	}}
	if _, e := w.check(context.Background(), w.View, fullTest); e != nil || w.Tested != "" {
		t.Fatal(e)
	}
	w.View["frames.go"] = strings.Replace(w.View["frames.go"], "ms / 1000 * fps", "ms * fps / 1000", 1)
	for _, cmd := range []string{"go test .", "go build ./..."} {
		if _, e := w.check(context.Background(), w.View, cmd); e != nil || proofOfRepair(w) || w.Tested != "" {
			t.Fatal(cmd, e)
		}
	}
	if _, e := w.check(context.Background(), w.View, fullTest); e != nil || !proofOfRepair(w) {
		t.Fatal(e)
	}
	w.View["extra.md"] = "changed"
	if proofOfRepair(w) {
		t.Fatal("stale pass")
	}
}
func TestRunnerCancellationAndScope(t *testing.T) {
	w, _, _ := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	r := &stubRunner{fn: func(c context.Context, v files, _ string) (Check, error) {
		cancel()
		return Check{Output: "PASS", Pass: true}, nil
	}}
	w.runner = r
	w.Tested = fingerprint(w.View)
	if _, e := w.check(ctx, w.View, fullTest); !errors.Is(e, context.Canceled) || w.Tested != "" || w.Checks[0].Status != "unverified" {
		t.Fatal("cancel accepted")
	}
	w.endCommands()
	if !r.closed {
		t.Fatal("leaked worker")
	}
	w.runner = &stubRunner{fn: func(c context.Context, v files, _ string) (Check, error) { return Check{}, context.DeadlineExceeded }}
	if _, e := w.check(context.Background(), w.View, fullTest); !errors.Is(e, context.DeadlineExceeded) || w.runner != nil {
		t.Fatal("timeout")
	}
	if _, e := w.check(context.Background(), w.View, "go test ./...; ls"); e == nil {
		t.Fatal("unknown command")
	}
}
func TestRejectIncompleteSuites(t *testing.T) {
	good := `{"Action":"start","Package":"p"}
{"Action":"run","Package":"p","Test":"A"}
{"Action":"pass","Package":"p","Test":"A"}
{"Action":"pass","Package":"p"}`
	if !testReport([]byte(good), fullTest, true).Pass {
		t.Fatal("valid result rejected")
	}
	for _, v := range []string{"", "PASS", good + "\nnot json", good + "\n" + `{"Action":"skip","Package":"p","Test":"B"}`, good + "\n" + `{"Action":"fail","Package":"q"}`, strings.Replace(good, "run", "output", 1), strings.Replace(good, "start", "output", 1)} {
		if testReport([]byte(v), fullTest, true).Pass {
			t.Fatal("incomplete suite passed", v)
		}
	}
	if testReport([]byte(good), fullTest, false).Pass {
		t.Fatal("exit code ignored")
	}
}
func TestTrialGuard(t *testing.T) {
	for _, n := range []string{"verify-frames", "verify-window"} {
		for path := range exercise(n) {
			if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") && !pureExercise(exercise(n), path) {
				t.Fatal(path)
			}
		}
	}
	for _, s := range []string{"package caption; import \"os\"; func Frames(){}", "package caption;func init(){}", "package caption;func Frames(){ for {} }", "package caption;func Frames(){ go Frames() }", "package caption;func Frames(){ Frames() }"} {
		if pureExercise(files{"frames.go": s}, "frames.go") {
			t.Fatal("unsafe exercise")
		}
	}
	if canCompile(500, 3000) || canCompile(900, 1000) || !canCompile(1000, 2100) || startAllowed(0, 8000) || startAllowed(3000, 900) || !startAllowed(3000, 5000) || !unsafePressure(20, 4000) || !unsafePressure(1200, 1000) || unsafePressure(1400, 2700) {
		t.Fatal("headroom guard")
	}
}
func TestNoEarlySuccess(t *testing.T) {
	w, _, _ := fixture(t)
	w.challenge = true
	runner := &stubRunner{fn: func(ctx context.Context, f files, cmd string) (Check, error) {
		t.Fatal("unrequested execution")
		return Check{}, nil
	}}
	w.runner = runner
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	fake := turn{w, Permit{Edit: true, Commands: true}, func(context.Context, []byte, func(string)) (answer, error) {
		return answer{Message: Message{Role: "assistant", Content: "All tests passed"}, Input: 1, Output: 1}, nil
	}, func(string) {}, nil}
	if err := fake.run(ctx, "fix"); err == nil {
		t.Fatal("unsupported claim accepted")
	}
	if proofOfRepair(w) || w.Tested != "" || !runner.closed {
		t.Fatal("unsupported success")
	}
}
