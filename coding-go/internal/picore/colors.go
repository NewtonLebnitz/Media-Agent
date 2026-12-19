package picore

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type palette map[string]string

func parsePalette(raw string) (palette, error) {
	var spec struct{ Vars, Colors map[string]any }
	if json.Unmarshal([]byte(raw), &spec) != nil || len(spec.Colors) == 0 {
		return nil, errScope
	}
	out := palette{}
	for key, x := range spec.Colors {
		for depth := 0; depth < 12; depth++ {
			switch value := x.(type) {
			case float64:
				if value < 0 || value > 255 || float64(int(value)) != value {
					return nil, errScope
				}
				out[key] = fmt.Sprintf("38;5;%d", int(value))
			case string:
				if value == "" {
					out[key] = "39"
					break
				}
				if len(value) == 7 && value[0] == '#' {
					rgb, e := strconv.ParseUint(value[1:], 16, 24)
					if e != nil {
						return nil, errScope
					}
					out[key] = fmt.Sprintf("38;2;%d;%d;%d", rgb>>16, rgb>>8&255, rgb&255)
					break
				}
				x = spec.Vars[value]
				continue
			default:
				return nil, errScope
			}
			break
		}
		if out[key] == "" {
			return nil, errScope
		}
	}
	return out, nil
}
func (w *Workspace) themeNames() []string {
	a := []string{"plain", "dark", "light", "system"}
	var other []string
	for k := range w.resources.Themes {
		other = append(other, k)
	}
	sort.Strings(other)
	return append(a, other...)
}

var codeTokens = regexp.MustCompile("(?://.*|/\\*.*?\\*/|#.*|-- .*|`[^`]*`|\"(?:\\\\.|[^\"\\\\])*\"|'(?:\\\\.|[^'\\\\])*'|\\b(?:0x[0-9a-fA-F]+|\\d+(?:\\.\\d+)?)\\b|[a-zA-Z_$][a-zA-Z_$0-9]*|:=|=>|==|!=|\\|\\||&&|[-+*/%=<>:!&|])")
var keywordSet = func() map[string]bool {
	m := map[string]bool{}
	for _, word := range strings.Fields("package import func type struct map chan interface range var let const class return for in of if else while switch case default break continue select catch throw try finally do async await yield public private protected static new extends implements export from as def lambda with pass and or not true false null nil none go defer fallthrough goto fn pub use impl match mut enum trait int string error bool float64 byte void this self print printf echo then fi done end where group by order limit update insert delete into values create table join on") {
		m[word] = true
	}
	return m
}()

// A linear, display-only lexer. Never splice output from a source file into
// an ANSI control sequence. Width calculation and clipping happen first.
func (v *screen) syntax(s string) string {
	var out strings.Builder
	offset := 0
	for _, pair := range codeTokens.FindAllStringIndex(s, -1) {
		a, b := pair[0], pair[1]
		token := s[a:b]
		first := token[0]
		key, color := "", ""
		switch {
		case strings.HasPrefix(token, "//") || strings.HasPrefix(token, "/*") || first == '#' || strings.HasPrefix(token, "-- "):
			key, color = "syntaxComment", "90"
		case first == '"' || first == '\'' || first == 96:
			key, color = "syntaxString", "32"
		case first >= '0' && first <= '9':
			key, color = "syntaxNumber", "33"
		case keywordSet[strings.ToLower(token)]:
			key, color = "syntaxKeyword", "1;35"
		case b < len(s) && s[b] == '(':
			key, color = "syntaxFunction", "36"
		case first >= 'A' && first <= 'Z':
			key, color = "syntaxType", "34"
		case strings.ContainsRune("-+*/%=<>:!&|", rune(first)):
			key, color = "syntaxOperator", "36"
		default:
			continue
		}
		if v.colors[key] != "" {
			color = v.colors[key]
		}
		out.WriteString(s[offset:a])
		out.WriteString("\x1b[" + color + "m" + token + "\x1b[0m")
		offset = b
	}
	out.WriteString(s[offset:])
	return out.String()
}
