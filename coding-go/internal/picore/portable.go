package picore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Export only human-facing conversation text. A portable log never carries
// commands, tool arguments, private reasoning, permissions or test receipts.
type exportHeader struct {
	Type    string `json:"type"`
	Version int    `json:"version"`
	ID      string `json:"id"`
	Name    string `json:"name"`
}
type exportLine struct {
	Type    string  `json:"type"`
	Message Message `json:"message"`
}

func (w *Workspace) exportSession(arg string) (string, error) {
	if arg == "" {
		arg = "session-" + nonce() + ".html"
	}
	if !component(arg) || len(arg) > 120 || !strings.HasSuffix(arg, ".html") && !strings.HasSuffix(arg, ".jsonl") {
		return "", errors.New("use /export NAME.html or NAME.jsonl")
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	page := strings.HasSuffix(arg, ".html")
	if page {
		fmt.Fprintf(&b, "<!doctype html><html><head><meta charset=utf-8><meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'\"><title>Session</title></head><body><h1>%s</h1>\n", html.EscapeString(w.Name))
	} else if e := enc.Encode(exportHeader{"session", 1, w.ID, w.Name}); e != nil {
		return "", e
	}
	for _, m := range w.History {
		if (m.Role != "user" && m.Role != "assistant") || m.Content == "" {
			continue
		}
		if page {
			fmt.Fprintf(&b, "<h2>%s</h2><pre>%s</pre>\n", m.Role, html.EscapeString(m.Content))
		} else if e := enc.Encode(exportLine{"message", Message{Role: m.Role, Content: m.Content}}); e != nil {
			return "", e
		}
	}
	if page {
		b.WriteString("</body></html>")
	}
	if b.Len() > maxState {
		return "", errScope
	}
	path := filepath.Join(w.folder, arg)
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return "", e
	}
	_, e = f.Write(b.Bytes())
	if e == nil {
		e = f.Sync()
	}
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return "", e
	}
	return path, nil
}

func (w *Workspace) importSession(arg string) (string, error) {
	if !component(arg) || !strings.HasSuffix(arg, ".jsonl") {
		return "", errScope
	}
	f, e := os.OpenRoot(w.folder)
	if e != nil {
		return "", e
	}
	defer f.Close()
	fi, e := f.Lstat(arg)
	if e != nil || !fi.Mode().IsRegular() || fi.Size() > maxState {
		return "", errScope
	}
	file, e := f.Open(arg)
	if e != nil {
		return "", e
	}
	defer file.Close()
	opened, statErr := file.Stat()
	if statErr != nil || !os.SameFile(fi, opened) || !singleFile(file) {
		return "", errScope
	}
	data, e := io.ReadAll(io.LimitReader(file, maxState+1))
	if e != nil || len(data) > maxState {
		return "", errScope
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	if len(lines) < 2 || len(lines) > 50000 {
		return "", errScope
	}
	var h exportHeader
	if json.Unmarshal(lines[0], &h) != nil || h.Type != "session" || h.Version != 1 || !validName(h.Name) {
		return "", errScope
	}
	base, _, e := snapshot(w.dir)
	if e != nil {
		return "", e
	}
	s := Session{ID: nonce(), Project: w.dir, Name: h.Name, Base: base, View: base.clone(), SourceChanged: true}
	for _, line := range lines[1:] {
		var row exportLine
		if json.Unmarshal(line, &row) != nil || row.Type != "message" {
			return "", errScope
		}
		m := row.Message
		if (m.Role != "user" && m.Role != "assistant") || m.Content == "" || !textOK(m.Content) || len(m.Calls) > 0 || m.ID != "" || m.Reasoning != "" {
			return "", errScope
		}
		s.History = append(s.History, m)
	}
	if e := w.activate(&s); e != nil {
		return "", e
	}
	return "Imported text only. New session on the current project snapshot. Review /history before sharing.\n" + w.info(), nil
}
