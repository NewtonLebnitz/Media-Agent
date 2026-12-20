package picore

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"testing"
)

// Reconstruct the candidate using only the original and the displayed edits.
func verifyLineDiff(t *testing.T, before, after string) int {
	t.Helper()
	var b strings.Builder
	fileDiff(&b, 1, "a.go", before, after)
	src := strings.Split(before, "\n")
	var out []string
	i := 0
	for _, line := range strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")[2:] {
		switch line[0] {
		case '@':
			var pos int
			if _, e := fmt.Sscanf(line, "@@ line %d @@", &pos); e != nil || pos-1 < i || pos > len(src)+1 {
				t.Fatal(line)
			}
			out = append(out, src[i:pos-1]...)
			i = pos - 1
		case '-', '+':
			txt, e := strconv.Unquote(line[2:])
			if e != nil {
				t.Fatal(e)
			}
			if line[0] == '-' {
				if i >= len(src) || txt != src[i] {
					t.Fatal(line)
				}
				i++
			} else {
				out = append(out, txt)
			}
		default:
			t.Fatal(line)
		}
	}
	if got := strings.Join(append(out, src[i:]...), "\n"); got != after {
		t.Fatalf("cannot reconstruct from %q", b.String())
	}
	return b.Len()
}
func TestDistantInsertions(t *testing.T) {
	var gap strings.Builder
	for i := 0; i < 3100; i++ {
		fmt.Fprintf(&gap, "const Old%d = %d\n\n", i, i)
	}
	before := "package pkg\n" + gap.String() + "// end\n"
	after := "package pkg\nimport \"io\"\n" + gap.String() + "// added\n// extra\n// end\n"
	if n := verifyLineDiff(t, before, after); n > 200 {
		t.Fatal("unmodified code included", n)
	}
	verifyLineDiff(t, after, before)
	_, pages, e := copyDiff(files{"a.go": after}, files{"a.go": before}, "git diff")
	if e != nil || pages != 1 {
		t.Fatal(pages, e)
	}
}
func TestReviewReconstruction(t *testing.T) {
	lines := []string{"", "a", "a", "b", "\r", "\t", "}", "雪", "@@ line 1 @@", "+\"", "- ", "\\n"}
	r := rand.New(rand.NewSource(73))
	gen := func() string {
		x := make([]string, r.Intn(42))
		for i := range x {
			x[i] = lines[r.Intn(len(lines))]
		}
		return strings.Join(x, "\n")
	}
	for n := 0; n < 500; n++ {
		verifyLineDiff(t, gen(), gen())
	}
	for _, s := range []string{"", "\n", "a\n", "a\r\n", "\n\n", "雪\nEOF"} {
		verifyLineDiff(t, s, s)
		verifyLineDiff(t, "", s)
		verifyLineDiff(t, s, "")
	}
	many := strings.Repeat("x\n", 33000)
	verifyLineDiff(t, "a\n"+many+"b", "x\n"+many+"y\nz")
}
