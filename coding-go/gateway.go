//go:build linux

package main

import (
	"context"
	"errors"
	"os"
	"time"
)

// Business rules and parser selection belong to the host. The provider
// only formats a request and exchanges one bounded response.
type liveProvider interface {
	prepare(inquiry) ([]byte, error)
	ready() bool
	exchangeWith(context.Context, []byte, func([]byte, bool) (decision, error)) (decision, error)
}

func (p deepSeek) ready() bool { return keyOK(p.key) }
func privateProvider(ctx context.Context) (deepSeek, error) {
	stat, e := os.Stdin.Stat()
	if e != nil || stat.Mode()&os.ModeNamedPipe == 0 {
		return deepSeek{}, errors.New("send requires a private credential pipe")
	}
	key, e := readPrompt(ctx, 258)
	if e != nil || !keyOK(key) {
		return deepSeek{}, errors.New("missing or invalid process credential")
	}
	return deepSeek{key: key}, nil
}

// A digest for the whole grant, separate from the portable request-body hash.
// Identical prompts in another task or batch require their own approval.
func approvalFor(v state, body []byte) string {
	if !hexID(v.BatchID, 32) {
		return ""
	}
	return digest([]byte("public-v1/" + endpoint + "/" + flash + "/" + v.BatchID + "/" + v.ID + "/" + v.Head + "/" + digest(body)))
}
func previewCall(s *store, v state, body []byte, taskLeft int) error {
	out := map[string]any{"Endpoint": endpoint, "Model": flash, "Bytes": len(body), "SHA256": digest(body), "Body": string(body), "TaskCallsRemaining": taskLeft, "MaxOutputTokens": maxOutput, "Batch": v.BatchID, "Mode": "preview-only", "CallsRemaining": 0}
	if v.BatchID != "" {
		_, b, err := s.accounting(v)
		if err != nil {
			return err
		}
		left := b.Left()
		out["Remaining"] = left
		out["Mode"] = "public"
		check := b.check(len(body))
		out["Admission"] = check
		if len(check.Reasons) == 0 {
			out["Approval"] = approvalFor(v, body)
			out["CallsRemaining"] = min(taskLeft, left.Calls)
		} else {
			out["Blocked"] = "batch closed or insufficient"
			out["Next"] = "Review Admission and the current batch. No request sent."
		}
	}
	return emit(out)
}

func exchangeStage(err error, u receipt) string {
	if err == nil && u.valid() {
		return "decoded"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var cause *providerFailure
	if errors.As(err, &cause) {
		switch cause.Stage {
		case "connection", "timeout", "http", "cancelled":
			return cause.Stage
		}
	}
	return "invalid-response"
}

// The adapter does not receive a file handle, ledger, approval or task ID.
// Only this host path may spend a workspace request.
func modelTurn(ctx context.Context, s *store, v state, p liveProvider, approval string) (state, decision, error) {
	if p == nil || !p.ready() || v.BatchID == "" {
		return v, decision{}, errBudget
	}
	var body []byte
	var err error
	decode := parseResponse
	switch {
	case v.Research != nil && v.Research.PublicTrial:
		body, err = packet(s, v, p)
	case v.Repair != nil && v.Repair.Public:
		body, err = repairPacket(v)
		decode = repairResponse
	default:
		return v, decision{}, stale
	}
	if err != nil {
		return v, decision{}, err
	}
	if approval == "" || approval != approvalFor(v, body) {
		return v, decision{}, errors.New("preview and approve this task and exact public request first")
	}
	if err = ctx.Err(); err != nil {
		return v, decision{}, err
	}
	v, c, err := s.reserveModel(v, body)
	if err != nil {
		return v, decision{}, err
	}
	run := newRunner(s)
	if err = run.guard(ctx, v); err != nil {
		return v, decision{}, err
	}
	b, err := s.get(v.BatchID)
	if err != nil || b.Budget == nil || b.Budget.Closed {
		return v, decision{}, stale
	}
	work, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	started := time.Now()
	var d decision
	err = run.watch(work, v, func(call context.Context) error {
		var e error
		d, e = p.exchangeWith(call, body, decode)
		if e != nil {
			return e
		}
		return call.Err()
	})
	u := d.Usage
	var failure *providerFailure
	if errors.As(err, &failure) {
		u = failure.Tokens
	}
	stage := exchangeStage(err, u)
	if e := s.settle(v.BatchID, c.Request, u, stage, int(time.Since(started).Milliseconds())); e != nil {
		return v, decision{}, errors.New("unconfirmed or duplicate usage; reservation retained")
	}
	if err != nil || !u.valid() {
		return v, decision{}, errProvider
	}
	if e := run.guard(ctx, v); e != nil {
		return v, decision{}, e
	}
	return v, d, nil
}
