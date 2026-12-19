package picore

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Match normalized text but apply to original byte ranges. Smart punctuation
// elsewhere and mixed line endings survive an unrelated replacement.
type editIndex struct {
	text   string
	offset []int
}

func normalizedEdit(s string, fuzzy bool) editIndex {
	var b strings.Builder
	index := make([]int, 0, len(s)+1)
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == '\r' {
			r = '\n'
			if i+1 < len(s) && s[i+1] == '\n' {
				n++
			}
		}
		if fuzzy {
			if unicode.IsSpace(r) && r != '\n' {
				j := i + n
				for j < len(s) {
					q, k := utf8.DecodeRuneInString(s[j:])
					if q == '\n' || q == '\r' || !unicode.IsSpace(q) {
						break
					}
					j += k
				}
				if j == len(s) || s[j] == '\r' || s[j] == '\n' {
					i = j
					continue
				}
				for i < j {
					q, k := utf8.DecodeRuneInString(s[i:])
					if q == '\u00a0' || q >= 0x2002 && q <= 0x200a || q == 0x202f || q == 0x205f || q == 0x3000 {
						q = ' '
					}
					length, _ := b.WriteRune(q)
					for range length {
						index = append(index, i)
					}
					i += k
				}
				continue
			}
			switch {
			case r >= 0x2018 && r <= 0x201b:
				r = '\''
			case r >= 0x201c && r <= 0x201f:
				r = '"'
			case r >= 0x2010 && r <= 0x2015 || r == 0x2212:
				r = '-'
			}
		}
		bytes, _ := b.WriteRune(r)
		for range bytes {
			index = append(index, i)
		}
		i += n
	}
	return editIndex{b.String(), append(index, len(s))}
}
func lineEnding(s string, start int) string {
	// A lone CR can be an in-line control in files that also contain LF.
	next := strings.IndexByte(s[start:], '\n')
	at := start + next
	if next < 0 {
		at = strings.LastIndexByte(s[:start], '\n')
	}
	if at < 0 && strings.Contains(s, "\r") {
		return "\r"
	}
	if at > 0 && s[at-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}
func locateEdit(src string, exact editIndex, fuzzy *editIndex, old string) (int, int, error) {
	needle := toLF(old)
	pos := strings.Index(exact.text, needle)
	if pos >= 0 {
		if strings.LastIndex(exact.text, needle) != pos {
			return 0, 0, errors.New("oldText matches more than once. Include surrounding lines")
		}
		return exact.offset[pos], exact.offset[pos+len(needle)], nil
	}
	if fuzzy.offset == nil {
		*fuzzy = normalizedEdit(src, true)
	}
	needle = normalizedEdit(old, true).text
	if strings.TrimSpace(needle) == "" {
		return 0, 0, errScope
	}
	pos = strings.Index(fuzzy.text, needle)
	if pos < 0 {
		return 0, 0, errors.New("oldText not found. Read the current file")
	}
	if strings.LastIndex(fuzzy.text, needle) != pos {
		return 0, 0, errors.New("ambiguous normalized oldText. Include surrounding lines")
	}
	return fuzzy.offset[pos], fuzzy.offset[pos+len(needle)], nil
}
func toLF(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}
