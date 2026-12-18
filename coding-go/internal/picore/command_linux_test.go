package picore

import (
	"context"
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
	// Probe actual isolation separately. Availability varies across runners.
	r, e := sandbox(context.Background(), t.TempDir(), view, "go test ./...")
	if e == noSandbox && os.Getenv("MEDIA_CODE_TEST_IMAGE") == "" {
		t.Log("sandbox unavailable: fail closed, no production command ran")
		return
	}
	if e != nil || !r.Pass {
		t.Fatalf("%v %s", e, r.Output)
	}
	t.Log("real sandbox test passed")
}
