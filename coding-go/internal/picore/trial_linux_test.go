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

// These are fixed, manually reviewed public Go files. Never build a session,
// credential directory, supplied path or live provider response in this test.
func TestReviewedCaptionChanges(t *testing.T) {
	copyFiles := func(f files, names ...string) files {
		result := f.clone()
		for _, name := range names {
			b, e := os.ReadFile(filepath.Join("testdata", "caption", name))
			if e != nil {
				t.Fatal(e)
			}
			result[name] = string(b)
		}
		return result
	}
	run := func(name string, f files, want bool, expected string) {
		t.Helper()
		d := t.TempDir()
		for n, s := range f {
			if e := os.WriteFile(filepath.Join(d, n), []byte(s), 0600); e != nil {
				t.Fatal(e)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "test", "-count=1", "-p=1", "-timeout=12s", "-json", "./...")
		cmd.Dir = d
		cmd.Env = append(os.Environ(), "GOPROXY=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOMAXPROCS=1")
		data, e := cmd.CombinedOutput()
		result := testReport(data, "go test ./...", e == nil)
		if ctx.Err() != nil || result.Pass != want || !strings.Contains(result.Output, expected) {
			t.Fatalf("%s: %v %s", name, e, result.Output)
		}
		t.Logf("%s: pass=%t, verified %s", name, result.Pass, expected)
	}
	baseline := captionProject()
	run("regression on original", copyFiles(baseline, "frames_test.go"), false, "1750, 24) = 24, want 42")
	repaired := copyFiles(baseline, "frames.go", "frames_test.go")
	run("frame fix", repaired, true, "TestFrames")
	feature := copyFiles(baseline, "cue.go", "preview_test.go")
	run("new feature", feature, true, "TestOverlap")
	all := copyFiles(repaired, "cue.go", "preview_test.go", "independent_test.go")
	run("combined and independent cases", all, true, "TestIndependentPreview")
	// A deliberately wrong implementation must fail the same tests.
	wrong := all.clone()
	wrong["cue.go"] = strings.Replace(all["cue.go"], "return end - start", "return end - start + 1", 1)
	run("off-by-one control", wrong, false, "overlap=201")
}
