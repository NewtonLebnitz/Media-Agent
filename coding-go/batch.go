//go:build linux

package main

import (
	"errors"
	"fmt"
	"strconv"
)

// A batch has its own bounded chain in the version 2 ledger. No schema change
// or historical rewrite. A task can name it only in its initial public event.
type budgetEvent struct {
	Open    limits
	Hold    charge
	Request string
	Use     receipt
	Stage   string `json:",omitempty"`
	Millis  int    `json:",omitempty"`
}

func (s *state) budgetTransition(e event) error {
	d := e.Budget
	if d == nil || s.Seq >= maxEvents || e != (event{Kind: e.Kind, Budget: d}) {
		return invalid
	}
	if e.Kind == "batch-open" {
		if s.Seq != 0 || !d.Open.valid() || *d != (budgetEvent{Open: d.Open}) {
			return invalid
		}
		s.Budget = &allowance{Limit: d.Open}
		s.Phase = "batch"
	} else {
		if s.Budget == nil {
			return invalid
		}
		switch e.Kind {
		case "batch-hold":
			if *d != (budgetEvent{Hold: d.Hold}) || d.Hold.Task == s.ID {
				return invalid
			}
			if err := s.Budget.hold(d.Hold); err != nil {
				return err
			}
		case "batch-usage":
			if *d != (budgetEvent{Request: d.Request, Use: d.Use, Stage: d.Stage, Millis: d.Millis}) || d.Millis < 0 || d.Millis > 300000 {
				return invalid
			}
			if err := s.Budget.complete(d.Request, d.Use, d.Stage, d.Millis); err != nil {
				return err
			}
		case "batch-close":
			if *d != (budgetEvent{}) || s.Budget.Closed {
				return invalid
			}
			s.Budget.Closed = true
			s.Phase = "batch-closed"
		default:
			return invalid
		}
	}
	s.Seq++
	return nil
}

// Stage describes the transport or parser, before any tool or edit is
// authorized. Neither raw provider errors nor model text belong in a batch.
func (b *allowance) complete(request string, u receipt, stage string, millis int) error {
	switch stage {
	case "decoded":
		if !u.valid() {
			return invalid
		}
	case "connection", "timeout", "http", "cancelled", "invalid-response":
	default:
		return invalid
	}
	for n, c := range b.Requests {
		if c.Request != request {
			continue
		}
		if c.Stage != "" || c.Usage != (receipt{}) {
			return invalid
		}
		if u != (receipt{}) {
			if err := b.record(request, u); err != nil {
				return err
			}
		}
		b.Requests[n].Stage = stage
		b.Requests[n].Millis = millis
		return nil
	}
	return invalid
}

func openBatch(s *store, l limits) (state, error) {
	if !l.valid() {
		return state{}, errBudget
	}
	return s.append(nonce(), "", event{Kind: "batch-open", Budget: &budgetEvent{Open: l}})
}

func batchCLI(s *store, cmd string, args []string) error {
	var v state
	var err error
	switch cmd {
	case "batch-open":
		var n [3]int
		for k, x := range args {
			v, e := strconv.Atoi(x)
			if e != nil || v <= 0 || strconv.Itoa(v) != x {
				return errBudget
			}
			n[k] = v
		}
		v, err = openBatch(s, limits{n[0], n[1], n[2]})
	case "batch-close":
		v, err = s.append(args[0], args[1], event{Kind: "batch-close", Budget: &budgetEvent{}})
	case "batch":
		v, err = s.get(args[0])
	default:
		return invalid
	}
	if err != nil {
		return err
	}
	return batchReport(v)
}
func batchReport(v state) error {
	if v.Budget == nil {
		return errors.New("expected a batch ID")
	}
	return emit(map[string]any{"Batch": v.ID, "Head": v.Head, "Ledger": v.Budget, "Model": flash, "Endpoint": endpoint, "Remaining": v.Budget.Left(), "Scope": "one workspace batch; unknown requests retain the full output reservation"})
}

// Commit both chains or neither. SQLite serializes competing writers. No
// transaction remains open while calling the provider.
func (s *store) reserveModel(v state, body []byte) (state, charge, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return state{}, charge{}, err
	}
	defer tx.Rollback()
	b, err := s.replay(tx, v.BatchID)
	if err != nil || b.Budget == nil {
		return state{}, charge{}, errBudget
	}
	now, err := s.replay(tx, v.ID)
	if err != nil || now.Head != v.Head {
		return state{}, charge{}, stale
	}
	if _, err = matchRequests(tx, now, b); err != nil {
		return state{}, charge{}, err
	}
	if check := b.Budget.check(len(body)); len(check.Reasons) > 0 {
		return state{}, charge{}, fmt.Errorf("%w. Limits %v, required %+v, available %+v, shortfall %+v", errBudget, check.Reasons, check.Required, check.Available, check.Shortfall)
	}
	c := charge{Task: v.ID, Request: nonce(), BodyHash: digest(body), Bytes: len(body)}
	var e event
	switch {
	case v.Research != nil && v.Research.PublicTrial:
		c.Kind = "investigate"
		e = event{Kind: "reserve", Research: &investigationEvent{Request: c.Request, Hash: c.BodyHash}}
	case v.Repair != nil && v.Repair.Public:
		c.Kind = "repair"
		e = event{Kind: "reserve-repair", Repair: &repairEvent{Request: c.Request, Hash: c.BodyHash}}
	default:
		return state{}, charge{}, invalid
	}
	_, err = s.appendTx(tx, b.ID, b.Head, event{Kind: "batch-hold", Budget: &budgetEvent{Hold: c}})
	if err != nil {
		return state{}, charge{}, err
	}
	next, err := s.appendTx(tx, v.ID, v.Head, e)
	if err != nil {
		return state{}, charge{}, err
	}
	if next.BatchID != b.ID {
		return state{}, charge{}, stale
	}
	return next, c, tx.Commit()
}

// Usage is a billing fact even if a response is stale or the chosen tool is
// refused. Closing a batch stops new holds but permits outstanding receipts.
func (s *store) settle(batch, request string, u receipt, stage string, millis int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	b, err := s.replay(tx, batch)
	if err != nil || b.Budget == nil {
		return invalid
	}
	_, err = s.appendTx(tx, batch, b.Head, event{Kind: "batch-usage", Budget: &budgetEvent{Request: request, Use: u, Stage: stage, Millis: millis}})
	if err != nil {
		return err
	}
	return tx.Commit()
}
