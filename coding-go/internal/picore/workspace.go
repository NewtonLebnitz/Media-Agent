// Package picore implements the interactive, copy-on-write coding workspace.
package picore

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxFile  = 256 << 10
	maxTree  = 4 << 20
	maxFiles = 512
	maxState = 16 << 20
)

var errScope = errors.New("outside the text workspace, protected path, link or sensitive content")
var suspect = regexp.MustCompile("(?i)(-----BEGIN [A-Z ]*PRIVATE KEY|sk-[a-z0-9_-]{15,}|gh[pousr]_[a-z0-9]{18,}|github_pat_[a-z0-9_]{16,}|AKIA[A-Z0-9]{16}|bearer[ \\t]+[a-z0-9._-]{12,}|(password|api[_-]?key|secret|token)[ \\t]*:?[=][ \\t]*[\"" + string(rune(96)) + "][^\"" + string(rune(96)) + "]{5,})")

func hash(b []byte) string     { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func fingerprint(v any) string { b, _ := json.Marshal(v); return hash(b) }
func textOK(s string) bool {
	return utf8.ValidString(s) && !suspect.MatchString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.Is(unicode.Cf, r) || unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	})
}
func component(s string) bool {
	if s == "" || strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") || strings.ContainsAny(s, "\\/:*?\"<>|") || !textOK(s) {
		return false
	}
	l := strings.ToLower(s)
	switch l {
	case "vendor", "node_modules", "build", "dist", "target", "workspace", "projects", "assets", "versions", "memory", "secrets", "credentials", "secrets.go", "credentials.go", "private_key.go", "id_rsa", "id_ed25519", "con", "prn", "aux", "nul":
		return false
	}
	return !strings.Contains(l, ".env") && !strings.Contains(l, "credentials.") && !strings.Contains(l, "secret.")
}
func pathOK(s string) bool {
	if !fs.ValidPath(s) || s == "." || len(s) > 300 || strings.Count(s, "/") > 16 || !filepath.IsLocal(filepath.FromSlash(s)) {
		return false
	}
	for _, v := range strings.Split(s, "/") {
		if !component(v) {
			return false
		}
	}
	switch strings.ToLower(filepath.Ext(s)) {
	case ".go", ".mod", ".sum", ".md", ".txt", ".rst", ".html", ".tpl", ".css", ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".vue", ".py", ".java", ".c", ".h", ".cc", ".cpp", ".hpp", ".rs", ".sh", ".ps1", ".sql", ".toml", ".yaml", ".yml", ".json", ".xml", ".rb", ".kt", ".swift", ".cs", ".php", ".lua", ".dart", ".svelte", ".scss", ".csv", ".proto", ".ini", ".lock":
		return true
	}
	switch strings.ToLower(filepath.Base(s)) {
	case "makefile", "dockerfile", "license", "readme":
		return true
	}
	return false
}

type files map[string]string

func (f files) sorted() []string {
	names := make([]string, 0, len(f))
	for n := range f {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
func (f files) validate() error {
	if len(f) > maxFiles {
		return errors.New("too many files, select a smaller directory")
	}
	lower := map[string]bool{}
	dirs := map[string]bool{}
	total := 0
	for n, b := range f {
		key := strings.ToLower(n)
		total += len(b)
		if !pathOK(n) || !textOK(b) || len(b) > maxFile || total > maxTree || lower[key] || dirs[key] {
			return fmt.Errorf("%w or tree limit", errScope)
		}
		lower[key] = true
		for i := strings.LastIndex(key, "/"); i >= 0; i = strings.LastIndex(key[:i], "/") {
			if lower[key[:i]] {
				return errScope
			}
			dirs[key[:i]] = true
		}
	}
	return nil
}

// All model reads use the snapshot, never a caller-provided OS path.
func original(root *os.Root, n string) (string, bool, error) {
	if !pathOK(n) {
		return "", false, errScope
	}
	return readProjectFile(root, n, maxFile, true)
}
func readProjectFile(root *os.Root, n string, limit int64, requireText bool) (string, bool, error) {
	f, _, err := openProjectFile(root, n, limit)
	if err != nil || f == nil {
		return "", false, err
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(b)) > limit || requireText && !textOK(string(b)) {
		return "", false, errScope
	}
	return string(b), true, nil
}

// A missing path returns a nil file and no error. The caller owns the handle.
func openProjectFile(root *os.Root, n string, limit int64) (*os.File, int64, error) {
	parts := strings.Split(n, "/")
	for i := range parts {
		p := filepath.FromSlash(strings.Join(parts[:i+1], "/"))
		fi, e := root.Lstat(p)
		if errors.Is(e, os.ErrNotExist) {
			return nil, 0, nil
		}
		if e != nil || fi.Mode()&os.ModeSymlink != 0 {
			return nil, 0, errScope
		}
		if i < len(parts)-1 {
			if !fi.IsDir() {
				return nil, 0, errScope
			}
			continue
		}
		if !fi.Mode().IsRegular() || fi.Size() > limit {
			return nil, 0, errScope
		}
		f, e := root.Open(p)
		if e != nil {
			return nil, 0, errScope
		}
		info, e := f.Stat()
		if e != nil || !os.SameFile(fi, info) || !singleFile(f) || info.Size() > limit {
			f.Close()
			return nil, 0, errScope
		}
		return f, info.Size(), nil
	}
	return nil, 0, errScope
}
func snapshot(dir string) (files, int, error) {
	return scanSnapshot(dir, new(GoOmissions))
}

func scanSnapshot(dir string, g *GoOmissions) (files, int, error) {
	r, e := os.OpenRoot(dir)
	if e != nil {
		return nil, 0, e
	}
	defer r.Close()
	f := files{}
	skip, total, entries := 0, 0, 0
	e = fs.WalkDir(r.FS(), ".", func(n string, d fs.DirEntry, e error) error {
		if e != nil {
			return errors.New("cannot enumerate the selected directory")
		}
		if n == "." {
			return nil
		}
		entries++
		if entries > 4096 {
			return errors.New("select a smaller project")
		}
		if d.IsDir() {
			if !component(d.Name()) || strings.Count(n, "/") >= 16 {
				skip++
				g.skip(d)
				return fs.SkipDir
			}
			return nil
		}
		b, ok, e := original(r, n)
		if e != nil || !ok {
			skip++
			g.skip(d)
			return nil
		}
		total += len(b)
		if len(f) >= maxFiles || total > maxTree {
			return errors.New("workspace exceeds 512 files or 4 MiB; choose a smaller directory")
		}
		f[n] = b
		return nil
	})
	if e != nil {
		return nil, 0, e
	}
	return f, skip, f.validate()
}
func (f files) clone() files {
	r := files{}
	for n, b := range f {
		r[n] = b
	}
	return r
}
func (f files) lineCount(n string) int {
	return strings.Count(strings.TrimSuffix(f[n], "\n"), "\n") + 1
}
func read(f files, n string, offset, limit int) (string, error) {
	b, ok := f[n]
	if !ok {
		return "", errScope
	}
	if offset == 0 {
		offset = 1
	}
	if limit == 0 {
		limit = 100
	}
	if offset < 1 || limit < 1 || offset > f.lineCount(n) {
		return "", errors.New("use a valid 1-based offset and positive limit")
	}
	lines := strings.Split(strings.TrimSuffix(b, "\n"), "\n")
	var out strings.Builder
	end := offset - 1
	for end < len(lines) && end-offset+1 < limit {
		line := fmt.Sprintf("%d %s\n", end+1, lines[end])
		if out.Len()+len(line) > 4096 || end+1 < len(lines) && out.Len()+len(line) > 4056 {
			break
		}
		out.WriteString(line)
		end++
	}
	if end < offset {
		return "", errors.New("single line exceeds 4096 bytes")
	}
	if end < len(lines) {
		fmt.Fprintf(&out, "Next offset %d of %d", end+1, len(lines))
	}
	return out.String(), nil
}

func (w *Workspace) invalidateCopy() {
	w.Tested, w.currentPass, w.passScope = "", "", ""
	if w.Task != nil {
		w.Task.Review = nil
	}
	w.clearSelection()
}

// A successful create supplied the entire file. An edit may have used
// partial reads or normalized text, so keep its read barrier.
func (w *Workspace) markChange(name string, created bool) {
	w.invalidateCopy()
	delete(w.seen, name)
	if created {
		w.seen[name] = hash([]byte(w.View[name]))
	}
}

func change(view files, seen map[string]string, op, name, old, next string) (files, error) {
	return changeFile(view, seen, op, name, old, next, nil)
}
func changeFile(view files, seen map[string]string, op, name, old, next string, edits []replacement) (files, error) {
	if !pathOK(name) {
		return nil, errScope
	}
	src, exists := view[name]
	if exists && seen[name] != hash([]byte(src)) {
		return nil, errors.New("read the current file first")
	}
	switch op {
	case "edit":
		if !exists {
			return nil, errors.New("use edit for an existing file")
		}
		if edits == nil {
			edits = []replacement{{old, next}}
		}
		var err error
		next, err = replaceAllExact(src, edits)
		if err != nil {
			return nil, err
		}
	case "write":
		if exists {
			return nil, errors.New("file exists; use edit for existing text")
		}
	default:
		return nil, errScope
	}
	if next == "" || next == src && exists {
		return nil, errors.New("empty or unchanged edit")
	}
	updated := view.clone()
	updated[name] = next
	return updated, updated.validate()
}
func changes(base, view files) []string {
	var ns []string
	for _, n := range view.sorted() {
		if old, ok := base[n]; !ok || view[n] != old {
			ns = append(ns, n)
		}
	}
	return ns
}
