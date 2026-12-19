//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

type surveyStatus struct {
	ID, Head, Mode, Phase, Reason        string
	Steps, Files, Excluded, Idle, Millis int
	Spent                                scanCost
	Pending                              *pendingScan `json:",omitempty"`
	Receipts                             []stepReceipt
	NetworkRequests                      int
}

func (v survey) status() surveyStatus {
	return surveyStatus{ID: v.ID, Head: v.Head, Mode: v.Mode, Phase: v.Phase, Reason: v.Reason, Steps: v.Steps, Files: v.Files, Excluded: v.Excluded, Idle: v.Idle, Millis: v.Millis, Spent: v.Spent, Pending: v.Pending, Receipts: v.Receipts}
}

type excerpt struct {
	Evidence proof
	Lines    []string
}
type inspection struct {
	Status                 surveyStatus
	Goal, Question, Answer string
	LocalNotes             []string
	Evidence               []excerpt
	Scope                  string
	BehaviorVerified       bool
}

func (s *store) inspectSurvey(ctx context.Context, v survey) (inspection, error) {
	result := inspection{Status: v.status(), Goal: v.Goal, Question: v.Question, Answer: v.Answer, LocalNotes: v.Notes, Scope: "Filtered working tree at review time. Read excerpts only. No execution, unique resolution or exhaustive search claimed."}
	ctx, stop := context.WithTimeout(ctx, scanMS*time.Millisecond)
	defer stop()
	scope, e := s.discover(ctx, v, 256)
	if e != nil {
		return inspection{}, errReview
	}
	defer scope.Close()
	for _, r := range v.Receipts {
		ref := r.Page.Evidence
		if ref == nil {
			continue
		}
		if e = ctx.Err(); e != nil {
			return inspection{}, e
		}
		data, e := scope.Read(ref.File)
		if e != nil || digest(data) != ref.Hash {
			return inspection{}, errReview
		}
		lines := linesOf(data)
		if ref.First < 1 || ref.Last < ref.First || ref.Last > len(lines) || ref.Last-ref.First >= 24 {
			return inspection{}, invalid
		}
		result.Evidence = append(result.Evidence, excerpt{*ref, lines[ref.First-1 : ref.Last]})
	}
	if _, e = s.freshSurvey(v.ID, v.Head); e != nil {
		return inspection{}, e
	}
	return result, nil
}
func exploreCLI(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errExplore
	}
	op := args[0]
	args = args[1:]
	count, ok := map[string]int{"init": 0, "start": 2, "step": 3, "run": 2, "status": 1, "review": 1, "pause": 2, "cancel": 2, "resume": 2, "ask": 2, "answer": 2, "revise": 2, "finish": 2}[op]
	if !ok || count != len(args) {
		return errExplore
	}
	root, e := os.OpenRoot(".")
	if e != nil {
		return errExplore
	}
	defer root.Close()
	if op == "init" {
		return initializeVersion(root, exploreSchema)
	}
	s, e := openVersion(root, op != "status" && op != "review", true)
	if e != nil {
		return e
	}
	defer s.close()
	if op == "start" {
		base, e := filepath.Abs(args[0])
		if e != nil {
			return errExplore
		}
		goal, e := readPrompt(ctx, 1026)
		if e != nil {
			return e
		}
		v, e := s.startSurvey(ctx, base, args[1], goal)
		if e != nil {
			return e
		}
		return emit(v.status())
	}
	v, e := s.loadSurvey(args[0])
	if e != nil {
		return e
	}
	switch op {
	case "status":
		return emit(v.status())
	case "review":
		result, e := s.inspectSurvey(ctx, v)
		if e != nil {
			return e
		}
		return emit(result)
	case "step":
		raw, e := readPrompt(ctx, 4098)
		if e != nil {
			return e
		}
		a, e := parseInquiry(raw)
		if e != nil {
			return e
		}
		v, p, e := s.surveyStep(ctx, v.ID, args[1], args[2], a, false)
		if e != nil {
			return e
		}
		return emit(map[string]any{"Status": v.status(), "Page": p})
	}
	if v.Head != args[1] {
		return stale
	}
	if op == "run" {
		v, e = s.trace(ctx, v)
	} else {
		var value string
		if op == "revise" || op == "ask" || op == "answer" || op == "finish" {
			value, e = readPrompt(ctx, 1026)
			if e != nil {
				return e
			}
		}
		if op == "finish" || op == "resume" {
			if _, err := s.inspectSurvey(ctx, v); err != nil {
				return err
			}
		}
		v, e = s.surveyControl(v, op, value)
	}
	if e != nil {
		return e
	}
	return emit(v.status())
}
