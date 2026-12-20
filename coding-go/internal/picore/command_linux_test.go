package picore

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResultClassification(t *testing.T) {
	for _, s := range []string{"", "PASS", "{\"Action\":\"pass\",\"Package\":\"p\"}", "{\"Action\":\"pass\",\"Package\":\"p\",\"Test\":\"X\"}", "{\"Action\":\"skip\"}"} {
		if testReport([]byte(s), "go test .", true).Pass {
			t.Fatal("false positive")
		}
	}
}
func TestReviewedGoFixture(t *testing.T) {
	// Hand-written, dependency-free test project. Never execute model input here.
	root := t.TempDir()
	view := files{"go.mod": "module example.invalid/check\n\ngo 1.25\n", "time.go": "package demo\nfunc Units(ms int) int { return ms/1000*1000 }\n",
		"time_test.go": "package demo\nimport \"testing\"\nfunc TestTime(t *testing.T){if Units(1750)!=1750{t.Error(\"lost milliseconds\")}}\n"}
	for i, want := range []bool{false, false, true} {
		if i == 1 {
			view["time.go"] = "package demo\nfunc Units(ms int) int {return ms/100*100}\n"
		}
		if i == 2 {
			view["time.go"] = "package demo\nfunc Units(ms int) int {return ms}\n"
		}
		for n, body := range view {
			if e := os.WriteFile(filepath.Join(root, n), []byte(body), 0600); e != nil {
				t.Fatal(e)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		command := exec.CommandContext(ctx, "go", "test", "-json", "-count=1", "-p=1", "-timeout=10s", "./...")
		command.Dir = root
		command.Env = append(os.Environ(), "GOPROXY=off", "GOTOOLCHAIN=local", "GOMAXPROCS=1")
		out, e := command.CombinedOutput()
		cancel()
		r := testReport(out, "go test ./...", e == nil)
		if r.Pass != want || !want && !strings.Contains(r.Output, "lost milliseconds") {
			t.Fatal(r.Output)
		}
		t.Logf("fixture %d, pass %t", i, r.Pass)
	}
	// In CI, drive the real command tool through a failing and a passing test
	// on the working copy. Only the model decisions are scripted.
	if os.Getenv("MEDIA_CODE_TEST_IMAGE") == "" {
		r, e := sandbox(context.Background(), t.TempDir(), view, "go test ./...")
		if e == noSandbox {
			t.Log("sandbox unavailable: fail closed, no production command ran")
			return
		}
		if e != nil || !r.Pass {
			t.Fatalf("%v %s", e, r.Output)
		}
		return
	}
	w, e := openWorkspace(root, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer w.close()
	bad := "ms/1000*1000"
	brokenSource := strings.Replace(view["time.go"], "return ms", "return "+bad, 1)
	if e = os.WriteFile(filepath.Join(root, "time.go"), []byte(brokenSource), 0600); e != nil {
		t.Fatal(e)
	}
	if e = w.start("", false); e != nil {
		t.Fatal(e)
	}
	ops := []Function{
		{"bash", `{"command":"go test ./..."}`},
		{"read", `{"path":"time.go"}`},
		{"edit", `{"path":"time.go","oldText":"ms/1000*1000","newText":"ms"}`},
		{"write", `{"path":"README.md","content":"Preserve milliseconds."}`},
		{"bash", `{"command":"go test ./..."}`},
	}
	i := 0
	modelStep := func(_ context.Context, body []byte, _ func(string)) (answer, error) {
		var req struct{ Messages []Message }
		if json.Unmarshal(body, &req) != nil || len(req.Messages) == 0 {
			t.Fatal("bad packet")
		}
		last := req.Messages[len(req.Messages)-1].Content
		if i == 1 && !strings.Contains(last, "lost milliseconds") || i == 5 && !strings.Contains(last, "TESTS PASSED") {
			t.Fatal(last)
		}
		a := answer{Message: Message{Role: "assistant"}, Input: 1, Output: 1}
		if i < len(ops) {
			a.Message.Calls = []Call{{fmt.Sprint(i), "function", ops[i]}}
		} else {
			a.Message.Content = "Checked"
		}
		i++
		return a, nil
	}
	run := turn{w, Permit{Edit: true, Commands: true}, modelStep, func(string) {}, nil}
	if e = run.run(context.Background(), "Fix timing and document it."); e != nil {
		t.Fatal(e)
	}
	if i != 6 || w.Tested != fingerprint(w.View) || w.View["time.go"] != view["time.go"] {
		t.Fatal("incomplete repair")
	}
	if _, e = w.diff(nil); e != nil {
		t.Fatal(e)
	}
	if _, e = w.apply(); e != nil {
		t.Fatal(e)
	}
	t.Log("real sandbox test passed: failing test, read, edit, write, passing test and apply")
	focus := files{"go.mod": view["go.mod"], "checks/lib.go": "package focused\nfunc N()int{return 7}\n", "checks/focus_test.go": "package focused\nimport \"testing\"\nfunc TestA(t *testing.T){}\nfunc TestAB(t *testing.T){t.Fatal(\"wrong selection\")}\n"}
	for _, c := range []struct {
		name string
		want bool
	}{{"go test ./checks -run TestA", true}, {"go test -run TestMissing ./checks", false}, {"go test ./checks", false}, {"go build ./checks", true}} {
		got, err := sandbox(context.Background(), t.TempDir(), focus, c.name)
		if err != nil || got.Pass != c.want {
			t.Fatalf("%s: %v %s", c.name, err, got.Output)
		}
	}
	focus["checks/lib.go"] = "package focused\nfunc N() int {return unknownName}\n"
	broken, err := sandbox(context.Background(), t.TempDir(), focus, "go build ./checks")
	if err != nil || broken.Pass || broken.Exit == 0 || !strings.Contains(broken.Output, "unknownName") {
		t.Fatalf("invalid library build: %v %s", err, broken.Output)
	}
	t.Log("focused checks: exact pass, empty selection rejected, package failure, valid and broken library builds")
}

// A pipe reader need not implement io.WriterTo. Do not let io.Copy bypass Write.
func TestCommandOutputBound(t *testing.T) {
	var dst capped
	const limit = 256 << 10
	src := struct{ io.Reader }{strings.NewReader(strings.Repeat("x", limit+1))}
	if _, err := io.Copy(&dst, src); err == nil || !dst.overflow || dst.data.Len() > limit {
		t.Fatal("uncapped command output")
	}
	var exact capped
	if _, err := io.Copy(&exact, strings.NewReader(strings.Repeat("x", limit))); err != nil || exact.overflow || exact.data.Len() != limit {
		t.Fatal("valid output rejected")
	}
}

func TestDownloadLinksRefused(t *testing.T) {
	d := t.TempDir()
	trusted := filepath.Join(d, "downloads")
	leaf := filepath.Join(trusted, "example.org", "lib", "@v")
	if err := os.MkdirAll(leaf, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(moduleSource, trusted)
	external := filepath.Join(d, "outside")
	if err := os.WriteFile(external, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	for i, link := range []func(string, string) error{os.Link, os.Symlink} {
		version := fmt.Sprintf("v1.2.%d", i)
		if err := link(external, filepath.Join(leaf, version+".zip")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(leaf, version+".mod"), []byte("module example.org/lib"), 0600); err != nil {
			t.Fatal(err)
		}
		line := "example.org/lib " + version
		digest := " h1:" + strings.Repeat("A", 43) + "=\n"
		view := files{"go.mod": "module example.org/project", "go.sum": line + digest + line + "/go.mod" + digest}
		if _, err := stageModules(context.Background(), view, filepath.Join(d, "out")); err != errModules {
			t.Fatal("staged a link", err)
		}
	}
}
