//go:build linux

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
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
	expect(t, len(used.Requests) == 1 && used.Unknown == 0 && used.KnownInput == 320 && used.KnownOutput == 43 && used.BodyBytes == len(body) && used.Requests[0].Stage == "decoded")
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
	for _, kind := range []string{"lost", "rejected-metered", "reused-id", "cancel", "no-key", "already-done", "damaged", "timeout", "http", "malformed"} {
		t.Run(kind, func(t *testing.T) {
			s := env(t)
			id := testBudget(t, s)
			i, r := pair(t, s, id)
			n := 0
			p := deepSeek{testKey, fakeTransport(func(req *http.Request) (*http.Response, error) {
				n++
				switch kind {
				case "timeout":
					return nil, context.DeadlineExceeded
				case "http":
					return fakeResponse(429, testKey), nil
				case "malformed":
					return fakeResponse(200, "{"), nil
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
				expect(t, b.KnownInput == 320 && b.Unknown == 0 && b.Requests[0].Stage == "invalid-response" && current(t, s, i.ID).Research.Pending != "")
			case "reused-id":
				expect(t, n == 2 && b.KnownInput == 320 && b.Unknown == 1 && current(t, s, r.ID).Repair.Pending != "")
			default:
				expect(t, n == 1 && b.Unknown == 1 && b.KnownInput == 0 && b.Requests[0].Stage == map[string]string{"lost": "connection", "cancel": "cancelled", "timeout": "timeout", "http": "http", "malformed": "invalid-response"}[kind])
			}
			raw, e := s.root.ReadFile(dbName)
			must(t, e)
			expect(t, !strings.Contains(string(raw), testKey))
		})
	}
}

func TestGatewayBounds(t *testing.T) {
	for _, k := range []string{"bytes", "output", "ledger-write"} {
		t.Run(k, func(t *testing.T) {
			s := env(t)
			l := limits{2, 2 * maxBody, 2 * maxOutput}
			if k == "bytes" {
				l.BodyBytes = 1
			}
			if k == "output" {
				l.OutputTokens = maxOutput
			}
			b, e := openBatch(s, l)
			must(t, e)
			i, r := pair(t, s, b.ID)
			if k == "ledger-write" {
				_, e = s.db.Exec("CREATE TRIGGER no_hold BEFORE INSERT ON events WHEN NEW.run='" + b.ID + "' BEGIN SELECT RAISE(ABORT,'no space'); END")
				must(t, e)
			}
			n := 0
			p := deepSeek{testKey, fakeTransport(func(*http.Request) (*http.Response, error) {
				n++
				return fakeResponse(200, wireReply("id", "list_files", "{}")), nil
			})}
			packet1, e := packet(s, i, p)
			must(t, e)
			e = researchTurn(bg, s, i.ID, i.Head, nil, p, approvalFor(i, packet1))
			if k != "output" {
				expect(t, e != nil && n == 0 && current(t, s, i.ID).Head == i.Head && current(t, s, b.ID).Head == b.Head)
				return
			}
			must(t, e)
			data, e := repairPacket(r)
			must(t, e)
			_, _, e = proposeRepair(bg, s, r.ID, r.Head, repairMode{remote: p, approval: approvalFor(r, data)})
			expect(t, errors.Is(e, errBudget) && n == 1 && current(t, s, b.ID).Budget.Left().OutputTokens == 469)
		})
	}
}

func TestGatewayCrash(t *testing.T) {
	if id := os.Getenv("MEDIA_CODE_TEST_RESERVED"); id != "" {
		root, e := os.OpenRoot(".")
		must(t, e)
		s, e := openStore(root, true)
		must(t, e)
		i := current(t, s, id)
		p := deepSeek{testKey, fakeTransport(func(*http.Request) (*http.Response, error) {
			os.Exit(45)
			return nil, errProvider
		})}
		b, e := packet(s, i, p)
		must(t, e)
		_ = researchTurn(bg, s, id, i.Head, nil, p, approvalFor(i, b))
		os.Exit(46)
	}
	s := env(t)
	b, e := openBatch(s, limits{1, maxBody, maxOutput})
	must(t, e)
	i, r := pair(t, s, b.ID)
	exe, e := os.Executable()
	must(t, e)
	ctx, cancel := context.WithTimeout(bg, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestGatewayCrash$")
	cmd.Dir = s.root.Name()
	cmd.Env = []string{"GOMAXPROCS=1", "MEDIA_CODE_TEST_RESERVED=" + i.ID}
	e = cmd.Run()
	expect(t, e != nil && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 45)
	peer, e := openStore(s.root, true)
	must(t, e)
	defer peer.close()
	after := current(t, peer, i.ID)
	held := current(t, peer, b.ID).Budget
	expect(t, held.Unknown == 1 && held.Left().Calls == 0 && held.Left().OutputTokens == 0 &&
		len(held.Requests) == 1 && after.Research.Pending == held.Requests[0].Request)
	_, e = peer.append(i.ID, after.Head, event{Kind: "discard", Research: &investigationEvent{Request: after.Research.Pending}})
	must(t, e)
	calls := 0
	p := deepSeek{testKey, fakeTransport(func(*http.Request) (*http.Response, error) { calls++; return nil, errProvider })}
	body, e := repairPacket(r)
	must(t, e)
	_, _, e = proposeRepair(bg, peer, r.ID, r.Head, repairMode{remote: p, approval: approvalFor(r, body)})
	expect(t, errors.Is(e, errBudget) && calls == 0 && current(t, s, b.ID).Budget.Unknown == 1)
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
	must(t, peer.settle(id, c.Request, u, "decoded", 20))
	expect(t, s.settle(id, c.Request, u, "decoded", 20) != nil)
	other, e := repairPacket(r)
	must(t, e)
	_, _, e = s.reserveModel(r, other)
	after := current(t, s, id).Budget
	expect(t, e != nil && after.Closed && after.Unknown == 0 && after.KnownOutput == 34 && len(after.Requests) == 1)
}
