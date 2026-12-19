package picore

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strings"
)

// A test name in stdout is not evidence. Match real Go test events to a
// top-level declaration in a new file, including the module-relative package.
// This establishes execution, not the quality of the assertions.
func newPassingTest(base, view files, passed map[string]bool) string {
	module := ""
	for _, line := range strings.Split(view["go.mod"], "\n") {
		words := strings.Fields(line)
		if len(words) >= 2 && words[0] == "module" {
			module = strings.Trim(words[1], "\"")
			break
		}
	}
	if module == "" {
		return ""
	}
	known := map[string]bool{}
	for _, set := range []files{base, view} {
		for _, file := range set.sorted() {
			if !strings.HasSuffix(file, "_test.go") {
				continue
			}
			_, existing := base[file]
			parsed, e := parser.ParseFile(token.NewFileSet(), file, set[file], parser.SkipObjectResolution)
			if e != nil {
				return ""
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
					return file + " " + fn.Name.Name
				}
			}
		}
	}
	return ""
}

// The baseline gets byte-identical new tests, never candidate implementation
// files. A single focused check keeps replay bounded even in a large module.
type ReplayRecord struct {
	Snapshot, Command, Summary string
	Exit                       int
	Matched                    bool
}

func (w *Workspace) replay(ctx context.Context, view files, rec *CheckRecord, passed map[string]bool) error {
	base := w.Base.clone()
	for n, b := range view {
		if _, existed := base[n]; !existed && strings.HasSuffix(n, "_test.go") {
			base[n] = b
		}
	}
	i := strings.LastIndexByte(rec.NewTest, ' ')
	if i < 0 {
		return errScope
	}
	dir := path.Dir(rec.NewTest[:i])
	if dir != "." {
		dir = "./" + dir
	}
	cmd := "go test " + dir + " -run " + rec.NewTest[i+1:]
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
		if errors.Is(err, errPressure) {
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
	if fingerprint(base) != r.Snapshot || result.Pass || result.Exit != 1 || newPassingTest(w.Base, base, common) != rec.NewTest {
		return errors.New("candidate passed but regression unverified: " + rec.NewTest + " must fail on original code with final tests. Check the assertion, imports and existing APIs. Replay: " + r.Summary)
	}
	r.Matched = true
	return nil
}
