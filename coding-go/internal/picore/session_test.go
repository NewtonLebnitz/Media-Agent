package picore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) (*Workspace, string, string) {
	t.Helper()
	root, home := t.TempDir(), t.TempDir()
	if os.WriteFile(filepath.Join(root, "x.md"), []byte("base"), 0600) != nil {
		t.Fatal("fixture")
	}
	w, e := openWorkspace(root, home)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(w.close)
	if e = w.start("", false); e != nil {
		t.Fatal(e)
	}
	return w, root, home
}
func TestApplyAndResume(t *testing.T) {
	w, d, h := fixture(t)
	if other, e := openWorkspace(d, h); e == nil {
		other.close()
		t.Fatal("competing session")
	}
	id := w.ID
	w.View["x.md"] = "selected"
	w.View["y.md"] = "unselected"
	if _, e := w.apply(); e == nil {
		t.Fatal("no diff")
	}
	if _, e := w.diff([]int{1}); e != nil {
		t.Fatal(e)
	}
	w.Test = "go test ./..."
	w.Tested = fingerprint(w.View)
	if _, e := w.apply(); e == nil {
		t.Fatal("old test")
	}
	w.Tested = fingerprint(w.selected)
	msg, e := w.apply()
	if e != nil {
		t.Fatal(e)
	}
	var b backup
	if e = loadState(strings.TrimPrefix(msg, "Applied and read back. Backup: "), &b); e != nil || b.Before["x.md"] != "base" {
		t.Fatal(e)
	}
	got, _ := os.ReadFile(filepath.Join(d, "x.md"))
	if string(got) != "selected" {
		t.Fatal("missing change")
	}
	if _, e = os.Stat(filepath.Join(d, "y.md")); !os.IsNotExist(e) {
		t.Fatal("unselected file")
	}
	if e = w.start("", true); e != nil {
		t.Fatal(e)
	}
	if e = w.start("latest", false); e != nil || w.ID != id || w.View["y.md"] != "unselected" {
		t.Fatal(e)
	}
	w.Test = ""
	if _, e = w.diff(nil); e != nil {
		t.Fatal(e)
	}
	if _, e = w.apply(); e != nil {
		t.Fatal(e)
	}
}
func TestConflictBeforeWrite(t *testing.T) {
	w, d, _ := fixture(t)
	w.View["a.md"] = "new"
	w.View["x.md"] = "changed"
	_, _ = w.diff(nil)
	if os.WriteFile(filepath.Join(d, "x.md"), []byte("external"), 0600) != nil {
		t.Fatal("fixture")
	}
	if _, e := w.apply(); e == nil {
		t.Fatal("no conflict")
	}
	if _, e := os.Stat(filepath.Join(d, "a.md")); !os.IsNotExist(e) {
		t.Fatal("partial")
	}
}
func TestResumeChecks(t *testing.T) {
	w, d, _ := fixture(t)
	id := w.ID
	w.Pending = true
	w.History = []Message{{Role: "assistant", Calls: []Call{{ID: "t"}}}}
	if w.save() != nil || w.start(id, false) != nil || w.Unknown != 1 || len(w.History) != 2 {
		t.Fatal("pending")
	}
	if w.start(id, false) != nil || w.Unknown != 1 {
		t.Fatal("duplicate")
	}
	w.View["x.md"] = "candidate"
	if w.save() != nil {
		t.Fatal("save")
	}
	if os.WriteFile(filepath.Join(d, "x.md"), []byte("external"), 0600) != nil {
		t.Fatal("fixture")
	}
	if w.start(id, false) == nil {
		t.Fatal("conflict")
	}
	if os.WriteFile(filepath.Join(w.folder, id+".json"), []byte("bad"), 0600) != nil {
		t.Fatal("fixture")
	}
	if w.start(id, false) == nil {
		t.Fatal("damaged state")
	}
}
