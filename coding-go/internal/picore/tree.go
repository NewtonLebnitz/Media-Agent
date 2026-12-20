package picore

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Path stores stable IDs for the active transcript. Only inactive messages
// need separate storage, so switching branches never copies whole histories.
type Entry struct {
	ID      int     `json:"id"`
	Parent  int     `json:"parentId"`
	Message Message `json:"message"`
}

func (s *Session) number() bool {
	if len(s.Path) > len(s.History) {
		return false
	}
	for len(s.Path) < len(s.History) {
		s.Path = append(s.Path, len(s.Path)+len(s.Other)+1)
	}
	return true
}
func (s *Session) nodes() []Entry {
	nodes := make([]Entry, len(s.History)+len(s.Other)+1)
	parent := 0
	for i, id := range s.Path {
		if id <= parent || id >= len(nodes) || nodes[id].ID != 0 {
			return nil
		}
		nodes[id] = Entry{id, parent, s.History[i]}
		parent = id
	}
	for _, n := range s.Other {
		if n.ID <= 0 || n.ID >= len(nodes) || n.Parent < 0 || n.Parent >= n.ID || nodes[n.ID].ID != 0 {
			return nil
		}
		nodes[n.ID] = n
	}
	return nodes
}
func (s *Session) validTree() bool {
	if !s.number() {
		return false
	}
	nodes := s.nodes()
	if nodes == nil || !validName(s.Name) {
		return false
	}
	for id, text := range s.Inputs {
		if id < 1 || id >= len(nodes) || nodes[id].Message.Role != "user" || userMessage(text) != nil {
			return false
		}
	}
	return true
}

// Editor text is distinct from what the model saw. In particular, editing a
// past @mention must never re-attach a stale copy of a file or parse its body.
func (s *Session) inputText(id int, m Message) string {
	if text, ok := s.Inputs[id]; ok && m.Role == "user" {
		return text
	}
	return m.Content
}
func (s *Session) addPrompt(prompt, typed string) {
	id := len(s.History) + len(s.Other) + 1
	s.History = append(s.History, Message{Role: "user", Content: prompt})
	if typed != "" && typed != prompt {
		if s.Inputs == nil {
			s.Inputs = map[int]string{}
		}
		s.Inputs[id] = typed
	}
}
func (s *Session) reindexInputs() {
	inputs := map[int]string{}
	for i, id := range s.Path {
		if text, ok := s.Inputs[id]; ok {
			inputs[i+1] = text
		}
	}
	s.Inputs = inputs
	s.Path = nil
}
func validName(name string) bool {
	return len(name) <= 160 && !strings.ContainsAny(name, "\r\n\t") && textOK(name)
}
func (w *Workspace) findSessions(word string) string {
	var b strings.Builder
	for _, id := range w.list() {
		var s Session
		if loadState(filepath.Join(w.folder, id+".json"), &s) != nil || s.Project != w.dir || s.ID != id || !validName(s.Name) {
			continue
		}
		title := s.Name
		for i, m := range s.History {
			if m.Role == "user" && i < len(s.Path) {
				title += "  " + short(strings.Join(strings.Fields(s.inputText(s.Path[i], m)), " "), 86)
				break
			}
		}
		if strings.Contains(strings.ToLower(id+" "+title), strings.ToLower(word)) {
			fmt.Fprintln(&b, id, title)
		}
		if b.Len() > 32000 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}
func (w *Workspace) tree(fork bool) string {
	var b strings.Builder
	active := map[int]bool{}
	for _, id := range w.Path {
		active[id] = true
	}
	for _, n := range w.nodes()[1:] {
		m := n.Message
		if fork && (m.Role != "user" || !active[n.ID]) {
			continue
		}
		mark := " "
		if active[n.ID] {
			mark = "*"
		}
		label := strings.Join(strings.Fields(w.inputText(n.ID, m)), " ")
		if len(m.Calls) > 0 {
			label = "tool batch (select its last result)"
		}
		fmt.Fprintf(&b, "%s %d ← %d  %s  %s\n", mark, n.ID, n.Parent, m.Role, short(label, 100))
	}
	return b.String() + "* active path. Use /tree ID or /fork USER_ID. Files stay at the current copy."
}
func (w *Workspace) navigate(cmd, arg string, interactive bool) (string, error) {
	if cmd == "/copy" {
		for i := len(w.History) - 1; i >= 0; i-- {
			if m := w.History[i]; m.Role == "assistant" && m.Content != "" {
				return m.Content, nil
			}
		}
		return "", errors.New("no answer yet")
	}
	if cmd == "/search" || cmd == "/resume" && arg == "" {
		return w.findSessions(arg), nil
	}
	if !w.validTree() {
		return "", errors.New("invalid session tree")
	}
	if (cmd == "/tree" || cmd == "/fork") && arg == "" {
		return w.tree(cmd == "/fork"), nil
	}
	if cmd == "/name" && arg == "" {
		return w.Name, nil
	}
	if !interactive {
		return "", errors.New("interactive sessions only")
	}
	if cmd == "/name" {
		if !validName(arg) {
			return "", errScope
		}
		old := w.Name
		w.Name = arg
		if e := w.save(); e != nil {
			w.Name = old
			return "", e
		}
		return "Session named " + arg, nil
	}
	if cmd == "/export" {
		return w.exportSession(arg)
	}
	if w.Pending || w.Unknown > 0 {
		return "", errors.New("unsettled usage prevents branching this session")
	}
	if w.launch.noSession && (cmd == "/import" || cmd == "/clone" || cmd == "/fork") {
		return "", errScope
	}
	if cmd == "/import" {
		return w.importSession(arg)
	}
	s := *w.Session
	draft := ""
	if cmd == "/clone" {
		if arg != "" {
			return "", errScope
		}
		s.History = append([]Message(nil), w.History...)
		s.Other = nil
	} else {
		nodes := w.nodes()
		id, e := strconv.Atoi(arg)
		if e != nil || id < 1 || id >= len(nodes) {
			return "", errors.New("select a listed entry ID")
		}
		m := nodes[id].Message
		if cmd == "/fork" {
			found := false
			for _, x := range w.Path {
				if x == id {
					found = true
				}
			}
			if !found || m.Role != "user" {
				return "", errors.New("fork requires a user entry on this path")
			}
		}
		if m.Role == "user" {
			draft = w.inputText(id, m)
			id = nodes[id].Parent
		} else if len(m.Calls) > 0 {
			return "", errors.New("choose the last result of this batch")
		}
		if id != 0 && nodes[id].Message.Role == "tool" {
			target := id
			j := id
			for j > 0 && nodes[j].Message.Role == "tool" {
				j = nodes[j].Parent
			}
			if j == 0 {
				return "", errScope
			}
			calls := nodes[j].Message.Calls
			for k := len(calls) - 1; k >= 0; k-- {
				if id == j || nodes[id].Message.ID != calls[k].ID {
					return "", errors.New("choose a complete tool group")
				}
				id = nodes[id].Parent
			}
			if id != j {
				return "", errScope
			}
			id = target
		}
		keep := make([]bool, len(nodes))
		for id > 0 {
			keep[id] = true
			id = nodes[id].Parent
		}
		s.Path = nil
		s.History = nil
		s.Other = nil
		for _, n := range nodes[1:] {
			if keep[n.ID] {
				s.Path = append(s.Path, n.ID)
				s.History = append(s.History, n.Message)
			} else if cmd == "/tree" {
				s.Other = append(s.Other, n)
			}
		}
		s.Memory = nil
		s.Usage = nil
		s.Task = nil
	}
	if cmd != "/tree" {
		s.ID = nonce()
		s.reindexInputs()
		s.LastApply = ""
		s.BackupDigest = ""
		s.Name = ""
		s.EstimatedUSD = 0
		s.Input = 0
		s.Output = 0
		s.Requests = 0
		s.Task = nil
		s.Base = s.Base.clone()
		s.View = s.View.clone()
	}
	s.SourceChanged = true
	if e := w.activate(&s); e != nil {
		return "", e
	}
	w.panel = Panel{}
	w.draft = draft
	return w.info() + "\nHistory changed. Files stay at the current copy. Inspect /diff before continuing.", nil
}
func (w *Workspace) activate(s *Session) error {
	if !s.validTree() || !s.validContext() {
		return errScope
	}
	prior := w.Session
	w.Session = s
	if e := w.save(); e != nil {
		w.Session = prior
		return e
	}
	w.clearSelection()
	w.previewUndo = ""
	w.draft = ""
	w.seen = map[string]string{}
	return nil
}
