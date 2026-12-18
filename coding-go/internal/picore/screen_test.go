package picore

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestScreenLayout(t *testing.T) {
	v := screen{title: "media-code", footer: "model · budget"}
	v.resize(44, 16)
	v.add("notice", "first")
	ed := editor{}
	ed.set("草稿\nabc")
	out := v.draw(&ed, "working")
	for _, s := range []string{"first", "model", "草稿", "abc▏", "working"} {
		if !strings.Contains(out, s) {
			t.Fatal(s, out)
		}
	}
	if v.draw(&ed, "working") != "" {
		t.Fatal("redundant redraw")
	}
	v.receive(update{kind: "delta", chunk: "<stream>"})
	out = v.draw(&ed, "working")
	if !strings.Contains(out, "<stream>") || strings.Contains(out, "草稿") {
		t.Fatal(out)
	}
	v.receive(update{kind: "assistant", chunk: "# Final\n\n> done"})
	out = v.draw(&ed, "allow")
	if strings.Contains(out, "stream") || !strings.Contains(out, "1 read/search") || !strings.Contains(out, "│ done") {
		t.Fatal(out)
	}
	v.add("tool", "one\ntwo\nthree\nfour\nfive\nsix\nseven")
	out = v.draw(&ed, "")
	if !strings.Contains(out, "Ctrl+O") || strings.Contains(out, "seven") {
		t.Fatal(out)
	}
	v.expanded = true
	v.dirty = true
	if !strings.Contains(v.draw(&ed, ""), "seven") {
		t.Fatal("tool output missing")
	}
	v.scroll(1)
	v.draw(&ed, "")
	if !strings.Contains(strings.Join(v.previous, "\n"), "first") {
		t.Fatal(v.previous)
	}
	v.resize(24, 9)
	out = v.draw(&ed, "hidden")
	if !strings.Contains(out, "hidden") || strings.Contains(out, "abc") || len(v.previous) != 9 {
		t.Fatal(out)
	}
	for _, s := range v.previous {
		if cells(s) > 23 {
			t.Fatal(s)
		}
	}
	v.resize(8, 4)
	if !strings.Contains(v.draw(&ed, "allow"), "Resize") {
		t.Fatal("missing warning")
	}
}
func TestScreenTranscript(t *testing.T) {
	w, _, _ := fixture(t)
	v := screen{}
	v.resize(56, 15)
	v.add("assistant", "previous-session")
	v.restore(w)
	var ed editor
	if strings.Contains(v.draw(&ed, ""), "previous-session") {
		t.Fatal("cross-session text")
	}
	for i := 0; i < 300; i++ {
		v.add("notice", strings.Repeat("用", 1200))
	}
	if !v.trimmed || len(v.blocks) > 256 || v.bytes > 512<<10 {
		t.Fatal("view retention")
	}
	v.receive(update{kind: "delta", chunk: strings.Repeat("你", 7200)})
	if !utf8.ValidString(v.partial) || len(v.partial) > 8192 {
		t.Fatal("tail cut")
	}
	v.receive(update{kind: "interrupted"})
	if !strings.Contains(v.blocks[len(v.blocks)-1].body, "Incomplete") || v.partial != "" {
		t.Fatal("lost interruption")
	}
}
func TestScreenStream(t *testing.T) {
	ch := make(chan update, 10)
	s := viewStream{output: ch}
	s.event(record{"type": "message_start", "message": record{"role": "assistant"}})
	s.emit("duplicate")
	s.event(record{"type": "message_update", "assistantMessageEvent": record{"type": "text_delta", "delta": "one"}})
	s.event(record{"type": "message_end", "message": record{"role": "assistant", "content": []record{{"type": "text", "text": "done"}, {"type": "thinking", "text": "private"}}}})
	s.event(record{"type": "tool_execution_start"})
	s.emit("\n→ read a.go\n")
	s.emit("duplicate")
	s.event(record{"type": "tool_execution_end", "result": record{"content": []record{{"type": "text", "text": "ok"}}}})
	s.emit("notice")
	close(ch)
	var out string
	for u := range ch {
		out += u.kind + ":" + strings.TrimSpace(u.chunk) + ";"
	}
	if out != "delta:one;assistant:done;action:→ read a.go;tool:ok;:notice;" {
		t.Fatal(out)
	}
}

func TestScreenReview(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["x.md"] = "new"
	out, e := w.diff(nil)
	if e != nil || w.reviewed == "" {
		t.Fatal(e)
	}
	v := screen{width: 30}
	v.checkReview(w, "/diff", out)
	if w.reviewed == "" {
		t.Fatal("small review refused")
	}
	v.checkReview(w, "/select 1", strings.Repeat("large\n", maxRows))
	if w.reviewed != "" || len(v.blocks) != 1 || !strings.Contains(v.blocks[0].body, "disabled") {
		t.Fatal("shortened diff allowed")
	}
}
