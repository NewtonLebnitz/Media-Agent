//go:build linux

package main

import (
	"strings"
	"testing"
)

func TestAdmissionDetails(t *testing.T) {
	b := allowance{Limit: limits{2, maxBody, maxOutput}, KnownOutput: 43, Requests: []charge{{}}}
	a := b.check(maxBody)
	expect(t, len(a.Reasons) == 1 && a.Reasons[0] == "output-tokens" && a.Shortfall.OutputTokens == 43 && a.Available.OutputTokens == 469 && !b.permits(maxBody))
	b.KnownOutput = 0
	expect(t, b.permits(maxBody))
	b.Closed = true
	b.BodyBytes = 1
	b.KnownOutput = 1
	expect(t, len(b.check(maxBody).Reasons) == 3)
}
func TestReceiptAgainstHistory(t *testing.T) {
	s := env(t)
	v, _ := pair(t, s, testBudget(t, s))
	v, c, e := s.reserveModel(v, []byte("fixed"))
	must(t, e)
	rows, _, e := s.accounting(v)
	must(t, e)
	expect(t, len(rows) == 1 && rows[0].Metering == "unknown-hold-retained")
	u := receipt{InputTokens: 320, OutputTokens: 43, ResponseHash: digest([]byte("receipt"))}
	must(t, s.settle(v.BatchID, c.Request, u, "invalid-response", 1))
	rows, b, e := s.accounting(v)
	must(t, e)
	expect(t, rows[0].Metering == "known" && rows[0].Action == "not-adopted" && b.Unknown == 0)
	v, e = s.append(v.ID, v.Head, event{Kind: "discard", Research: &investigationEvent{Request: c.Request}})
	must(t, e)
	rows, b, e = s.accounting(v)
	must(t, e)
	expect(t, rows[0].Action == "discarded" && rows[0].InputTokens == 320 && v.Research.Unknown == 1)
	tx, e := s.db.Begin()
	must(t, e)
	defer tx.Rollback()
	b.Requests[0].BodyHash = digest([]byte("mismatch"))
	_, e = matchRequests(tx, v, state{Budget: b, ID: v.BatchID})
	expect(t, e == errAssociation)
}
func TestExhaustedQuestion(t *testing.T) {
	s := env(t)
	v := localFiles(t, s, 1)
	v.Phase = "clarifying"
	v.Research.Calls = dispatchLimit
	o, e := observe(s.root, v)
	must(t, e)
	expect(t, strings.Contains(o.Next, "no continuation"))
	_, r := pair(t, s, "")
	o, e = observe(s.root, r)
	must(t, e)
	expect(t, strings.Contains(o.Next, "preview-only"))
}
