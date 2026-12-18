package picore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectResources(t *testing.T) {
	w, dir, _ := fixture(t)
	add := func(n, b string) {
		f := filepath.Join(dir, n)
		if os.MkdirAll(filepath.Dir(f), 0700) != nil || os.WriteFile(f, []byte(b), 0600) != nil {
			t.Fatal(n)
		}
	}
	add("AGENTS.md", "Preserve exports.")
	add(".pi/skills/trace/SKILL.md", "---\nname: trace\ndescription: Find callers\n---\nDo not modify tests.")
	add(".agents/skills/manual/SKILL.md", "---\nname: manual\ndisable-model-invocation: true\n---\nOnly by hand.")
	add(".pi/prompts/review.md", "---\ndescription: Review\n---\nReview \u0024{1:-code}. \u0024{@:2}")
	if w.start("", false) != nil {
		t.Fatal("start")
	}
	if _, e := w.expand("/review"); e == nil || w.resources.context() != "" {
		t.Fatal("trusted by default")
	}
	if _, e := w.local(context.Background(), "/trust on", true); e != nil {
		t.Fatal(e)
	}
	if w.start(w.ID, false) != nil {
		t.Fatal("reopen")
	}
	b, e := packet(w, Permit{}, 2)
	if e != nil || !strings.Contains(string(b), "Preserve exports.") || !strings.Contains(string(b), "Find callers") || strings.Contains(string(b), "Only by hand") || strings.Contains(string(b), "Do not modify tests.") {
		t.Fatal("progressive disclosure", e)
	}
	result, e := w.execute(context.Background(), Call{"one", "function", Function{"read", `{"path":".pi/skills/trace/SKILL.md"}`}}, Permit{})
	if e != nil || !strings.Contains(result, "modify tests") {
		t.Fatal("missing skill", e)
	}
	if s, e := w.expand("/skill:manual explain"); e != nil || !strings.Contains(s, "Only by hand.") {
		t.Fatal("manual skill")
	}
	if s, e := w.expand("/review \"Go code\" @x.md"); e != nil || !strings.HasPrefix(s, "Review Go code. @x.md") || !strings.Contains(s, "base") {
		t.Fatal("reference", s, e)
	}
	if _, e := w.expand("inspect @../x.md"); e == nil {
		t.Fatal("escape")
	}
	if _, e := w.local(context.Background(), "/trust off", true); e != nil || w.resources.trusted {
		t.Fatal("revoke", e)
	}
	add(".pi/prompts/apply.md", "nothing")
	if _, e := w.local(context.Background(), "/trust on", true); e == nil || w.resources.trusted {
		t.Fatal("shadowed a command")
	}
}
func TestPromptSlots(t *testing.T) {
	args := commandArgs(`"" "a b" don't 'hi'`)
	if len(args) != 4 {
		t.Fatal(args)
	}
	got, e := expandTemplate("$1,\u0024{1:-fallback},$2,\u0024{@:2:2},$@,$ARGUMENTS,\u0024{@:0:1}", args)
	if e != nil || got != ",fallback,a b,a b don't, a b don't hi, a b don't hi," {
		t.Fatal(got, e)
	}
	if _, e := expandTemplate(strings.Repeat("$@", 10000), []string{strings.Repeat("a", 80)}); e == nil {
		t.Fatal("expansion bomb")
	}
}
