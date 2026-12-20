package picore

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestReviewBaseline(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["x.md"] = "changed"
	w.Test = fullTest
	w.Tested = fingerprint(w.View)
	cmd := func(s string) (string, error) {
		return w.execute(context.Background(), Call{Function: Function{"bash", `{"command":"` + s + `"}`}}, Permit{true, true})
	}
	for _, s := range []string{"git diff", "git diff -- x.md", "git diff --stat", "git diff --stat && git diff -- x.md"} {
		v, e := cmd(s)
		if e != nil || strings.Contains(v, "No passing") || !strings.Contains(v, "x.md") || w.matching() {
			t.Errorf("%s: %v %s", s, e, v)
		}
	}
	if !pathOK("templates/page.tpl") || pathOK("../a.tpl") {
		t.Error("template")
	}
}

func TestReviewPages(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["x.md"] = strings.Repeat("审查", 1650)
	w.Tested = fingerprint(w.View)
	w.currentPass = w.Tested
	w.Task = &TaskState{Requests: 1}
	w.online = true
	all := Permit{true, true}
	if s := w.reviewOutput(Permit{}, "go test ./...", "test", true); s != "test" || w.Task.Review != nil {
		t.Fatal("scope")
	}
	text := w.reviewOutput(all, fullTest, "ok", true)
	r := w.Task.Review
	if !strings.Contains(text, "Diff page 1/") || r.Pages < 3 || r.Delivered != 1 || !textOK(text) {
		t.Fatal("page 1")
	}
	tag := "[review " + w.Tested[:12] + "]\nScope and risks checked"
	w.Task.Requests++
	for _, cmd := range []string{"git diff --page 3", "git diff --stat", "git diff -- x.md", "git diff --page 2"} {
		v, e := w.inspectDiff(cmd)
		if e != nil {
			t.Fatal(e)
		}
		if cmd == "git diff --page 2" {
			v = "truncated"
		}
		w.reviewOutput(all, cmd, v, false)
	}
	if r.Delivered != 1 || w.acknowledge(tag) {
		t.Fatal("partial review")
	}
	for i := 2; i <= r.Pages; i++ {
		cmd := fmt.Sprintf("git diff --page %d", i)
		v, e := w.inspectDiff(cmd)
		if e != nil || len(v) > 4096 || !textOK(v) {
			t.Fatal("page", i, e)
		}
		w.reviewOutput(all, cmd, v, false)
	}
	if w.acknowledge(tag) {
		t.Fatal("not sent yet")
	}
	w.Task.Requests++
	if w.acknowledge("done") || !w.acknowledge(tag) || w.matching() {
		t.Fatal("acknowledgement")
	}
	w.View["x.md"] += "!"
	if w.acknowledge(tag) || w.reviewStatus() != "stale" {
		t.Fatal("stale review")
	}
}
func TestReviewLoop(t *testing.T) {
	for _, tc := range []string{"complete", "forgot", "refused", "budget", "edit again"} {
		t.Run(tc, func(t *testing.T) {
			w, _, _ := fixture(t)
			w.View["x.md"] = "after"
			w.online = true
			w.requestLimit = 4
			if tc == "budget" {
				w.requestLimit = 1
			}
			w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) { return Check{Pass: true}, nil }}
			step := 0
			tr := turn{w, Permit{true, true}, func(_ context.Context, b []byte, _ func(string)) (answer, error) {
				step++
				m := Message{Role: "assistant"}
				switch {
				case step == 1:
					m.Calls = []Call{{"t", "function", Function{"bash", `{"command":"go test ./..."}`}}}
				case step == 2 && tc == "edit again":
					w.seen["x.md"] = hash([]byte("after"))
					m.Calls = []Call{{"e", "function", Function{"edit", `{"path":"x.md","oldText":"after","newText":"next"}`}}}
				case tc == "refused" || tc == "forgot" && step == 2 || tc == "edit again":
					m.Content = "done"
				default:
					if !strings.Contains(string(b), "Diff page 1/1") {
						t.Fatal("evidence missing")
					}
					m.Content = "[review " + w.Tested[:12] + "]\nScope checked. Browser unverified."
				}
				return answer{m, 100, 12}, nil
			}, func(string) {}, nil}
			e := tr.run(context.Background(), "fix")
			switch tc {
			case "budget", "refused":
				if e != errReview || w.Task.Status != "review incomplete" || w.Tested == "" || step > 3 {
					t.Fatal(e, step)
				}
			case "edit again":
				if e != errUnverified || w.Tested != "" {
					t.Fatal(e)
				}
			default:
				if e != nil || !w.Task.Review.Acknowledged || w.matching() {
					t.Fatal(e)
				}
			}
		})
	}
}
func TestReviewLimits(t *testing.T) {
	for _, cmd := range []string{"git diff --page 0", "git diff --page 2", "git diff --stat && go test ./...", "git diff --stat && git diff -- x.go | head", "git diff --stat && git diff -- ../a.go"} {
		if _, _, e := copyDiff(files{"x.go": "a"}, files{}, cmd); e == nil {
			t.Fatal(cmd)
		}
	}
	hint := addedGoNames(files{"a.go": "package a;func Old(){}"}, files{"a.go": "package a;func Old(){};func (s S) New(){};func hidden(){}", "b_test.go": "package a;func TestX(){}"})
	if !strings.Contains(hint, "New") || strings.Contains(hint, "Old") || strings.Contains(hint, "hidden") || strings.Contains(hint, "TestX") {
		t.Fatal(hint)
	}
}
