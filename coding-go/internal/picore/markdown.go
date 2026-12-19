package picore

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// Styled text is a projection only. The transcript, provider, clipboard and
// exports keep the original Markdown. No HTML, OSC links or remote resources.
var markdownParser = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList)).Parser()

type visualLine struct{ style, s string }

const maxRows = 2400

type page struct {
	width   int
	rows    []visualLine
	clipped bool
}

func (v *page) line(style, prefix, s string) {
	if len(v.rows) >= maxRows {
		v.clipped = true
		return
	}
	prefix = clipLine(prefix, max(0, v.width-2))
	room := v.width - cells(prefix)
	for _, part := range strings.Split(strings.ReplaceAll(display(s), "\t", "  "), "\n") {
		if len(v.rows) >= maxRows {
			v.clipped = true
			return
		}
		start, col := 0, 0
		g := uniseg.NewGraphemes(part)
		for g.Next() {
			if col+g.Width() > room {
				i, _ := g.Positions()
				v.rows = append(v.rows, visualLine{style, prefix + part[start:i]})
				if len(v.rows) >= maxRows {
					v.clipped = true
					return
				}
				start = i
				col = 0
			}
			col += g.Width()
		}
		v.rows = append(v.rows, visualLine{style, prefix + part[start:]})
	}
}
func inlineText(node ast.Node, src []byte) string {
	var buf strings.Builder
	_ = ast.Walk(node, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		switch a := n.(type) {
		case *ast.Text:
			if enter {
				buf.Write(a.Segment.Value(src))
				if a.HardLineBreak() || a.SoftLineBreak() {
					buf.WriteByte('\n')
				}
			}
		case *ast.String:
			if enter {
				buf.Write(a.Value)
			}
		case *ast.AutoLink:
			if enter {
				buf.Write(a.Label(src))
			}
		case *ast.Link:
			if !enter {
				fmt.Fprintf(&buf, " (%s)", a.Destination)
			}
		case *ast.Image:
			if enter {
				buf.WriteString("[image: ")
			} else {
				buf.WriteString("]")
			}
		case *ast.RawHTML:
			if enter {
				buf.Write(a.Segments.Value(src))
			}
		case *ast.CodeSpan:
			buf.WriteByte(96)
		case *ast.Emphasis:
			buf.WriteString(strings.Repeat("*", a.Level))
		case *ext.Strikethrough:
			buf.WriteString("~~")
		case *ext.TaskCheckBox:
			if enter {
				if a.IsChecked {
					buf.WriteString("☑ ")
				} else {
					buf.WriteString("☐ ")
				}
			}
		}
		return ast.WalkContinue, nil
	})
	return buf.String()
}

func (v *page) table(t *ext.Table, src []byte, prefix string) {
	var widths []int
	var rows [][]string
	for r := t.FirstChild(); r != nil; r = r.NextSibling() {
		row := []string{}
		for c := r.FirstChild(); c != nil; c = c.NextSibling() {
			if len(widths) <= len(row) {
				widths = append(widths, 0)
			}
			value := strings.ReplaceAll(strings.ReplaceAll(display(inlineText(c, src)), "\n", " "), "\t", "  ")
			widths[len(row)] = max(widths[len(row)], cells(value))
			row = append(row, value)
		}
		rows = append(rows, row)
	}
	total := cells(prefix) + max(0, len(widths)-1)*3
	for _, n := range widths {
		total += n
	}
	for i, row := range rows {
		style := ""
		if i == 0 {
			style = "title"
		}
		if total > v.width {
			// Stack cells instead of losing data at the edge of a narrow terminal.
			if i == 0 && len(rows) > 1 {
				continue
			}
			for j, s := range row {
				if i > 0 && j < len(rows[0]) {
					s = rows[0][j] + ": " + s
				}
				v.line(style, prefix, s)
			}
			v.line("", prefix, "")
			continue
		}
		for j, s := range row {
			row[j] += strings.Repeat(" ", widths[j]-cells(s))
		}
		v.line(style, prefix, strings.Join(row, " │ "))
		if i == 0 {
			v.line("rule", prefix, strings.Repeat("─", max(0, total-cells(prefix))))
		}
	}
}
func (v *page) blocks(node ast.Node, src []byte, prefix string, depth int) {
	if depth > 32 {
		v.clipped = true
		return
	}
	for cur := node.FirstChild(); cur != nil; cur = cur.NextSibling() {
		if len(v.rows) >= maxRows {
			v.clipped = true
			return
		}
		switch n := cur.(type) {
		case *ast.Heading:
			v.line("title", prefix, strings.Repeat("#", n.Level)+" "+inlineText(n, src))
		case *ast.FencedCodeBlock:
			v.line("accent", prefix, "╭ "+string(n.Language(src)))
			v.line("code", prefix+"│ ", strings.TrimSuffix(string(n.Lines().Value(src)), "\n"))
			v.line("accent", prefix, "╰─")
		case *ast.CodeBlock:
			v.line("code", prefix+"│ ", strings.TrimSuffix(string(n.Lines().Value(src)), "\n"))
		case *ast.HTMLBlock:
			v.line("", prefix, string(n.Text(src)))
		case *ast.ThematicBreak:
			v.line("rule", prefix, "────────")
		case *ast.Blockquote:
			v.blocks(n, src, prefix+"│ ", depth+1)
		case *ast.List:
			num := n.Start
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				marker := "• "
				if n.IsOrdered() {
					marker = fmt.Sprintf("%d. ", num)
					num++
				}
				first := len(v.rows)
				v.blocks(c, src, prefix+strings.Repeat(" ", cells(marker)), depth+1)
				if first < len(v.rows) {
					r := &v.rows[first]
					r.s = strings.TrimPrefix(r.s, prefix+strings.Repeat(" ", cells(marker)))
					r.s = clipLine(prefix+marker+r.s, v.width)
				}
			}
		case *ext.Table:
			v.table(n, src, prefix)
		default:
			v.line("", prefix, inlineText(n, src))
		}
		if depth == 0 && cur.NextSibling() != nil {
			v.line("", "", "")
		}
	}
}
func (v *page) markdown(s string) {
	if len(s) > 64<<10 || !utf8.ValidString(s) || strings.Count(s, "|") > 2048 {
		v.line("rule", "", "Large reply · plain view")
		v.line("", "", s)
		return
	}
	src := []byte(s)
	v.blocks(markdownParser.Parse(text.NewReader(src)), src, "", 0)
}
