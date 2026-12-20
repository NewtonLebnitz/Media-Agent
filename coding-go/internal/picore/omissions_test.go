package picore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func scopeFixture(t *testing.T) (*Workspace, string) {
	t.Helper()
	w, d, _ := fixture(t)
	w.View["x.md"] = "changed"
	w.runner = &stubRunner{fn: func(_ context.Context, f files, cmd string) (Check, error) {
		if len(f) != 1 {
			t.Fatal("filtered content reached runner")
		}
		return Check{Pass: true, Output: "ok"}, nil
	}}
	return w, d
}

func hideTest(t *testing.T, d string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d, "confidential_test.go"), []byte("package demo\nvar x = \"\x1b[32m\""), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestOmittedTestCannotCertifySelection(t *testing.T) {
	w, d := scopeFixture(t)
	hideTest(t, d)
	out, err := w.check(context.Background(), w.View, fullTest)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.verification(0).Status; got != "snapshot only" {
		t.Errorf("got %q for filtered test", got)
	}
	diff, err := w.diff(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "snapshot only") || !strings.Contains(diff, "snapshot only") || strings.Contains(out+diff, "confidential") {
		t.Errorf("misleading or unsafe output %q %q", out, diff)
	}
	if _, err := w.apply(); err == nil {
		t.Error("applied incomplete check")
	}
}

func TestOmittedTestAfterReview(t *testing.T) {
	w, d := scopeFixture(t)
	if _, err := w.check(context.Background(), w.View, fullTest); err != nil || w.verification(0).Status != "full suite passed" {
		t.Fatal(err)
	}
	if _, err := w.diff(nil); err != nil {
		t.Fatal(err)
	}
	hideTest(t, d)
	if _, err := w.apply(); err == nil || !strings.Contains(err.Error(), "snapshot only") {
		t.Fatal("stale approval", err)
	}
	if b, err := os.ReadFile(filepath.Join(d, "x.md")); err != nil || string(b) != "base" || w.LastApply != "" {
		t.Fatal("source touched")
	}
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	if err := w.start(w.ID, false); err != nil || w.Tested != "" || w.Omissions.TestFiles != 1 {
		t.Fatal(err, w.Tested, w.Omissions)
	}
}

func TestOmittedTestReviewAndResume(t *testing.T) {
	w, d := scopeFixture(t)
	hideTest(t, d)
	if _, err := w.check(context.Background(), w.View, fullTest); err != nil {
		t.Fatal(err)
	}
	if _, err := w.check(context.Background(), w.View, "go build ./..."); err != nil {
		t.Fatal(err)
	}
	w.Task = &TaskState{Status: "running"}
	b, err := packet(w, Permit{true, true}, 2)
	w.Task = nil
	if err != nil || !strings.Contains(string(b), "snapshot only") || strings.Contains(string(b), "Full suite passed") || strings.Contains(string(b), "confidential") {
		t.Fatal("unsafe or misleading model prompt", err)
	}
	report := w.verification(0)
	if report.Status != "snapshot only" || report.Omissions.TestFiles != 1 || w.outcome(nil, 0) != "snapshot only" {
		t.Fatal(report)
	}
	diff, err := w.inspectDiff("git diff")
	if err != nil {
		t.Fatal(err)
	}
	checks, err := w.local(context.Background(), "/checks", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{diff, w.info(), w.checkHandoff(w.Checks[0]), report.summary(), checks} {
		if strings.Contains(s, "confidential") || strings.Contains(strings.ToLower(s), "full suite passed") || !strings.Contains(s, "snapshot only") {
			t.Error(s)
		}
	}
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(d, "confidential_test.go")); err != nil {
		t.Fatal(err)
	}
	if err := w.start(w.ID, false); err != nil || w.Tested != "" {
		t.Fatal("omitted pass promoted", err)
	}
	if _, err := w.diff(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.apply(); err == nil {
		t.Fatal("stale evidence accepted")
	}
}

func TestOmittedTestFailureWins(t *testing.T) {
	w, d := scopeFixture(t)
	hideTest(t, d)
	if err := w.start("", false); err != nil {
		t.Fatal(err)
	}
	w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) { return Check{Output: "failure", Exit: 1}, nil }}
	if _, err := w.check(context.Background(), w.View, fullTest); err != nil {
		t.Fatal(err)
	}
	if v := w.verification(0); v.Status != "failed" || v.Omissions.TestFiles != 1 {
		t.Fatal(v)
	}
}

func TestOmittedInventory(t *testing.T) {
	d := t.TempDir()
	for _, dir := range []string{"secrets", ".git"} {
		if err := os.Mkdir(filepath.Join(d, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for n, b := range map[string]string{"good.go": "package demo", "hidden.go": "\x00", "private_test.go": "\x1b", "binary.png": "x", "ignore.md": "\x00", "_unused.go": "\x00", ".etc_test.go": "\x00", "go.sum": "\x00", "secrets/a.go": "package demo", "native.s": "TEXT"} {
		if err := os.WriteFile(filepath.Join(d, n), []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var g GoOmissions
	f, _, err := scanSnapshot(d, &g)
	if err != nil || len(f) != 1 || g != (GoOmissions{TestFiles: 1, Sources: 3, UnknownDirs: 1}) {
		t.Fatal(g, err, len(f))
	}
}

func TestOmittedNonGoEditing(t *testing.T) {
	w, d := scopeFixture(t)
	if err := os.Mkdir(filepath.Join(d, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := w.diff(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.apply(); err != nil {
		t.Fatal(err)
	}
	w.View["new.go"] = "package example"
	if _, err := w.diff(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.apply(); err == nil {
		t.Fatal("untested Go edit with unknown scope")
	}
}
