package picore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Exports never contain provider reasoning, tool calls or test receipts.
func visibleText(m Message) bool {
	return (m.Role == "user" || m.Role == "assistant") && m.Content != ""
}
func (w *Workspace) transcript() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta http-equiv="Content-Security-Policy" content="default-src 'none';style-src 'unsafe-inline';base-uri 'none';form-action 'none'"><title>Coding conversation</title><style>
body{margin:auto;padding:32px 18px;max-width:860px;font:16px/1.6 system-ui,sans-serif;background:#f5f7fb;color:#193042}h1{overflow-wrap:anywhere;font-size:26px}article{padding:16px 20px;margin:20px 0;border-radius:13px;background:white;border:1px solid #d9e3e8}.user{background:#e1f3f0}a{color:#12655b;text-decoration:none}pre{white-space:pre-wrap;overflow-wrap:anywhere;font:15px/1.65 ui-monospace,monospace;margin:8px 0}small{color:#46566b}
</style></head><body><small>MEDIA AGENT / Visible conversation</small>`)
	title := w.Name
	if title == "" {
		title = "Coding session"
	}
	fmt.Fprintf(&b, "<h1>%s</h1>", html.EscapeString(title))
	count := 0
	for _, m := range w.History {
		if !visibleText(m) {
			continue
		}
		count++
		fmt.Fprintf(&b, `<article id="m%d" class="%s"><a href="#m%d">%02d · %s</a><pre>%s</pre></article>`, count, m.Role, count, count, m.Role, html.EscapeString(m.Content))
		if b.Len() > maxState {
			return nil, errScope
		}
	}
	fmt.Fprintf(&b, "<small>%d messages · Current path only</small></body></html>", count)
	return b.Bytes(), nil
}
func (w *Workspace) exportSession(arg string) (string, error) {
	all := strings.HasPrefix(arg, "--tree ")
	if all {
		arg = strings.TrimSpace(strings.TrimPrefix(arg, "--tree "))
	}
	if arg == "" {
		arg = "session-" + nonce() + ".html"
	}
	page := strings.HasSuffix(arg, ".html")
	if !component(arg) || len(arg) > 120 || !page && !strings.HasSuffix(arg, ".jsonl") || all && page {
		return "", errors.New("use /export NAME.html or /export [--tree] NAME.jsonl")
	}
	var body []byte
	var e error
	if page {
		body, e = w.transcript()
	} else {
		body, e = w.exportLines(all)
	}
	if e != nil {
		return "", e
	}
	return w.newExport(arg, body)
}
func (w *Workspace) newExport(arg string, body []byte) (string, error) {
	if !component(arg) || len(body) > maxState {
		return "", errScope
	}
	path := filepath.Join(w.folder, arg)
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return "", e
	}
	_, e = f.Write(body)
	if e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return "", e
	}
	return path, nil
}

// Pi v3 message projection. The timestamp describes the export. Historical
// messages do not carry individual times or per-message usage in our store.
func (w *Workspace) exportLines(all bool) ([]byte, error) {
	if !w.validTree() {
		return nil, errScope
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	now := time.Now().UTC()
	ts := now.Format(time.RFC3339Nano)
	if e := enc.Encode(record{"type": "session", "version": 3, "id": w.ID, "name": w.Name, "cwd": w.dir, "timestamp": ts}); e != nil {
		return nil, e
	}
	active := map[int]bool{}
	leaf := 0
	for _, id := range w.Path {
		active[id] = true
		leaf = id
	}
	refs := map[int]any{}
	for _, n := range w.nodes()[1:] {
		if !all && !active[n.ID] {
			continue
		}
		refs[n.ID] = refs[n.Parent]
		m := n.Message
		if !visibleText(m) {
			continue
		}
		id := fmt.Sprintf("%08x", n.ID)
		payload := record{"role": m.Role, "content": m.Content, "timestamp": now.UnixMilli()}
		if m.Role == "assistant" {
			payload["content"] = []record{{"type": "text", "text": m.Content}}
			payload["stopReason"] = "stop"
			payload["model"] = "transcript"
			payload["provider"] = "media-agent"
			payload["api"] = "openai-completions"
			payload["usage"] = record{"input": 0, "output": 0, "totalTokens": 0, "cacheRead": 0, "cacheWrite": 0, "cost": record{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0, "total": 0}}
		}
		if e := enc.Encode(record{"type": "message", "timestamp": ts, "id": id, "parentId": refs[n.Parent], "message": payload}); e != nil {
			return nil, e
		}
		refs[n.ID] = id
		if b.Len() > maxState {
			return nil, errScope
		}
	}
	if e := enc.Encode(record{"type": "session_info", "name": w.Name, "timestamp": ts, "id": "fffffffe", "parentId": refs[leaf]}); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}

type transcriptEntry struct {
	Type, ID, Name, Cwd string
	Version             int
	Parent              *string `json:"parentId"`
	Message             struct {
		Role      string
		Content   json.RawMessage
		Reasoning string            `json:"reasoning_content"`
		Calls     []json.RawMessage `json:"tool_calls"`
		ID        string            `json:"tool_call_id"`
	}
}

func parseText(content json.RawMessage) (string, error) {
	var text string
	if len(content) > 0 && content[0] == '"' && json.Unmarshal(content, &text) == nil {
		return text, nil
	}
	var parts []struct{ Type, Text string }
	if json.Unmarshal(content, &parts) != nil {
		return "", errScope
	}
	var b strings.Builder
	for _, part := range parts {
		switch part.Type {
		case "text":
			b.WriteString(part.Text)
		case "thinking", "redactedThinking", "toolCall", "image": // Never restore authority or binary data.
		default:
			return "", errScope
		}
	}
	return b.String(), nil
}

func (w *Workspace) decodeLines(data []byte) (*Session, error) {
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	if len(lines) > 50000 {
		return nil, errScope
	}
	var h transcriptEntry
	if json.Unmarshal(lines[0], &h) != nil || h.Type != "session" || !validName(h.Name) || h.ID == "" || len(h.ID) > 128 || !textOK(h.ID) || h.Version != 1 && h.Version != 3 {
		return nil, errScope
	}
	s := &Session{ID: nonce(), Name: h.Name, Project: w.dir, SourceChanged: true}
	if h.Version == 3 {
		if !filepath.IsAbs(h.Cwd) || filepath.Clean(h.Cwd) != filepath.Clean(w.dir) {
			return nil, errors.New("transcript belongs to another project")
		}
		if validID(h.ID) && h.ID != w.ID {
			if _, e := os.Lstat(filepath.Join(w.folder, h.ID+".json")); os.IsNotExist(e) {
				s.ID = h.ID
			}
		}
	}
	var entries []Entry
	indices := map[string]int{}
	leaf := 0
	for _, line := range lines[1:] {
		var r transcriptEntry
		if json.Unmarshal(line, &r) != nil {
			return nil, errScope
		}
		if h.Version == 3 {
			if r.ID == "" || len(r.ID) > 128 || !textOK(r.ID) {
				return nil, errScope
			}
			if _, ok := indices[r.ID]; ok {
				return nil, errScope
			}
			leaf = 0
			if r.Parent != nil {
				prev, ok := indices[*r.Parent]
				if !ok {
					return nil, errors.New("incomplete session tree")
				}
				leaf = prev
			}
		}
		switch r.Type {
		case "session_info":
			if h.Version != 3 || !validName(r.Name) {
				return nil, errScope
			}
			s.Name = r.Name
		case "message":
			m := r.Message
			if h.Version == 3 && (m.Role == "toolResult" || m.Role == "bashExecution" || m.Role == "custom" || m.Role == "branchSummary" || m.Role == "compactionSummary") {
				break
			}
			if m.Role != "user" && m.Role != "assistant" || len(m.Calls) != 0 || m.Reasoning != "" || m.ID != "" {
				return nil, errScope
			}
			content, e := parseText(m.Content)
			if e != nil || !textOK(content) {
				return nil, errScope
			}
			if content == "" {
				if h.Version == 1 {
					return nil, errScope
				}
				break
			}
			entries = append(entries, Entry{ID: len(entries) + 1, Parent: leaf, Message: Message{Role: m.Role, Content: content}})
			leaf = len(entries)
		case "thinking_level_change", "model_change", "custom", "custom_message", "branch_summary", "compaction", "label":
			if h.Version != 3 {
				return nil, errScope
			}
		default:
			return nil, errScope
		}
		if h.Version == 3 {
			indices[r.ID] = leaf
		}
	}
	keep := make([]bool, len(entries)+1)
	for leaf > 0 {
		keep[leaf] = true
		leaf = entries[leaf-1].Parent
	}
	for _, v := range entries {
		if keep[v.ID] {
			s.History = append(s.History, v.Message)
			s.Path = append(s.Path, v.ID)
		} else {
			s.Other = append(s.Other, v)
		}
	}
	return s, nil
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
	s, e := w.decodeLines(data)
	if e != nil {
		return "", e
	}
	if w.index != nil {
		if e := w.verifyIndex(context.Background()); e != nil {
			return "", e
		}
		s.IndexID = w.index.id
		s.Base = w.Base.clone()
		s.View = s.Base.clone()
		if e = w.activate(s); e != nil {
			return "", e
		}
		return "Imported visible text on current project index. No tools, permissions, media or test receipts restored.\n" + w.info(), nil
	}
	base, _, e := snapshot(w.dir)
	if e != nil {
		return "", e
	}
	s.Base = base
	s.View = base.clone()
	if e = w.activate(s); e != nil {
		return "", e
	}
	return "Imported visible text on current project snapshot. No tools, permissions, media or test receipts restored.\n" + w.info(), nil
}
