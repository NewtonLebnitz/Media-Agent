package picore

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strings"
)

// A plan survives only if both the host and the worker accept the same
// grammar. Arguments are always data, including in the Linux shell wrapper.
type goPlan struct{ Op, Target, Focus string }

var packagePath = regexp.MustCompile(`^\./[a-zA-Z0-9_][a-zA-Z0-9_-]*(/[a-zA-Z0-9_][a-zA-Z0-9_-]*)*(/\.\.\.)?$`)
var testName = regexp.MustCompile(`^Test[A-Za-z0-9_]+$`)

func parseGo(cmd string) (goPlan, bool) {
	var zero goPlan
	if len(cmd) > 420 || !strings.HasPrefix(cmd, "go ") {
		return zero, false
	}
	fields := strings.Split(cmd, " ")
	if len(fields) < 3 || len(fields) > 5 {
		return zero, false
	}
	p := goPlan{Op: fields[1], Focus: "-"}
	if p.Op != "test" && p.Op != "build" {
		return zero, false
	}
	left := fields[2:]
	if len(left) > 1 {
		if p.Op != "test" {
			return zero, false
		}
		switch {
		case left[0] == "-run":
			p.Focus = left[1]
			left = left[2:]
		case len(left) == 3 && left[1] == "-run":
			p.Focus = left[2]
			left = left[:1]
		default:
			return zero, false
		}
		if !testName.MatchString(p.Focus) || len(p.Focus) > 128 {
			return zero, false
		}
	}
	if len(left) == 0 {
		p.Target = "."
	} else if len(left) == 1 {
		p.Target = left[0]
	} else {
		return zero, false
	}
	if p.Target != "." && p.Target != "./..." && (!packagePath.MatchString(p.Target) || len(p.Target) > 256) {
		return zero, false
	}
	return p, true
}
func isRun(cmd string) bool { _, ok := parseGo(cmd); return ok }

func (p goPlan) in(view files) bool {
	if p.Target == "." || p.Target == "./..." {
		return true
	}
	for name := range view {
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		if p.matchesFile(name) {
			return true
		}
	}
	return false
}

// Suggestions are declarations, never observations that a test executed.
func (p goPlan) focusHelp(view files) string {
	msg := "No passing tests. -run matches one exact name. To run the group use go test " + p.Target + "."
	var matches []string
	for _, name := range view.sorted() {
		if !strings.HasSuffix(name, "_test.go") || !p.matchesFile(name) {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, view[name], parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		for _, d := range file.Decls {
			f, ok := d.(*ast.FuncDecl)
			if !ok || f.Recv != nil {
				continue
			}
			n := f.Name.Name
			if len(n) <= 128 && strings.HasPrefix(n, p.Focus) && testName.MatchString(n) {
				matches = append(matches, n)
				if len(matches) == 6 {
					break
				}
			}
		}
		if len(matches) == 6 {
			break
		}
	}
	if len(matches) > 0 {
		msg += " Possible names in source: " + strings.Join(matches, ", ")
	}
	return msg
}

func (p goPlan) matchesFile(name string) bool {
	dir := path.Dir(name)
	if p.Target == "./..." {
		return true
	}
	target := strings.TrimPrefix(p.Target, "./")
	root := strings.TrimSuffix(target, "/...")
	return dir == root || root != target && strings.HasPrefix(dir, root+"/")
}

func statusOf(view, base files) string {
	var out strings.Builder
	out.WriteString("Working copy vs session start (not the Git index)\n")
	changed := changes(base, view)
	if len(changed) == 0 {
		return out.String() + "No changes."
	}
	for _, n := range changed {
		kind := "M"
		if _, ok := base[n]; !ok {
			kind = "A"
		}
		fmt.Fprintf(&out, "%s %s\n", kind, n)
	}
	return short(out.String(), 4096)
}

func listPaths(view files, cmd string) (string, error) {
	var prefix, glob string
	if strings.HasPrefix(cmd, "ls ") {
		dir := strings.TrimSuffix(strings.TrimPrefix(cmd, "ls "), "/")
		if dir != "." {
			dir = strings.TrimPrefix(dir, "./")
			if !pathOK(dir + "/x.go") {
				return "", errScope
			}
			prefix = dir + "/"
		}
	} else {
		glob = strings.TrimPrefix(cmd, "find . -name ")
		if len(glob) > 128 || glob == "" || strings.ContainsAny(glob, "/\\[]?\n\r") {
			return "", errScope
		}
	}
	var names []string
	for _, n := range view.sorted() {
		if !strings.HasPrefix(n, prefix) {
			continue
		}
		if glob != "" {
			match, e := path.Match(glob, path.Base(n))
			if e != nil {
				return "", errScope
			}
			if !match {
				continue
			}
		}
		names = append(names, n)
	}
	if len(names) == 0 {
		return "No matching files in the copy.", nil
	}
	return short(strings.Join(names, "\n"), 4096), nil
}

// Use the Go formatter embedded in the host. No process, argument expansion,
// or writes to the original. Only files changed in this copy are eligible.
func (w *Workspace) formatGo(ctx context.Context, cmd string, p Permit) (string, error) {
	if !p.Edit || !p.Commands || w.challenge {
		return "", errScope
	}
	raw := strings.TrimPrefix(cmd, "gofmt -w ")
	names := strings.Fields(raw)
	if _, ok := w.View[raw]; ok {
		names = []string{raw}
	}
	if len(names) == 0 || len(names) > 32 {
		return "", errScope
	}
	next := w.View.clone()
	for _, n := range names {
		old, ok := w.View[n]
		if !ok || !pathOK(n) || !strings.HasSuffix(n, ".go") || protected(w.Base, n) || w.Base[n] == old {
			return "", errors.New("format only changed .go files in the copy")
		}
		formatted, e := format.Source([]byte(old))
		if e != nil {
			return "", e
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		next[n] = string(formatted)
	}
	if e := next.validate(); e != nil {
		return "", e
	}
	if len(changes(w.View, next)) == 0 {
		return "Already formatted.", nil
	}
	w.View = next
	w.Test = fullTest
	w.invalidateCopy()
	for _, n := range names {
		delete(w.seen, n)
	}
	return "Formatted copy: " + raw, nil
}

// Accept one dependency the model commonly needs. Validate the entire plan
// before changing anything. Neither operand is ever passed to a shell.
func (w *Workspace) formatAndCheck(ctx context.Context, cmd string, p Permit) (string, error) {
	format, next, chain := strings.Cut(cmd, " && ")
	if !strings.HasPrefix(format, "gofmt -w ") || strings.ContainsAny(format, ";&|\r\n") || (chain && next != fullTest) {
		return "", errors.New("use gofmt -w PATH or gofmt -w PATH && go test ./...")
	}
	first, e := w.formatGo(ctx, format, p)
	if e != nil || !chain {
		return first, e
	}
	if e = w.save(); e != nil {
		return "", e
	}
	result, e := w.check(ctx, w.View, fullTest)
	if e != nil {
		return "", fmt.Errorf("copy formatted, check unavailable: %w", e)
	}
	return first + "\n" + result, nil
}

// Recursive literal grep over the approved snapshot only.
func searchArgs(view files, arg string) (string, []string, error) {
	flag, rest, _ := strings.Cut(arg, " ")
	switch flag {
	case "-rn", "-nr", "-r", "-n":
		arg = strings.TrimSpace(rest)
		if strings.HasSuffix(arg, " .") {
			arg = strings.TrimSuffix(arg, " .")
		}
	default:
	}
	return grepTargets(view, arg)
}
