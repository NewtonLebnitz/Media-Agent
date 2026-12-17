//go:build linux

package main

import (
	"errors"
	"strconv"
)

// A batch has its own bounded chain in the version 2 ledger. No schema change
// or historical rewrite. A task can name it only in its initial public event.
type budgetEvent struct {
	Open    limits
	Hold    charge
	Request string
	Use     receipt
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
			if *d != (budgetEvent{Request: d.Request, Use: d.Use}) {
				return invalid
			}
			if err := s.Budget.record(d.Request, d.Use); err != nil {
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
	return emit(map[string]any{"Batch": v.ID, "Head": v.Head, "Ledger": v.Budget, "Remaining": v.Budget.Left(), "Scope": "one workspace batch; unknown requests retain the full output reservation"})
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
func (s *store) settle(batch, request string, u receipt) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	b, err := s.replay(tx, batch)
	if err != nil || b.Budget == nil {
		return invalid
	}
	_, err = s.appendTx(tx, batch, b.Head, event{Kind: "batch-usage", Budget: &budgetEvent{Request: request, Use: u}})
	if err != nil {
		return err
	}
	return tx.Commit()
}
