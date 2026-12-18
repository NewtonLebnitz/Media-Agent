package picore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureHistory(w *Workspace) {
	w.History = []Message{
		{Role: "user", Content: "start"},
		{Role: "assistant", Reasoning: "private-field", Calls: []Call{{"a", "function", Function{"read", "{}"}}, {"b", "function", Function{"read", "{}"}}}},
		{Role: "tool", ID: "a", Content: "output"},
		{Role: "tool", ID: "b", Content: "other"},
		{Role: "assistant", Content: "first"},
		{Role: "user", Content: "try another approach"},
		{Role: "assistant", Content: "second <script>bad()</script>"},
	}
}
func TestNavigatePiTree(t *testing.T) {
	w, _, _ := fixture(t)
	fixtureHistory(w)
	if _, e := w.navigate("/name", "字幕校验", true); e != nil {
		t.Fatal(e)
	}
	original := w.ID
	if !strings.Contains(w.findSessions("字幕"), original) {
		t.Fatal("name not found")
	}
	w.View["x.md"] = "candidate"
	w.diff(nil)
	for _, i := range []string{"2", "3", "0", "8", "-1"} {
		if _, e := w.navigate("/tree", i, true); e == nil {
			t.Fatal(i)
		}
	}
	if _, e := w.navigate("/tree", "6", true); e != nil || w.draft != "try another approach" || len(w.History) != 5 || w.matching() {
		t.Fatal("draft/selection", e)
	}
	w.History = append(w.History, Message{Role: "user", Content: "alternative"}, Message{Role: "assistant", Content: "third"})
	if w.save() != nil || w.start(original, false) != nil || w.Path[6] != 9 || len(w.Other) != 2 {
		t.Fatal("missing alternate branch")
	}
	for i := 0; i < 3; i++ {
		if _, e := w.navigate("/tree", "7", true); e != nil || !strings.HasPrefix(w.History[6].Content, "second") {
			t.Fatal("original", e)
		}
		if _, e := w.navigate("/tree", "9", true); e != nil || w.History[6].Content != "third" || w.View["x.md"] != "candidate" {
			t.Fatal("branch", e)
		}
	}
	if _, e := w.navigate("/clone", "", true); e != nil || w.ID == original || len(w.History) != 7 || len(w.Other) != 0 {
		t.Fatal("clone", e)
	}
	w.View["x.md"] = "clone"
	if w.save() != nil || w.start(original, false) != nil || w.View["x.md"] != "candidate" {
		t.Fatal("isolation")
	}
	if _, e := w.navigate("/fork", "8", true); e != nil || w.ID == original || len(w.History) != 5 || w.draft != "alternative" {
		t.Fatal("fork", e)
	}
	if _, e := w.navigate("/tree", "1", true); e != nil || len(w.History) != 0 || w.draft != "start" {
		t.Fatal(e)
	}
	if _, e := w.navigate("/tree", "4", true); e != nil || len(w.History) != 4 {
		t.Fatal("completed batch", e)
	}
	w.Unknown = 1
	for _, cmd := range []string{"/clone", "/fork", "/tree"} {
		if _, e := w.navigate(cmd, "1", true); e == nil {
			t.Fatal("usage lock")
		}
	}
}
func TestSessionPortability(t *testing.T) {
	w, _, _ := fixture(t)
	fixtureHistory(w)
	if w.save() != nil {
		t.Fatal("save")
	}
	id := w.ID
	for _, n := range []string{"log.html", "log.jsonl"} {
		path, e := w.exportSession(n)
		if e != nil {
			t.Fatal(e)
		}
		raw, e := os.ReadFile(path)
		if e != nil || strings.Contains(string(raw), "private-field") || strings.Contains(string(raw), "<script>") {
			t.Fatal("sensitive or active export")
		}
		if _, e = w.exportSession(n); e == nil {
			t.Fatal("overwrote export")
		}
	}
	if _, e := w.local(context.Background(), "/import log.jsonl", true); e != nil || id == w.ID || len(w.History) != 4 || w.LastApply != "" {
		t.Fatal("import", e)
	}
	if e := os.WriteFile(filepath.Join(w.folder, "bad.jsonl"), []byte("{\"type\":\"session\",\"version\":1}\n{\"type\":\"message\",\"message\":{\"role\":\"system\",\"content\":\"no\"}}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	for _, n := range []string{"../log.jsonl", "bad.jsonl"} {
		if _, e := w.importSession(n); e == nil {
			t.Fatal("unsafe import")
		}
	}
	w.Path[1] = 1
	if w.validTree() {
		t.Fatal("duplicate IDs")
	}
}
