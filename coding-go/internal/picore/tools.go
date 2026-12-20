package picore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

type ToolArgs struct {
	Edits      []replacement `json:"edits,omitempty"`
	Pattern    string        `json:"pattern,omitempty"`
	IgnoreCase bool          `json:"ignoreCase,omitempty"`
	Literal    bool          `json:"literal,omitempty"`
	Path       string        `json:"path"`
	Offset     int           `json:"offset,omitempty"`
	Limit      int           `json:"limit,omitempty"`
	Content    string        `json:"content,omitempty"`
	Old        string        `json:"oldText,omitempty"`
	New        string        `json:"newText,omitempty"`
	Command    string        `json:"command,omitempty"`
}
type Permit struct{ Edit, Commands bool }

func toolset(permissions Permit) []any {
	var list []any
	makeTool := func(name, desc string, required []string, optional ...string) {
		fields := map[string]any{}
		for _, n := range append(required, optional...) {
			typ := "string"
			if n == "offset" || n == "limit" {
				typ = "integer"
			}
			fields[n] = map[string]any{"type": typ}
			if n == "edits" {
				fields[n] = record{"type": "array", "minItems": 1, "maxItems": maxEdits, "items": record{"type": "object", "required": []string{"oldText", "newText"}, "properties": record{"oldText": record{"type": "string", "minLength": 1}, "newText": record{"type": "string"}}, "additionalProperties": false}}
			}
		}
		list = append(list, map[string]any{"type": "function", "function": map[string]any{"name": name, "description": desc, "parameters": map[string]any{"type": "object", "properties": fields, "required": required, "additionalProperties": false}}})
	}
	makeTool("read", "Read a relative text file. Lines start at 1. Follow the next offset.", []string{"path"}, "offset", "limit")
	if permissions.Edit {
		makeTool("write", "Create a new text file in the copy. Never overwrite.", []string{"path", "content"})
		makeTool("edit", "Use one edit call per file. Group every change to that file in edits. Use exact text. Each oldText must identify one unique range in the original read, with no overlapping ranges. After write you know the new file. Re-read after edits or formatting.", []string{"path", "edits"})
	}
	commands := "ls [DIR], find . -name *.go, cat PATH, grep -rn \"literal text\" . (or exact files), git status, git diff [--stat | --name-only | --page N | -- PATH ...]. Snapshot only. No history, pipes, shell or extra flags. Use separate calls."
	if permissions.Commands {
		commands += " Also go test ./..., go test ./pkg [-run TestName] (one exact test per call), go build ./... or ./pkg. gofmt -w PATH [PATH...] formats changed Go files. Only allowed chain: gofmt -w PATH && go test ./... ."
	}
	makeTool("bash", commands, []string{"command"})
	return list
}
func parseArgs(c Call) (ToolArgs, error) {
	var a ToolArgs
	allowed := map[string][]string{"ls": {"path", "limit"}, "grep": {"pattern", "path", "ignoreCase", "literal", "limit"}, "find": {"pattern", "path", "limit"}, "read": {"path", "offset", "limit"}, "edit": {"path", "edits", "oldText", "newText"}, "write": {"path", "content"}, "bash": {"command"}}[c.Function.Name]
	bad := errors.New("invalid tool arguments")
	d := json.NewDecoder(strings.NewReader(c.Function.Arguments))
	if t, e := d.Token(); e != nil || t != json.Delim('{') {
		return a, bad
	}
	used := map[string]bool{}
	for d.More() {
		tok, e := d.Token()
		name, _ := tok.(string)
		if e != nil || used[name] {
			return a, bad
		}
		var found bool
		for _, key := range allowed {
			if key == name {
				found = true
			}
		}
		var v json.RawMessage
		if !found || d.Decode(&v) != nil || bytes.Equal(v, []byte("null")) {
			return a, bad
		}
		used[name] = true
	}
	if _, e := d.Token(); e != nil {
		return a, bad
	}
	if _, e := d.Token(); e != io.EOF || json.Unmarshal([]byte(c.Function.Arguments), &a) != nil || len(allowed) == 0 || !used[allowed[0]] && c.Function.Name != "ls" {
		return a, bad
	}
	if c.Function.Name == "edit" {
		if used["edits"] {
			if len(used) != 2 || len(a.Edits) < 1 || len(a.Edits) > maxEdits {
				return a, bad
			}
		} else if !used["oldText"] || !used["newText"] {
			return a, bad
		}
		return a, nil
	}
	if !strings.Contains(" read ls find grep ", " "+c.Function.Name+" ") && len(used) != len(allowed) {
		return a, bad
	}
	return a, nil
}
func short(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xc0 == 0x80 {
		n--
	}
	return s[:n] + "\n[truncated]"
}
func shellRead(view files, base files, cmd string) (string, error) {
	return shellFiles(context.Background(), view, base, cmd, func(n string) (string, error) {
		b, ok := view[n]
		if !ok {
			return "", errScope
		}
		return b, nil
	})
}
func shellFiles(ctx context.Context, view, base files, cmd string, load func(string) (string, error)) (string, error) {
	if isDiff(cmd) {
		v, _, e := copyDiff(view, base, cmd)
		return v, e
	}
	if cmd == "go version" {
		return "", errors.New("go version is unavailable. Read go.mod for the project language version")
	}
	if !strings.HasPrefix(cmd, "grep ") && strings.ContainsAny(cmd, ";|&\r\n") {
		return "", errors.New("unsupported command. Send one command per bash call. Use separate tool calls in the same reply, in order")
	}
	switch {
	case cmd == "ls" || cmd == "find ." || cmd == "ls -la":
		return short(strings.Join(view.sorted(), "\n"), 4096), nil
	case strings.HasPrefix(cmd, "ls ") || strings.HasPrefix(cmd, "find . -name "):
		return listPaths(view, cmd)
	case cmd == "git status" || cmd == "git status --short":
		return statusOf(view, base), nil
	case strings.HasPrefix(cmd, "cat "):
		n := strings.TrimSpace(cmd[4:])
		b, e := load(n)
		if e != nil {
			return "", e
		}
		return read(files{n: b}, n, 1, 100)
	case strings.HasPrefix(cmd, "grep "):
		term, names, e := searchArgs(view, strings.TrimSpace(cmd[5:]))
		if e != nil {
			return "", e
		}
		var result strings.Builder
		for _, n := range names {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			b, e := load(n)
			if e != nil {
				return "", e
			}
			for i, l := range strings.Split(b, "\n") {
				if strings.Contains(l, term) {
					fmt.Fprintf(&result, "%s:%d %s\n", n, i+1, short(l, 200))
					if result.Len() > 3800 {
						return short(result.String(), 3800) + "\n[refine search]", nil
					}
				}
			}
		}
		if result.Len() == 0 {
			return fmt.Sprintf("No matches in %d searched files.", len(names)), nil
		}
		return result.String(), nil
	}
	return "", errors.New("unsupported command. Use ls, find . -name *.go, grep LITERAL, cat PATH, git status, git diff, go test ./..., go test ./pkg -run TestName, go build ./... or gofmt -w FILE")
}

type Check struct {
	skipped       bool
	failedSeconds float64
	PassCount     int
	occurrences   map[string]int
	SeedSkips     map[string]bool
	Output        string
	Pass          bool
	NoTests       bool
	PassedTests   map[string]bool
	FailedKeys    map[string]bool
	FailedTest    string
	Exit          int
}

func (w *Workspace) execute(ctx context.Context, c Call, p Permit) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	a, e := parseArgs(c)
	if e != nil {
		return "", e
	}
	if !w.permittedTool(c.Function.Name) {
		return "", errScope
	}
	switch c.Function.Name {
	case "ls", "find", "grep":
		return w.search(ctx, c.Function.Name, a)
	case "read":
		if body, ok := w.resources.Readable[a.Path]; ok {
			return read(files{a.Path: body}, a.Path, a.Offset, a.Limit)
		}
		b, e := w.body(a.Path)
		if e != nil {
			return "", e
		}
		result, e := read(files{a.Path: b}, a.Path, a.Offset, a.Limit)
		if e == nil {
			w.seen[a.Path] = hash([]byte(b))
		}
		return result, e
	case "edit", "write":
		if !p.Edit {
			return "", errors.New("read-only request")
		}
		if protected(w.Base, a.Path) {
			return "", errors.New("original tests and module metadata are read-only")
		}
		if w.challenge && (a.Path != "frames.go" && a.Path != "shift.go" && a.Path != "window.go" || c.Function.Name != "edit") {
			return "", errors.New("only edit existing implementation files in this exercise")
		}
		if c.Function.Name == "write" {
			a.New = a.Content
		}
		v, e := w.changeCopy(c.Function.Name, a.Path, a.Old, a.New, a.Edits)
		if e != nil {
			return "", e
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if w.challenge && !pureExercise(v, a.Path) {
			return "", errors.New("exercise edits must be small pure Go functions without imports or new declarations")
		}
		w.View = v
		if p.Commands {
			w.Test = fullTest
		}
		w.markChange(a.Path, c.Function.Name == "write")
		return "Changed copy: " + a.Path + " · " + w.version(v)[:12] + ". Original untouched.", nil
	case "bash":
		if isDiff(a.Command) {
			return w.inspectDiff(a.Command)
		}
		if strings.HasPrefix(a.Command, "gofmt -w ") {
			return w.formatAndCheck(ctx, a.Command, p)
		}
		if !isRun(a.Command) {
			if strings.HasPrefix(a.Command, "go test ") {
				return "", errors.New("use go test ./... or go test ./pkg -run TestName. Use one TestName per call, no regex, pipes or chains")
			}
			if strings.HasPrefix(a.Command, "git log") {
				return "", errors.New("the snapshot has no Git history. Use git status or git diff")
			}
			return w.shell(ctx, w.View, a.Command)
		}
		if !p.Commands {
			return "", errors.New("build and test permission required")
		}
		if w.challenge && a.Command != fullTest {
			return "", errScope
		}
		return w.check(ctx, w.View, a.Command)
	}
	return "", errScope
}

// Paths select entries in the same snapshot. No shell, flags or glob expansion.
func grepTargets(view files, arg string) (string, []string, error) {
	bad := errors.New("use grep -rn \"literal text\" . or grep -n \"text\" file.go. No extra flags. Use the grep tool for directories if enabled")
	if arg == "" || strings.HasPrefix(arg, "-") {
		return "", nil, bad
	}
	term, rest, _ := strings.Cut(arg, " ")
	if arg[0] == 34 || arg[0] == 39 {
		i := strings.IndexByte(arg[1:], arg[0])
		if i < 0 {
			return "", nil, bad
		}
		term, rest = arg[1:1+i], arg[i+2:]
		if rest != "" && !strings.HasPrefix(rest, " ") {
			return "", nil, bad
		}
	} else if strings.Contains(arg, " ") {
		fields := strings.Fields(rest)
		// Preserve the original literal phrase form except for apparent file arguments.
		paths := false
		for _, name := range fields {
			_, exists := view[name]
			if exists || pathOK(name) || strings.ContainsAny(name, "/*") {
				paths = true
				break
			}
		}
		if !paths {
			term = arg
			rest = ""
		}
	}
	if term == "" {
		return "", nil, bad
	}
	names := strings.Fields(rest)
	if len(names) == 0 {
		names = view.sorted()
	} else {
		seen := map[string]bool{}
		for _, n := range names {
			if _, ok := view[n]; !ok || seen[n] {
				return "", nil, bad
			}
			seen[n] = true
		}
	}
	return term, names, nil
}
