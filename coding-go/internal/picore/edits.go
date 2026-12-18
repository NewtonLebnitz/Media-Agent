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
	windows := strings.Contains(src, "\r\n") && !strings.Contains(strings.ReplaceAll(src, "\r\n", ""), "\n")
	crlf := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n") }
	size := len(src)
	for i, edit := range edits {
		old, next := edit.Old, edit.New
		if windows {
			old, next = crlf(old), crlf(next)
		}
		if old == "" || !textOK(next) || !textOK(old) {
			return "", errScope
		}
		pos := strings.Index(src, old)
		if pos < 0 {
			return "", fmt.Errorf("edit %d: oldText not found. Read the current file and include exact spacing", i+1)
		}
		if pos != strings.LastIndex(src, old) {
			return "", fmt.Errorf("edit %d: oldText matches more than once. Include surrounding lines", i+1)
		}
		matches = append(matches, span{pos, pos + len(old), next})
		size += len(next) - len(old)
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].start < matches[j].start })
	if size < 1 || size > maxFile {
		return "", errScope
	}
	var b strings.Builder
	b.Grow(size)
	pos := 0
	for _, m := range matches {
		if m.start < pos {
			return "", errors.New("overlapping edits. Combine the affected ranges and try again")
		}
		b.WriteString(src[pos:m.start])
		b.WriteString(m.text)
		pos = m.end
	}
	b.WriteString(src[pos:])
	return b.String(), nil
}
