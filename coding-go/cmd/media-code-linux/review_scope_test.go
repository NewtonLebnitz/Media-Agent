//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewSnapshot(t *testing.T) {
	root := t.TempDir()
	run := func(args ...string) string {
		c := exec.Command("git", args...)
		c.Dir = root
		c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		b, e := c.Output()
		must(t, e)
		return strings.TrimSpace(string(b))
	}
	run("init", "-q")
	write := func(name, body string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0600)) }
	write("a.go", "package a\nconst Value = 4\n")
	write("secret.go", "package a\nconst password = \"not-a-real-password\"\n")
	must(t, os.Symlink("a.go", filepath.Join(root, "linked.go")))
	run("add", ".")
	run("-c", "user.name=Fixture", "-c", "user.email=go@example.invalid", "commit", "-qm", "fixture")
	id := run("rev-parse", "HEAD")
	write("a.go", "private uncommitted change")
	write("untracked.go", "private local file")
	s, e := snapshotReview(bg, root, id, "Explain Value", 1, []string{"a.go"})
	must(t, e)
	expect(t, s.valid() && s.Source.Files[0].Code == "package a\nconst Value = 4\n")
	for _, bad := range []string{"../a.go", "/a.go", "a.go:line", "secret.go", "linked.go", "untracked.go", "x.env", ".git/config", "*.go", "vendor/a.go", "-help.go", "a\\b.go"} {
		_, e = snapshotReview(bg, root, id, "Explain", 1, []string{bad})
		expect(t, e != nil)
	}
	for _, bad := range []string{"HEAD", strings.Repeat("f", 40), "--help"} {
		_, e = snapshotReview(bg, root, bad, "Explain", 1, []string{"a.go"})
		expect(t, e != nil)
	}
	_, e = snapshotReview(bg, root, id, "Explain", 2, []string{"a.go", "a.go"})
	expect(t, e != nil)
	s.Source.Files[0].Code = strings.Repeat("x", maxBytes+1)
	expect(t, !s.valid())
}
