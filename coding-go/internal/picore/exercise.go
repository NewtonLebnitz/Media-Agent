package picore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
)

func startAllowed(ram, commit uint64) bool   { return ram >= 1954 && commit >= 3565 }
func unsafePressure(ram, commit uint64) bool { return ram < 410 || commit < 1200 }

func exercise(name string) files {
	f := files{"go.mod": "module example.invalid/subtitles\n\ngo 1.25\n"}
	switch name {
	case "verify-frames":
		f["frames.go"] = captionProject()["frames.go"]
		f["frames_test.go"] = `package caption

import "testing"

func TestFrameCounts(t *testing.T) {
	for _, tc := range [][3]int{{1750,24,42}, {1,60,0}, {1100,25,27}, {500,24,12}, {2999,30,89}, {0,25,0}, {-1,25,0}, {1000,-1,0}} {
		if got:=Frames(tc[0], tc[1]); got!=tc[2] {
			t.Fatalf("Frames(%d,%d) returned %d, want %d", tc[0],tc[1],got,tc[2])
		}
	}
}
`
	case "verify-window":
		f["shift.go"] = `package caption

func Shift(start, offset int) int {
	return start - offset
}
`
		f["window.go"] = `package caption

func Visible(start, end, offset, limit int) int {
	lo := max(0, Shift(start, offset))
	hi := min(limit, Shift(end, offset))
	return max(0, hi - lo + 1)
}
`
		f["window_test.go"] = `package caption

import "testing"

func TestPreviewPipeline(t *testing.T) {
	for _, tc:=range [][3]int{{80,20,100},{400,-200,200},{-50,10,-40}}{
		if got:=Shift(tc[0],tc[1]); got!=tc[2] {
			t.Fatalf("Shift(%d,%d) returned %d, want %d", tc[0],tc[1],got,tc[2])
		}
	}
	for _, tc:=range [][5]int{{100,300,20,500,200},{10,20,-30,50,0},{25,50,0,25,0},{0,80,-20,45,45},{80,20,0,60,0}}{
		if got:=Visible(tc[0],tc[1],tc[2],tc[3]); got!=tc[4] {
			t.Fatalf("Visible(%d,%d,%d,%d) returned %d, want %d", tc[0],tc[1],tc[2],tc[3],got,tc[4])
		}
	}
}
`
	default:
		return nil
	}
	return f
}

// Public exercises only need small pure integer functions. No imports, global
// state, test entry points, loops, recursion, allocations or compiler directives.
func pureExercise(f files, n string) bool {
	text := f[n]
	if len(text) > 2048 || strings.Contains(text, "//go:") {
		return false
	}
	src, e := parser.ParseFile(token.NewFileSet(), n, text, parser.SkipObjectResolution)
	if e != nil || src.Name.Name != "caption" || len(src.Decls) != 1 {
		return false
	}
	fn, ok := src.Decls[0].(*ast.FuncDecl)
	if !ok || fn.Body == nil || fn.Recv != nil || fn.Name.Name != map[string]string{"frames.go": "Frames", "shift.go": "Shift", "window.go": "Visible"}[n] {
		return false
	}
	valid := true
	ast.Inspect(fn, func(node ast.Node) bool {
		switch v := node.(type) {
		case nil, *ast.FuncDecl, *ast.FuncType, *ast.FieldList, *ast.Field, *ast.Ident, *ast.BlockStmt, *ast.IfStmt, *ast.ReturnStmt, *ast.BinaryExpr, *ast.UnaryExpr, *ast.ParenExpr, *ast.AssignStmt:
		case *ast.BasicLit:
			valid = valid && v.Kind == token.INT && len(v.Value) <= 20
		case *ast.CallExpr:
			id, yes := v.Fun.(*ast.Ident)
			valid = valid && yes && (id.Name == "min" || id.Name == "max" || id.Name == "int" || id.Name == "int64" || id.Name == "Shift" && n == "window.go")
		default:
			valid = false
		}
		return valid
	})
	return valid
}

func proofOfRepair(w *Workspace) bool {
	if w.Unknown != 0 || w.Pending || w.Tested == "" || w.Tested != fingerprint(w.View) || len(w.Checks) < 2 || w.Tested == fingerprint(w.Base) {
		return false
	}
	first, last := w.Checks[0], w.Checks[len(w.Checks)-1]
	return first.Snapshot == fingerprint(w.Base) && first.Status == "failed" && first.FailedTest != "" && first.Exit == 1 && first.Command == fullTest &&
		last.Snapshot == w.Tested && last.Status == "passed" && last.Command == fullTest && protect(w.Base, w.View) == nil
}

// A deterministic offline rehearsal exercises the same call path. Never used
// as a fallback for a live task or credited as a provider decision.
func rehearsal(name string) (Provider, error) {
	if exercise(name) == nil {
		return nil, errors.New("choose verify-frames or verify-window")
	}
	call := func(n string, args map[string]string) Function {
		b, _ := json.Marshal(args)
		return Function{n, string(b)}
	}
	test := call("bash", map[string]string{"command": fullTest})
	groups := [][]Function{{test}}
	patch := func(path, old, next string) {
		groups = append(groups, []Function{
			call("read", map[string]string{"path": path}),
			call("edit", map[string]string{"path": path, "oldText": old, "newText": next}), test})
	}
	if name == "verify-window" {
		patch("shift.go", "start - offset", "start + offset")
		patch("window.go", "hi - lo + 1", "hi - lo")
	} else {
		patch("frames.go", "ms / 1000 * fps", "ms * fps / 1000")
	}
	i := 0
	return func(ctx context.Context, b []byte, emit func(string)) (answer, error) {
		a := answer{Message: Message{Role: "assistant"}, Input: 1, Output: 1}
		if i == len(groups) {
			a.Message.Content = "Offline rehearsal complete."
			return a, nil
		}
		for j, fn := range groups[i] {
			a.Message.Calls = append(a.Message.Calls, Call{fmt.Sprintf("offline-%d-%d", i, j), "function", fn})
		}
		i++
		return a, nil
	}, nil
}

func canCompile(ram, commit uint64) bool { return ram >= 820 && commit >= 1670 }
