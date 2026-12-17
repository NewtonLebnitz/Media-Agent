//go:build linux

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"media-agent/coding/internal/repository"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPagingReceipts(t *testing.T) {
	s := surveyStore(t)
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "hits.go"), []byte(strings.Repeat("hit\n", 26)), 0600))
	v, e := s.startSurvey(bg, root, "manual", "inspect")
	must(t, e)
	a := inquiryAction{Name: "grep", Query: "hit"}
	next, p, e := s.surveyStep(bg, v.ID, v.Head, nonce(), a, false)
	must(t, e)
	expect(t, p.Next != nil && p.Returned == 24)
	token := next.Receipts[0].Cursor
	a.Cursor = token
	a.Query = "other"
	_, _, e = s.surveyStep(bg, next.ID, next.Head, nonce(), a, false)
	expect(t, e != nil)
	a.Query = "hit"
	other, e := s.startSurvey(bg, root, "manual", "different task")
	must(t, e)
	_, _, e = s.surveyStep(bg, other.ID, other.Head, nonce(), a, false)
	expect(t, e != nil)
	v, p, e = s.surveyStep(bg, next.ID, next.Head, nonce(), a, false)
	must(t, e)
	expect(t, p.Returned == 2 && p.Items[0].Line == 25 && p.Next == nil && v.Idle == 0)
}
func TestScopeByteAndCountBounds(t *testing.T) {
	root := t.TempDir()
	state := t.TempDir()
	for name, data := range map[string]string{"a.go": strings.Repeat("x", maxBytes), "b.go": strings.Repeat("a", maxBytes+1), "c.go": "\xff", "d.go": "a\x00b", "e.go": strings.Repeat("xy\n", 25)} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(data), 0600))
	}
	view, e := repository.Discover(bg, root, state, "one", 256)
	must(t, e)
	defer view.Close()
	expect(t, len(view.Items) == 4 && view.Excluded == 1)
	read := func(a inquiryAction) sourcePage {
		p, e := scanSource(bg, view, a, position{}, scanCost{64, scanBytes, 0}, func() error { return nil })
		must(t, e)
		raw, _ := json.Marshal(p)
		expect(t, len(raw) <= 4096)
		return p
	}
	a := inquiryAction{Name: "read", File: view.Items[0].ID, Start: 1, Count: 1}
	p := read(a)
	expect(t, p.Evidence == nil && p.Reason == "line-too-large")
	a.File = view.Items[3].ID
	a.Count = 24
	p = read(a)
	expect(t, p.Returned == 24 && p.Next.Line == 25)
	a.Count = 25
	expect(t, !a.valid())
	p = read(inquiryAction{Name: "grep", Query: "not found"})
	expect(t, p.Skipped == 2 && p.Scanned.Files == 4 && p.Reason == "partial")
	_, e = repository.Discover(bg, root, state, "one", 4)
	expect(t, e == repository.ErrWide)
}
func TestScanBudgetAndCancellation(t *testing.T) {
	root := t.TempDir()
	for i := range 65 {
		must(t, os.WriteFile(filepath.Join(root, fmt.Sprintf("%02d.go", i)), []byte("needle"), 0600))
	}
	view, e := repository.Discover(bg, root, t.TempDir(), "one", 256)
	must(t, e)
	defer view.Close()
	a := inquiryAction{Name: "grep", Query: "none"}
	for _, tc := range []struct {
		limit scanCost
		files int
	}{{scanCost{64, scanBytes, 0}, 64}, {scanCost{64, 12, 0}, 2}} {
		p, e := scanSource(bg, view, a, position{}, tc.limit, func() error { return nil })
		must(t, e)
		expect(t, p.Next != nil && p.Scanned.Files == tc.files && p.Returned == 0 && p.Reason == "scan-limit")
	}
	count := 0
	p, e := scanSource(bg, view, a, position{}, scanCost{64, scanBytes, 0}, func() error {
		count++
		if count == 3 {
			return context.Canceled
		}
		return nil
	})
	expect(t, e == context.Canceled && p.Scanned.Files == 2)
}
func TestSurveyAtomicFailure(t *testing.T) {
	s := surveyStore(t)
	v, e := s.startSurvey(bg, scopeFiles(t), "manual", "inspect")
	must(t, e)
	_, e = s.db.Exec("CREATE TRIGGER refuse_record BEFORE INSERT ON events WHEN NEW.seq=3 BEGIN SELECT RAISE(ABORT,'full'); END")
	must(t, e)
	_, _, e = s.surveyStep(bg, v.ID, v.Head, nonce(), inquiryAction{Name: "list"}, false)
	expect(t, e != nil)
	held, e := s.loadSurvey(v.ID)
	must(t, e)
	expect(t, held.Seq == 2 && held.Pending != nil && len(held.Receipts) == 0)
	_, e = s.db.Exec("DROP TRIGGER refuse_record")
	must(t, e)
	resumed, e := s.surveyControl(held, "resume", "")
	must(t, e)
	expect(t, resumed.Spent == held.Spent && resumed.Steps == 1 && resumed.Pending == nil)
}
func TestLastSurveyStep(t *testing.T) {
	s := surveyStore(t)
	v, e := s.startSurvey(bg, scopeFiles(t), "manual", "inspect")
	must(t, e)
	for i := range maxExploreSteps {
		v, e = s.surveyControl(v, "ask", "unit?")
		must(t, e)
		if i < maxExploreSteps-1 {
			v, e = s.surveyControl(v, "answer", "seconds")
			must(t, e)
		}
	}
	expect(t, v.Phase == "reported" && v.Question != "" && v.Steps == 12)
	_, e = s.surveyControl(v, "answer", "minutes")
	expect(t, e != nil)
}
func FuzzInquiryInput(f *testing.F) {
	for _, s := range []string{`{"name":"list"}`, `{"name":"grep","query":"-l"}`, `{"name":"read","count":-1}`, `{"name":"list","name":"exec"}`, "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		a, e := parseInquiry(s)
		if e != nil {
			return
		}
		raw, e := json.Marshal(a)
		must(t, e)
		b, e := parseInquiry(string(raw))
		must(t, e)
		expect(t, a == b && b.valid())
	})
}
func TestRevisedGoal(t *testing.T) {
	s := surveyStore(t)
	v, e := s.startSurvey(bg, scopeFiles(t), "manual", "goal")
	must(t, e)
	_, e = s.surveyControl(v, "finish", "unverified")
	expect(t, e != nil)
	v, e = s.surveyControl(v, "ask", "which unit?")
	must(t, e)
	next, e := s.surveyControl(v, "revise", "inspect both units")
	must(t, e)
	_, e = s.surveyControl(v, "answer", "stale")
	expect(t, e != nil)
	expect(t, next.Question == "" && next.Steps == v.Steps && next.Spent == v.Spent && next.Head != v.Head)
}
func TestTraceControlDependency(t *testing.T) {
	src := []byte("package app\nfunc run(){\nif ledger.allowed(count) {\n unrelated()\n} else {\n logFailure(\"blocked\")\n}\ncleanup()\n}\n")
	names := nearbyCalls(src, 1, 9, 6)
	expect(t, len(names) == 1 && names[0] == "allowed")
	second := []byte("package app\nfunc allowed()bool{ return ok() && balance.left >= minReserve }\n")
	names = nearbyCalls(second, 1, 2, 2)
	expect(t, len(names) == 1 && names[0] == "minReserve")
	direct := []byte("package app\nfunc allowed()bool{ return ok() && balance.left >= 42 }\n")
	expect(t, len(nearbyCalls(direct, 1, 2, 2)) == 0)
}
