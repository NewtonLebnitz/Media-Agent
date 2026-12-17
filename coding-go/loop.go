//go:build linux

package main

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
)

const maxSources = 8
const dispatchLimit = 12
const toolLimit = 30

type input struct{ File, Hash string }
type recipe struct{ Old, New, Reason string }

func lesson(goal string) recipe {
	switch goal {
	case "frame-index":
		return recipe{"ms / 1000 * 25", "ms * 25 / 1000", "For small nonnegative millisecond values at 25 fps, dividing first drops the fractional second. Check overflow and units."}
	case clip:
		return recipe{"t <= end", "t < end", "For half-open clips, the end belongs to the next clip. Confirm the interval convention."}
	case overlap:
		return recipe{"a <= d && c <= b", "a < d && c < b", "For nonempty half-open intervals, touching endpoints do not overlap."}
	}
	return recipe{}
}

type loopState struct {
	Goal                    string
	Inputs                  []input
	Lines                   []int
	Selection               int
	Calls, Tools, Abandoned int
	Pending                 string
	Trace                   []string
}

// Each event has one operation. No model text or raw source in the trace.
type step struct {
	Goal    string  `json:",omitempty"`
	Inputs  []input `json:",omitempty"`
	Request string  `json:",omitempty"`
	Tool    string  `json:",omitempty"`
	Lines   []int   `json:",omitempty"`
	Choice  int     `json:",omitempty"`
}

func validInputs(files []input) bool {
	if len(files) == 0 || len(files) > maxSources {
		return false
	}
	for i, f := range files {
		if !validPath(f.File) || !hexID(f.Hash, 64) {
			return false
		}
		for _, g := range files[:i] {
			if strings.EqualFold(g.File, f.File) {
				return false
			}
		}
	}
	return true
}
func beginLoop(s *store, goal string, files []string) (state, error) {
	if s.version != schema {
		return state{}, errors.New("use init in a separate fresh workspace for offline tasks")
	}
	if len(files) == 0 || len(files) > maxSources || lesson(goal).Old == "" {
		return state{}, errors.New("choose frame-index, clip-boundary or overlap and 1 to 8 Go files")
	}
	unlock, e := s.acquire()
	if e != nil {
		return state{}, e
	}
	defer unlock()
	st := &step{Goal: goal}
	for _, name := range files {
		b, e := source(s.root, Plan{Check: syntax, File: name})
		if e != nil {
			return state{}, e
		}
		st.Inputs = append(st.Inputs, input{name, digest(b)})
	}
	return s.append(nonce(), "", event{Kind: "start", Step: st})
}
func (l *loopState) check(root *os.Root) error {
	if l == nil {
		return nil
	}
	for _, f := range l.Inputs {
		b, e := source(root, Plan{Check: syntax, File: f.File})
		if e != nil || digest(b) != f.Hash {
			return errors.New("approved input changed or unavailable; inspect and start a fresh task")
		}
	}
	return nil
}

// Execution is restricted to one allowlisted action in each phase.
var allowed = map[string]string{"opening": "list_files", "listed": "search_text", "found": "ask_user", "chosen": "read_file", "read": "propose_edit"}

func (s state) cost() int {
	if s.Phase == "listed" {
		return len(s.Loop.Inputs)
	}
	return 1
}
func (s state) affordable() bool {
	return s.Loop.Calls < dispatchLimit && s.Loop.Tools+s.cost() <= toolLimit && s.Seq < maxEvents-16
}

func (s *state) advance(e event, project string) error {
	d := e.Step
	if e.Epoch != s.Epoch || e.Proof != nil {
		return invalid
	}
	if e.Kind == "start" {
		if s.Seq != 0 || e.Plan != nil || lesson(d.Goal).Old == "" || !validInputs(d.Inputs) || d.Request != "" || d.Tool != "" || d.Lines != nil || d.Choice != 0 {
			return invalid
		}
		s.Loop = &loopState{Goal: d.Goal, Inputs: d.Inputs}
		s.Phase = "opening"
		return nil
	}
	l := s.Loop
	if l == nil || s.Plan.Run != "" || d.Goal != "" || d.Inputs != nil {
		return invalid
	}
	if e.Kind != "result" && (e.Plan != nil || d.Tool != "" || d.Lines != nil) {
		return invalid
	}
	if e.Kind != "answer" && d.Choice != 0 {
		return invalid
	}
	if s.Paused && e.Kind != "resolve" {
		return stale
	}
	switch e.Kind {
	case "dispatch":
		if allowed[s.Phase] == "" || l.Pending != "" || !hexID(d.Request, 32) || !s.affordable() {
			return stale
		}
		l.Calls++
		l.Tools += s.cost()
		l.Pending = d.Request
	case "resolve":
		if d.Request != l.Pending || (!s.Paused && l.Pending == "") {
			return invalid
		}
		if l.Pending != "" {
			l.Abandoned++
			l.Pending = ""
		}
		s.Paused = false
	case "answer":
		if s.Phase != "asking" || d.Request != "" || l.Pending != "" || d.Choice < 0 || d.Choice > len(l.Lines) {
			return invalid
		}
		if d.Choice == 0 {
			s.Phase = "reported"
			return nil
		}
		if l.Lines[d.Choice-1] <= 0 {
			return errors.New("choose a unique match or explain")
		}
		l.Selection = d.Choice
		s.Phase = "chosen"
	case "result":
		if l.Pending == "" || l.Pending != d.Request || d.Tool == "" || allowed[s.Phase] != d.Tool {
			return stale
		}
		if (d.Tool == "propose_edit") != (e.Plan != nil) || (d.Tool == "search_text") != (d.Lines != nil) {
			return invalid
		}
		switch d.Tool {
		case "list_files":
			s.Phase = "listed"
		case "search_text":
			if len(d.Lines) != len(l.Inputs) {
				return invalid
			}
			s.Phase = "reported"
			for _, n := range d.Lines {
				if n < -1 || n > maxBytes {
					return invalid
				}
				if n > 0 {
					s.Phase = "found"
				}
			}
			l.Lines = d.Lines
		case "ask_user":
			s.Phase = "asking"
		case "read_file":
			s.Phase = "read"
		case "propose_edit":
			f := l.Inputs[l.Selection-1]
			fix := lesson(l.Goal)
			p := e.Plan
			if p.Check != syntax || !p.valid(project, s.ID) || p.File != f.File || p.Before != f.Hash || p.Old != fix.Old || p.New != fix.New {
				return invalid
			}
			s.Phase = "ready"
			s.Plan = *p
		default:
			return invalid
		}
		l.Pending = ""
		l.Trace = append(l.Trace, d.Tool)
	default:
		return invalid
	}
	return nil
}

// Require a unique expression in code. A match in a comment or string is not a target.
func locate(b []byte, old string) (int, error) {
	fs := token.NewFileSet()
	f, err := parser.ParseFile(fs, "input.go", b, parser.SkipObjectResolution)
	if err != nil {
		return 0, errors.New("cannot parse selected source")
	}
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		x, ok := node.(*ast.BinaryExpr)
		if !ok {
			return true
		}
		a, z := fs.PositionFor(x.Pos(), false), fs.PositionFor(x.End(), false)
		if string(b[a.Offset:z.Offset]) == old {
			if bytes.Count(b, []byte(old)) == 1 {
				n = a.Line
			} else {
				n = -1
			}
		}
		return true
	})
	return n, nil
}
func answer(s *store, id, head, text string) (state, error) {
	v, e := s.get(id)
	if e != nil {
		return v, e
	}
	if v.Head != head || v.Phase != "asking" {
		return v, stale
	}
	if e = v.Loop.check(s.root); e != nil {
		return v, e
	}
	choice := 0
	if text != "explain" {
		choice, e = strconv.Atoi(text)
		if e != nil || choice < 1 || strconv.Itoa(choice) != text {
			return v, invalid
		}
	}
	return s.append(id, head, event{Kind: "answer", Step: &step{Choice: choice}})
}
func resolve(s *store, id, head string) error {
	release, e := s.acquire()
	if e != nil {
		return e
	}
	defer release()
	v, e := s.get(id)
	if e != nil {
		return e
	}
	if v.Head != head || v.Loop == nil {
		return stale
	}
	_, e = s.append(id, head, event{Kind: "resolve", Step: &step{Request: v.Loop.Pending}})
	return e
}
func (l *loopState) inspect(root *os.Root, v state) (observation, error) {
	o := observation{Task: v, Original: "unchanged", Candidate: "absent", Verification: "not verified"}
	if e := l.check(root); e != nil {
		o.Original = "changed or unavailable"
		o.Next = "inspect changed input"
		return o, e
	}
	key := v.ID + " " + v.Head
	switch {
	case v.Cancelled:
		o.Next = "cancelled"
	case l.Pending != "" || v.Paused:
		o.Next = "after stopping, discard outstanding action and clear pause: resolve " + key
	case v.Phase == "reported":
		o.Next = "inspection only; no candidate requested or no unique target"
	case v.Phase == "asking":
		o.Next = "choose a 1-based input with a positive line or explain: answer " + key + " NUMBER|explain"
	case !v.affordable():
		o.Next = "budget reached; inspect or cancel"
	default:
		o.Next = "run " + key
	}
	return o, nil
}
