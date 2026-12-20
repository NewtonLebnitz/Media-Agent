package picore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// A manifest is process-local. Only the content identity and edited originals
// belong to a session. Reopening without exactly the same inputs fails closed.
const (
	indexFiles   = 24000
	indexEntries = 80000
	indexBytes   = 128 << 20
	indexRead    = 2 << 20
)

type manifest struct {
	hashes files
	names  []string
	id     string
	size   int
}

// Reuse only successful byte checks from process-local manifests. Never trust
// session digests or timestamps. File handles, paths and limits are checked
// on every scan, including duplicates and reopened workspaces.
func (prior *manifest) scan(ctx context.Context, dir string, g *GoOmissions) (*manifest, files, int, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, 0, err
	}
	defer r.Close()
	m := &manifest{hashes: files{}}
	seed := files{}
	checked := map[string]bool{}
	if prior != nil {
		for _, digest := range prior.hashes {
			checked[digest] = true
		}
	}
	entries, skip := 0, 0
	folded := map[string]bool{}
	err = fs.WalkDir(r.FS(), ".", func(n string, d fs.DirEntry, e error) error {
		if e != nil {
			return errors.New("cannot enumerate indexed project")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if n == "." {
			return nil
		}
		entries++
		if entries > indexEntries {
			return errors.New("index entry limit exceeded")
		}
		if d.IsDir() {
			if !component(d.Name()) || strings.Count(n, "/") >= 16 {
				skip++
				g.skip(d)
				return fs.SkipDir
			}
		} else {
			if !pathOK(n) {
				skip++
				g.skip(d)
				return nil
			}
			body, ok, e := readProjectFile(r, n, indexRead, false)
			if e != nil || !ok {
				skip++
				g.skip(d)
				return nil
			}
			digest := hash([]byte(body))
			if !checked[digest] {
				if !textOK(body) {
					skip++
					g.skip(d)
					return nil
				}
				checked[digest] = true
			}
			m.size += len(body)
			if len(m.hashes) >= indexFiles || m.size > indexBytes {
				return errors.New("index exceeds 24000 files or 128 MiB")
			}
			m.hashes[n] = digest
			if n == "go.mod" || n == "AGENTS.md" {
				if len(body) > maxFile {
					return errScope
				}
				seed[n] = body
			}
		}
		k := strings.ToLower(n)
		if folded[k] {
			return errors.New("case collision in index")
		}
		folded[k] = true
		return nil
	})
	if err != nil {
		return nil, nil, 0, err
	}
	m.names = m.hashes.sorted()
	m.id = fingerprint(m.hashes)
	return m, seed, skip, nil
}

func (s *Session) version(f files) string {
	if s.IndexID == "" {
		return fingerprint(f)
	}
	delta := s.delta(f)
	if len(delta) == 0 {
		return s.IndexID
	}
	return fingerprint([]any{s.IndexID, delta})
}
func (s *Session) delta(f files) files {
	out := files{}
	for _, n := range changes(s.Base, f) {
		out[n] = f[n]
	}
	return out
}
func (m *manifest) checkSparse(s *Session) error {
	if m == nil {
		if s.IndexID != "" {
			return errors.New("reopen with --indexed")
		}
		return nil
	}
	if s.IndexID != m.id {
		return fmt.Errorf("%w: indexed baseline differs, preserve the session and open a new one", conflict)
	}
	for n, v := range s.Base {
		if hash([]byte(v)) != m.hashes[n] {
			return conflict
		}
	}
	for n := range s.View {
		if _, ok := s.Base[n]; !ok && m.hashes[n] != "" {
			return conflict
		}
	}
	return protect(s.Base, s.View)
}
func (w *Workspace) names() []string {
	if w.index == nil {
		return w.View.sorted()
	}
	for n := range w.View {
		if w.index.hashes[n] == "" {
			return w.catalog(w.View).sorted()
		}
	}
	return w.index.names
}

// A catalog is for names only. Never use it as file contents.
func (w *Workspace) catalog(f files) files {
	if w.index == nil {
		return f
	}
	all := make(files, len(w.index.names)+len(f))
	for _, n := range w.index.names {
		all[n] = ""
	}
	for n, v := range f {
		all[n] = v
	}
	return all
}
func (w *Workspace) body(n string) (string, error) {
	if v, ok := w.View[n]; ok {
		return v, nil
	}
	if w.index == nil || w.index.hashes[n] == "" {
		return "", errScope
	}
	r, e := os.OpenRoot(w.dir)
	if e != nil {
		return "", e
	}
	defer r.Close()
	return w.index.load(r, n)
}
func (m *manifest) load(r *os.Root, n string) (string, error) {
	if m.hashes[n] == "" || !pathOK(n) {
		return "", errScope
	}
	// Only the exact bytes screened by scan may leave this function.
	b, ok, e := readProjectFile(r, n, indexRead, false)
	if e != nil || !ok || hash([]byte(b)) != m.hashes[n] {
		return "", conflict
	}
	return b, nil
}
func (w *Workspace) changeCopy(op, n, old, next string, edits []replacement) (files, error) {
	if w.index == nil {
		return changeFile(w.View, w.seen, op, n, old, next, edits)
	}
	view := w.View
	_, loaded := view[n]
	var src string
	if !loaded && w.index.hashes[n] != "" {
		b, e := w.body(n)
		if e != nil {
			return nil, e
		}
		if len(b) > maxFile {
			return nil, errors.New("large indexed files are read only")
		}
		if protected(w.index.hashes, n) {
			return nil, errScope
		}
		src = b
		view = view.clone()
		view[n] = src
	} else if !loaded {
		k := strings.ToLower(n)
		for _, p := range w.index.names {
			q := strings.ToLower(p)
			if k == q || strings.HasPrefix(k, q+"/") || strings.HasPrefix(q, k+"/") {
				return nil, errScope
			}
		}
	}
	result, e := changeFile(view, w.seen, op, n, old, next, edits)
	if e != nil {
		return nil, e
	}
	if !loaded && w.index.hashes[n] != "" {
		w.Base[n] = src
		w.View[n] = src
	}
	return result, nil
}

func (w *Workspace) verifyIndex(ctx context.Context) error {
	if w.index == nil {
		return nil
	}
	var g GoOmissions
	m, _, _, err := w.index.scan(ctx, w.dir, &g)
	if err != nil {
		return err
	}
	if m.id != w.IndexID {
		return conflict
	}
	if w.remote != nil && w.remote.Prepared != "" {
		return checkWorkerInputs(ctx, w.dir, m, w.remote.Prepared)
	}
	if g != w.Omissions {
		return conflict
	}
	return nil
}
func (w *Workspace) refreshIndex(before, after files) error {
	if w.index == nil {
		return nil
	}
	want := w.index.hashes.clone()
	for n := range before {
		if _, ok := after[n]; !ok {
			delete(want, n)
		}
	}
	for n, b := range after {
		want[n] = hash([]byte(b))
	}
	var gaps GoOmissions
	m, _, skip, err := w.index.scan(context.Background(), w.dir, &gaps)
	if err == nil && w.remote != nil && w.remote.Prepared != "" {
		err = checkWorkerInputs(context.Background(), w.dir, m, w.remote.Prepared)
		if err == nil {
			gaps = GoOmissions{}
		}
	}
	if err != nil || m.id != fingerprint(want) || gaps != w.Omissions {
		return conflict
	}
	w.index = m
	w.IndexID = m.id
	w.skip = skip
	w.Tested = ""
	w.endCommands()
	return nil
}
func (w *Workspace) verifySource(g *GoOmissions) error {
	if w.index != nil {
		*g = w.Omissions
		return w.verifyIndex(context.Background())
	}
	current, _, e := scanSnapshot(w.dir, g)
	if e != nil || fingerprint(current) != fingerprint(w.Base) {
		return conflict
	}
	return nil
}
func (w *Workspace) search(ctx context.Context, kind string, a ToolArgs) (string, error) {
	if w.index == nil {
		return searchSnapshot(ctx, w.View, kind, a)
	}
	return searchFiles(ctx, w.names(), w.body, kind, a)
}
func (w *Workspace) shell(ctx context.Context, v files, cmd string) (string, error) {
	if w.index == nil || isDiff(cmd) || strings.HasPrefix(cmd, "git status") {
		return shellRead(v, w.Base, cmd)
	}
	return shellFiles(ctx, w.catalog(v), w.Base, cmd, w.body)
}

// Small indexed projects can still use existing local workers. Never feed
// a sparse overlay to a worker expecting a complete file set.
type materializingRunner struct {
	commandRunner
	dir   string
	index *manifest
}

func (r *materializingRunner) run(ctx context.Context, v files, cmd string) (Check, error) {
	if len(r.index.names) > maxFiles || r.index.size > maxTree {
		return Check{}, errors.New("local worker capacity exceeded. Use a pinned delta worker")
	}
	root, e := os.OpenRoot(r.dir)
	if e != nil {
		return Check{}, e
	}
	defer root.Close()
	out := v.clone()
	for _, n := range r.index.names {
		if ctx.Err() != nil {
			return Check{}, ctx.Err()
		}
		if _, ok := out[n]; ok {
			continue
		}
		b, e := r.index.load(root, n)
		if e != nil {
			return Check{}, e
		}
		out[n] = b
	}
	if e := out.validate(); e != nil {
		return Check{}, e
	}
	return r.commandRunner.run(ctx, out, cmd)
}
