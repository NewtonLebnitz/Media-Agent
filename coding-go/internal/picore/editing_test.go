package picore

import (
	"strings"
	"testing"
)

func driveKeys(ed *editor, s string) {
	ch := make(chan input, len(s)+1)
	lines(strings.NewReader(s), true, ch)
	for ev := range ch {
		ed.edit(ev)
	}
}
func TestEditorGraphemes(t *testing.T) {
	ed := editor{width: 5}
	driveKeys(&ed, "你e\u0301🇨🇳\x02\x7f")
	if string(ed.line) != "你🇨🇳" || ed.pos != 1 {
		t.Fatal(ed)
	}
	driveKeys(&ed, "\x06\x7f")
	if string(ed.line) != "你" {
		t.Fatal(ed)
	}
	driveKeys(&ed, "\x1f")
	if string(ed.line) != "你🇨🇳" {
		t.Fatal(ed)
	}
	if clipLine("a你e\u0301🇨🇳z", 5) != "a你e\u0301…" {
		t.Fatal(clipLine("a你e\u0301🇨🇳z", 5))
	}
}
func TestEditorMultiline(t *testing.T) {
	ed := editor{width: 6}
	ed.remember("old")
	driveKeys(&ed, "你好ab\x1b[13;2uhello\x01\x06\x06\x1b[A")
	if ed.pos != 1 {
		t.Fatal(ed)
	}
	driveKeys(&ed, "\x1b[A")
	if string(ed.line) != "old" {
		t.Fatal(ed)
	}
	driveKeys(&ed, "\x1b[B\x17\x19")
	if string(ed.line) != "你好ab\nhello" {
		t.Fatal(ed)
	}
	driveKeys(&ed, "\x1bb\x0b")
	if string(ed.line) != "你好ab\n" {
		t.Fatal(ed)
	}
	ed.forget()
	driveKeys(&ed, "12你34x\x1b[A")
	if ed.pos != 1 {
		t.Fatal(ed.pos)
	}
	driveKeys(&ed, "\x1b[B")
	if ed.pos != 6 {
		t.Fatal(ed.pos)
	}
}

func TestEditorByteBudget(t *testing.T) {
	var ed editor
	ed.set(strings.Repeat("文", promptLimit/3))
	if ed.fits("文") || !ed.fits("a") {
		t.Fatal("limit must count bytes")
	}
	ed.forget()
	driveKeys(&ed, "word\x1b[1;5D\x1bd\x19")
	if string(ed.line) != "word" {
		t.Fatal(ed)
	}
	ed.forget()
	driveKeys(&ed, "\x1f")
	if len(ed.line) > 0 {
		t.Fatal("undo crossed submit")
	}
}
