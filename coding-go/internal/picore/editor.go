package picore

import (
	"bufio"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Decode keys separately. Only the console goroutine edits the buffer. In
// particular, a delayed completion cannot replace a newer line of input.
func lines(in io.Reader, tty bool, out chan<- input) {
	defer close(out)
	if !tty {
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 4096), promptLimit)
		for sc.Scan() {
			out <- input{text: sc.Text()}
		}
		return
	}
	ch := make(chan rune, 64)
	go keys(in, ch)
	for c := range ch {
		ev := input{}
		switch c {
		case 3:
			ev.cancel = true
		case 4:
			out <- input{quit: true}
			return
		case 13:
			ev.key = "submit"
		case 10:
			ev.key = "add"
			ev.text = "\n"
		case 127, 8:
			ev.key = "del"
		case 21:
			ev.key = "clear"
		case 1:
			ev.key = "home"
		case 5:
			ev.key = "end"
		case 16:
			ev.key = "model"
		case 15:
			ev.key = "tools"
		case 9:
			ev.key = "tab"
		case 27:
			select {
			case next, ok := <-ch:
				if !ok {
					return
				}
				if next == '\r' || next == '\n' {
					ev.key = "submit"
					ev.queue = true
				} else if next == '[' || next == 'O' {
					var seq string
					for len(seq) < 16 {
						k, ok := <-ch
						if !ok {
							return
						}
						seq += string(k)
						if k >= 64 && k <= 126 {
							break
						}
					}
					if seq == "200~" {
						// Never interpret a pasted newline, slash command or Ctrl key as an
						// input event. Discard an oversized or unterminated paste as a unit.
						var buf strings.Builder
						end := ""
						over := false
						for {
							k, ok := <-ch
							if !ok {
								return
							}
							if buf.Len() > promptLimit {
								over = true
							}
							if !over {
								buf.WriteRune(k)
							}
							end += string(k)
							if len(end) > 6 {
								end = end[len(end)-6:]
							}
							if end == "\x1b[201~" {
								break
							}
						}
						if over {
							ev.key = "overflow"
						} else {
							ev.key = "add"
							ev.text = display(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSuffix(buf.String(), end), "\r\n", "\n"), "\r", "\n"))
						}
					} else {
						ev.key = map[string]string{"A": "up", "B": "down", "C": "right", "D": "left", "H": "home", "F": "end", "3~": "delete", "Z": "cycle"}[seq]
						if ev.key == "" {
							continue
						}
					}
				} else {
					ev.cancel = true
				}
			case <-time.After(45 * time.Millisecond):
				ev.cancel = true
			}
		default:
			if !unicode.IsPrint(c) {
				continue
			}
			ev.key = "add"
			ev.text = string(c)
		}
		out <- ev
	}
}

type editor struct {
	line    []rune
	pos     int
	history []string
	back    int
	saved   string
}

func (ed *editor) set(s string) { ed.line = []rune(s); ed.pos = len(ed.line) }
func (ed *editor) remember(s string) {
	if len(s) == 0 || len(s) > 4096 || !textOK(s) || strings.HasPrefix(s, "/rollback ") || s == "/apply" || strings.HasPrefix(s, "应用") {
		return
	}
	if len(ed.history) == 0 || ed.history[len(ed.history)-1] != s {
		ed.history = append(ed.history, s)
	}
	if len(ed.history) > 100 {
		ed.history = ed.history[1:]
	}
}
func (ed *editor) edit(ev input) {
	switch ev.key {
	case "add":
		ed.line = slices.Insert(ed.line, ed.pos, []rune(ev.text)...)
		ed.pos += len([]rune(ev.text))
	case "left":
		ed.pos = max(0, ed.pos-1)
	case "right":
		ed.pos = min(len(ed.line), ed.pos+1)
	case "home":
		ed.pos = 0
	case "end":
		ed.pos = len(ed.line)
	case "del":
		if ed.pos > 0 {
			ed.pos--
			ed.line = slices.Delete(ed.line, ed.pos, ed.pos+1)
		}
	case "delete":
		if ed.pos < len(ed.line) {
			ed.line = slices.Delete(ed.line, ed.pos, ed.pos+1)
		}
	case "clear":
		ed.set("")
		ed.back = 0
	case "up", "down":
		if ed.back == 0 {
			ed.saved = string(ed.line)
		}
		if ev.key == "up" {
			ed.back = min(len(ed.history), ed.back+1)
		} else {
			ed.back = max(0, ed.back-1)
		}
		if ed.back == 0 {
			ed.set(ed.saved)
		} else {
			ed.set(ed.history[len(ed.history)-ed.back])
		}
	}
}
func (ed *editor) render() string {
	// Keep the editable part on a single terminal line. A cursor marker remains
	// unambiguous with wide characters and an embedded line break.
	start := max(0, ed.pos-54)
	end := min(len(ed.line), ed.pos+15)
	s := string(ed.line[start:ed.pos])
	if start > 0 {
		s = "…" + s
	}
	if ed.pos < end {
		s += "▏" + string(ed.line[ed.pos:end])
	}
	if end < len(ed.line) {
		s += "…"
	}
	return strings.ReplaceAll(s, "\n", " ↵ ")
}
func (ed *editor) complete(w *Workspace) string {
	prefix := string(ed.line[:ed.pos])
	first := strings.LastIndexAny(prefix, " \n\t") + 1
	tok := prefix[first:]
	var choices []string
	if strings.HasPrefix(tok, "/") && first == 0 {
		for _, x := range strings.Fields(commandNames) {
			choices = append(choices, "/"+x)
		}
		for _, items := range [][]resource{w.resources.Skills, w.resources.Templates} {
			for _, x := range items {
				choices = append(choices, "/"+x.Name)
			}
		}
	} else {
		for _, n := range w.View.sorted() {
			if strings.HasPrefix(tok, "@") {
				if strings.Contains(n, " ") {
					n = "\"" + n + "\""
				}
				n = "@" + n
			}
			choices = append(choices, n)
		}
	}
	var matches []string
	for _, x := range choices {
		if strings.HasPrefix(x, tok) {
			matches = append(matches, x)
		}
	}
	if len(matches) == 1 {
		ed.edit(input{key: "add", text: strings.TrimPrefix(matches[0], tok) + " "})
		return ""
	}
	if len(matches) == 0 {
		return "No completion"
	}
	return strings.Join(matches[:min(len(matches), 12)], "   ")
}
func paint(s, theme string) string {
	if theme != "light" && theme != "dark" {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		color := ""
		switch {
		case strings.HasPrefix(l, "+ "), strings.Contains(l, "TESTS PASSED"):
			color = "32"
		case strings.HasPrefix(l, "- "), strings.HasPrefix(l, "! "):
			color = "31"
		case strings.HasPrefix(l, "→ "), strings.HasPrefix(l, "@@"), strings.HasPrefix(l, "#"):
			color = "36"
		}
		if color != "" {
			lines[i] = "\x1b[" + color + "m" + l + "\x1b[0m"
		}
	}
	return strings.Join(lines, "\n")
}
