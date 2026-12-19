package picore

import (
	"fmt"
	"github.com/rivo/uniseg"
	"os"
	"runtime"
	"strings"

	"golang.org/x/term"
)

type choice struct{ label, command string }
type picker struct {
	title  string
	items  []choice
	filter string
	index  int
}

func (w *Workspace) choices(cmd string) *picker {
	m := &picker{title: cmd}
	add := func(label, action string) { m.items = append(m.items, choice{label, action}) }
	options := func(now string, items ...string) {
		for _, s := range items {
			prefix := "  "
			if s == now {
				prefix = "• "
				m.index = len(m.items)
			}
			add(prefix+s, cmd+" "+s)
		}
	}
	switch cmd {
	case "/settings":
		add("Model          "+w.modelID(), "/model")
		add("Thinking       "+w.effort, "/thinking")
		add("Color theme    "+w.options.Theme, "/theme")
		add("Model cycle    "+strings.Join(w.models(), ", "), "/scoped-models")
		add(fmt.Sprintf("Project trust  %t", w.options.Trusted), "/trust")
		add("Steering       "+queueMode(w.steerAll), "/steering")
		add("Follow-up      "+queueMode(w.followAll), "/follow-up")
		add("Auto compact   "+flagName(!w.noCompact), "/auto-compact")
		add("Reconnect      "+flagName(!w.noRetry), "/auto-retry")
		add("Show limits and controls", "/settings show")
	case "/login":
		add("DeepSeek · memory only", "/login deepseek")
		if runtime.GOOS == "windows" {
			add("DeepSeek · save encrypted project key", "/login deepseek save")
		}
		add("GitHub · Gist token, memory only", "/login github")
	case "/logout":
		add("Disconnect DeepSeek", "/logout deepseek")
		add("Forget Gist token", "/logout github")
	case "/theme":
		options(w.themeName(), w.themeNames()...)
	case "/thinking":
		options(w.effort, "off", "low", "high", "max")
	case "/steering":
		options(queueMode(w.steerAll), "one-at-a-time", "all")
	case "/follow-up":
		options(queueMode(w.followAll), "one-at-a-time", "all")
	case "/auto-compact":
		options(flagName(!w.noCompact), "on", "off")
	case "/auto-retry":
		options(flagName(!w.noRetry), "on", "off")
	case "/trust":
		m.title = "Project instructions, skills and templates"
		options(flagName(w.options.Trusted), "off", "on")
	case "/model":
		m.title = "DeepSeek model · check costs before changing"
		options(w.modelID(), model, proModel)
	case "/scoped-models":
		options(strings.Join(w.models(), ","), model, proModel, model+","+proModel, proModel+","+model)
	case "/resume":
		for _, line := range strings.Split(w.findSessions(""), "\n") {
			id, name, _ := strings.Cut(line, " ")
			if !validID(id) {
				continue
			}
			mark := "  "
			if id == w.ID {
				mark = "• "
			}
			add(mark+id[:8]+"  "+strings.TrimSpace(name), cmd+" "+id)
		}
	case "/fork", "/tree":
		if !w.validTree() {
			return nil
		}
		m.title = cmd + " · history only, files stay current"
		ids := map[int]bool{}
		for _, id := range w.Path {
			ids[id] = true
		}
		nodes := w.nodes()
		depths := make([]int, len(nodes))
		for _, n := range nodes[1:] {
			depths[n.ID] = depths[n.Parent] + 1
			user := n.Message.Role == "user"
			if !user && (cmd == "/fork" || !visibleText(n.Message) || len(n.Message.Calls) > 0) || cmd == "/fork" && !ids[n.ID] {
				continue
			}
			label := strings.Join(strings.Fields(w.inputText(n.ID, n.Message)), " ")
			mark := " "
			if ids[n.ID] {
				mark = "*"
				m.index = len(m.items)
			}
			add(fmt.Sprintf("%s %d ← %d %s%s  %s", mark, n.ID, n.Parent, strings.Repeat(" ", min(depths[n.ID], 6)), n.Message.Role, short(label, 320)), fmt.Sprintf("%s %d", cmd, n.ID))
		}
	default:
		c, ok := w.command(cmd)
		if !ok {
			return nil
		}
		for _, s := range c.Choices {
			add(s, cmd+" "+s)
		}
	}
	if len(m.items) == 0 {
		return nil
	}
	return m
}
func flagName(v bool) string {
	if v {
		return "on"
	}
	return "off"
}
func (m *picker) matches() []choice {
	if m.filter == "" {
		return m.items
	}
	result := []choice{}
	key := strings.ToLower(m.filter)
	for _, c := range m.items {
		if strings.Contains(strings.ToLower(c.label+" "+c.command), key) {
			result = append(result, c)
		}
	}
	return result
}
func (m *picker) input(e input) (string, bool) {
	if e.cancel {
		return "", true
	}
	switch e.key {
	case "add":
		if len(m.filter)+len(e.text) <= 120 && textOK(e.text) && !strings.ContainsAny(e.text, "\r\n\t") {
			m.filter += e.text
			m.index = 0
		}
	case "del":
		if r := []rune(m.filter); len(r) > 0 {
			m.filter = string(r[:len(r)-1])
			m.index = 0
		}
	case "clear":
		m.filter = ""
		m.index = 0
	case "page-up":
		m.index = max(0, m.index-m.page())
	case "page-down":
		m.index = max(0, min(len(m.matches())-1, m.index+m.page()))
	case "up":
		m.index = max(0, m.index-1)
	case "down":
		m.index = max(0, min(len(m.matches())-1, m.index+1))
	case "submit":
		rows := m.matches()
		if m.index < len(rows) {
			return rows[m.index].command, true
		}
	}
	return "", false
}
func clipLine(s string, cols int) string {
	if cols < 1 {
		return ""
	}
	s = strings.ReplaceAll(strings.ReplaceAll(display(s), "\t", "  "), "\n", " ")
	if uniseg.StringWidth(s) <= cols {
		return s
	}
	g := uniseg.NewGraphemes(s)
	end := 0
	for g.Next() {
		cols -= g.Width()
		if cols < 1 {
			break
		}
		_, end = g.Positions()
	}
	return s[:end] + "…"
}
func (m *picker) page() int {
	_, h, _ := term.GetSize(int(os.Stderr.Fd()))
	if h < 1 {
		h = 18
	}
	return max(1, min(h-6, 16))
}
func (m *picker) render() string {
	width, height, e := term.GetSize(int(os.Stderr.Fd()))
	if e != nil || width == 0 || height == 0 {
		width = 80
		height = 18
	}
	width = max(width-2, 8)
	n := max(1, min(height-6, 16))
	rows := m.matches()
	start := max(0, min(m.index-n/2, len(rows)-n))
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[2J")
	line := func(s string) { b.WriteString(clipLine(display(s), width) + "\n") }
	line("  " + m.title)
	line("  Filter: " + m.filter)
	line("")
	for i := start; i < min(len(rows), start+n); i++ {
		label := "  " + rows[i].label
		if m.index == i {
			b.WriteString("\x1b[7m")
			line("› " + rows[i].label)
			b.WriteString("\x1b[0m")
		} else {
			line(label)
		}
	}
	if len(rows) == 0 {
		line("  No matches")
	}
	line("")
	line(fmt.Sprintf("  ↑ ↓ move   Enter select   Esc back   %d matches", len(rows)))
	return b.String()
}
