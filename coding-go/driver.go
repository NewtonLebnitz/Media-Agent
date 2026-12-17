//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Only metadata about this task crosses the offline adapter boundary.
// The host owns the input paths, text, recipe, selected range and approvals.
type turnRequest struct {
	Project, Task, Head, Request, Goal, Phase string
	Matches                                   []int
	Selection                                 int
}
type action struct{ Project, Task, Head, Request, Tool string }
type turnProvider interface {
	Next(context.Context, turnRequest) ([]byte, error)
}
type scripted struct{}

func (scripted) Next(ctx context.Context, r turnRequest) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tool := allowed[r.Phase]
	if tool == "" {
		return nil, invalid
	}
	return json.Marshal(action{r.Project, r.Task, r.Head, r.Request, tool})
}
func parseAction(data []byte, r turnRequest) (string, error) {
	var a action
	if len(data) > 2048 || strict(data, &a) != nil || a.Tool == "" ||
		a != (action{r.Project, r.Task, r.Head, r.Request, allowed[r.Phase]}) {
		return "", errors.New("refused incomplete, unexpected or stale offline action")
	}
	return a.Tool, nil
}

func execute(ctx context.Context, s *store, v state, tool string) (event, error) {
	l := v.Loop
	d := &step{Tool: tool, Request: l.Pending}
	result := event{Kind: "result", Step: d}
	fix := lesson(l.Goal)
	switch tool {
	case "list_files":
		if !validInputs(l.Inputs) {
			return result, invalid
		}
	case "search_text", "read_file":
		for i, f := range l.Inputs {
			if tool == "read_file" && i+1 != l.Selection {
				continue
			}
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			b, e := readFile(s.root, f.File)
			if e != nil || digest(b) != f.Hash {
				return result, stale
			}
			n, e := locate(b, fix.Old)
			if e != nil {
				return result, e
			}
			if tool == "search_text" {
				d.Lines = append(d.Lines, n)
			} else if n <= 0 || n != l.Lines[i] {
				return result, stale
			}
		}
	case "ask_user":
		// Persist the question before leaving the loop.
	case "propose_edit":
		f := l.Inputs[l.Selection-1]
		p, e := prepareFor(ctx, s.root, s.project, v.ID, f.File, syntax, exact{fix.Old, fix.New})
		if e != nil {
			return result, e
		}
		if p.Before != f.Hash {
			return result, stale
		}
		result.Plan = &p
	default:
		return result, invalid
	}
	return result, nil
}

func oneTurn(ctx context.Context, s *store, v state, p turnProvider) (state, error) {
	// A crash after dispatch leaves an outstanding ID. Never infer a free retry.
	if e := v.Loop.check(s.root); e != nil {
		return v, e
	}
	if e := ctx.Err(); e != nil {
		return v, e
	}
	v, e := s.append(v.ID, v.Head, event{Kind: "dispatch", Step: &step{Request: nonce()}})
	if e != nil {
		return v, e
	}
	r := newRunner(s)
	if e = r.guard(ctx, v); e != nil {
		return v, e
	}
	req := turnRequest{s.project, v.ID, v.Head, v.Loop.Pending, v.Loop.Goal, v.Phase, append([]int(nil), v.Loop.Lines...), v.Loop.Selection}
	var data []byte
	e = r.watch(ctx, v, func(work context.Context) error {
		var err error
		data, err = p.Next(work, req)
		if err != nil {
			return errors.New("offline response unavailable; check status before resolving")
		}
		return work.Err()
	})
	if e != nil {
		return v, e
	}
	tool, e := parseAction(data, req)
	if e != nil {
		return v, e
	}
	if e = r.guard(ctx, v); e != nil {
		return v, e
	}
	if e = v.Loop.check(s.root); e != nil {
		return v, e
	}
	result, e := execute(ctx, s, v, tool)
	if e != nil {
		return v, e
	}
	if e = v.Loop.check(s.root); e != nil {
		return v, e
	}
	if e = r.guard(ctx, v); e != nil {
		return v, e
	}
	return s.append(v.ID, v.Head, result)
}
func drive(ctx context.Context, s *store, id, head string, p turnProvider) error {
	unlock, e := s.acquire()
	if e != nil {
		return e
	}
	defer unlock()
	v, e := s.get(id)
	if e != nil {
		return e
	}
	if v.Head != head || v.Loop == nil || v.Cancelled || v.Paused || allowed[v.Phase] == "" || v.Loop.Pending != "" {
		return stale
	}
	for allowed[v.Phase] != "" {
		if !v.affordable() {
			return errors.New("task budget exhausted")
		}
		turn, stop := context.WithTimeout(ctx, 20*time.Second)
		v, e = oneTurn(turn, s, v, p)
		stop()
		if e != nil {
			return e
		}
	}
	return nil
}
