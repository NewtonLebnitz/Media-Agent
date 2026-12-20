package picore

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestMarkdownView(t *testing.T) {
	s := "# Heading\n\n- [x] OK\n- **yes**\n\n> 文字 [ref](https://example.org)\n\n```go\nfmt.Println(1)\n```\n\n|City|Time|\n|---|---|\n|北京|900|\n\n\x1b]52;c;fake\a\u009b\u202e"
	for _, width := range []int{12, 55} {
		v := page{width: width}
		v.markdown(s)
		var out string
		for _, r := range v.rows {
			if cells(r.s) > width || strings.ContainsAny(r.s, "\x1b\a\u009b\u202e") || !utf8.ValidString(r.s) {
				t.Fatal(width, r)
			}
			out += r.s + "\n"
		}
		gate := "City │ Time"
		if width == 12 {
			gate = "City: 北京"
			if !strings.Contains(out, gate) {
				gate = "City │ Time"
			}
		}
		for _, want := range []string{"# Heading", "☑ OK", "│ 文字", "╭ go", "北京", gate, "900"} {
			if !strings.Contains(out, want) {
				t.Fatal(want, out)
			}
		}
	}
}
func TestViewBounds(t *testing.T) {
	v := page{width: 8}
	v.markdown(strings.Repeat("界", 40000))
	if !v.clipped || len(v.rows) != maxRows || v.rows[0].style != "rule" {
		t.Fatal(len(v.rows))
	}
}
