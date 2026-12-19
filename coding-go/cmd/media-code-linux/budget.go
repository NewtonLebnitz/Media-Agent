//go:build linux

package main

import "errors"

// The host knows exact body bytes in advance. Actual prompt tokens are
// reported separately. Neither number is a monetary spending limit.
type limits struct{ Calls, BodyBytes, OutputTokens int }

func (l limits) valid() bool {
	return l.Calls >= 1 && l.Calls <= 64 && l.BodyBytes >= 1 && l.BodyBytes <= 64*maxBody && l.OutputTokens >= maxOutput && l.OutputTokens <= 64*maxOutput
}

type charge struct {
	Task, Request, Kind, BodyHash string
	Bytes                         int
	Usage                         receipt
	Stage                         string `json:",omitempty"`
	Millis                        int    `json:",omitempty"`
}
type allowance struct {
	Limit                                       limits
	Requests                                    []charge
	Unknown, KnownInput, KnownOutput, BodyBytes int
	Closed                                      bool
}

var errMeter = errors.New("invalid reservation or usage receipt")
var errBudget = errors.New("batch missing, closed or insufficient; no request sent")

func (b allowance) Left() limits {
	return limits{b.Limit.Calls - len(b.Requests), b.Limit.BodyBytes - b.BodyBytes, b.Limit.OutputTokens - b.KnownOutput - b.Unknown*maxOutput}
}

type allowanceCheck struct {
	Reasons                        []string
	Required, Available, Shortfall limits
}

func (b allowance) check(n int) allowanceCheck {
	a := allowanceCheck{Required: limits{1, n, maxOutput}, Available: b.Left()}
	if !b.Limit.valid() {
		a.Reasons = append(a.Reasons, "invalid-batch")
	}
	if b.Closed {
		a.Reasons = append(a.Reasons, "batch-closed")
	}
	if n <= 0 || n > maxBody {
		a.Reasons = append(a.Reasons, "request-size")
	}
	short := func(reason string, need, have int) int {
		if have >= need {
			return 0
		}
		a.Reasons = append(a.Reasons, reason)
		return need - have
	}
	a.Shortfall = limits{short("calls", 1, a.Available.Calls), short("body-bytes", n, a.Available.BodyBytes), short("output-tokens", maxOutput, a.Available.OutputTokens)}
	return a
}

func (b allowance) permits(n int) bool { return len(b.check(n).Reasons) == 0 }
func (b *allowance) hold(c charge) error {
	if !b.permits(c.Bytes) {
		return errBudget
	}
	if !hexID(c.Task, 32) || !hexID(c.Request, 32) || !hexID(c.BodyHash, 64) || c.Usage != (receipt{}) || c.Stage != "" || c.Millis != 0 || c.Kind != "investigate" && c.Kind != "repair" {
		return errMeter
	}
	for _, q := range b.Requests {
		if q.Request == c.Request {
			return errMeter
		}
	}
	b.Requests = append(b.Requests, c)
	b.BodyBytes += c.Bytes
	b.Unknown++
	return nil
}

// Only a metered response can release unused output capacity. Missing or
// duplicate receipts leave the full hold in place, even after cancellation.
func (b *allowance) record(request string, u receipt) error {
	if !u.valid() {
		return errMeter
	}
	pos := -1
	for n, q := range b.Requests {
		if q.Usage.ResponseHash == u.ResponseHash {
			return errMeter
		}
		if q.Request == request && q.Usage == (receipt{}) {
			pos = n
		}
	}
	if pos < 0 {
		return errMeter
	}
	b.Requests[pos].Usage = u
	b.Unknown--
	b.KnownInput += u.InputTokens
	b.KnownOutput += u.OutputTokens
	return nil
}
