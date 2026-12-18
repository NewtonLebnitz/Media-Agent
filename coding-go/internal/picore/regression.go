package picore

import (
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
