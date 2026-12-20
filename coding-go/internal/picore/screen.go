package picore

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"
)

// Only the console goroutine touches this view. Snapshot the footer when the
// worker is idle. Never traverse live workspace state to repaint a keystroke.
type transcriptBlock struct {
	kind, body string
}
type screen struct {
	consent                         string
	widget                          []string
	colors                          palette
	blocks                          []transcriptBlock
	bytes, offset, width, height    int
	theme, footer, title, partial   string
	expanded, trimmed, dirty, paint bool
	rows                            []visualLine
	previous                        []string
}

func terminalSize() (int, int) {
	width, height, err := term.GetSize(int(os.Stderr.Fd()))
	if err != nil {
		return 0, 0
	}
	return width, height
}
func (v *screen) resize(width, height int) {
	width = min(400, max(1, width-1))
	height = min(150, max(1, height))
	if v.width != width || v.height != height {
		v.width = width
		v.height = height
		v.dirty = true
		v.paint = true
		v.previous = nil
	}
}
func (v *screen) snapshot(w *Workspace) {
	if v.theme != w.themeName() {
		v.dirty = true
	}
	v.consent = w.consentLabel()
	v.theme = w.themeName()
	v.colors = w.resources.Themes[v.theme]
	v.title = "media-code " + releaseVersion + "  ·  " + w.ID + "  ·  /help  /hotkeys  /quit"
	v.widget = w.panel.Widget
	v.footer = w.statusLine()
	if w.panel.Status != "" {
		v.footer = w.panel.Status + " · " + v.footer
	}
	v.paint = true
}
func tailBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}
func (v *screen) add(kind, body string) {
	if len(body) == 0 {
		return
	}
	if len(body) > 128<<10 {
		body = "[View shortened · use /history or /export for recorded messages]\n" + tailBytes(body, 128<<10)
	}
	v.blocks = append(v.blocks, transcriptBlock{kind, display(body)})
	v.bytes += len(v.blocks[len(v.blocks)-1].body)
	for len(v.blocks) > 256 || v.bytes > 512<<10 {
		v.trimmed = true
		v.bytes -= len(v.blocks[0].body)
		v.blocks[0] = transcriptBlock{}
		v.blocks = v.blocks[1:]
	}
	v.dirty = true
	v.paint = true
}
func (v *screen) restore(w *Workspace) {
	v.blocks = nil
	v.bytes = 0
	v.offset = 0
	v.trimmed = false
	v.partial = ""
	v.dirty = true
	start := max(0, len(w.History)-128)
	v.trimmed = start != 0
	for i := start; i < len(w.History); i++ {
		m := w.History[i]
		switch m.Role {
		case "user":
			s := m.Content
			if i < len(w.Path) {
				s = w.inputText(w.Path[i], m)
			}
			v.add("user", s)
		case "assistant":
			v.add("assistant", m.Content)
			for _, c := range m.Calls {
				v.add("action", "→ "+safeNotice(c.Function.Name))
			}
		case "tool":
			v.add("tool", m.Content)
		}
	}
	v.snapshot(w)
}
func (v *screen) receive(u update) {
	switch u.kind {
	case "delta":
		// Only the tail is needed during streaming. The end event supplies the
		// complete final message, including for non-streamed completions.
		v.partial = tailBytes(v.partial+display(u.chunk), 8192)
		v.paint = true
	case "assistant", "interrupted":
		if u.kind == "interrupted" && v.partial != "" {
			v.add("notice", "[Incomplete response]\n"+v.partial)
		}
		v.partial = ""
		v.paint = true
		if u.kind == "assistant" {
			v.add("assistant", u.chunk)
		}
	default:
		v.add(u.kind, strings.Trim(u.chunk, "\n"))
	}
}
func (v *screen) refresh() {
	if !v.dirty {
		return
	}
	v.dirty = false
	// Render newest first so even a large /history cannot bury a newer result.
	pages := [][]visualLine{}
	count := 0
	trim := v.trimmed
	for i := len(v.blocks) - 1; i >= 0; i-- {
		b := v.blocks[i]
		page := page{width: max(4, v.width)}
		switch b.kind {
		case "user":
			page.line("user", "› ", b.body)
		case "assistant":
			page.markdown(b.body)
		case "tool", "failed":
			style := "rule"
			if b.kind == "failed" {
				style = "error"
			}
			page.line(style, "  ", b.body)
			if !v.expanded && len(page.rows) > 6 {
				page.rows = append(page.rows[:5], visualLine{"accent", "  … Ctrl+O to expand tools"})
			}
		case "action":
			page.line("accent", "", b.body)
		default:
			page.line("", "", b.body)
		}
		if page.clipped {
			page.rows = append(page.rows, visualLine{"error", "[View truncated]"})
		}
		pages = append(pages, page.rows)
		count += len(page.rows)
		if count >= maxRows {
			trim = true
			break
		}
	}
	v.rows = make([]visualLine, 0, count+1)
	for i := len(pages) - 1; i >= 0; i-- {
		v.rows = append(v.rows, pages[i]...)
	}
	if trim {
		v.rows = v.rows[max(0, len(v.rows)-maxRows):]
		v.rows = append([]visualLine{{"rule", "Older output hidden · /history or /export"}}, v.rows...)
	}
}
func (v *screen) scroll(dir int) {
	v.offset = max(0, v.offset+dir*max(1, v.height/2))
	v.paint = true
}
func (v *screen) style(line visualLine) string {
	s := clipLine(line.s, v.width)
	if v.theme != "dark" && v.theme != "light" && v.theme != "system" && v.colors == nil {
		return s
	}
	if line.style == "code" {
		return v.syntax(s)
	}
	color := ""
	switch line.style {
	case "title":
		color = "1;36"
	case "accent":
		color = "36"
	case "user":
		color = "1;35"
	case "rule":
		color = "2"
	case "error":
		color = "31"
	case "allow":
		color = "1;33"
	}
	key := map[string]string{"title": "mdHeading", "accent": "accent", "rule": "muted", "error": "error", "user": "userMessageText", "allow": "warning"}[line.style]
	if key != "" && v.colors[key] != "" {
		color = v.colors[key]
	}
	if color == "" {
		return paint(s, v.theme)
	}
	return "\x1b[" + color + "m" + s + "\x1b[0m"
}

// Produce only changed rows. Each write is positioned explicitly, so a long
// reply or an asynchronous tool result cannot overwrite the draft.
func (v *screen) draw(ed *editor, mode string) string {
	v.refresh()
	v.paint = false
	w, h := v.width, v.height
	if w < 16 || h < 6 {
		tip := []string{clipLine("Resize terminal", w)}
		return v.diff(tip)
	}
	ed.width = w - 4
	input, at := ed.layout()
	n := min(len(input), max(1, h/4))
	top := max(0, min(at-n/2, len(input)-n))
	var draft []visualLine
	for i := top; i < top+n; i++ {
		row := input[i]
		s := row.text
		if i == at {
			s = string(ed.line[row.start:ed.pos]) + "▏" + string(ed.line[ed.pos:row.end])
		}
		marker := "  "
		if i == top {
			marker = "› "
			if top > 0 {
				marker = "↑ "
			}
		}
		if i == top+n-1 && i+1 < len(input) {
			marker = "↓ "
		}
		draft = append(draft, visualLine{"user", marker + s})
	}
	if mode == "hidden" {
		draft = []visualLine{{"user", "hidden › "}}
	}
	divider := "PgUp/PgDn scroll  ·  Ctrl+J newline  ·  Tab complete"
	style := "rule"
	switch mode {
	case "working":
		divider = "working · Esc stop · Enter steer · Alt+Enter follow-up"
		style = "accent"
	case "allow":
		divider = "1 read/search   2 + edit copy   3 + " + v.consent + "   Esc cancels"
		style = "allow"
	case "compact":
		divider = "1 read/search · summarize history   Esc cancels"
		style = "allow"
	case "hidden":
		divider = "Private input · Enter submit · Esc cancel"
		style = "allow"
	}
	if v.offset > 0 && mode != "allow" && mode != "compact" {
		divider = fmt.Sprintf("↑ %d lines · PgDn to return · ", v.offset) + divider
	}
	if mode == "" && ed.popup != nil {
		hints := ed.hintLines(h - 5 - len(draft))
		draft = append(draft, hints...)
		if ed.popup.selected {
			divider = "Enter / Tab insert · Esc dismiss"
		} else {
			divider = "Tab select · ↑ ↓ move · Esc dismiss"
		}
	}
	var widgets []visualLine
	if mode == "" && ed.popup == nil {
		for _, s := range v.widget[:min(len(v.widget), max(0, h-6-len(draft)))] {
			widgets = append(widgets, visualLine{"accent", s})
		}
	}
	pane := h - 3 - len(draft) - len(widgets)
	end := len(v.rows)
	if v.partial != "" {
		tmp := page{width: w}
		tmp.line("", "", v.partial)
		end += len(tmp.rows)
		v.rows = append(v.rows, tmp.rows...)
		defer func() { v.rows = v.rows[:len(v.rows)-len(tmp.rows)] }()
	}
	v.offset = min(v.offset, max(0, end-pane))
	end -= v.offset
	start := max(0, end-pane)
	out := []string{v.style(visualLine{"title", v.title})}
	for _, r := range v.rows[start:end] {
		out = append(out, v.style(r))
	}
	for len(out) < pane+1 {
		out = append(out, "")
	}
	for _, r := range widgets {
		out = append(out, v.style(r))
	}
	out = append(out, v.style(visualLine{style, divider}))
	for _, r := range draft {
		out = append(out, v.style(r))
	}
	out = append(out, v.style(visualLine{"rule", v.footer}))
	return v.diff(out)
}
func (v *screen) diff(out []string) string {
	var buf strings.Builder
	if len(v.previous) != len(out) {
		buf.WriteString("\x1b[H\x1b[2J")
		v.previous = nil
	}
	for i, s := range out {
		if i < len(v.previous) && s == v.previous[i] {
			continue
		}
		fmt.Fprintf(&buf, "\x1b[%d;1H\x1b[2K%s", i+1, s)
	}
	v.previous = out
	return buf.String()
}

// A shortened diff must never leave the copy selected for application.
func (v *screen) checkReview(w *Workspace, command, body string) {
	name := strings.Fields(command)
	if len(name) == 0 || (name[0] != "/diff" && name[0] != "/select") {
		return
	}
	if len(body) <= 128<<10 {
		view := page{width: max(4, v.width)}
		view.line("", "", body)
		if !view.clipped && len(view.rows) < maxRows-8 {
			return
		}
	}
	w.clearSelection()
	v.add("notice", "Review too large for this view. Apply disabled. Use /select for fewer files or restart with --plain.")
}
