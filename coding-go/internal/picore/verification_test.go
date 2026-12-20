package picore

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestUnchangedChecks(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cmds    []string
		results []string
		want    error
		status  string
	}{
		{"discussion", nil, nil, nil, "answered"},
		{"build unresolved", []string{"go build ./...", fullTest}, []string{"fail", "pass"}, errCheckFailed, "checks failed"},
		{"last turn", []string{"go build ./...", fullTest}, []string{"fail", "pass"}, errCheckFailed, "checks failed"},
		{"build retried", []string{"go build ./...", "go build ./...", fullTest}, []string{"fail", "pass", "pass"}, nil, "full check passed"},
		{"failure", []string{fullTest}, []string{"fail"}, errCheckFailed, "checks failed"},
		{"incomplete", []string{fullTest}, []string{"error"}, errUnverified, "unverified"},
		{"build after failure", []string{fullTest, "go build ./..."}, []string{"fail", "pass"}, errCheckFailed, "checks failed"},
		{"focus after failure", []string{fullTest, "go test . -run TestX"}, []string{"fail", "pass"}, errCheckFailed, "checks failed"},
		{"full recovery", []string{fullTest, fullTest}, []string{"fail", "pass"}, nil, "full check passed"},
		{"focus only", []string{"go test . -run TestX"}, []string{"pass"}, nil, "answered"},
		{"new failure", []string{fullTest, "go test . -run TestX"}, []string{"pass", "fail"}, errCheckFailed, "checks failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := fixture(t)
			w.Base["go.mod"] = "module sample\n"
			w.Base["x.go"] = "package sample"
			w.View = w.Base.clone()
			w.online = true
			if tc.name == "last turn" {
				w.requestLimit = 2
			}
			w.Checks = []CheckRecord{{Snapshot: fingerprint(w.View), Command: fullTest, Status: "failed"}}
			i := 0
			w.runner = &stubRunner{fn: func(_ context.Context, _ files, cmd string) (Check, error) {
				r := tc.results[i]
				i++
				if r == "error" {
					return Check{}, errors.New("runner stopped")
				}
				if r == "fail" {
					return Check{Exit: 1, FailedTest: "TestX"}, nil
				}
				return Check{Pass: true}, nil
			}}
			step := 0
			tr := turn{w, Permit{true, true}, func(_ context.Context, b []byte, _ func(string)) (answer, error) {
				m := Message{Role: "assistant", Content: "Diagnosis"}
				if step < len(tc.cmds) {
					m.Content = ""
					m.Calls = []Call{{string(rune('A' + step)), "function", Function{"bash", `{"command":"` + tc.cmds[step] + `"}`}}}
				}
				step++
				return answer{m, 120, 15}, nil
			}, func(string) {}, nil}
			err := tr.run(context.Background(), "Investigate and report")
			if !errors.Is(err, tc.want) || w.Task.Status != tc.status || i != len(tc.cmds) || tc.name != "last turn" && w.History[len(w.History)-1].Content != "Diagnosis" {
				t.Fatalf("err %v status %s runs %d", err, w.Task.Status, i)
			}
		})
	}
}

func TestNoRepeatedGapInReview(t *testing.T) {
	middle := strings.Repeat("untouched\n", 1400)
	d, pages, e := copyDiff(files{"x.go": "new\n" + middle + "end"}, files{"x.go": "old\n" + middle + "orig"}, "git diff")
	if e != nil || pages != 1 || !strings.Contains(d, "@@ line 1402 @@") || !strings.Contains(d, `+ "end"`) || !strings.Contains(d, `- "old"`) || strings.Contains(d, "untouched") {
		t.Fatalf("pages %d %v", pages, e)
	}
}

func TestVerificationFacts(t *testing.T) {
	w, _, _ := fixture(t)
	f := fingerprint(w.View)
	w.Tested = f
	w.currentPass = f
	w.Checks = []CheckRecord{
		{Snapshot: "other", Command: fullTest, Status: "failed"},
		{Snapshot: f, Command: fullTest, Status: "failed"},
		{Snapshot: f, Command: fullTest, Status: "passed", NewTest: "api_test.go TestContract", Replay: &ReplayRecord{Matched: true}},
	}
	v := w.verification(0)
	if v.Checks != 2 || v.Failed != 1 || !v.RegressionMatched || !strings.Contains(v.summary(), "TestContract") || v.Status != "full suite passed" {
		t.Fatal(v)
	}
	if w.verification(3).Status != "unchecked" {
		t.Fatal("leaked earlier evidence")
	}
	w.View["x.md"] = "v2"
	v = w.verification(0)
	if v.Status != "unchecked" || v.NewTest != "" || v.RegressionMatched {
		t.Fatal("old proof", v)
	}
	w.View = w.Base.clone()
	w.Tested = ""
	w.currentPass = ""
	if v = w.verification(0); v.Status == "full suite passed" || v.NewTest != "" {
		t.Fatal("invalidated proof", v)
	}
}

func TestVerificationGuidance(t *testing.T) {
	w, _, _ := fixture(t)
	for _, tc := range []struct {
		permit Permit
		want   bool
	}{{Permit{true, true}, true}, {Permit{}, false}, {Permit{Edit: true}, false}} {
		b, e := packet(w, tc.permit, 3)
		if e != nil || strings.Contains(string(b), "counterexample") != tc.want {
			t.Fatal(e, tc)
		}
	}
	w.challenge = true
	b, e := packet(w, Permit{true, true}, 3)
	if e != nil || strings.Contains(string(b), "counterexample") {
		t.Fatal("changed exercise", e)
	}
}

func TestVerificationRecheck(t *testing.T) {
	w, _, _ := fixture(t)
	w.online = true
	w.View["x.md"] = "v2"
	f := fingerprint(w.View)
	w.Task = &TaskState{Requests: 2}
	w.currentPass = f
	w.Tested = f
	w.Checks = []CheckRecord{{Command: fullTest, Snapshot: f, Status: "passed", NewTest: "api_test.go TestContract"}}
	a := w.reviewOutput(Permit{true, true}, fullTest, "ok", true)
	if !strings.Contains(a, "TestContract") {
		t.Fatal(a)
	}
	w.Task.Requests++
	if !w.acknowledge("[review " + f[:12] + "]\nVerified") {
		t.Fatal("not acknowledged")
	}
	w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) { return Check{Exit: 1}, nil }}
	w.Base["go.mod"] = "module sample"
	w.View["go.mod"] = "module sample"
	w.Base["x.go"] = "package sample"
	w.View["x.go"] = "package sample"
	f = fingerprint(w.View)
	w.currentPass = f
	w.Tested = f
	w.reviewOutput(Permit{true, true}, fullTest, "ok", true)
	w.Task.Requests++
	if !w.acknowledge("[review " + f[:12] + "]\nVerified") {
		t.Fatal("precondition")
	}
	if _, e := w.check(context.Background(), w.View, fullTest); e != nil {
		t.Fatal(e)
	}
	if w.acknowledge("[review "+f[:12]+"]\nVerified") || w.Task.Review != nil || w.verification(1).Status != "failed" {
		t.Fatal("stale review")
	}
}

func TestVerificationTransformLeads(t *testing.T) {
	w, _, _ := fixture(t)
	w.Base["used.go"] = "package p\n//line wrong.go:99\nfunc f(){ norm.ReplaceAll(nil,nil); norm.ReplaceAll(nil,nil) }"
	w.Base["other.go"] = "package p\nfunc f(){other.Clean(x)}"
	w.View = w.Base.clone()
	w.View["x.go"] = `package p
// fake.Clean()
var norm=regexp.MustCompile("hidden-literal")
var text="other.ToUpper(x)"`
	w.View["x_test.go"] = "package p\nfunc f(){test.Trim(x)}"
	w.View["bad.go"] = "package"
	w.seen["used.go"] = "read"
	s := w.transformLeads()
	if strings.Count(s, "norm.ReplaceAll") != 1 || !strings.Contains(s, "used.go:3") || !strings.Contains(s, "x.go:3 regexp.MustCompile") {
		t.Fatal(s)
	}
	for _, bad := range []string{"wrong.go", "other.", "fake.", "hidden-literal", "test.Trim"} {
		if strings.Contains(s, bad) {
			t.Fatal(s)
		}
	}
	for i := 0; i < 28; i++ {
		w.View[string(rune('a'+i))+"f.go"] = "package p\nfunc f(){path.Clean(x)}"
	}
	if len(w.transformLeads()) > 700 || strings.Count(w.transformLeads(), "path.Clean") > 8 {
		t.Fatal("too many hints")
	}
	w.allowed = map[string]bool{"bash": true}
	if w.transformLeads() != "" {
		t.Fatal("read disabled")
	}
}

func TestVerificationEarlyReview(t *testing.T) {
	w, _, _ := fixture(t)
	w.online = true
	w.View["a.go"] = "package p\nvar rule=regexp.MustCompile(s)"
	w.View["long.md"] = strings.Repeat("x", 7200)
	w.Task = &TaskState{Requests: 1}
	scope := Permit{true, true}
	w.Tested = fingerprint(w.View)
	if !strings.Contains(w.reviewRules(scope), "Prior turns do not count") || w.reviewRules(Permit{}) != "" {
		t.Fatal("wrong resume guidance")
	}
	w.currentPass = w.Tested
	first := w.reviewOutput(scope, fullTest, "ok", true)
	if w.Task.Review.Pages < 2 || !strings.Contains(first, "a.go:2 regexp.MustCompile") {
		t.Fatal("late lead")
	}
	if !strings.Contains(w.reviewRules(scope), "first page") {
		t.Fatal("no early follow-up")
	}
	next, _ := w.inspectDiff("git diff --page 2")
	if w.reviewOutput(scope, "git diff --page 2", next, false) != next {
		t.Fatal("duplicate hint")
	}
}

func TestVerificationPartialReminder(t *testing.T) {
	for _, recover := range []bool{true, false} {
		w, _, _ := fixture(t)
		w.online = true
		w.View["x.md"] = "change"
		w.Base["go.mod"] = "module sample"
		w.Base["x.go"] = "package sample"
		w.View["go.mod"] = w.Base["go.mod"]
		w.View["x.go"] = w.Base["x.go"]
		w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) { return Check{Pass: true}, nil }}
		step := 0
		tr := turn{w, Permit{true, true}, func(_ context.Context, b []byte, _ func(string)) (answer, error) {
			step++
			m := Message{Role: "assistant", Content: "Done"}
			if step == 1 || step == 3 && recover {
				cmd := "go test . -run TestX"
				if step == 3 {
					cmd = fullTest
				}
				m.Content = ""
				m.Calls = []Call{{string(rune('A' + step)), "function", Function{"bash", `{"command":"` + cmd + `"}`}}}
			}
			if step == 3 && !strings.Contains(string(b), "Only partial checks") {
				t.Fatal("missing guidance")
			}
			if step == 4 {
				m.Content = "[review " + w.Tested[:12] + "]\nReview"
			}
			return answer{m, 20, 20}, nil
		}, func(string) {}, nil}
		err := tr.run(context.Background(), "change")
		if recover && (err != nil || step != 4 || !w.Task.Review.Acknowledged) {
			t.Fatal(err, step)
		}
		if !recover && (err != errUnverified || step != 3) {
			t.Fatal(err, step)
		}
	}
}
