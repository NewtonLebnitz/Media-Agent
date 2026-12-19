package picore

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestHostCommand(t *testing.T) {
	w, _, _ := fixture(t)
	c := Command{"quality", "Select a review", []string{"fast", "full"}, func(_ context.Context, arg string) (Panel, error) {
		return Panel{Message: "selected", Status: arg, Draft: "Inspect tests", Widget: []string{"host panel"}}, nil
	}}
	if w.registerCommands([]Command{c}) != nil {
		t.Fatal("register")
	}
	m := w.choices("/quality")
	if m == nil || len(m.items) != 2 {
		t.Fatal("picker")
	}
	c.Choices[1] = "altered"
	if _, e := w.local(context.Background(), "/quality altered", true); e == nil {
		t.Fatal("mutated")
	}
	var events []record
	w.events = func(r record) { events = append(events, r) }
	if s, e := w.local(context.Background(), m.items[1].command, true); e != nil || s != "selected" || len(events) != 2 || w.draft != "Inspect tests" {
		t.Fatal(s, e, events)
	}
	v := screen{}
	v.resize(80, 15)
	v.snapshot(w)
	frame := v.draw(&editor{}, "")
	if !strings.Contains(frame, "host panel") || !strings.Contains(frame, "full ·") {
		t.Fatal(frame)
	}
	if strings.Contains(v.draw(&editor{}, "allow"), "host panel") {
		t.Fatal("panel in consent")
	}
	if e := w.start("", false); e != nil || len(w.panel.Widget) != 0 {
		t.Fatal("panel leaked")
	}
	c.Name = "apply"
	if w.registerCommands([]Command{c}) == nil {
		t.Fatal("reserved")
	}
}
func TestExtensionBoundaries(t *testing.T) {
	w, _, _ := fixture(t)
	for _, panel := range []Panel{{Draft: "/apply"}, {Draft: "!ls"}, {Status: "\x1b[2J"}, {Widget: []string{"bad\npanel"}}} {
		c := Command{Name: "panel", Run: func(context.Context, string) (Panel, error) { return panel, nil }}
		if _, e := w.runCommand(context.Background(), c, ""); e == nil {
			t.Fatal("accepted", panel)
		}
	}
	calls := 0
	opts := Options{Project: t.TempDir(), Home: t.TempDir(), Requests: 2, BeforeTool: func(ctx context.Context, c Call) error {
		calls++
		return errors.New("private veto")
	}}
	turnNumber := 0
	opts.Provider = func(ctx context.Context, b []byte, emit func(string)) (answer, error) {
		turnNumber++
		if turnNumber == 1 {
			return answer{Message{Role: "assistant", Calls: []Call{{"w", "function", Function{"write", `{"path":"x.md","content":"wrong"}`}}}}, 10, 5}, nil
		}
		if !strings.Contains(string(b), "blocked by the host") || strings.Contains(string(b), "private veto") {
			t.Fatal("veto result")
		}
		return answer{Message{Role: "assistant", Content: "blocked"}, 10, 4}, nil
	}
	a, e := Open(opts)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	_, e = a.Prompt(context.Background(), "write x.md", Permit{Edit: true})
	if calls != 1 || len(a.w.View) != 0 || turnNumber != 2 {
		t.Fatal(calls, turnNumber, e)
	}
}
