//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func newRepair(t *testing.T, s *store) state {
	t.Helper()
	must(t, s.root.WriteFile("input.go", publicSample()[1], 0600))
	v, e := beginRepair(bg, s, "deadline", "input.go", false)
	must(t, e)
	return v
}
func repairReady(t *testing.T, s *store) (state, string) {
	t.Helper()
	v := newRepair(t, s)
	v, d, e := proposeRepair(bg, s, v.ID, v.Head, repairMode{automatic: true})
	must(t, e)
	expect(t, v.Phase == "awaiting-review" && d != nil)
	return v, d.Expression
}
func absent(t *testing.T, s *store, v state) {
	t.Helper()
	_, e := s.root.Lstat(output(v.ID))
	expect(t, errors.Is(e, os.ErrNotExist))
}

func TestRepairRecovery(t *testing.T) {
	for _, pt := range []string{"after-grant", "partial", "after-write", "after-sync", "after-check"} {
		t.Run(pt, func(t *testing.T) {
			s := env(t)
			v, expr := repairReady(t, s)
			r := newRunner(s)
			r.hook = func(p string) {
				if p == pt {
					control(t, s, v, "pause")
				}
			}
			expect(t, r.runWith(bg, v.ID, v.Head, false, expr) != nil)
			paused := current(t, s, v.ID)
			expect(t, paused.Paused && paused.Phase != "complete")
			r = newRunner(s)
			switch pt {
			case "after-grant":
				absent(t, s, v)
				expect(t, r.run(bg, v.ID, "", true) != nil)
				expect(t, r.runWith(bg, v.ID, v.Head, false, expr) != nil)
				must(t, r.runWith(bg, v.ID, paused.Head, false, expr))
			case "partial":
				b, e := readFile(s.root, output(v.ID))
				must(t, e)
				expect(t, len(b) > 0 && digest(b) != paused.Plan.After)
				expect(t, r.run(bg, v.ID, "", true) != nil)
				again, e := readFile(s.root, output(v.ID))
				must(t, e)
				expect(t, bytes.Equal(b, again))
				return
			default:
				must(t, r.run(bg, v.ID, "", true))
			}
			o, e := observe(s.root, current(t, s, v.ID))
			must(t, e)
			expect(t, o.BehaviorVerified)
		})
	}
}

func TestRepairEvidenceBinding(t *testing.T) {
	s := env(t)
	v, expr := repairReady(t, s)
	p, e := v.Repair.approvedPlan(bg, s, v, expr)
	must(t, e)
	// An older generic plan or grant must never bypass the repair lifecycle.
	_, e = s.append(v.ID, v.Head, event{Kind: "grant", Epoch: 1})
	expect(t, e != nil)
	p.Run = nonce()
	_, e = s.append(p.Run, "", event{Kind: "plan", Plan: &p})
	expect(t, e != nil)
	for _, change := range []func(*Plan){
		func(p *Plan) { p.Check = checkPrefix + "deadline/" + nonce() },
		func(p *Plan) { p.Project = nonce() }, func(p *Plan) { p.New = "ms+0" },
		func(p *Plan) { p.File = "unrelated.go" }, func(p *Plan) { p.After = digest(nil) },
	} {
		q := p
		q.Run = v.ID
		change(&q)
		_, e = s.append(v.ID, v.Head, event{Kind: "grant", Epoch: 1, Plan: &q, Repair: &repairEvent{}})
		expect(t, e != nil)
	}
	absent(t, s, v)
	expect(t, current(t, s, v.ID).Head == v.Head)
}
func TestRepairWorkflow(t *testing.T) {
	s := env(t)
	v := newRepair(t, s)
	next, d, e := proposeRepair(bg, s, v.ID, v.Head, repairMode{expression: "(ms+999)/1000*1000"})
	must(t, e)
	expect(t, next.Phase == "proposing" && d == nil && next.Repair.Attempts[0].Feedback.Got == 2000)
	absent(t, s, v)
	fixed, d, e := proposeRepair(bg, s, v.ID, next.Head, repairMode{automatic: true})
	must(t, e)
	expect(t, d != nil && d.Expression == "ms" && d.Before == "ms / 1000 * 1000" && len(fixed.Repair.Attempts) == 2)
	r := newRunner(s)
	expect(t, r.run(bg, v.ID, fixed.Head, false) != nil)
	expect(t, r.runWith(bg, v.ID, next.Head, false, d.Expression) != nil)
	expect(t, r.runWith(bg, v.ID, fixed.Head, false, "ms+0") != nil)
	absent(t, s, v)
	must(t, r.runWith(bg, v.ID, fixed.Head, false, d.Expression))
	o, e := observe(s.root, current(t, s, v.ID))
	must(t, e)
	expect(t, o.BehaviorVerified && o.Outcome == "contract-verified" && o.Candidate == "matches" && o.Task.Proof.Checks[1] > 3000)
	b, e := readFile(s.root, output(v.ID))
	must(t, e)
	expect(t, digest(b) == d.After && bytes.Contains(b, []byte("return ms\n")))
	expect(t, r.runWith(bg, v.ID, fixed.Head, false, d.Expression) != nil)
	must(t, s.root.WriteFile(output(v.ID), []byte("changed"), 0600))
	o, e = observe(s.root, current(t, s, v.ID))
	expect(t, e != nil && !o.BehaviorVerified)
	b, e = readFile(s.root, "input.go")
	must(t, e)
	expect(t, bytes.Equal(b, publicSample()[1]))
}
func TestRepairRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, expr, status string
		count              int
	}{
		{"two-errors", "ms/1000", "public-failure", 2},
		{"test-fitting", "ms % 3001", "final-failure", 1},
		{"wrong-type", "ms==1", "rejected", 1},
		{"division-by-zero", "ms/(ms-ms)", "rejected", 1},
		{"injection", "ms;panic(0)", "rejected", 1},
		{"overflow", "ms*25/25", "rejected", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := env(t)
			v := newRepair(t, s)
			for i := 0; i < tc.count; i++ {
				w, d, e := proposeRepair(bg, s, v.ID, v.Head, repairMode{expression: tc.expr})
				must(t, e)
				expect(t, d == nil && w.Repair.Attempts[i].Status == tc.status)
				v = w
			}
			expect(t, v.Phase == "stopped")
			_, _, e := proposeRepair(bg, s, v.ID, v.Head, repairMode{automatic: true})
			expect(t, e != nil)
			expect(t, newRunner(s).runWith(bg, v.ID, v.Head, false, "ms") != nil)
			absent(t, s, v)
		})
	}
}
func TestRepairConflicts(t *testing.T) {
	for _, stage := range []string{"source", "existing", "other-task", "cancel", "pause", "before-create", "after-check", "missing-proof", "control"} {
		t.Run(stage, func(t *testing.T) {
			s := env(t)
			v, expr := repairReady(t, s)
			r := newRunner(s)
			alter := func() { must(t, s.root.WriteFile("input.go", []byte("user edit"), 0600)) }
			switch stage {
			case "source":
				alter()
			case "existing":
				must(t, s.root.WriteFile(output(v.ID), []byte("keep"), 0600))
			case "other-task":
				other, _ := repairReady(t, s)
				v.Head = other.Head
			case "cancel", "pause":
				control(t, s, v, stage)
			case "before-create", "after-check":
				r.hook = func(p string) {
					if p == stage {
						alter()
					}
				}
			case "missing-proof":
				r.check = func(ctx context.Context, k string, b []byte) (Evidence, error) {
					proof, e := checkRepair(ctx, k, b)
					proof.Checks = proof.Checks[:1]
					return proof, e
				}
			case "control":
				r.hook = func(p string) {
					if p == "after-grant" {
						control(t, s, v, "cancel")
					}
				}
			}
			expect(t, r.runWith(bg, v.ID, v.Head, false, expr) != nil)
			o, _ := observe(s.root, current(t, s, v.ID))
			expect(t, !o.BehaviorVerified)
			switch stage {
			case "existing":
				b, e := readFile(s.root, output(v.ID))
				must(t, e)
				expect(t, string(b) == "keep")
			case "after-check", "missing-proof":
				expect(t, o.Candidate == "matches")
			default:
				absent(t, s, v)
			}
		})
	}
}
func TestRepairTrial(t *testing.T) {
	s := env(t)
	local := newRepair(t, s)
	v, e := beginRepairInBatch(bg, s, "deadline", "", true, testBudget(t, s))
	must(t, e)
	_, e = repairPacket(local)
	expect(t, e != nil)
	calls := 0
	provider := &deepSeek{key: testKey, transport: fakeTransport(func(req *http.Request) (*http.Response, error) {
		b, e := io.ReadAll(req.Body)
		if e != nil {
			return nil, e
		}
		calls++
		if bytes.Contains(b, []byte("input.go")) || bytes.Contains(b, []byte("3001")) || bytes.Contains(b, []byte(testKey)) || bytes.Contains(b, []byte("tools")) {
			return nil, errProvider
		}
		if calls == 1 {
			return fakeResponse(200, reportReply(`{"expression":"(ms+999)/1000*1000"}`)), nil
		}
		if !bytes.Contains(b, []byte("public check")) || !bytes.Contains(b, []byte("2000")) {
			return nil, errProvider
		}
		return fakeResponse(200, strings.Replace(reportReply(`{"expression":"ms+0"}`), "response", "second", 1)), nil
	})}
	bad := repairMode{remote: provider, approval: "bad"}
	for _, task := range []state{local, v} {
		_, _, e = proposeRepair(bg, s, task.ID, task.Head, bad)
		expect(t, e != nil)
	}
	_, _, e = proposeRepair(bg, s, v.ID, v.Head, repairMode{automatic: true})
	expect(t, e != nil && calls == 0)
	for i := 1; i <= 2; i++ {
		body, e := repairPacket(v)
		must(t, e)
		old := v
		w, d, e := proposeRepair(bg, s, v.ID, v.Head, repairMode{remote: provider, approval: approvalFor(v, body)})
		must(t, e)
		expect(t, calls == i && len(w.Repair.Attempts) == i && w.Repair.Attempts[i-1].Usage.InputTokens == 320)
		_, _, e = proposeRepair(bg, s, old.ID, old.Head, repairMode{remote: provider, approval: approvalFor(v, body)})
		expect(t, e != nil && calls == i)
		if i == 1 {
			expect(t, d == nil && w.Phase == "proposing")
		} else {
			expect(t, d != nil && d.Expression == "ms+0" && w.Phase == "awaiting-review")
		}
		v = w
	}
	absent(t, s, v)
	must(t, newRunner(s).runWith(bg, v.ID, v.Head, false, "ms+0"))
	o, e := observe(s.root, current(t, s, v.ID))
	must(t, e)
	expect(t, o.BehaviorVerified)
}
func TestRepairControls(t *testing.T) {
	for _, mode := range []string{"cancel", "pause", "lost", "truncated", "duplicate", "extra", "wrong-mode", "old-id"} {
		t.Run(mode, func(t *testing.T) {
			s := env(t)
			v, e := beginRepairInBatch(bg, s, "deadline", "", true, testBudget(t, s))
			must(t, e)
			calls := 0
			p := &deepSeek{key: testKey, transport: fakeTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				switch mode {
				case "cancel", "pause":
					control(t, s, v, mode)
					select {
					case <-req.Context().Done():
					case <-time.After(2 * time.Second):
						return nil, errProvider
					}
				case "lost":
					return nil, errors.New(testKey)
				case "truncated":
					return fakeResponse(200, "{"), nil
				case "duplicate":
					return fakeResponse(200, reportReply(`{"expression":"ms","expression":"ms"}`)), nil
				case "extra":
					return fakeResponse(200, reportReply(`{"expression":"ms","apply":true}`)), nil
				case "wrong-mode":
					return fakeResponse(200, wireReply("a", "list_files", "{}")), nil
				case "old-id":
					if calls == 1 {
						return fakeResponse(200, reportReply(`{"expression":"ms/1000"}`)), nil
					}
				}
				return fakeResponse(200, reportReply(`{"expression":"ms"}`)), nil
			})}
			b, e := repairPacket(v)
			must(t, e)
			m := repairMode{remote: p, approval: approvalFor(v, b)}
			if mode == "old-id" {
				v, _, e = proposeRepair(bg, s, v.ID, v.Head, m)
				must(t, e)
				b, e = repairPacket(v)
				must(t, e)
				m.approval = approvalFor(v, b)
			}
			_, _, e = proposeRepair(bg, s, v.ID, v.Head, m)
			expect(t, e != nil && !strings.Contains(e.Error(), testKey))
			prev := calls
			v = current(t, s, v.ID)
			expect(t, v.Repair.Pending != "" && v.Plan.Run == "")
			if mode == "cancel" {
				expect(t, v.Cancelled)
			}
			if mode == "pause" {
				expect(t, v.Paused)
			}
			_, _, e = proposeRepair(bg, s, v.ID, v.Head, m)
			expect(t, e != nil && calls == prev)
			absent(t, s, v)
		})
	}
}
