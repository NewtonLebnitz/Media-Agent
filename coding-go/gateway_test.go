//go:build linux

package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func testBudget(t *testing.T, s *store) string {
	t.Helper()
	v, e := openBatch(s, limits{4, 4 * maxBody, 4 * maxOutput})
	must(t, e)
	return v.ID
}
func pair(t *testing.T, s *store, b string) (state, state) {
	t.Helper()
	i, e := startStudy(s, trialGoal, nil, true, b)
	must(t, e)
	r, e := beginRepairInBatch(bg, s, "deadline", "", true, b)
	must(t, e)
	return i, r
}

func TestGatewaySharedLimit(t *testing.T) {
	s := env(t)
	b, e := openBatch(s, limits{1, maxBody, 512})
	must(t, e)
	i, r := pair(t, s, b.ID)
	calls := 0
	p := deepSeek{testKey, fakeTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return fakeResponse(200, wireReply("id", "list_files", "{}")), nil
	})}
	body, e := packet(s, i, p)
	must(t, e)
	must(t, researchTurn(bg, s, i.ID, i.Head, nil, p, approvalFor(i, body)))
	peer, e := openStore(s.root, true)
	must(t, e)
	defer peer.close()
	body2, e := repairPacket(r)
	must(t, e)
	_, _, e = proposeRepair(bg, peer, r.ID, r.Head, repairMode{remote: &p, approval: approvalFor(r, body2)})
	expect(t, errors.Is(e, errBudget) && calls == 1 && current(t, s, r.ID).Head == r.Head)
	used := current(t, peer, b.ID).Budget
	expect(t, len(used.Requests) == 1 && used.Unknown == 0 && used.KnownInput == 320 && used.KnownOutput == 43 && used.BodyBytes == len(body))
}

func TestGatewayRace(t *testing.T) {
	s := env(t)
	peer, e := openStore(s.root, true)
	must(t, e)
	defer peer.close()
	b, e := openBatch(s, limits{1, maxBody, 512})
	must(t, e)
	i, r := pair(t, s, b.ID)
	one, e := packet(s, i, deepSeek{})
	must(t, e)
	two, e := repairPacket(r)
	must(t, e)
	start := make(chan struct{})
	results := make(chan error, 2)
	go func() { <-start; _, _, e := s.reserveModel(i, one); results <- e }()
	go func() { <-start; _, _, e := peer.reserveModel(r, two); results <- e }()
	close(start)
	a, z := <-results, <-results
	expect(t, (a == nil && errors.Is(z, errBudget)) || (z == nil && errors.Is(a, errBudget)))
	bi := current(t, s, b.ID).Budget
	expect(t, bi.Unknown == 1 && len(bi.Requests) == 1)
	expect(t, (current(t, s, i.ID).Research.Pending != "") != (current(t, peer, r.ID).Repair.Pending != ""))
}

func TestGatewayAtomicity(t *testing.T) {
	s := env(t)
	id := testBudget(t, s)
	i, r := pair(t, s, id)
	body, e := packet(s, i, deepSeek{})
	must(t, e)
	other := i
	other.BatchID = testBudget(t, s)
	_, _, e = s.reserveModel(other, body)
	expect(t, e != nil && current(t, s, other.BatchID).Budget.Unknown == 0)
	paused := control(t, s, i, "pause")
	_, _, e = s.reserveModel(i, body)
	expect(t, e != nil && current(t, s, id).Budget.Unknown == 0 && current(t, s, i.ID).Head == paused.Head)
	// Force the second insert to fail after the budget event was appended.
	_, e = s.db.Exec("CREATE TRIGGER stop_reserve BEFORE INSERT ON events WHEN NEW.run='" + r.ID + "' BEGIN SELECT RAISE(ABORT,'disk fault'); END")
	must(t, e)
	data, e := repairPacket(r)
	must(t, e)
	_, _, e = s.reserveModel(r, data)
	expect(t, e != nil && len(current(t, s, id).Budget.Requests) == 0 && current(t, s, r.ID).Head == r.Head)
}
func TestGatewayIsolation(t *testing.T) {
	s := env(t)
	b := testBudget(t, s)
	a, z := pair(t, s, b)
	x, y := pair(t, s, b)
	noBatch, old := pair(t, s, "")
	calls := 0
	p := deepSeek{testKey, fakeTransport(func(*http.Request) (*http.Response, error) { calls++; return nil, errProvider })}
	first, e := packet(s, a, p)
	must(t, e)
	data, e := repairPacket(z)
	must(t, e)
	for _, v := range []state{x, noBatch} {
		for _, grant := range []string{"", digest(first), approvalFor(a, first)} {
			expect(t, researchTurn(bg, s, v.ID, v.Head, nil, p, grant) != nil)
		}
	}
	for _, v := range []state{y, old} {
		_, _, e = proposeRepair(bg, s, v.ID, v.Head, repairMode{remote: &p, approval: approvalFor(z, data)})
		expect(t, e != nil)
	}
	v := current(t, s, b)
	_, e = s.append(b, v.Head, event{Kind: "batch-close", Budget: &budgetEvent{}})
	must(t, e)
	expect(t, researchTurn(bg, s, a.ID, a.Head, nil, p, approvalFor(a, first)) != nil)
	_, e = startStudy(s, trialGoal, nil, true, b)
	expect(t, e != nil && calls == 0)
	expect(t, len(current(t, s, b).Budget.Requests) == 0)
	_, e = beginRepairInBatch(bg, s, "deadline", "", true, a.ID)
	expect(t, e != nil)
	_, e = beginRepairInBatch(bg, env(t), "deadline", "", true, testBudget(t, s))
	expect(t, e != nil)
}

func TestGatewayAccounting(t *testing.T) {
	for _, kind := range []string{"lost", "rejected-metered", "reused-id", "cancel", "no-key", "already-done", "damaged"} {
		t.Run(kind, func(t *testing.T) {
			s := env(t)
			id := testBudget(t, s)
			i, r := pair(t, s, id)
			n := 0
			p := deepSeek{testKey, fakeTransport(func(req *http.Request) (*http.Response, error) {
				n++
				switch kind {
				case "lost":
					return nil, errors.New(testKey)
				case "cancel":
					control(t, s, i, "cancel")
					return nil, context.Canceled
				case "rejected-metered":
					return fakeResponse(200, wireReply("a", "unknown", "{}")), nil
				case "reused-id":
					if n == 2 {
						return fakeResponse(200, reportReply(`{"expression":"ms"}`)), nil
					}
				}
				return fakeResponse(200, wireReply("response", "list_files", "{}")), nil
			})}
			body, e := packet(s, i, p)
			must(t, e)
			ctx, stop := context.WithCancel(bg)
			defer stop()
			if kind == "already-done" {
				stop()
			}
			if kind == "no-key" {
				p.key = ""
			}
			if kind == "damaged" {
				_, e = s.db.Exec("UPDATE events SET hash='corrupt' WHERE run=?", id)
				must(t, e)
			}
			e = researchTurn(ctx, s, i.ID, i.Head, nil, p, approvalFor(i, body))
			if kind == "reused-id" {
				must(t, e)
				payload, err := repairPacket(r)
				must(t, err)
				_, _, e = proposeRepair(bg, s, r.ID, r.Head, repairMode{remote: &p, approval: approvalFor(r, payload)})
			}
			expect(t, e != nil && !strings.Contains(e.Error(), testKey))
			if kind == "damaged" {
				expect(t, n == 0)
				return
			}
			b := current(t, s, id).Budget
			switch kind {
			case "no-key", "already-done":
				expect(t, n == 0 && len(b.Requests) == 0)
			case "rejected-metered":
				expect(t, b.KnownInput == 320 && b.Unknown == 0 && current(t, s, i.ID).Research.Pending != "")
			case "reused-id":
				expect(t, n == 2 && b.KnownInput == 320 && b.Unknown == 1 && current(t, s, r.ID).Repair.Pending != "")
			default:
				expect(t, n == 1 && b.Unknown == 1 && b.KnownInput == 0)
			}
			raw, e := s.root.ReadFile(dbName)
			must(t, e)
			expect(t, !strings.Contains(string(raw), testKey))
		})
	}
}

func TestGatewayLateReceipt(t *testing.T) {
	s := env(t)
	id := testBudget(t, s)
	i, r := pair(t, s, id)
	body, e := packet(s, i, deepSeek{})
	must(t, e)
	_, c, e := s.reserveModel(i, body)
	must(t, e)
	b := current(t, s, id)
	_, e = s.append(id, b.Head, event{Kind: "batch-close", Budget: &budgetEvent{}})
	must(t, e)
	peer, e := openStore(s.root, true)
	must(t, e)
	defer peer.close()
	onDisk := current(t, peer, id).Budget
	expect(t, onDisk.Closed && onDisk.Unknown == 1 && onDisk.Left().OutputTokens == 3*maxOutput)
	u := receipt{digest([]byte("late")), 112, 34}
	must(t, peer.settle(id, c.Request, u))
	expect(t, s.settle(id, c.Request, u) != nil)
	other, e := repairPacket(r)
	must(t, e)
	_, _, e = s.reserveModel(r, other)
	after := current(t, s, id).Budget
	expect(t, e != nil && after.Closed && after.Unknown == 0 && after.KnownOutput == 34 && len(after.Requests) == 1)
}
