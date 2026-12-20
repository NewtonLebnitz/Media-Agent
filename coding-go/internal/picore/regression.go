package picore

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strings"
)

func (s *Session) captureStart() {
	s.ObservedRed = nil
	s.StartDelta = nil
	for _, n := range changes(s.Base, s.View) {
		if s.StartDelta == nil {
			s.StartDelta = files{}
		}
		s.StartDelta[n] = s.View[n]
	}
	s.StartDigest = s.version(s.View)
}

func (s *Session) regressionBase() (files, error) {
	if len(s.StartDelta) == 0 && s.StartDigest == "" {
		return s.Base, nil
	}
	f := s.Base.clone()
	for n, b := range s.StartDelta {
		f[n] = b
	}
	if s.version(f) != s.StartDigest || f.validate() != nil || protect(s.Base, f) != nil {
		return nil, errors.New("task baseline changed. Start a new task before replay")
	}
	return f, nil
}

func newPassingTest(base, view files, passed map[string]bool) string {
	if list := newTests(base, view, passed); len(list) > 0 {
		return list[0]
	}
	return ""
}

// Match declarations by package and name, including additions to a staged file.
func newTests(base, view files, passed map[string]bool) []string {
	module := ""
	for _, line := range strings.Split(view["go.mod"], "\n") {
		words := strings.Fields(line)
		if len(words) >= 2 && words[0] == "module" {
			module = strings.Trim(words[1], "\"")
			break
		}
	}
	if module == "" {
		return nil
	}
	known := map[string]bool{}
	var found []string
	for index, set := range []files{base, view} {
		for _, file := range set.sorted() {
			if !strings.HasSuffix(file, "_test.go") {
				continue
			}
			existing := index == 0
			parsed, e := parser.ParseFile(token.NewFileSet(), file, set[file], parser.SkipObjectResolution)
			if e != nil {
				return nil
			}
			for _, decl := range parsed.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") {
					continue
				}
				k := path.Join(module, path.Dir(file)) + "\x00" + fn.Name.Name
				if existing {
					known[k] = true
					continue
				}
				if passed[k] && !known[k] {
					found = append(found, file+" "+fn.Name.Name)
				}
			}
		}
	}
	return found
}

// Keep every new, top-level failure observed before implementation changes.
// A passing control or a different new test must not stand in for it.
func (s *Session) observeFailure(f files, result Check) {
	if !s.NeedsReplay || result.Exit != 1 || len(result.FailedKeys) == 0 {
		return
	}
	start, err := s.regressionBase()
	if err != nil {
		return
	}
	for _, n := range changes(start, f) {
		if !strings.HasSuffix(n, "_test.go") {
			return
		}
	}
	for _, test := range newTests(start, f, result.FailedKeys) {
		if !slices.Contains(s.ObservedRed, test) {
			s.ObservedRed = append(s.ObservedRed, test)
		}
	}
}

type ReplayRecord struct {
	Snapshot, Command, Summary string
	Exit                       int
	Matched                    bool
	Matches                    []string `json:",omitempty"`
}

func (w *Workspace) replay(ctx context.Context, view files, rec *CheckRecord, passed map[string]bool) error {
	start, err := w.regressionBase()
	if err != nil {
		return err
	}
	base := start.clone()
	for n, b := range view {
		if strings.HasSuffix(n, "_test.go") {
			base[n] = b
		}
	}
	tests := newTests(start, view, passed)
	if len(tests) == 0 {
		return errScope
	}
	i := strings.LastIndexByte(rec.NewTest, ' ')
	if i < 0 {
		return errScope
	}
	dir := path.Dir(rec.NewTest[:i])
	if dir != "." {
		dir = "./" + dir
	}
	cmd := "go test " + dir
	if len(tests) == 1 {
		cmd += " -run " + rec.NewTest[i+1:]
	} else {
		for _, test := range tests {
			if path.Dir(test[:strings.LastIndexByte(test, ' ')]) != path.Dir(rec.NewTest[:i]) {
				cmd = fullTest
				break
			}
		}
	}
	if !isRun(cmd) {
		return errScope
	}
	r := &ReplayRecord{Snapshot: fingerprint(base), Command: cmd, Exit: -1}
	rec.Replay = r
	if err := ctx.Err(); err != nil {
		return err
	}
	result, err := w.runner.run(ctx, base, cmd)
	if err != nil {
		w.endCommands()
		if errors.Is(err, errPressure) || errors.Is(err, errSSHUnavailable) {
			w.runnerBlocked = err
		}
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r.Exit = result.Exit
	r.Summary = short(safeNotice(result.Output), 900)
	common := map[string]bool{}
	for k := range result.FailedKeys {
		if passed[k] {
			common[k] = true
		}
	}
	matches := newTests(start, base, common)
	if fingerprint(base) != r.Snapshot || result.Pass || result.Exit != 1 || len(matches) == 0 {
		return errors.New("candidate passed but regression unverified: a new test must fail on the task baseline with final tests. Check the assertion, imports and existing APIs. Replay: " + r.Summary)
	}
	for _, key := range w.ObservedRed {
		if !slices.Contains(matches, key) {
			return errors.New("regression unverified: previously failing test must still reproduce on the task baseline and pass here: " + safeNotice(key))
		}
	}
	r.Matches = matches
	rec.NewTest = matches[0]
	r.Matched = true
	return nil
}
