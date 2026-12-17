//go:build linux

package main

import (
	"database/sql"
	"errors"
)

var errAssociation = errors.New("cannot verify task and batch association; keep the original records and do not resend")

type requestState struct {
	Request, Metering, Action string
	InputTokens, OutputTokens int
}

// The caller replays both chains in one snapshot. Inspect reserve events too:
// a discard clears the current request ID but cannot erase its cost.
func matchRequests(tx *sql.Tx, v, b state) ([]requestState, error) {
	if b.Budget == nil || v.BatchID != b.ID {
		return nil, errAssociation
	}
	byID := map[string]charge{}
	for _, c := range b.Budget.Requests {
		if c.Task == v.ID {
			byID[c.Request] = c
		}
	}
	rows, err := tx.Query("SELECT body FROM events WHERE run=? ORDER BY seq", v.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	var result []requestState
	for rows.Next() {
		var raw []byte
		var e event
		if rows.Scan(&raw) != nil || strict(raw, &e) != nil {
			return nil, errAssociation
		}
		var id, hash, kind string
		switch e.Kind {
		case "reserve":
			id, hash, kind = e.Research.Request, e.Research.Hash, "investigate"
		case "reserve-repair":
			id, hash, kind = e.Repair.Request, e.Repair.Hash, "repair"
		case "observation", "grade", "discard":
			if len(result) == 0 {
				continue
			}
			p := &result[len(result)-1]
			if e.Kind == "discard" {
				if e.Research.Request != "" {
					p.Action = "discarded"
				}
				continue
			}
			var usage receipt
			if e.Kind == "observation" {
				usage = e.Research.Finding.Usage
			} else {
				usage = e.Repair.Result.Usage
			}
			if usage != byID[p.Request].Usage || !usage.valid() {
				return nil, errAssociation
			}
			p.Action = "recorded"
			continue
		default:
			continue
		}
		c, ok := byID[id]
		if !ok || seen[id] || c.BodyHash != hash || c.Kind != kind {
			return nil, errAssociation
		}
		seen[id] = true
		p := requestState{Request: id, Metering: "unknown-hold-retained", Action: "not-adopted"}
		if c.Usage.valid() {
			p.Metering = "known"
			p.InputTokens = c.Usage.InputTokens
			p.OutputTokens = c.Usage.OutputTokens
		}
		result = append(result, p)
	}
	if rows.Err() != nil || len(result) != len(byID) {
		return nil, errAssociation
	}
	return result, nil
}

func (s *store) accounting(v state) ([]requestState, *allowance, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	now, err := s.replay(tx, v.ID)
	if err != nil || now.Head != v.Head {
		return nil, nil, stale
	}
	b, err := s.replay(tx, v.BatchID)
	if err != nil {
		return nil, nil, errAssociation
	}
	out, err := matchRequests(tx, now, b)
	return out, b.Budget, err
}
