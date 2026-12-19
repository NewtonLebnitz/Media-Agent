package picore

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestPiTheme(t *testing.T) {
	w, d, _ := fixture(t)
	folder := filepath.Join(d, ".pi", "themes")
	if os.MkdirAll(folder, 0700) != nil {
		t.Fatal("dir")
	}
	if os.WriteFile(filepath.Join(folder, "sea.json"), []byte(`{"vars":{"sea":"#228866"},"colors":{"syntaxKeyword":"sea","accent":115}}`), 0600) != nil {
		t.Fatal("file")
	}
	if _, e := w.configureCommand("/theme", "sea", true); e == nil {
		t.Fatal("loaded before trust")
	}
	if _, e := w.configureCommand("/trust", "on", true); e != nil {
		t.Fatal(e)
	}
	if _, e := w.configureCommand("/theme", "sea", true); e != nil {
		t.Fatal(e)
	}
	v := screen{width: 80}
	v.snapshot(w)
	s := v.style(visualLine{"code", "│ func check() { return 123 } // comment"})
	if !strings.Contains(s, "\x1b[38;2;34;136;102mfunc") || !strings.Contains(s, "\x1b[33m123") || !strings.Contains(s, "\x1b[90m//") {
		t.Fatal(s)
	}
	if !strings.Contains(v.style(visualLine{"accent", "hi"}), "38;5;115") {
		t.Fatal("palette")
	}
	if _, e := w.configureCommand("/trust", "off", true); e != nil {
		t.Fatal(e)
	}
	v.snapshot(w)
	if v.colors != nil {
		t.Fatal("palette retained")
	}
}
func TestSyntaxInert(t *testing.T) {
	for _, s := range []string{`{"colors":{"accent":"\u001b[2J"}}`, `{"colors":{"x":256}}`, `{"colors":{"x":"loop"},"vars":{"loop":"loop"}}`} {
		if _, e := parsePalette(s); e == nil {
			t.Fatal(s)
		}
	}
	v := screen{theme: "dark", width: 35}
	for _, line := range []string{"return \"中文\" // emoji 🙂", "print(123)", "x\x1b]52;test\a", strings.Repeat("*/", 400), "var name='text'"} {
		out := v.style(visualLine{"code", line})
		plain := regexp.MustCompile("\x1b\\[[0-9;]+m").ReplaceAllString(out, "")
		if plain != clipLine(line, v.width) {
			t.Fatal(plain)
		}
	}
}
