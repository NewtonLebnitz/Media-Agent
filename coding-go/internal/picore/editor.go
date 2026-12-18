package picore

import (
	"bufio"
	"io"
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
			ev.key = "eof"
		case 2:
			ev.key = "left"
		case 6:
			ev.key = "right"
		case 23:
			ev.key = "kill-left"
		case 11:
			ev.key = "kill-end"
		case 25:
			ev.key = "yank"
		case 31:
			ev.key = "undo"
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
				} else if key := map[rune]string{'b': "word-left", 'f': "word-right", 'd': "kill-right", 'y': "yank-pop", 127: "kill-left", 8: "kill-left"}[next]; key != "" {
					ev.key = key
				} else if next == '[' || next == 'O' {
					var seq string
					for len(seq) < 16 {
						var k rune
						select {
						case k, ok = <-ch:
							if !ok {
								return
							}
						case <-time.After(200 * time.Millisecond):
							seq = ""
							break
						}
						if k == 0 {
							break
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
						ev.key = map[string]string{"A": "up", "B": "down", "C": "right", "D": "left", "H": "home", "F": "end", "3~": "delete", "Z": "cycle", "1;5D": "word-left", "1;5C": "word-right", "1;3D": "word-left", "1;3C": "word-right", "3;3~": "kill-right", "3;2~": "delete", "5;5~": "page-up", "6;5~": "page-down", "5~": "page-up", "6~": "page-down", "13;2u": "newline", "27;2;13~": "newline"}[seq]
						if ev.key == "newline" {
							ev.key = "add"
							ev.text = "\n"
						}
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
	width   int
	undo    []savedLine
	last    string
	cuts    []string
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
func (ed *editor) historyStep(d int) {
	if ed.back == 0 {
		ed.saved = string(ed.line)
	}
	ed.back = min(len(ed.history), max(0, ed.back-d))
	if ed.back == 0 {
		ed.set(ed.saved)
	} else {
		ed.set(ed.history[len(ed.history)-ed.back])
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
