package picore

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

type savedLine struct {
	value string
	at    int
}

// Positions stay rune-based for the input decoder. Width, movement and
// deletion use extended grapheme clusters, including flags and combining marks.
func edges(rs []rune, at int) (int, int) {
	if len(rs) == 0 {
		return 0, 0
	}
	start := at
	for start > 0 && rs[start-1] != '\n' {
		start--
	}
	if start == at && at > 0 {
		start--
	}
	end := at
	for end < len(rs) && rs[end] != '\n' {
		end++
	}
	if end < len(rs) {
		end++
	}
	g := uniseg.NewGraphemes(string(rs[start:end]))
	left, right := 0, len(rs)
	for g.Next() {
		n := start + utf8.RuneCountInString(g.Str())
		if n <= at {
			left = start
		} else {
			right = n
			break
		}
		start = n
	}
	return left, right
}
func (ed *editor) word(left bool) int {
	pos := ed.pos
	if left {
		for pos > 0 && unicode.IsSpace(ed.line[pos-1]) {
			pos--
		}
		if pos > 0 {
			punctuation := unicode.IsPunct(ed.line[pos-1])
			for pos > 0 && !unicode.IsSpace(ed.line[pos-1]) && unicode.IsPunct(ed.line[pos-1]) == punctuation {
				pos--
			}
		}
	} else {
		for pos < len(ed.line) && unicode.IsSpace(ed.line[pos]) {
			pos++
		}
		if pos < len(ed.line) {
			punctuation := unicode.IsPunct(ed.line[pos])
			for pos < len(ed.line) && !unicode.IsSpace(ed.line[pos]) && unicode.IsPunct(ed.line[pos]) == punctuation {
				pos++
			}
		}
	}
	return pos
}
func (ed *editor) recordUndo(key string) {
	if key == "typing" && ed.last == "typing" {
		return
	}
	if len(ed.line) > 8192 {
		ed.undo = nil
		return
	}
	if len(ed.undo) >= 24 {
		ed.undo = slices.Delete(ed.undo, 0, 1)
	}
	ed.undo = append(ed.undo, savedLine{string(ed.line), ed.pos})
}

// Adjacent cuts are one undoable action per key and one paste entry.
// Keep the most recent entries within a single prompt's byte budget.
func (ed *editor) cut(a, b int) {
	if a >= b {
		return
	}
	ed.recordUndo("kill")
	value := string(ed.line[a:b])
	if n := len(ed.cuts); ed.last == "kill" && n > 0 {
		if a < ed.pos {
			value += ed.cuts[n-1]
		} else {
			value = ed.cuts[n-1] + value
		}
		ed.cuts = slices.Delete(ed.cuts, n-1, n)
	}
	ed.cuts = append(ed.cuts, value)
	total := 0
	for i := len(ed.cuts) - 1; i >= 0; i-- {
		total += len(ed.cuts[i])
		if total > promptLimit || len(ed.cuts)-i > 32 {
			ed.cuts = slices.Delete(ed.cuts, 0, i+1)
			break
		}
	}
	ed.last = "kill"
	ed.back = 0
	ed.line = slices.Delete(ed.line, a, b)
	ed.pos = a
}

func (ed *editor) pasteCut(rotate bool) {
	n := len(ed.cuts)
	if n == 0 {
		return
	}
	start := ed.pos
	value := ed.cuts[n-1]
	if rotate {
		if ed.last != "yank" || n < 2 {
			return
		}
		start -= utf8.RuneCountInString(value)
		if start < 0 || string(ed.line[start:ed.pos]) != value {
			return
		}
		value = ed.cuts[n-2]
	}
	if len(string(ed.line[:start]))+len(value)+len(string(ed.line[ed.pos:])) > promptLimit {
		return
	}
	ed.recordUndo("yank")
	if rotate {
		old := ed.cuts[n-1]
		copy(ed.cuts[1:], ed.cuts[:n-1])
		ed.cuts[0] = old
	}
	ed.line = slices.Replace(ed.line, start, ed.pos, []rune(value)...)
	ed.pos = start + utf8.RuneCountInString(value)
	ed.last = "yank"
	ed.back = 0
}

func (ed *editor) bounds() (int, int) {
	a, b := ed.pos, ed.pos
	for a > 0 && ed.line[a-1] != '\n' {
		a--
	}
	for b < len(ed.line) && ed.line[b] != '\n' {
		b++
	}
	return a, b
}

type inputRow struct {
	start, end int
	text       string
}

func splitInput(rs []rune, width int) (rows []inputRow) {
	width = max(2, width)
	g := uniseg.NewGraphemes(string(rs))
	start, i, col := 0, 0, 0
	for g.Next() {
		chunk := g.Str()
		n := utf8.RuneCountInString(chunk)
		size := g.Width()
		if chunk == "\t" {
			size = 2
		}
		if chunk == "\n" || col+size > width {
			rows = append(rows, inputRow{start, i, string(rs[start:i])})
			col = 0
			start = i
			if chunk == "\n" {
				i += n
				start = i
				continue
			}
		}
		col += size
		i += n
	}
	rows = append(rows, inputRow{start, len(rs), string(rs[start:])})
	if col == width {
		rows = append(rows, inputRow{i, i, ""})
	}
	return rows
}
func (ed *editor) layout() ([]inputRow, int) {
	rows := splitInput(ed.line, ed.width)
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].start <= ed.pos {
			return rows, i
		}
	}
	return rows, 0
}
func cells(s string) int { return uniseg.StringWidth(strings.ReplaceAll(s, "\t", "  ")) }
func (ed *editor) vertical(d int) bool {
	if ed.width < 2 {
		return false
	}
	rows, i := ed.layout()
	if i+d < 0 || i+d >= len(rows) {
		return false
	}
	col := cells(string(ed.line[rows[i].start:ed.pos]))
	row := rows[i+d]
	g := uniseg.NewGraphemes(row.text)
	at := row.start
	for g.Next() {
		col -= cells(g.Str())
		if col < 0 {
			break
		}
		at += utf8.RuneCountInString(g.Str())
	}
	if at == row.end && i+d+1 < len(rows) && at == rows[i+d+1].start && at > row.start {
		at, _ = edges(ed.line, at)
	}
	ed.pos = at
	return true
}
func (ed *editor) forget() {
	ed.jump = 0
	ed.popup = nil
	ed.line = nil
	ed.pos = 0
	ed.undo = nil
	ed.back = 0
	ed.saved = ""
	ed.last = ""
}
func (ed *editor) fits(s string) bool {
	if len(s) > promptLimit {
		return false
	}
	return len(ed.line)+len(s) <= promptLimit/4 || len(string(ed.line))+len(s) <= promptLimit
}
func (ed *editor) insert(s string) {
	if s == "" || !ed.fits(s) {
		return
	}
	key := "add"
	if utf8.RuneCountInString(s) == 1 && s != "\n" {
		key = "typing"
	}
	ed.recordUndo(key)
	ed.last = key
	ed.line = slices.Insert(ed.line, ed.pos, []rune(s)...)
	ed.pos += utf8.RuneCountInString(s)
}
func (ed *editor) edit(ev input) {
	if d := ed.jump; d != 0 {
		ed.jump = 0
		if ev.key == "add" && utf8.RuneCountInString(ev.text) == 1 {
			ch, _ := utf8.DecodeRuneInString(ev.text)
			for i := ed.pos + d; i >= 0 && i < len(ed.line); i += d {
				if ed.line[i] == ch {
					ed.pos = i
					break
				}
			}
			return
		}
	}
	switch ev.key {
	case "jump":
		ed.jump = 1
		return
	case "jump-back":
		ed.jump = -1
		return
	case "prev":
		ed.historyStep(-1)
		return
	case "next":
		ed.historyStep(1)
		return
	}
	if ev.key == "add" {
		ed.insert(ev.text)
		return
	}
	switch ev.key {
	case "clear":
		a, _ := ed.bounds()
		if a == ed.pos && a > 0 {
			a--
		}
		ed.cut(a, ed.pos)
		return
	case "kill-end":
		_, b := ed.bounds()
		if b == ed.pos && b < len(ed.line) {
			b++
		}
		ed.cut(ed.pos, b)
		return
	case "kill-left":
		ed.cut(ed.word(true), ed.pos)
		return
	case "kill-right":
		ed.cut(ed.pos, ed.word(false))
		return
	case "yank", "yank-pop":
		ed.pasteCut(ev.key == "yank-pop")
		return
	}
	ed.last = ev.key
	switch ev.key {
	case "left":
		ed.pos, _ = edges(ed.line, ed.pos)
	case "right":
		_, ed.pos = edges(ed.line, ed.pos)
	case "home":
		ed.pos, _ = ed.bounds()
	case "end":
		_, ed.pos = ed.bounds()
	case "word-left":
		ed.pos = ed.word(true)
	case "word-right":
		ed.pos = ed.word(false)
	case "del", "delete":
		if ev.key == "del" && ed.pos == 0 || ev.key == "delete" && ed.pos == len(ed.line) {
			return
		}
		ed.recordUndo("delete")
		a, b := edges(ed.line, ed.pos)
		if ev.key == "del" {
			b = ed.pos
		} else {
			a = ed.pos
		}
		ed.line = slices.Delete(ed.line, a, b)
		ed.pos = a
	case "undo":
		if n := len(ed.undo); n > 0 {
			old := ed.undo[n-1]
			ed.undo = slices.Delete(ed.undo, n-1, n)
			ed.set(old.value)
			ed.pos = old.at
		}
	case "up", "down":
		d := -1
		if ev.key == "down" {
			d = 1
		}
		if ed.vertical(d) {
			return
		}
		ed.historyStep(d)
	}
}
