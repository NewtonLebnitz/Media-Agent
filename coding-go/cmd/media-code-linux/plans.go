//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/rand"

	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const maxEdit = 4096
const stateDir = ".runtime/media-code-v1"
const syntax = "go-syntax"
const clip = "clip-boundary"
const overlap = "overlap"
const toolVersion = "0.1.0"

func nonce() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func output(id string) string { return stateDir + "/candidates/" + id + ".go" }
func validPath(path string) bool {
	if !filepath.IsLocal(path) || filepath.Clean(path) != path || !strings.HasSuffix(path, ".go") || len(path) > 512 || !utf8.ValidString(path) {
		return false
	}
	for _, p := range strings.Split(path, "/") {
		if strings.HasPrefix(p, ".") || strings.TrimSpace(p) != p || strings.ContainsAny(p, "\\:\r\n\t\x00") {
			return false
		}
	}
	return true
}

type fixture struct {
	source, old, new string
	before, after    []int
}

func example(s string) (fixture, bool) {
	switch s {
	case clip:
		return fixture{"package sample\n\nfunc Active(start, end, t int) bool {\n\treturn start <= t && t <= end\n}\n", "t <= end", "t < end", []int{0, 1, 1, 3, 2, 2, 0}, []int{0, 1, 1, 2, 2, 0, 0}}, true
	case overlap:
		return fixture{"package sample\n\nfunc Overlaps(a, b, c, d int) bool {\n\treturn a <= d && c <= b\n}\n", "a <= d && c <= b", "a < d && c < b", []int{1, 1, 1, 1, 1, 0}, []int{0, 0, 1, 1, 1, 0}}, true
	}
	return fixture{}, false
}

type Evidence struct {
	Tool   string
	Digest string
	Checks []int
}

func (v Evidence) valid(kind, hash string, original bool) bool {
	if isRepair(kind) {
		return v.validRepair(kind, hash, original)
	}
	if v.Tool != toolVersion+"/"+kind || v.Digest != hash || v.Checks == nil {
		return false
	}
	if kind == syntax {
		return len(v.Checks) == 0
	}
	ex, ok := example(kind)
	if !ok {
		return false
	}
	want := ex.after
	if original {
		want = ex.before
	}
	if len(want) != len(v.Checks) {
		return false
	}
	for i := range want {
		if v.Checks[i] != want[i] {
			return false
		}
	}
	return true
}

type Plan struct {
	Run, Project, File, Before, After, Old, New, Check string
	Baseline                                           Evidence
}

func (p Plan) valid(project, id string) bool {
	if p.Run != id || p.Project != project || !hexID(p.Before, 64) || !hexID(p.After, 64) || p.Before == p.After ||
		len(p.Old) == 0 || len(p.Old) > maxEdit || len(p.New) > maxEdit || !p.Baseline.valid(p.Check, p.Before, true) {
		return false
	}
	if isRepair(p.Check) {
		return (validPath(p.File) || p.File == "") && len(p.New) > 0 && len(p.New) <= 256 && len(p.Old) <= 256
	}
	if p.Check == syntax {
		return validPath(p.File)
	}
	f, ok := example(p.Check)
	return ok && p.File == "" && p.Old == f.old && p.New == f.new && p.Before == digest([]byte(f.source)) && p.After == digest([]byte(strings.Replace(f.source, f.old, f.new, 1)))
}
func edit(src []byte, old, new string) ([]byte, error) {
	if len(old) == 0 || len(old) > maxEdit || len(new) > maxEdit || old == new || !utf8.ValidString(old+new) {
		return nil, errors.New("invalid or unchanged edit")
	}
	a := bytes.Index(src, []byte(old))
	if a < 0 || a != bytes.LastIndex(src, []byte(old)) {
		return nil, errors.New("edit must match exactly once, including overlapping matches")
	}
	out := bytes.Replace(src, []byte(old), []byte(new), 1)
	if len(out) > maxBytes {
		return nil, errors.New("candidate exceeds limit")
	}
	return out, nil
}

// The provider can return data only. The host owns paths, permission and checks.
type Request struct {
	Project, Run, File, Hash string
	Source                   []byte
}
type Proposal struct{ Project, Run, Hash, Old, New string }
type Provider interface {
	Propose(context.Context, Request) (Proposal, error)
}
type exact struct{ old, new string }

func (p exact) Propose(ctx context.Context, r Request) (Proposal, error) {
	return Proposal{r.Project, r.Run, r.Hash, p.old, p.new}, ctx.Err()
}
func prepare(ctx context.Context, root *os.Root, project, file, kind string, provider Provider) (Plan, error) {
	return prepareFor(ctx, root, project, nonce(), file, kind, provider)
}
func prepareFor(ctx context.Context, root *os.Root, project, id, file, kind string, provider Provider) (Plan, error) {
	var p Plan
	p.Project = project
	p.Run = id
	p.File = file
	p.Check = kind
	src, err := source(root, p)
	if err != nil {
		return p, err
	}
	p.Before = digest(src)
	p.Baseline, err = verify(ctx, kind, src)
	if err != nil {
		return p, fmt.Errorf("baseline: %w", err)
	}
	if !p.Baseline.valid(kind, p.Before, true) {
		return p, errors.New("baseline did not match the expected checks")
	}
	if err = ctx.Err(); err != nil {
		return p, err
	}
	// This offline turn has one proposal slot. No model retries or hidden calls.
	q, err := provider.Propose(ctx, Request{project, p.Run, file, p.Before, bytes.Clone(src)})
	if err != nil {
		return p, err
	}
	if q.Project != project || q.Run != p.Run || q.Hash != p.Before {
		return p, errors.New("misrouted proposal")
	}
	p.Old = q.Old
	p.New = q.New
	dst, err := edit(src, p.Old, p.New)
	if err != nil {
		return p, err
	}
	p.After = digest(dst)
	if !p.valid(project, p.Run) {
		return p, errors.New("invalid proposal")
	}
	if _, err = parser.ParseFile(token.NewFileSet(), "candidate.go", dst, parser.SkipObjectResolution); err != nil {
		return p, err
	}
	return p, ctx.Err()
}

// The child parses data. It never compiles, imports or executes the user's code.
func evaluate(kind string, src []byte) (Evidence, error) {
	if isRepair(kind) {
		return checkRepair(context.Background(), kind, src)
	}
	v := Evidence{toolVersion + "/" + kind, digest(src), []int{}}
	file, err := parser.ParseFile(token.NewFileSet(), "sample.go", src, parser.SkipObjectResolution)
	if err != nil {
		return v, err
	}
	if kind == syntax {
		return v, nil
	}
	f, ok := example(kind)
	if !ok || (string(src) != f.source && string(src) != strings.Replace(f.source, f.old, f.new, 1)) {
		return v, errors.New("unknown example bytes")
	}
	fn := file.Decls[0].(*ast.FuncDecl)
	expr := fn.Body.List[0].(*ast.ReturnStmt).Results[0].(*ast.BinaryExpr)
	// Only the two byte-checked exercises enter this small expression evaluator.
	test := func(values map[string]int) int {
		cmp := func(e ast.Expr) bool {
			b := e.(*ast.BinaryExpr)
			x := values[b.X.(*ast.Ident).Name]
			y := values[b.Y.(*ast.Ident).Name]
			return x < y || (b.Op == token.LEQ && x == y)
		}
		if cmp(expr.X) && cmp(expr.Y) {
			return 1
		}
		return 0
	}
	if kind == clip {
		for _, t := range []int{-1, 0, 4, 5, 8, 9, 10} {
			v.Checks = append(v.Checks, test(map[string]int{"start": 0, "end": 5, "t": t})+2*test(map[string]int{"start": 5, "end": 9, "t": t}))
		}
	} else {
		for _, c := range [][4]int{{0, 5, 5, 9}, {5, 9, 0, 5}, {0, 5, 4, 9}, {1, 3, 0, 4}, {1, 3, 1, 3}, {1, 2, 3, 4}} {
			v.Checks = append(v.Checks, test(map[string]int{"a": c[0], "b": c[1], "c": c[2], "d": c[3]}))
		}
	}
	return v, nil
}
func worker(kind string) error {
	src, err := io.ReadAll(io.LimitReader(os.Stdin, maxBytes+1))
	if err != nil || len(src) > maxBytes {
		return errors.New("bad worker input")
	}
	v, err := evaluate(kind, src)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(v)
}
func strict(b []byte, v any) error {
	if err := json.Unmarshal(b, v); err != nil {
		return err
	}
	canonical, err := json.Marshal(v)
	if err != nil || !bytes.Equal(canonical, b) {
		return errors.New("noncanonical record or unexpected fields")
	}
	return nil
}
func verify(parent context.Context, kind string, src []byte) (Evidence, error) {
	var v Evidence
	exe, err := os.Executable()
	if err != nil {
		return v, err
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "__check", kind)
	cmd.Stdin = bytes.NewReader(src)
	cmd.Env = []string{"GOMAXPROCS=1", "GOMEMLIMIT=64MiB"}
	b, err := cmd.Output()
	if ctx.Err() != nil {
		return v, ctx.Err()
	}
	if err != nil {
		return v, fmt.Errorf("verification subprocess: %w", err)
	}
	if len(b) > 4096 {
		return v, errors.New("independent check failed")
	}
	err = strict(bytes.TrimSuffix(b, []byte{'\n'}), &v)
	return v, err
}
