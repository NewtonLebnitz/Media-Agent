//go:build linux

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func surveyStore(t *testing.T) *store {
	t.Helper()
	root, e := os.OpenRoot(t.TempDir())
	must(t, e)
	t.Cleanup(func() { root.Close() })
	must(t, initializeVersion(root, exploreSchema))
	_, e = openStore(root, true)
	expect(t, e != nil)
	s, e := openVersion(root, true, true)
	must(t, e)
	t.Cleanup(s.close)
	return s
}
func TestTraceAcrossFiles(t *testing.T) {
	s := surveyStore(t)
	source := scopeFiles(t)
	v, e := s.startSurvey(bg, source, "trace", "missing frame")
	must(t, e)
	v, e = s.trace(bg, v)
	must(t, e)
	expect(t, v.Phase == "reported" && v.Pending == nil)
	p, e := s.inspectSurvey(bg, v)
	must(t, e)
	t.Logf("trace steps=%d files=%d reads=%d evidence=%d", v.Steps, v.Files, v.Spent.Files, len(p.Evidence))
	expect(t, len(p.Evidence) == 3 && !p.BehaviorVerified && v.Spent.fits(taskCapacity))
	raw, _ := json.Marshal(p)
	expect(t, strings.Contains(string(raw), "ms / unit") && strings.Contains(string(raw), "extra/alt.go"))
	_, e = s.surveyControl(v, "resume", "")
	expect(t, e != nil)
	must(t, os.WriteFile(filepath.Join(source, "logic.go"), []byte("package changed"), 0600))
	_, e = s.inspectSurvey(bg, v)
	expect(t, e != nil)
	_, e = s.loadSurvey(v.ID)
	must(t, e)
}
func TestSurveyControls(t *testing.T) {
	s := surveyStore(t)
	peer, e := openVersion(s.root, true, true)
	must(t, e)
	defer peer.close()
	v, e := s.startSurvey(bg, scopeFiles(t), "manual", "private question")
	must(t, e)
	old := v
	v, e = s.surveyControl(v, "ask", "Which time units?")
	must(t, e)
	_, e = peer.surveyControl(old, "pause", "")
	expect(t, e != nil)
	v, e = peer.surveyControl(v, "answer", "private answer")
	must(t, e)
	meta, _ := json.Marshal(v.status())
	expect(t, !strings.Contains(string(meta), "private"))
	v, e = peer.surveyControl(v, "pause", "")
	must(t, e)
	_, _, e = s.surveyStep(bg, v.ID, v.Head, nonce(), inquiryAction{Name: "list"}, false)
	expect(t, e != nil)
	v, e = s.surveyControl(v, "resume", "")
	must(t, e)
	token := nonce()
	head := v.Head
	v, p, e := s.surveyStep(bg, v.ID, head, token, inquiryAction{Name: "list"}, false)
	must(t, e)
	expect(t, len(p.Items) == 5)
	got, page, e := peer.surveyStep(bg, v.ID, head, token, inquiryAction{Name: "list"}, false)
	must(t, e)
	expect(t, v.Head == got.Head && page.Returned == 5 && len(page.Items) == 0)
	_, _, e = peer.surveyStep(bg, v.ID, head, token, inquiryAction{Name: "grep", Query: "abc"}, false)
	expect(t, e != nil)
	v, e = peer.surveyControl(v, "cancel", "")
	must(t, e)
	_, e = s.surveyControl(v, "resume", "")
	expect(t, e != nil)
}
func TestSurveyRecovery(t *testing.T) {
	s := surveyStore(t)
	v, e := s.startSurvey(bg, scopeFiles(t), "manual", "check")
	must(t, e)
	v.Steps = 1
	v.Millis = scanMS
	v.Spent.Files = 64
	v.Spent.Bytes = scanBytes
	k := nonce()
	v.Pending = &pendingScan{k, keyFor(inquiryAction{Name: "list"}), scanCost{64, scanBytes, 0}}
	v, e = s.saveSurvey(v)
	must(t, e)
	other, e := openVersion(s.root, true, true)
	must(t, e)
	defer other.close()
	v, e = other.loadSurvey(v.ID)
	must(t, e)
	_, _, e = other.surveyStep(bg, v.ID, v.Head, nonce(), inquiryAction{Name: "list"}, false)
	expect(t, e != nil)
	after, e := other.surveyControl(v, "resume", "")
	must(t, e)
	expect(t, after.Spent == v.Spent && after.Millis == v.Millis && after.Pending == nil)
	g, _, e := other.surveyStep(bg, v.ID, v.Head, k, inquiryAction{Name: "list"}, false)
	must(t, e)
	expect(t, g.Head == after.Head && g.Steps == 1)
	ctx, cancel := context.WithCancel(bg)
	cancel()
	_, _, e = other.surveyStep(ctx, g.ID, g.Head, nonce(), inquiryAction{Name: "list"}, false)
	expect(t, e != nil)
	_, e = other.freshSurvey(g.ID, g.Head)
	must(t, e)
	_, e = s.db.Exec("UPDATE events SET body='{}' WHERE seq=1")
	must(t, e)
	_, e = s.loadSurvey(v.ID)
	expect(t, e != nil)
}
func TestSurveyBoundaries(t *testing.T) {
	s := surveyStore(t)
	existing := env(t)
	_, e := openVersion(existing.root, true, true)
	expect(t, e != nil)
	_, e = s.startSurvey(bg, s.root.Name(), "manual", "bad")
	expect(t, e != nil)
	source := scopeFiles(t)
	v, e := s.startSurvey(bg, source, "manual", "find")
	must(t, e)
	for range 3 {
		v, _, e = s.surveyStep(bg, v.ID, v.Head, nonce(), inquiryAction{Name: "grep", Query: "no hits"}, false)
		must(t, e)
	}
	expect(t, v.Phase == "reported" && v.Idle == 3)
	v, e = s.startSurvey(bg, source, "manual", "inspect")
	must(t, e)
	must(t, os.WriteFile(filepath.Join(source, "new.go"), []byte("package extra"), 0600))
	_, _, e = s.surveyStep(bg, v.ID, v.Head, nonce(), inquiryAction{Name: "list"}, false)
	expect(t, e != nil)
	after, e := s.loadSurvey(v.ID)
	must(t, e)
	expect(t, after.Phase == "reported")
}
