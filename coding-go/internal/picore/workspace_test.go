package picore

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSmall(t *testing.T) {
	d := t.TempDir()
	for n, b := range map[string]string{"中文 文件.md": "a\nb\nc", ".env": "not shared", "bad.txt": "secret = \"synthetic-only\"", "data.mp4": "ignored"} {
		if e := os.WriteFile(filepath.Join(d, n), []byte(b), 0600); e != nil {
			t.Fatal(e)
		}
	}
	f, skip, e := snapshot(d)
	if e != nil || len(f) != 1 || skip != 3 {
		t.Fatal(e, len(f), skip)
	}
	n := "中文 文件.md"
	if s, e := read(f, n, 1, 2); e != nil || !strings.Contains(s, "Next offset 3") {
		t.Fatal(e, s)
	}
	seen := map[string]string{n: hash([]byte(f[n]))}
	r, e := change(f, seen, "edit", n, "b", "z")
	if e != nil || r[n] != "a\nz\nc" || f[n] == r[n] {
		t.Fatal(e)
	}
	if _, e := change(r, seen, "edit", n, "z", "c"); e == nil {
		t.Fatal("stale edit")
	}
	v, e := change(r, seen, "write", "lib/add.go", "", "package lib")
	if e != nil || len(changes(f, v)) != 2 {
		t.Fatal(e)
	}
	if _, e := change(files{"a.md": "aaa"}, map[string]string{"a.md": hash([]byte("aaa"))}, "edit", "a.md", "aa", "c"); e == nil {
		t.Fatal("ambiguous")
	}
	for _, s := range []string{"../a.go", ".git/file.go", "C:/a.go", "NUL", "x\\y.go", "./a.md", "/a.md", "a/.env", "secret.go", "x/../b.go", "a/.hidden/f.go"} {
		if pathOK(s) {
			t.Fatal(s)
		}
	}
}
func TestNoLinks(t *testing.T) {
	if runtime.GOOS != "linux" {
		return
	}
	d := t.TempDir()
	p := filepath.Join(d, "base.txt")
	if os.WriteFile(p, []byte("unchanged"), 0600) != nil || os.Link(p, p+".txt") != nil || os.Symlink(p, p+".md") != nil {
		t.Fatal("fixture")
	}
	f, _, e := snapshot(d)
	if e != nil || len(f) != 0 {
		t.Fatal(f, e)
	}
}
