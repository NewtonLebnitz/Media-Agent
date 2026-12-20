//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"math"
	"strconv"
	"strings"
)

// Narrow exercise contracts. An expression has no access to Go calls, pointers,
// imports, IO or mutation. All tests use a 64-bit target, regardless of host.
type contract struct{ fn, args, result string }

var contracts = map[string]contract{
	"deadline":    {"deadline", "ms", "int"},
	"frame-index": {"Frame", "ms", "int"},
	clip:          {"Active", "start end t", "bool"},
	overlap:       {"Overlaps", "a b c d", "bool"},
}
var errScope = errors.New("unsupported source or expression for this repair contract")
var errArithmetic = errors.New("unsafe integer operation")

type inputs [4]int64
type calc func(inputs) (int64, error)
type target struct {
	start, end int
	run        calc
}

// Validate BOTH branches eagerly. Only evaluation short-circuits.
func compileExpr(e ast.Expr, names []string, depth int) (calc, error) {
	if depth > 16 {
		return nil, errScope
	}
	switch x := e.(type) {
	case *ast.ParenExpr:
		return compileExpr(x.X, names, depth+1)
	case *ast.Ident:
		for i, n := range names {
			if n == x.Name {
				return func(a inputs) (int64, error) { return a[i], nil }, nil
			}
		}
	case *ast.BasicLit:
		if x.Kind != token.INT || (len(x.Value) > 1 && x.Value[0] == '0') {
			return nil, errScope
		}
		n, err := strconv.ParseInt(x.Value, 10, 64)
		if err == nil {
			return func(inputs) (int64, error) { return n, nil }, nil
		}
	case *ast.BinaryExpr:
		switch x.Op {
		case token.ADD, token.SUB, token.MUL, token.QUO, token.REM, token.LSS, token.LEQ, token.GTR, token.GEQ, token.EQL, token.NEQ, token.LAND, token.LOR:
		default:
			return nil, errScope
		}
		left, err := compileExpr(x.X, names, depth+1)
		if err != nil {
			return nil, err
		}
		right, err := compileExpr(x.Y, names, depth+1)
		if err != nil {
			return nil, err
		}
		return func(in inputs) (int64, error) {
			a, err := left(in)
			if err != nil {
				return 0, err
			}
			if x.Op == token.LAND && a == 0 || x.Op == token.LOR && a != 0 {
				return a, nil
			}
			b, err := right(in)
			if err != nil {
				return 0, err
			}
			return calculate(x.Op, a, b)
		}, nil
	}
	return nil, errScope
}
func calculate(op token.Token, a, b int64) (int64, error) {
	switch op {
	case token.LAND, token.LOR:
		return b, nil
	case token.LSS:
		return int64(btoi(a < b)), nil
	case token.LEQ:
		return int64(btoi(a <= b)), nil
	case token.GTR:
		return int64(btoi(a > b)), nil
	case token.GEQ:
		return int64(btoi(a >= b)), nil
	case token.EQL:
		return int64(btoi(a == b)), nil
	case token.NEQ:
		return int64(btoi(a != b)), nil
	case token.ADD:
		c := a + b
		if (b > 0 && c < a) || (b < 0 && c > a) {
			break
		}
		return c, nil
	case token.SUB:
		c := a - b
		if (b > 0 && c > a) || (b < 0 && c < a) {
			break
		}
		return c, nil
	case token.MUL:
		c := a * b
		if b != 0 && (a == math.MinInt64 && b == -1 || c/b != a) {
			break
		}
		return c, nil
	case token.QUO, token.REM:
		if b == 0 || a == math.MinInt64 && b == -1 {
			break
		}
		if op == token.QUO {
			return a / b, nil
		}
		return a % b, nil
	}
	return 0, errArithmetic
}
func named(e ast.Expr, want string) bool { i, ok := e.(*ast.Ident); return ok && i.Name == want }
func parseTarget(goal string, src []byte) (target, error) {
	bad := target{}
	spec, ok := contracts[goal]
	if !ok || len(src) > 4096 {
		return bad, errScope
	}
	fs := token.NewFileSet()
	f, err := parser.ParseFile(fs, "target.go", src, parser.SkipObjectResolution|parser.ParseComments)
	if err != nil || len(f.Comments) != 0 || len(f.Decls) != 1 {
		return bad, errScope
	}
	fn, ok := f.Decls[0].(*ast.FuncDecl)
	if !ok || fn.Name.Name != spec.fn || fn.Recv != nil || fn.Type.TypeParams != nil || fn.Body == nil || len(fn.Body.List) != 1 {
		return bad, errScope
	}
	var names []string
	for _, field := range fn.Type.Params.List {
		if !named(field.Type, "int") || len(field.Names) == 0 {
			return bad, errScope
		}
		for _, n := range field.Names {
			names = append(names, n.Name)
		}
	}
	res := fn.Type.Results
	if strings.Join(names, " ") != spec.args || res == nil || len(res.List) != 1 || len(res.List[0].Names) != 0 || !named(res.List[0].Type, spec.result) {
		return bad, errScope
	}
	stmt, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(stmt.Results) != 1 {
		return bad, errScope
	}
	expr := stmt.Results[0]
	start, end := fs.PositionFor(expr.Pos(), false).Offset, fs.PositionFor(expr.End(), false).Offset
	if end-start > 256 || bytes.ContainsAny(src[start:end], "\r\n") {
		return bad, errScope
	}
	run, err := compileExpr(expr, names, 0)
	if err != nil {
		return bad, err
	}
	cfg := types.Config{Sizes: types.SizesFor("gc", "amd64")}
	if _, err = cfg.Check("exercise", fs, []*ast.File{f}, nil); err != nil {
		return bad, errScope
	}
	return target{start, end, run}, nil
}
func replacement(goal string, src []byte, t target, expr string) ([]byte, target, error) {
	if len(expr) == 0 || len(expr) > 256 || strings.TrimSpace(expr) != expr || strings.ContainsAny(expr, "\r\n") || expr == string(src[t.start:t.end]) {
		return nil, target{}, errScope
	}
	dst := append(bytes.Clone(src[:t.start]), expr...)
	dst = append(dst, src[t.end:]...)
	fixed, err := parseTarget(goal, dst)
	if err != nil || fixed.start != t.start || fixed.end != t.start+len(expr) {
		return nil, target{}, errScope
	}
	return dst, fixed, nil
}

type mismatch struct {
	Input     inputs
	Want, Got int64
}
type verdict struct {
	Status, After, Seed string
	Baseline, Feedback  mismatch
	Checked             int
}

// The oracle is independent of the proposed AST and uses a different
// formulation for frames and overlap. Empty half-open intervals are legal.
func expected(goal string, x inputs) int64 {
	switch goal {
	case "deadline":
		return x[0]
	case "frame-index":
		return x[0] / 40
	case clip:
		return int64(btoi(x[0] <= x[2] && x[2] < x[1]))
	case overlap:
		return int64(btoi(max(x[0], x[2]) < min(x[1], x[3])))
	}
	panic("unknown contract")
}
func publicCases(goal string) []inputs {
	switch goal {
	case clip:
		return []inputs{{0, 5, 5}, {0, 5, 4}, {0, 5, 0}, {1, 1, 1}, {1, 6, 0}, {1, 6, 7}}
	case overlap:
		return []inputs{{0, 5, 5, 9}, {2, 2, 1, 3}, {1, 3, 2, 2}, {1, 4, 2, 6}, {1, 2, 3, 4}, {1, 3, 1, 3}}
	default:
		return []inputs{{1500}, {0}, {39}, {40}, {999}, {1000}, {2000}, {3000}}
	}
}

// A fresh challenge is chosen only after a legal expression passes public
// cases. Never send the seed or this suite's failures back for another try.
func challenge(goal, seed string) []inputs {
	var cases []inputs
	if goal == "deadline" || goal == "frame-index" {
		for i := int64(0); i <= 3001; i++ {
			cases = append(cases, inputs{i})
		}
		for _, i := range []int64{85899346, 86400000, math.MaxInt64/25 + 1, math.MaxInt64 - 1, math.MaxInt64} {
			cases = append(cases, inputs{i})
		}
	} else {
		for a := int64(0); a <= 4; a++ {
			for b := a; b <= 4; b++ {
				for c := int64(0); c <= 4; c++ {
					if goal == clip {
						cases = append(cases, inputs{a, b, c})
						continue
					}
					for d := c; d <= 4; d++ {
						cases = append(cases, inputs{a, b, c, d})
					}
				}
			}
		}
	}
	for i := 0; i < 96; i++ {
		sum := sha256.Sum256([]byte(seed + "/" + strconv.Itoa(i)))
		var x inputs
		for k := range x {
			x[k] = int64(binary.LittleEndian.Uint64(sum[k*8:]) & math.MaxInt64)
		}
		switch goal {
		case clip:
			x[0], x[1] = min(x[0], x[1]), max(x[0], x[1])
			if i%3 == 0 {
				x[2] = x[0]
			} else if i%3 == 1 {
				x[2] = x[1]
			}
			x[3] = 0
		case overlap:
			x[0], x[1] = min(x[0], x[1]), max(x[0], x[1])
			x[2], x[3] = min(x[2], x[3]), max(x[2], x[3])
			if i%3 == 0 {
				x[0] = x[1]
			}
		default:
			x = inputs{x[0]}
		}
		cases = append(cases, x)
	}
	return cases
}
func compareCases(ctx context.Context, goal string, run calc, cases []inputs) (mismatch, error) {
	for _, x := range cases {
		if err := ctx.Err(); err != nil {
			return mismatch{}, err
		}
		got, err := run(x)
		if err != nil {
			return mismatch{}, err
		}
		if want := expected(goal, x); want != got {
			return mismatch{x, want, got}, nil
		}
	}
	return mismatch{}, nil
}

var noDefect = errors.New("no public failure reproduced; no proposal authorized")

func baseline(ctx context.Context, goal string, src []byte) (target, mismatch, error) {
	t, err := parseTarget(goal, src)
	if err != nil {
		return target{}, mismatch{}, err
	}
	m, err := compareCases(ctx, goal, t.run, publicCases(goal))
	if err == nil && m == (mismatch{}) {
		err = noDefect
	}
	return t, m, err
}
func judge(ctx context.Context, goal string, src []byte, expr string) (verdict, error) {
	t, m, err := baseline(ctx, goal, src)
	if err != nil {
		return verdict{}, err
	}
	dst, fixed, err := replacement(goal, src, t, expr)
	if err != nil {
		return verdict{}, err
	}
	v := verdict{Status: "public-failure", After: digest(dst), Baseline: m}
	pub := publicCases(goal)
	v.Feedback, err = compareCases(ctx, goal, fixed.run, pub)
	if err != nil || v.Feedback != (mismatch{}) {
		return v, err
	}
	v.Seed = nonce()
	tests := challenge(goal, v.Seed)
	hidden, err := compareCases(ctx, goal, fixed.run, tests)
	if err != nil {
		return verdict{}, err
	}
	if hidden != (mismatch{}) {
		v.Status = "final-failure"
		return v, nil
	}
	v.Checked = len(tests) + len(pub)
	v.Status = "accepted"
	return v, nil
}
