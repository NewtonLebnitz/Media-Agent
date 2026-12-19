package picore

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// Completion is input editing. It cannot dispatch a command or grant consent.
type suggestions struct {
	values            []string
	start, end, index int
	selected, history bool
}

func matchRank(candidate, pattern string) int {
	s := strings.ToLower(candidate)
	q := strings.ToLower(pattern)
	if q == s {
		return 0
	}
	if strings.HasPrefix(s, q) {
		return 1
	}
	if strings.HasPrefix(filepath.Base(s), q) {
		return 2
	}
	if strings.Contains(s, q) {
		return 3
	}
	pos := 0
	for _, r := range q {
		j := strings.IndexRune(s[pos:], r)
		if j < 0 {
			return -1
		}
		pos += j + len(string(r))
	}
	return 4
}
func (w *Workspace) picturePaths() []string {
	if !w.images || w.modelID() != model {
		return nil
	}
	r, e := os.OpenRoot(w.dir)
	if e != nil {
		return nil
	}
	defer r.Close()
	var names []string
	count := 0
	_ = fs.WalkDir(r.FS(), ".", func(n string, d fs.DirEntry, e error) error {
		count++
		if e != nil || count > 4096 || len(names) >= maxFiles {
			return fs.SkipAll
		}
		if n == "." {
			return nil
		}
		if d.IsDir() {
			if !component(d.Name()) || strings.Count(n, "/") >= 16 {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && isPicture(n) && pathOK(n+".txt") {
			names = append(names, n)
		}
		return nil
	})
	return names
}
func (ed *editor) choices(w *Workspace, explicit bool) *suggestions {
	if len(ed.line) > 4096 {
		return nil
	}
	prefix := string(ed.line[:ed.pos])
	first := strings.LastIndexAny(prefix, " \n\t") + 1
	// A quote after @ can contain spaces. Do not split that token in half.
	if i := strings.LastIndex(prefix, "@\""); i != -1 && !strings.ContainsAny(prefix[i+2:], "\"\n") {
		first = i
	}
	tok := prefix[first:]
	q := tok
	var pool []string
	mention := strings.HasPrefix(tok, "@")
	command := first == 0 && strings.HasPrefix(tok, "/")
	if !explicit && !mention && !command {
		return nil
	}
	switch {
	case command:
		for _, c := range w.userCommands {
			pool = append(pool, "/"+c.Name)
		}
		for _, n := range strings.Fields(commandNames) {
			pool = append(pool, "/"+n)
		}
		for _, group := range [][]resource{w.resources.Skills, w.resources.Templates} {
			for _, r := range group {
				pool = append(pool, "/"+r.Name)
			}
		}
	case mention:
		q = strings.Trim(strings.TrimPrefix(tok, "@"), "\"")
		pool = append(w.View.sorted(), w.imageNames...)
	default:
		name, _, _ := strings.Cut(prefix, " ")
		switch name {
		case "/thinking":
			pool = []string{"off", "low", "high", "max"}
		case "/theme":
			pool = w.themeNames()
		case "/steering", "/follow-up":
			pool = []string{"all", "one-at-a-time"}
		case "/trust", "/auto-retry", "/auto-compact":
			pool = []string{"on", "off"}
		case "/model":
			pool = w.models()
		default:
			pool = w.View.sorted()
		}
	}
	found := &suggestions{start: len([]rune(prefix[:first])), end: ed.pos}
	if strings.HasPrefix(tok, "@\"") {
		for i := ed.pos; i < len(ed.line) && ed.line[i] != '\n'; i++ {
			if ed.line[i] == '"' {
				found.end = i + 1
				break
			}
		}
	} else {
		for found.end < len(ed.line) && !unicode.IsSpace(ed.line[found.end]) {
			found.end++
		}
	}
	var groups [5][]string
	for _, n := range pool {
		rank := matchRank(n, q)
		if rank < 0 {
			continue
		}
		if mention {
			if strings.Contains(n, " ") {
				n = "\"" + n + "\""
			}
			n = "@" + n
		}
		groups[rank] = append(groups[rank], n)
	}
	for rank, xs := range groups {
		if rank == 4 && len(found.values) > 0 {
			break
		}
		found.values = append(found.values, xs...)
	}
	if len(found.values) == 0 || !explicit && found.values[0] == tok {
		return nil
	}
	return found
}
func (ed *editor) applySuggestion() {
	c := ed.popup
	if c == nil || c.index >= len(c.values) {
		return
	}
	text := c.values[c.index]
	if !c.history && c.end == len(ed.line) {
		text += " "
	}
	if len(string(ed.line[:c.start]))+len(text)+len(string(ed.line[c.end:])) > promptLimit {
		return
	}
	ed.recordUndo("complete")
	ed.line = slices.Replace(ed.line, c.start, c.end, []rune(text)...)
	ed.pos = c.start + len([]rune(text))
	ed.back = 0
	ed.last = "complete"
	ed.popup = nil
}
func (ed *editor) suggestKey(w *Workspace, ev input) bool {
	c := ed.popup
	if ev.cancel && c != nil {
		ed.popup = nil
		return true
	}
	if ev.key == "recall" {
		if c != nil && c.history {
			c.index = (c.index + 1) % len(c.values)
			return true
		}
		list := &suggestions{end: len(ed.line), selected: true, history: true}
		for i := len(ed.history) - 1; i >= 0; i-- {
			if matchRank(ed.history[i], string(ed.line)) >= 0 {
				list.values = append(list.values, ed.history[i])
			}
		}
		if len(list.values) > 0 {
			ed.popup = list
		}
		return true
	}
	if ev.key == "tab" && c == nil {
		ed.popup = ed.choices(w, true)
		if ed.popup != nil && len(ed.popup.values) == 1 {
			ed.applySuggestion()
		}
		return true
	}
	if c == nil {
		return false
	}
	switch ev.key {
	case "up", "down":
		delta := 1
		if ev.key == "up" {
			delta = -1
		}
		c.index = (c.index + delta + len(c.values)) % len(c.values)
		c.selected = true
	case "tab":
		if len(c.values) == 1 || c.selected {
			ed.applySuggestion()
		} else {
			c.selected = true
		}
	case "submit":
		if !c.selected {
			ed.popup = nil
			return false
		}
		ed.applySuggestion()
	default:
		ed.popup = nil
		return false
	}
	return true
}
func (ed *editor) hintLines(count int) []visualLine {
	c := ed.popup
	if c == nil || count < 1 {
		return nil
	}
	count = min(count, 5, len(c.values))
	top := min(max(0, c.index-count/2), len(c.values)-count)
	var out []visualLine
	for i := top; i < top+count; i++ {
		marker := "  "
		style := "rule"
		if i == c.index {
			marker = "› "
			style = "accent"
		}
		out = append(out, visualLine{style, marker + c.values[i]})
	}
	return out
}
