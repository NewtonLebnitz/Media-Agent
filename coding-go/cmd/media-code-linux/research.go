//go:build linux

package main

import (
	"errors"
	"os"
)

type investigationEvent struct {
	Start                *investigation `json:",omitempty"`
	Request, Hash, Reply string
	Finding              *finding `json:",omitempty"`
}

func (i *investigation) snapshot(root *os.Root) ([][]byte, error) {
	if i.PublicTrial {
		if !i.allowedTrial() {
			return nil, invalid
		}
		return publicSample(), nil
	}
	var out [][]byte
	for _, f := range i.Inputs {
		b, e := source(root, Plan{File: f.File, Check: syntax})
		if e != nil || digest(b) != f.Hash {
			return nil, errors.New("input changed or unavailable; start a new investigation")
		}
		out = append(out, b)
	}
	return out, nil
}
func (s *state) investigate(e event) error {
	d := e.Research
	if e.Epoch != 0 || e.Step != nil || e.Proof != nil || e.Plan != nil || d == nil {
		return invalid
	}
	if d.Start != nil {
		i := d.Start
		if e.Kind != "investigate" || s.Seq != 0 || d.Finding != nil || d.Request != "" || d.Hash != "" || d.Reply != "" || !plain(i.Goal, 1024) || !validInputs(i.Inputs) ||
			(i.PublicTrial && !i.allowedTrial()) || i.Pending != "" || i.PayloadHash != "" || i.History != nil || i.Calls != 0 || i.Tools != 0 || i.ElapsedMS != 0 || i.Unknown != 0 || i.InputTokens != 0 || i.OutputTokens != 0 {
			return invalid
		}
		s.Research = i
		s.Phase = "investigating"
		return nil
	}
	i := s.Research
	if i == nil || s.Paused && e.Kind != "discard" {
		return stale
	}
	if (d.Finding != nil) != (e.Kind == "observation") || (d.Hash != "") != (e.Kind == "reserve") || (d.Reply != "") != (e.Kind == "clarify") {
		return invalid
	}
	switch e.Kind {
	case "reserve":
		if s.Phase != "investigating" || i.Pending != "" || !hexID(d.Request, 32) || !hexID(d.Hash, 64) || i.Calls >= i.limit() || i.Tools >= toolLimit || s.Seq >= maxEvents-8 {
			return stale
		}
		i.Calls++
		i.Pending = d.Request
		i.PayloadHash = d.Hash
	case "observation":
		if i.Pending == "" || i.Pending != d.Request || s.Phase != "investigating" || !i.accept(*d.Finding) {
			return errAction
		}
		f := *d.Finding
		i.Tools += i.cost(f.Action)
		i.InputTokens += f.Usage.InputTokens
		i.OutputTokens += f.Usage.OutputTokens
		i.ElapsedMS += f.Millis
		i.History = append(i.History, f)
		i.Pending, i.PayloadHash = "", ""
		switch f.Action.Name {
		case "ask_user":
			s.Phase = "clarifying"
		case "finish":
			s.Phase = "reported"
		}
	case "clarify":
		if s.Phase != "clarifying" || d.Request != "" || !plain(d.Reply, 512) || i.PublicTrial && !sampleAnswer(d.Reply) {
			return invalid
		}
		i.History[len(i.History)-1].Answer = d.Reply
		s.Phase = "investigating"
	case "discard":
		if d.Request != i.Pending || (!s.Paused && i.Pending == "") {
			return stale
		}
		if i.Pending != "" {
			i.Unknown++
			i.Pending, i.PayloadHash = "", ""
		}
		s.Paused = false
	default:
		return invalid
	}
	return nil
}

func startInvestigation(s *store, goal string, paths []string, trial bool) (state, error) {
	return startStudy(s, goal, paths, trial, "")
}
func startStudy(s *store, goal string, paths []string, trial bool, batch string) (state, error) {
	unlock, e := s.acquire()
	if e != nil {
		return state{}, e
	}
	defer unlock()
	i := &investigation{Goal: goal, PublicTrial: trial}
	if trial {
		if len(paths) > 0 || goal != trialGoal {
			return state{}, invalid
		}
		i.Inputs = trialInputs()
	} else {
		if len(paths) == 0 || len(paths) > maxSources || !plain(goal, 1024) {
			return state{}, errAction
		}
		for _, name := range paths {
			b, e := source(s.root, Plan{Check: syntax, File: name})
			if e != nil {
				return state{}, e
			}
			i.Inputs = append(i.Inputs, input{name, digest(b)})
		}
	}
	return s.append(nonce(), "", event{Kind: "investigate", BatchID: batch, Research: &investigationEvent{Start: i}})
}

func (i *investigation) inspect(root *os.Root, v state) (observation, error) {
	o := observation{Task: v, Original: "unchanged", Candidate: "absent", Verification: "analysis only"}
	if _, e := i.snapshot(root); e != nil {
		o.Original = "changed or unavailable"
		o.Next = "inspect changed input"
		return o, e
	}
	key := v.ID + " " + v.Head
	switch {
	case v.Cancelled:
		o.Next = "cancelled; an outstanding request may have been billed"
	case i.Pending != "" || v.Paused:
		o.Next = "inspect outstanding request before discard " + key + "; no automatic retry or refund"
	case v.Phase == "reported":
		o.Next = "review " + v.ID
	case i.Calls >= i.limit() || i.Tools >= toolLimit || v.Seq >= maxEvents-8:
		o.Next = "limit reached; review or cancel"
		if v.Phase == "clarifying" {
			o.Next = "question saved; task limit reached, no continuation available; review or cancel"
		}
	case v.Phase == "clarifying":
		o.Next = "review the question, then reply " + key + " via stdin"
	case i.PublicTrial && v.BatchID == "":
		o.Next = "preview-only; no batch attached"
	case i.PublicTrial:
		o.Next = "preview " + key + " before approving one public DeepSeek request"
	default:
		o.Next = "offline only: act " + key + " TOOL with JSON arguments on stdin"
	}
	return o, nil
}

// Ordinary status, including cancellation receipts, must not print dialogue.
func redact(v *state) {
	v.Plan.Old, v.Plan.New = "", ""
	if v.Research == nil {
		return
	}
	i := *v.Research
	i.Goal = ""
	i.History = append([]finding(nil), i.History...)
	for n := range i.History {
		h := &i.History[n]
		h.Answer, h.Action.Text, h.Action.Query = "", "", ""
	}
	v.Research = &i
}
