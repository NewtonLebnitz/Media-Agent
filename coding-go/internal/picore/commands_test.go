package picore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestFocusedGoGrammar(t *testing.T) {
	view := files{"internal/sub/x_test.go": "package sub", "root.go": "package p"}
	for _, s := range []string{"go test ./...", "go test .", "go build ./...", "go test ./internal/sub", "go test ./internal/... -run TestOne", "go test -run TestOne ./internal/sub", "go test -run TestOne", "go build ./internal/sub"} {
		if p, ok := parseGo(s); !ok || !p.in(view) {
			t.Error(s)
		}
	}
	for _, s := range []string{"go test ./../sub", "go test ../..", "go test ./internal2/...", "go test ./internal", "go test ./internal/sub/../x", "go test ./pkg;ls", "go test . | x", "go test . -run Test.*", "go test . -run ^TestA$", "go test -run TestA -exec", "go test -run TestA ./internal/sub\n", "go test ./... -v", "go test ./... -run TestA -run TestB", "go build . -run TestA", "go test -run TestA;ls", "go test  .", "go test ./a/.git", "go test . -run TestA$(ls)", "go test ./... -run -", "go run .", "go test -run", "go test ./internal/sub -run TestA/Part"} {
		if p, ok := parseGo(s); ok && p.in(view) {
			t.Errorf("accepted %q", s)
		}
	}
	w, _, _ := fixture(t)
	w.Base = view
	w.View = view.clone()
	w.runner = &stubRunner{fn: func(ctx context.Context, f files, cmd string) (Check, error) {
		return Check{Pass: true}, nil
	}}
	ctx := context.Background()
	if _, e := w.check(ctx, w.View, "go test ./internal/sub -run TestX"); e != nil || w.Tested != "" {
		t.Fatal(e)
	}
	if _, e := w.check(ctx, w.View, "go test ./..."); e != nil || w.Tested == "" {
		t.Fatal(e)
	}
	if _, e := w.check(ctx, w.View, "go test ./... -run TestOne"); e != nil || w.Tested != fingerprint(w.View) {
		t.Fatal("focused pass lost a current full pass")
	}
}
func TestCopyNavigationAndFormatting(t *testing.T) {
	w, _, _ := fixture(t)
	w.Base = files{"a/f.go": "package a\n", "ab/f.go": "package ab\n", "a/s_test.go": "package a\n"}
	w.View = w.Base.clone()
	w.View["a/f.go"] = "package a\nfunc F()int{return 1}\n"
	w.View["a/b.md"] = "secret body"
	for cmd, want := range map[string]string{"ls ./a": "a/b.md\na/f.go\na/s_test.go", "find . -name *_test.go": "a/s_test.go", "ls missing": "No matching files in the copy."} {
		if s, e := shellRead(w.View, w.Base, cmd); e != nil || s != want {
			t.Error(cmd, s, e)
		}
	}
	if s, e := shellRead(w.View, w.Base, "git status"); e != nil || !strings.Contains(s, "M a/f.go") || !strings.Contains(s, "A a/b.md") || strings.Contains(s, "secret body") {
		t.Fatal(s, e)
	}
	for _, cmd := range []string{"ls ../", "find . -name ../x", "ls /etc"} {
		if _, e := shellRead(w.View, w.Base, cmd); e == nil {
			t.Fatal(cmd)
		}
	}
	ctx := context.Background()
	w.Tested = fingerprint(w.View)
	if _, e := w.diff(nil); e != nil {
		t.Fatal(e)
	}
	all := Permit{Edit: true, Commands: true}
	cmd := "gofmt -w a/f.go"
	for _, p := range []Permit{{}, {Edit: true}, {Commands: true}} {
		if _, e := w.formatGo(ctx, cmd, p); e == nil {
			t.Fatal("permission")
		}
	}
	w.challenge = true
	if _, e := w.formatGo(ctx, cmd, all); e == nil {
		t.Fatal("trial")
	}
	w.challenge = false
	for _, s := range []string{"a/s_test.go", "../a/f.go", "ab/f.go", "a/b.md", "a/f.go; ls"} {
		if _, e := w.formatGo(ctx, "gofmt -w "+s, all); e == nil {
			t.Fatal(s)
		}
	}
	if _, e := w.formatGo(ctx, cmd, all); e != nil || w.matching() || w.Tested != "" || w.Test != fullTest || w.Base["a/f.go"] != "package a\n" || !strings.Contains(w.View["a/f.go"], "return 1 }") {
		t.Fatal("formatter", e, w.View)
	}
	if _, e := w.formatGo(ctx, cmd, all); e != nil {
		t.Fatal(e)
	}
}
func TestSilentBuildIsNotTestEvidence(t *testing.T) {
	if !testReport(nil, "go build ./internal/repository", true).Pass || testReport(nil, "go build ./...", false).Pass || testReport(nil, fullTest, true).Pass || testReport(nil, "go test ./pkg", true).Pass {
		t.Fatal("bad empty result")
	}
}
func TestKeepFirstFailure(t *testing.T) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	for _, ev := range [][3]string{{"start", "", ""}, {"output", "", strings.Repeat("早", 2000)}, {"run", "TestLate", ""}, {"output", "TestLate", "expected 150, got 149\n"}, {"fail", "TestLate", ""}, {"output", "", strings.Repeat("尾", 1600)}, {"fail", "", ""}} {
		if e := enc.Encode(map[string]string{"Action": ev[0], "Package": "p", "Test": ev[1], "Output": ev[2]}); e != nil {
			t.Fatal(e)
		}
	}
	chk := testReport([]byte(b.String()), fullTest, false)
	if chk.Pass || !strings.Contains(chk.Output, "expected 150") || !strings.Contains(chk.Output, "尾") || !textOK(chk.Output) || len(chk.Output) > 3300 {
		t.Fatal("lost diagnostics")
	}
}
