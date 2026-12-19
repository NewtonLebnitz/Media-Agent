//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"media-agent/coding/internal/repository"
	"path"
	"sort"
	"strings"
)

const (
	scanFiles = 64
	scanBytes = 2 << 20
	pageBytes = 4096
	pageItems = 24
)

var errExplore = errors.New("invalid or unavailable investigation step")

type inquiryAction struct {
	Name   string `json:"name"`
	Query  string `json:"query,omitempty"`
	File   string `json:"file,omitempty"`
	Start  int    `json:"start,omitempty"`
	Count  int    `json:"count,omitempty"`
	Focus  int    `json:"focus,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}

func (a inquiryAction) valid() bool {
	b := inquiryAction{Name: a.Name, Cursor: a.Cursor}
	if a.Cursor != "" && !hexID(a.Cursor, 32) {
		return false
	}
	switch a.Name {
	case "list":
	case "glob", "grep", "symbol":
		if !plain(a.Query, 128) || strings.ContainsAny(a.Query, "\r\n") {
			return false
		}
		if a.Name == "glob" {
			if strings.ContainsAny(a.Query, "/\\:") || strings.Contains(a.Query, "..") {
				return false
			}
			if _, e := path.Match(a.Query, ""); e != nil {
				return false
			}
		}
		if a.Name == "symbol" && !token.IsIdentifier(a.Query) {
			return false
		}
		b.Query = a.Query
	case "read":
		if !hexID(a.File, 32) || a.Start < 1 || a.Start > maxBytes || a.Count < 1 || a.Count > 24 {
			return false
		}
		b.File = a.File
		b.Start = a.Start
		b.Count = a.Count
		if a.Focus != 0 && (a.Focus < a.Start || a.Focus >= a.Start+a.Count) {
			return false
		}
		b.Focus = a.Focus
	default:
		return false
	}
	return a == b
}
func parseInquiry(raw string) (inquiryAction, error) {
	var a inquiryAction
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	var fields map[string]json.RawMessage
	if len(raw) > 4096 || !uniqueObject([]byte(raw)) || d.Decode(&a) != nil || !a.valid() || json.Unmarshal([]byte(raw), &fields) != nil {
		return a, errExplore
	}
	encoded, _ := json.Marshal(a)
	var want map[string]json.RawMessage
	if json.Unmarshal(encoded, &want) != nil || len(fields) != len(want) {
		return a, errExplore
	}
	return a, nil
}

type location struct {
	File, Path string
	Line       int    `json:",omitempty"`
	Text       string `json:",omitempty"`
}
type proof struct {
	File, Path, Hash string
	First, Last      int
}
type position struct{ Index, Line int }
type scanCost struct{ Files, Bytes, Entries int }
type pageInfo struct {
	Next              *position `json:",omitempty"`
	Evidence          *proof    `json:",omitempty"`
	Scanned           scanCost
	Skipped, Returned int
	Reason            string `json:",omitempty"`
}
type sourcePage struct {
	pageInfo
	Items []location
	Calls []string `json:",omitempty"`
}

// Only read pages can create evidence. A search hit is a navigation hint.
// Prioritize nearby calls, keeping ambiguous names as candidates.
func nearbyCalls(b []byte, first, last, focus int) []string {
	fs := token.NewFileSet()
	f, err := parser.ParseFile(fs, "source.go", b, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	type candidate struct {
		distance int
		name     string
	}
	// Prefer the branch that produced the message over adjacent logging,
	// serialization and successful-return paths. Locations use physical lines.
	lineOf := func(pos token.Pos) int { return fs.PositionFor(pos, false).Line }
	var target ast.Node = f
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil || focus < lineOf(n.Pos()) || focus > lineOf(n.End()) {
			return false
		}
		switch q := n.(type) {
		case *ast.FuncDecl:
			target = q
		case *ast.ValueSpec:
			target = q
		case *ast.IfStmt:
			target = q.Cond
		}
		return true
	})
	var choices []candidate
	var limits []string
	literalBound := false
	ast.Inspect(target, func(n ast.Node) bool {
		// A field compared with a named threshold can point directly at
		// a declaration, even when the line has no function calls.
		if expr, ok := n.(*ast.BinaryExpr); ok && lineOf(expr.Pos()) >= first && lineOf(expr.End()) <= last {
			switch expr.Op {
			case token.GEQ, token.GTR, token.LSS, token.LEQ:
				_, field := expr.X.(*ast.SelectorExpr)
				if value, ok := expr.Y.(*ast.BasicLit); field && ok && (value.Kind == token.INT || value.Kind == token.FLOAT) {
					literalBound = true
				}
				id, simple := expr.Y.(*ast.Ident)
				if field && simple && len(id.Name) > 1 && len(id.Name) <= 64 && len(limits) < 4 {
					limits = append(limits, id.Name)
				}
			}
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		line := fs.PositionFor(call.Pos(), false).Line
		if line < first || line > last {
			return true
		}
		var name string
		switch v := call.Fun.(type) {
		case *ast.Ident:
			name = v.Name
		case *ast.SelectorExpr:
			name = v.Sel.Name
		}
		switch name {
		case "len", "cap", "min", "max", "append", "copy", "make", "new", "panic", "recover", "close", "delete", "clear", "print", "println", "string", "int", "byte":
			return true
		}
		if name != "" && len(name) <= 64 {
			d := line - focus
			if d < 0 {
				d = -d
			}
			choices = append(choices, candidate{d, name})
		}
		return true
	})
	// A directly visible numeric threshold needs no declaration search.
	// Keep the surrounding check as evidence instead of tracing helpers.
	if len(limits) > 0 || literalBound {
		return limits
	}
	sort.SliceStable(choices, func(i, j int) bool { return choices[i].distance < choices[j].distance })
	var out []string
	for _, c := range choices {
		if len(out) >= 4 {
			break
		}
		out = append(out, c.name)
	}
	return out
}
func (s scanCost) fits(other scanCost) bool {
	return s.Files >= 0 && s.Bytes >= 0 && s.Entries >= 0 && s.Files <= other.Files && s.Bytes <= other.Bytes && s.Entries <= other.Entries
}
func scanSource(ctx context.Context, scope *repository.Scope, a inquiryAction, pos position, limit scanCost, check func() error) (sourcePage, error) {
	var p sourcePage
	if a.Name == "list" || a.Name == "glob" {
		if e := check(); e != nil {
			return p, e
		}
	}
	if !a.valid() || pos.Index < 0 || pos.Index > len(scope.Items) || pos.Line < 0 {
		return p, errExplore
	}
	used := 0
	add := func(x location) bool {
		enc, _ := json.Marshal(x)
		if len(p.Items) >= pageItems || used+len(enc)+1 > 3000 {
			return false
		}
		p.Items = append(p.Items, x)
		used += len(enc) + 1
		p.Returned++
		return true
	}
	for i := pos.Index; i < len(scope.Items); i++ {
		f := scope.Items[i]
		if e := ctx.Err(); e != nil {
			return p, e
		}
		if a.Name == "list" || a.Name == "glob" {
			if a.Name == "glob" {
				match, _ := path.Match(a.Query, path.Base(f.Path))
				if !match {
					continue
				}
			}
			if !add(location{File: f.ID, Path: f.Path}) {
				p.Next = &position{Index: i}
				break
			}
			continue
		}
		if a.Name == "read" && a.File != f.ID {
			continue
		}
		if e := check(); e != nil {
			return p, e
		}
		if p.Scanned.Files >= limit.Files || p.Scanned.Bytes+int(f.Size) > limit.Bytes {
			if p.Scanned.Files == 0 {
				return p, errExplore
			}
			p.Next = &position{Index: i}
			p.Reason = "scan-limit"
			break
		}
		p.Scanned.Files++
		p.Scanned.Bytes += int(f.Size)
		b, e := scope.Read(f.ID)
		if e != nil {
			if a.Name == "read" {
				return p, e
			}
			p.Skipped++
			continue
		}
		lines := linesOf(b)
		start := 1
		if pos.Index == i {
			start = max(start, pos.Line)
		}
		if a.Name == "read" {
			start = max(a.Start, start)
			if start > len(lines) {
				return p, errExplore
			}
			end := min(start+a.Count-1, len(lines))
			for j := start; j <= end; j++ {
				x := location{File: f.ID, Line: j, Text: strings.TrimSuffix(lines[j-1], "\r")}
				if !add(x) {
					if j == start {
						p.Reason = "line-too-large"
						return p, nil
					}
					break
				}
			}
			last := start + len(p.Items) - 1
			p.Evidence = &proof{f.ID, f.Path, digest(b), start, last}
			if last < len(lines) {
				p.Next = &position{Index: i, Line: last + 1}
			}
			focus := a.Focus
			if focus < start || focus > last {
				focus = min(start+min(5, a.Count/2), last)
			}
			p.Calls = nearbyCalls(b, start, last, focus)
			break
		}
		decl := map[int]bool{}
		if a.Name == "symbol" {
			if e = symbols(b, a.Query, func(n int) { decl[n] = true }); e != nil {
				p.Skipped++
				continue
			}
		}
		for j := start; j <= len(lines); j++ {
			if (a.Name == "grep" && strings.Contains(lines[j-1], a.Query)) || decl[j] {
				if !add(location{File: f.ID, Path: f.Path, Line: j}) {
					p.Next = &position{Index: i, Line: j}
					break
				}
			}
		}
		if p.Next != nil {
			break
		}
	}
	if a.Name == "read" && p.Evidence == nil {
		return p, errExplore
	}
	if p.Next != nil && p.Reason == "" {
		p.Reason = "more"
	}
	if p.Skipped > 0 {
		p.Reason = "partial"
	}
	if raw, _ := json.Marshal(p); len(raw) > pageBytes {
		return p, errExplore
	}
	return p, ctx.Err()
}
