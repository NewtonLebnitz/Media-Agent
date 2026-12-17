//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

var errAction = errors.New("invalid investigation action or evidence")

type readAction struct {
	Name                     string
	File, Start, Count, Line int
	Text, Query              string
}

type toolSpec struct {
	name, description string
	fields            []string
}

var readTools = []toolSpec{
	{"list_files", "List allowed file numbers and line counts.", []string{}},
	{"read_file", "Read up to 24 lines from one file. Numbers start at 1. Stops at EOF.", []string{"file", "start", "count"}},
	{"search_text", "Find a case-sensitive literal across files. Returns positions only.", []string{"query"}},
	{"find_symbol", "Find a Go function, method, type or value declaration by exact name.", []string{"query"}},
	{"ask_user", "Ask one short question if missing information changes the diagnosis.", []string{"text"}},
	{"finish", "State the finding, uncertainty and next check. Cite a physical line you read.", []string{"file", "line", "text"}},
}

func plain(s string, n int) bool {
	return len(s) <= n && utf8.ValidString(s) && strings.TrimSpace(s) != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return (unicode.IsControl(r) && r != '\n' && r != '\t') || unicode.Is(unicode.Cf, r) || r == utf8.RuneError
	})
}

// encoding/json accepts repeated keys and case aliases by default. Reject both
// before decoding untrusted wire objects. Limit depth independently of byte size.
func uniqueObject(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var walk func(int) bool
	walk = func(depth int) bool {
		if depth > 18 {
			return false
		}
		tok, e := d.Token()
		if e != nil {
			return false
		}
		switch tok {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				key, ok := k.(string)
				if e != nil || !ok || key == "" || strings.ToLower(key) != key || seen[key] {
					return false
				}
				for _, c := range key {
					if c > 127 {
						return false
					}
				}
				seen[key] = true
				if !walk(depth + 1) {
					return false
				}
			}
			end, e := d.Token()
			return e == nil && end == json.Delim('}')
		case json.Delim('['):
			if depth == 0 {
				return false
			}
			for d.More() {
				if !walk(depth + 1) {
					return false
				}
			}
			end, e := d.Token()
			return e == nil && end == json.Delim(']')
		}
		return depth > 0
	}
	if !walk(0) {
		return false
	}
	_, e := d.Token()
	return e == io.EOF
}

func decodeTool(name, args string) (readAction, error) {
	var a readAction
	if len(args) > 4096 || !uniqueObject([]byte(args)) {
		return a, errAction
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(args), &fields) != nil {
		return a, errAction
	}
	for _, spec := range readTools {
		if name != spec.name || len(fields) != len(spec.fields) {
			continue
		}
		dest := map[string]any{"file": &a.File, "start": &a.Start, "count": &a.Count, "query": &a.Query, "line": &a.Line, "text": &a.Text}
		for _, key := range spec.fields {
			raw := fields[key]
			if string(raw) == "null" || json.Unmarshal(raw, dest[key]) != nil {
				return a, errAction
			}
		}
		a.Name = name
		if a.valid() {
			return a, nil
		}
	}
	return readAction{}, errAction
}

func (a readAction) valid() bool {
	b := readAction{Name: a.Name}
	switch a.Name {
	case "list_files":
	case "search_text", "find_symbol":
		if !plain(a.Query, 120) || strings.Contains(a.Query, "\n") {
			return false
		}
		b.Query = a.Query
	case "read_file":
		if a.File < 1 || a.File > maxSources || a.Start < 1 || a.Start > maxBytes || a.Count < 1 || a.Count > 24 {
			return false
		}
		b.File, b.Start, b.Count = a.File, a.Start, a.Count
	case "ask_user":
		if !plain(a.Text, 512) {
			return false
		}
		b.Text = a.Text
	case "finish":
		if a.File < 1 || a.File > maxSources || a.Line < 1 || a.Line > maxBytes || !plain(a.Text, 1800) {
			return false
		}
		b.File, b.Line, b.Text = a.File, a.Line, a.Text
	default:
		return false
	}
	return a == b
}

func linesOf(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// Do not let //line directives redefine the physical locations in evidence.
func symbols(b []byte, query string, hit func(int)) error {
	fs := token.NewFileSet()
	f, e := parser.ParseFile(fs, "input.go", b, parser.SkipObjectResolution)
	if e != nil {
		return errors.New("cannot inspect declarations in invalid Go")
	}
	match := func(n *ast.Ident) {
		if n.Name == query {
			hit(fs.PositionFor(n.Pos(), false).Line)
		}
	}
	for _, decl := range f.Decls {
		switch x := decl.(type) {
		case *ast.FuncDecl:
			match(x.Name)
		case *ast.GenDecl:
			for _, item := range x.Specs {
				switch y := item.(type) {
				case *ast.ValueSpec:
					for _, n := range y.Names {
						match(n)
					}
				case *ast.TypeSpec:
					match(y.Name)
				}
			}
		}
	}
	return nil
}

func perform(files [][]byte, a readAction) (string, error) {
	if !a.valid() || len(files) == 0 || len(files) > maxSources || a.File > len(files) {
		return "", errAction
	}
	var out any
	switch a.Name {
	case "read_file":
		lines := linesOf(files[a.File-1])
		if a.Start > len(lines) {
			return "", errAction
		}
		out = lines[a.Start-1 : min(len(lines), a.Start-1+a.Count)]
	case "list_files":
		var list []map[string]int
		for i, b := range files {
			list = append(list, map[string]int{"file": i + 1, "lines": len(linesOf(b))})
		}
		out = list
	case "search_text", "find_symbol":
		hits := []map[string]int{}
		more := false
		for i, b := range files {
			hit := func(n int) {
				if len(hits) < 24 {
					hits = append(hits, map[string]int{"file": i + 1, "line": n})
				} else {
					more = true
				}
			}
			if a.Name == "find_symbol" {
				if e := symbols(b, a.Query, hit); e != nil {
					return "", e
				}
			} else {
				for j, line := range linesOf(b) {
					if strings.Contains(line, a.Query) {
						hit(j + 1)
					}
				}
			}
		}
		out = map[string]any{"positions": hits, "truncated": more}
	default:
		out = a.Text
	}
	b, e := json.Marshal(out)
	if e != nil || len(b) > 4096 {
		return "", errors.New("tool output too large; request fewer lines")
	}
	return string(b), nil
}
