package picore

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

func selectTools(s string, none bool) (map[string]bool, error) {
	if s == "" && !none {
		return nil, nil
	}
	ids := map[string]bool{}
	if s == "" {
		return ids, nil
	}
	if none {
		return nil, errScope
	}
	for _, id := range strings.Split(s, ",") {
		switch id {
		case "read", "write", "edit", "bash", "ls", "grep", "find":
			ids[id] = true
		default:
			return nil, errScope
		}
	}
	return ids, nil
}
func (w *Workspace) permittedTool(name string) bool {
	if w.allowed != nil {
		return w.allowed[name]
	}
	return name != "ls" && name != "grep" && name != "find"
}
func (w *Workspace) declarations(p Permit) []any {
	if w.allowed == nil {
		return toolset(p)
	}
	var out []any
	for _, d := range toolset(p) {
		id := d.(record)["function"].(record)["name"].(string)
		if w.allowed[id] {
			out = append(out, d)
		}
	}
	for _, id := range []string{"ls", "find", "grep"} {
		if !w.allowed[id] {
			continue
		}
		fields := record{"path": record{"type": "string"}, "limit": record{"type": "integer"}}
		need := []string{}
		description := "List immediate entries at path or project root."
		if id != "ls" {
			need = append(need, "pattern")
			fields["pattern"] = record{"type": "string"}
			description = "Match project files recursively by basename glob or relative path glob."
		}
		if id == "grep" {
			description = "Match lines with a regular expression or literal text."
			for _, k := range []string{"ignoreCase", "literal"} {
				fields[k] = record{"type": "boolean"}
			}
		}
		out = append(out, record{"type": "function", "function": record{"name": id, "description": description, "parameters": record{"type": "object", "properties": fields, "required": need, "additionalProperties": false}}})
	}
	return out
}
func searchSnapshot(ctx context.Context, f files, kind string, a ToolArgs) (string, error) {
	return searchFiles(ctx, f.sorted(), func(n string) (string, error) { return f[n], nil }, kind, a)
}
func searchFiles(ctx context.Context, names []string, load func(string) (string, error), kind string, a ToolArgs) (string, error) {
	dir := strings.TrimSuffix(a.Path, "/")
	if dir == "." {
		dir = ""
	}
	if strings.HasPrefix(a.Path, "/") || dir != "" && (dir == ".." || strings.HasPrefix(dir, "../") || path.Clean(dir) != dir) || a.Limit < 0 || len(a.Pattern) > 512 {
		return "", errScope
	}
	maxHits := a.Limit
	if maxHits == 0 {
		maxHits = 100
	}
	var re *regexp.Regexp
	if kind == "grep" {
		if a.Pattern == "" {
			return "", errScope
		}
		pat := a.Pattern
		if a.Literal {
			pat = regexp.QuoteMeta(pat)
		}
		if a.IgnoreCase {
			pat = "(?i)" + pat
		}
		var e error
		re, e = regexp.Compile(pat)
		if e != nil {
			return "", e
		}
	}
	var b strings.Builder
	hits := 0
	add := func(s string) bool {
		if hits >= maxHits || b.Len()+len(s) > 3980 {
			b.WriteString("[truncated. Narrow the search.]")
			return false
		}
		hits++
		b.WriteString(s)
		b.WriteByte('\n')
		return true
	}
	last := ""
	for _, n := range names {
		if e := ctx.Err(); e != nil {
			return "", e
		}
		rel := n
		if dir != "" {
			if !strings.HasPrefix(n, dir+"/") && n != dir {
				continue
			}
			rel = strings.TrimPrefix(n, dir+"/")
		}
		switch kind {
		case "ls":
			base, _, nested := strings.Cut(rel, "/")
			if nested {
				base += "/"
			}
			if base != last && !add(base) {
				return b.String(), nil
			}
			last = base
		case "find":
			pat := strings.TrimPrefix(a.Pattern, "**/")
			if pat == "" {
				return "", errors.New("missing pattern")
			}
			target := rel
			if !strings.Contains(pat, "/") {
				target = path.Base(rel)
			}
			ok, e := path.Match(pat, target)
			if e != nil {
				return "", e
			}
			if ok && !add(n) {
				return b.String(), nil
			}
		case "grep":
			i := 0
			body, e := load(n)
			if e != nil {
				return "", e
			}
			for line := range strings.Lines(body) {
				i++
				line = strings.TrimSuffix(line, "\n")
				if re.MatchString(line) && !add(fmt.Sprintf("%s:%d:%s", n, i, short(line, 500))) {
					return b.String(), nil
				}
			}
		}
	}
	return b.String(), nil
}
