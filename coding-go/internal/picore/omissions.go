package picore

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// Count potential omissions, not test cases. Never expose the contents or
// names of excluded paths to the runner, session or model.
type GoOmissions struct {
	TestFiles, Sources, UnknownDirs int
}

func (g *GoOmissions) skip(d fs.DirEntry) {
	n := d.Name()
	if strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") {
		return
	}
	switch {
	case d.IsDir() || d.Type()&fs.ModeSymlink != 0:
		g.UnknownDirs++
	case strings.HasSuffix(n, "_test.go"):
		g.TestFiles++
	case strings.HasSuffix(n, ".go"), n == "go.mod", n == "go.sum", strings.HasSuffix(n, ".s"), strings.HasSuffix(n, ".syso"):
		g.Sources++
	}
}

func (g GoOmissions) notice() string {
	if g == (GoOmissions{}) {
		return ""
	}
	return fmt.Sprintf("snapshot only (omitted test files: %d, other Go inputs: %d, uninspected directories or links: %d). Go delivery blocked. Verify separately on the complete project. Repeating the same test cannot expand scope.", g.TestFiles, g.Sources, g.UnknownDirs)
}

func (w *Workspace) requiresInventory(selected files) bool {
	if w.Test != "" {
		return true
	}
	for _, n := range changes(w.Base, selected) {
		if strings.EqualFold(filepath.Ext(n), ".go") {
			return true
		}
	}
	return false
}

func (w *Workspace) passLabel() string {
	if msg := w.Omissions.notice(); msg != "" {
		return msg
	}
	return "full suite passed"
}
