package picore

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewBatchBudget(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["x.md"] = strings.Repeat("审查", 1650)
	w.online = true
	w.requestLimit = 2
	w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) { return Check{Pass: true}, nil }}
	step := 0
	tr := turn{w, Permit{true, true}, func(_ context.Context, b []byte, _ func(string)) (answer, error) {
		step++
		m := Message{Role: "assistant"}
		if step == 1 {
			m.Calls = []Call{{"t", "function", Function{"bash", `{"command":"go test ./..."}`}}}
		} else {
			for i := 1; i <= 4; i++ {
				if !strings.Contains(string(b), fmt.Sprintf("Diff page %d/4", i)) {
					t.Fatalf("page %d missing", i)
				}
			}
			m.Content = "[review " + w.Tested[:12] + "]\nChecked the copy and risks."
		}
		return answer{m, 100, 12}, nil
	}, func(string) {}, nil}
	if e := tr.run(context.Background(), "review"); e != nil || step != 2 || !w.Task.Review.Acknowledged {
		t.Fatal(e, step)
	}
}

func TestBoundedReviewBatch(t *testing.T) {
	w, _, _ := fixture(t)
	w.online = true
	w.Task = &TaskState{Requests: 1}
	w.View["x.md"] = strings.Repeat("x", 30500)
	w.Tested = fingerprint(w.View)
	w.currentPass = w.Tested
	p := Permit{true, true}
	if got := w.reviewBatch(Permit{}, fullTest, "pass", true); got != "pass" || w.Task.Review != nil {
		t.Fatal("scope")
	}
	first := w.reviewBatch(p, fullTest, "pass", true)
	if w.Task.Review.Delivered != 8 || strings.Contains(first, "Diff page 9/") || w.finalOnly(p, 1) {
		t.Fatal("overdelivery")
	}
	w.Task.Requests++
	for _, n := range []int{10, 9} {
		cmd := fmt.Sprintf("git diff --page %d", n)
		out, _ := w.inspectDiff(cmd)
		w.reviewBatch(p, cmd, out, false)
		if n == 10 && w.Task.Review.Delivered != 8 {
			t.Fatal("gap ignored")
		}
	}
	tag := "[review " + w.Tested[:12] + "]\nReviewed"
	if w.Task.Review.Delivered != 10 || w.acknowledge(tag) {
		t.Fatal("premature receipt")
	}
	w.Task.Requests++
	w.View["x.md"] = "late change"
	if w.acknowledge(tag) {
		t.Fatal("stale receipt")
	}
}

func TestTaskScopedReplay(t *testing.T) {
	for _, mode := range []string{"both", "control", "prior", "tamper"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := fixture(t)
			w.Base = files{"go.mod": "module a\n", "m.go": "package m\nconst N=0"}
			w.View = w.Base.clone()
			w.View["m.go"] = "package m\nconst N=1"
			w.View["reg_test.go"] = "package m\nfunc TestOld(){}\n"
			w.captureStart()
			w.NeedsReplay = true
			data, _ := json.Marshal(w.Session)
			var saved Session
			if err := json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			w.Session = &saved
			w.View["m.go"] = "package m\nconst N=2"
			w.View["reg_test.go"] += "func TestControl(){}\nfunc TestOne(){}\nfunc TestTwo(){}\n"
			if mode == "tamper" {
				w.StartDelta["m.go"] = "package m"
			}
			w.runner = &stubRunner{fn: func(_ context.Context, v files, cmd string) (Check, error) {
				if cmd == fullTest {
					return Check{Pass: true, PassedTests: map[string]bool{"a\x00TestOld": true, "a\x00TestControl": true, "a\x00TestOne": true, "a\x00TestTwo": true}}, nil
				}
				if cmd != "go test ." || !strings.HasSuffix(v["m.go"], "N=1") || v["reg_test.go"] != w.View["reg_test.go"] {
					t.Fatal(cmd, v)
				}
				if mode == "control" {
					return Check{Pass: true}, nil
				}
				if mode == "prior" {
					return Check{Exit: 1, FailedKeys: map[string]bool{"a\x00TestOld": true}}, nil
				}
				return Check{Exit: 1, FailedKeys: map[string]bool{"a\x00TestOne": true, "a\x00TestTwo": true}}, nil
			}}
			_, e := w.check(context.Background(), w.View, fullTest)
			if mode != "both" {
				if e == nil || w.Tested != "" {
					t.Fatal("false pass")
				}
				return
			}
			if e != nil || strings.Join(w.Checks[0].Replay.Matches, ",") != "reg_test.go TestOne,reg_test.go TestTwo" {
				t.Fatal(e, w.Checks)
			}
		})
	}
}

func TestSSHProfileAndEvidence(t *testing.T) {
	w, _, _ := fixture(t)
	p := sshProfile{Project: w.dir, Base: fingerprint(w.Base), Host: "example.org", User: "worker", Port: 22, Directory: "/srv/check", Python: "/usr/bin/python3", Digest: strings.Repeat("a", 64)}
	for _, s := range []string{"-oProxyCommand=x", "bad host", "a;exit", "a\nx", "@host", "$(x)"} {
		bad := p
		bad.Host = s
		if bad.valid(w.dir, w.Base) {
			t.Fatal(s)
		}
		bad = p
		bad.Directory = "/srv/" + s
		if bad.valid(w.dir, w.Base) {
			t.Fatal(s)
		}
	}
	b, _ := json.Marshal(p)
	for _, dir := range []string{w.dir, t.TempDir()} {
		name := filepath.Join(dir, "runner.json")
		if e := os.WriteFile(name, b, 0600); e != nil {
			t.Fatal(e)
		}
		if (w.loadSSH(name) == nil) != (dir != w.dir) {
			t.Fatal(dir)
		}
	}
	w.Base["a.md"] = "drift"
	if _, e := w.openRunner(context.Background()); e == nil {
		t.Fatal("stale pin")
	}
	for _, rc := range []int{0, 1, 125, 255} {
		if c, e := remoteReport(rc, []byte("bad json"), nil, fullTest); c.Pass || len(c.FailedKeys) > 0 || rc > 1 && e == nil {
			t.Fatal(rc)
		}
	}
	if _, e := remoteReport(0, nil, []byte("unexpected"), "go build ."); e == nil {
		t.Fatal("stderr ignored")
	}
}
func TestSeedComparison(t *testing.T) {
	stream := func(test, seed string) []byte {
		return []byte(fmt.Sprintf(`{"Action":"start","Package":"p"}
{"Action":"run","Package":"p","Test":"%s"}
{"Action":"pass","Package":"p","Test":"%s"}
{"Action":"run","Package":"p","Test":"%s"}
{"Action":"skip","Package":"p","Test":"%s"}
{"Action":"pass","Package":"p"}`, test, test, seed, seed))
	}
	orig := stream("TestKeep", "FuzzA/seed#10")
	clean := compareReport(orig, fullTest, true, nil, true)
	if !clean.Pass || len(clean.SeedSkips) != 1 || testReport(orig, fullTest, true).Pass || !compareReport(orig, fullTest, true, &clean, false).Pass {
		t.Fatal(clean)
	}
	for _, v := range [][]byte{stream("TestOther", "FuzzA/seed#10"), stream("TestKeep", "FuzzA/seed#11"), stream("TestKeep", "TestSkip"), append(orig, 'x')} {
		if compareReport(v, fullTest, true, &clean, false).Pass {
			t.Fatal(string(v))
		}
	}
	if compareReport(stream("TestKeep", "TestSkip"), fullTest, true, nil, true).Pass {
		t.Fatal("ordinary skip on pristine suite")
	}
}
func TestReplayRetainsOriginalFailures(t *testing.T) {
	w, _, _ := fixture(t)
	w.Base = files{"go.mod": "module a\n", "m.go": "package m\nconst N=0"}
	w.View = w.Base.clone()
	w.captureStart()
	w.NeedsReplay = true
	w.View["m_test.go"] = "package m\nfunc TestFirst(){}\nfunc TestSecond(){}\n"
	w.observeFailure(w.View, Check{Exit: 1, FailedKeys: map[string]bool{"a\x00TestSecond": true}})
	if len(w.ObservedRed) != 1 {
		t.Fatal(w.ObservedRed)
	}
	w.View["m.go"] = "package m\nconst N=1"
	w.runner = &stubRunner{fn: func(_ context.Context, v files, cmd string) (Check, error) {
		if cmd == fullTest {
			return Check{Pass: true, PassedTests: map[string]bool{"a\x00TestFirst": true, "a\x00TestSecond": true}}, nil
		}
		return Check{Exit: 1, FailedKeys: map[string]bool{"a\x00TestFirst": true}}, nil
	}}
	if _, e := w.check(context.Background(), w.View, fullTest); e == nil || w.Tested != "" {
		t.Fatal("different failure substituted")
	}
	w.captureStart()
	if len(w.ObservedRed) != 0 {
		t.Fatal("new task retained prior evidence")
	}
}
