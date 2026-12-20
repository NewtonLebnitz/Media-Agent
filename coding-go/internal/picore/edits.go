package picore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

const maxEdits = 128

type replacement struct {
	Old string `json:"oldText"`
	New string `json:"newText"`
}

func (r *replacement) UnmarshalJSON(raw []byte) error {
	bad := errors.New("expected one oldText and one newText")
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, e := dec.Token(); e != nil || tok != json.Delim('{') {
		return bad
	}
	var old, next *string
	for dec.More() {
		k, e := dec.Token()
		if e != nil {
			return bad
		}
		switch k {
		case "oldText":
			if old != nil || dec.Decode(&old) != nil || old == nil {
				return bad
			}
		case "newText":
			if next != nil || dec.Decode(&next) != nil || next == nil {
				return bad
			}
		default:
			return bad
		}
	}
	if tok, e := dec.Token(); e != nil || tok != json.Delim('}') || old == nil || next == nil {
		return bad
	}
	*r = replacement{*old, *next}
	return nil
}

// Resolve every range against the exact same read snapshot. Never search in
// intermediate replacements, including when one new value contains another key.
func replaceAllExact(src string, edits []replacement) (string, error) {
	if len(edits) == 0 || len(edits) > maxEdits {
		return "", errScope
	}
	type span struct {
		start, end int
		text       string
	}
	matches := make([]span, 0, len(edits))
	exact := normalizedEdit(src, false)
	var fuzzy editIndex
	size := len(src)
	for i, edit := range edits {
		old, next := edit.Old, edit.New
		if old == "" || len(old) > maxFile || len(next) > maxFile || !textOK(old) || !textOK(next) {
			return "", errScope
		}
		start, end, e := locateEdit(src, exact, &fuzzy, old)
		if e != nil {
			return "", fmt.Errorf("edit %d: %w", i+1, e)
		}
		next = strings.ReplaceAll(toLF(next), "\n", lineEnding(src, start))
		matches = append(matches, span{start, end, next})
		size += len(next) - (end - start)
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].start < matches[j].start })
	if size < 1 || size > maxFile {
		return "", errScope
	}
	var b strings.Builder
	b.Grow(size)
	// Keep a retained CR and an inserted LF as two logical line breaks.
	trailingCR := false
	push := func(s string) {
		if s == "" {
			return
		}
		if trailingCR && s[0] == '\n' {
			b.WriteByte('\n')
		}
		b.WriteString(s)
		trailingCR = s[len(s)-1] == '\r'
	}
	pos := 0
	for _, m := range matches {
		if m.start < pos {
			return "", errors.New("overlapping edits. Combine the affected ranges and try again")
		}
		push(src[pos:m.start])
		push(m.text)
		pos = m.end
	}
	push(src[pos:])
	if b.Len() > maxFile {
		return "", errScope
	}
	return b.String(), nil
}
