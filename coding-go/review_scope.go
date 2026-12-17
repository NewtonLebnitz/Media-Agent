//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const reviewFileLimit = 32
const reviewByteLimit = 512 << 10

var errReviewScope = errors.New("review refused: check the commit, selected Go paths, size and sensitive material")
var safeGoName = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_.-]*/){0,5}[A-Za-z0-9][A-Za-z0-9_.-]*\.go$`)
var keyPattern = regexp.MustCompile(`(?i)(-----BEGIN [A-Z ]*PRIVATE KEY|sk-[a-z0-9_-]{15,}|gh[pousr]_[a-z0-9]{18,}|github_pat_[a-z0-9_]{16,}|AKIA[A-Z0-9]{16}|bearer[ \t]+[a-z0-9._-]{12,}|(password|api[_-]?key|secret|token)[ \t]*:?[=][ \t]*["'\x60][^"'\x60]{5,})`)

func cleanReviewText(s string, n int) bool { return plain(s, n) && !keyPattern.MatchString(s) }
func allowedGoPath(name string) bool {
	if len(name) > 150 || !safeGoName.MatchString(name) || strings.Contains(name, "..") || keyPattern.MatchString(name) {
		return false
	}
	for _, part := range strings.Split(strings.ToLower(name), "/") {
		switch part {
		case "vendor", "node_modules", "secrets", "credentials", "credentials.go", "secrets.go", "private_key.go", "build", "dist", "tmp":
			return false
		}
	}
	return true
}

type reviewScope struct {
	Commit       string
	MinimumFiles int
	Source       investigationView
}

func (s reviewScope) valid() bool {
	v := s.Source
	if !hexID(s.Commit, 40) || !cleanReviewText(v.Goal, 1024) || s.MinimumFiles < 1 || s.MinimumFiles > 2 || len(v.Files) < s.MinimumFiles || len(v.Files) > reviewFileLimit {
		return false
	}
	total := 0
	last := ""
	for _, f := range v.Files {
		total += len(f.Code)
		if !allowedGoPath(f.Name) || strings.ToLower(f.Name) <= last || !cleanReviewText(f.Code, maxBytes) || total > reviewByteLimit {
			return false
		}
		last = strings.ToLower(f.Name)
	}
	return true
}

// Run only fixed plumbing commands in a trusted local checkout. Never load
// a checked-out path, apply a filter or fetch a missing object.
func gitReview(ctx context.Context, root string, input []byte, limit int, args ...string) ([]byte, error) {
	argv := []string{"--no-pager", "--no-lazy-fetch", "--no-replace-objects", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull, "--git-dir=" + filepath.Join(root, ".git")}
	c := exec.CommandContext(ctx, "git", append(argv, args...)...)
	c.Dir = root
	c.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=", "LC_ALL=C"}
	for _, name := range []string{"SystemRoot", "TEMP", "TMP", "TMPDIR", "PATH"} {
		if val := os.Getenv(name); val != "" {
			c.Env = append(c.Env, name+"="+val)
		}
	}
	c.Stdin = bytes.NewReader(input)
	pipe, e := c.StdoutPipe()
	if e != nil || c.Start() != nil {
		return nil, errReviewScope
	}
	b, e := io.ReadAll(io.LimitReader(pipe, int64(limit)+1))
	if e != nil || len(b) > limit {
		_ = pipe.Close()
		_ = c.Process.Kill()
	}
	if c.Wait() != nil || e != nil || len(b) > limit {
		return nil, errReviewScope
	}
	return b, nil
}

func snapshotReview(ctx context.Context, root, commit, goal string, minimum int, names []string) (reviewScope, error) {
	var empty reviewScope
	if !hexID(commit, 40) || !cleanReviewText(goal, 1024) || len(names) < minimum || len(names) > reviewFileLimit || minimum < 1 || minimum > 2 {
		return empty, errReviewScope
	}
	root, e := filepath.Abs(root)
	if e != nil {
		return empty, errReviewScope
	}
	info, e := os.Lstat(filepath.Join(root, ".git"))
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return empty, errReviewScope
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	argv := []string{"ls-tree", "-zl", "--full-tree", commit, "--"}
	want := map[string]bool{}
	for _, name := range names {
		if !allowedGoPath(name) || want[name] {
			return empty, errReviewScope
		}
		want[name] = true
		argv = append(argv, ":(top,literal)"+name)
	}
	kind, e := gitReview(ctx, root, nil, 32, "cat-file", "-t", commit)
	if e != nil || string(kind) != "commit\n" {
		return empty, errReviewScope
	}
	tree, e := gitReview(ctx, root, nil, 16<<10, argv...)
	if e != nil {
		return empty, errReviewScope
	}
	var files []sourceUnit
	var ids, headers []string
	size := 0
	for _, line := range strings.Split(strings.TrimSuffix(string(tree), "\x00"), "\x00") {
		meta, name, ok := strings.Cut(line, "\t")
		a := strings.Fields(meta)
		if !ok || !want[name] || len(a) != 4 || (a[0] != "100644" && a[0] != "100755") || a[1] != "blob" || !hexID(a[2], 40) {
			return empty, errReviewScope
		}
		n, e := strconv.Atoi(a[3])
		if e != nil || n <= 0 || n > maxBytes {
			return empty, errReviewScope
		}
		size += n
		if size > reviewByteLimit {
			return empty, errReviewScope
		}
		files = append(files, sourceUnit{Name: name})
		ids = append(ids, a[2])
		headers = append(headers, a[2]+" blob "+a[3]+"\n")
		delete(want, name)
	}
	if len(want) > 0 {
		return empty, errReviewScope
	}
	blobs, e := gitReview(ctx, root, []byte(strings.Join(ids, "\n")+"\n"), size+4096, "cat-file", "--batch")
	if e != nil {
		return empty, errReviewScope
	}
	for i, header := range headers {
		if !bytes.HasPrefix(blobs, []byte(header)) {
			return empty, errReviewScope
		}
		n, _ := strconv.Atoi(strings.Fields(header)[2])
		blobs = blobs[len(header):]
		if len(blobs) <= n || blobs[n] != '\n' {
			return empty, errReviewScope
		}
		files[i].Code = strings.ReplaceAll(string(blobs[:n]), "\r\n", "\n")
		blobs = blobs[n+1:]
	}
	sort.Slice(files, func(i, j int) bool { return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name) })
	scope := reviewScope{commit, minimum, investigationView{goal, files}}
	if len(blobs) != 0 || !scope.valid() {
		return empty, errReviewScope
	}
	return scope, nil
}
