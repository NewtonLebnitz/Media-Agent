//go:build linux

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestInvestigationBoundary(t *testing.T) {
	s := env(t)
	must(t, s.root.WriteFile("question.go", []byte(brokenFrame), 0600))
	v, e := startInvestigation(s, "private goal", []string{"question.go"}, false)
	must(t, e)
	p := deepSeek{testKey, fakeTransport(func(*http.Request) (*http.Response, error) { t.Fatal("contacted provider"); return nil, nil })}
	_, e = packet(s, v, p)
	expect(t, e != nil)
	expect(t, researchTurn(bg, s, v.ID, v.Head, nil, p, digest(nil)) != nil)
	expect(t, newRunner(s).run(bg, v.ID, v.Head, false) != nil)
	expect(t, drive(bg, s, v.ID, v.Head, scripted{}) != nil)
	expect(t, resolve(s, v.ID, v.Head) != nil)
	step := func(a readAction) {
		must(t, researchTurn(bg, s, v.ID, v.Head, &a, nil, ""))
		v = current(t, s, v.ID)
	}
	step(readAction{Name: "ask_user", Text: "clarify scope"})
	expect(t, v.Phase == "clarifying")
	v, e = s.append(v.ID, v.Head, event{Kind: "clarify", Research: &investigationEvent{Reply: "local answer"}})
	must(t, e)
	step(readAction{Name: "read_file", File: 1, Start: 1, Count: 8})
	f := finding{Action: readAction{Name: "finish", File: 1, Line: 3, Text: "outside EOF"}}
	expect(t, !v.Research.accept(f) && !v.Research.accept(v.Research.History[1]))
	step(readAction{Name: "finish", File: 1, Line: 2, Text: "check precision"})
	expect(t, v.Phase == "reported")
	redact(&v)
	b, e := json.Marshal(v)
	must(t, e)
	for _, text := range []string{"private goal", "clarify scope", "local answer", "check precision"} {
		expect(t, !strings.Contains(string(b), text))
	}
	v = current(t, s, v.ID)
	expect(t, v.Research.History[0].Answer == "local answer")
	must(t, s.root.WriteFile("question.go", []byte("replaced"), 0600))
	o, e := observe(s.root, v)
	expect(t, e != nil && o.Outcome == "conflict")
	_, e = startInvestigation(s, "override", nil, true)
	expect(t, e != nil)
	_, e = startInvestigation(s, trialGoal, []string{"question.go"}, true)
	expect(t, e != nil)
	_, e = startInvestigation(s, "x", []string{"../question.go"}, false)
	expect(t, e != nil)
	_, e = startInvestigation(s, "x", []string{"question.go", "question.go"}, false)
	expect(t, e != nil)
}

func TestResearchControls(t *testing.T) {
	for _, kind := range []string{"cancel", "pause"} {
		t.Run(kind, func(t *testing.T) {
			s := env(t)
			v, e := startStudy(s, trialGoal, nil, true, testBudget(t, s))
			must(t, e)
			peer, e := openStore(s.root, true)
			must(t, e)
			defer peer.close()
			ctx, stop := context.WithTimeout(bg, 4*time.Second)
			defer stop()
			started := make(chan struct{})
			p := deepSeek{testKey, fakeTransport(func(req *http.Request) (*http.Response, error) {
				close(started)
				<-req.Context().Done()
				return fakeResponse(200, wireReply("old", "list_files", "{}")), nil
			})}
			b, e := packet(s, v, p)
			must(t, e)
			done := make(chan error, 1)
			go func() { done <- researchTurn(ctx, s, v.ID, v.Head, nil, p, approvalFor(v, b)) }()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("dispatch never reached transport")
			}
			mid := current(t, peer, v.ID)
			expect(t, mid.Research.Pending != "" && mid.Research.PayloadHash == digest(b))
			control(t, peer, mid, kind)
			expect(t, <-done != nil && ctx.Err() == nil)
			last := current(t, peer, v.ID)
			expect(t, len(last.Research.History) == 0 && last.Research.Calls == 1)
			_, e = packet(peer, last, p)
			expect(t, e != nil)
			e = researchCLI(bg, peer, "discard", []string{last.ID, last.Head})
			if kind == "cancel" {
				expect(t, e != nil)
			} else {
				must(t, e)
				i := current(t, peer, v.ID).Research
				expect(t, i.Unknown == 1 && i.Calls == 1 && i.Pending == "")
			}
		})
	}
}

func TestNoBlindRetry(t *testing.T) {
	s := env(t)
	v, e := startStudy(s, trialGoal, nil, true, testBudget(t, s))
	must(t, e)
	calls := 0
	p := deepSeek{testKey, fakeTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return fakeResponse(429, "{}"), nil
	})}
	for n := 1; n <= trialCalls; n++ {
		b, e := packet(s, v, p)
		must(t, e)
		expect(t, researchTurn(bg, s, v.ID, v.Head, nil, p, approvalFor(v, b)) != nil)
		v = current(t, s, v.ID)
		expect(t, v.Research.Pending != "" && v.Research.Calls == n)
		expect(t, researchTurn(bg, s, v.ID, v.Head, nil, p, approvalFor(v, b)) != nil && calls == n)
		v, e = s.append(v.ID, v.Head, event{Kind: "discard", Research: &investigationEvent{Request: v.Research.Pending}})
		must(t, e)
	}
	_, e = packet(s, v, p)
	expect(t, e != nil && calls == 4 && v.Research.Unknown == 4)
	control(t, s, v, "cancel")
}

func TestTrialConversation(t *testing.T) {
	s := env(t)
	v, e := startStudy(s, trialGoal, nil, true, testBudget(t, s))
	must(t, e)
	p := deepSeek{testKey, fakeTransport(func(*http.Request) (*http.Response, error) {
		return fakeResponse(200, wireReply("same", "ask_user", `{"text":"Units?"}`)), nil
	})}
	b, e := packet(s, v, p)
	must(t, e)
	must(t, researchTurn(bg, s, v.ID, v.Head, nil, p, approvalFor(v, b)))
	v = current(t, s, v.ID)
	_, e = packet(s, v, p)
	expect(t, e != nil)
	_, e = s.append(v.ID, v.Head, event{Kind: "clarify", Research: &investigationEvent{Reply: "private!"}})
	expect(t, e != nil)
	v, e = s.append(v.ID, v.Head, event{Kind: "clarify", Research: &investigationEvent{Reply: "Use milliseconds."}})
	must(t, e)
	b, e = packet(s, v, p)
	must(t, e)
	expect(t, strings.Contains(string(b), "Use milliseconds."))
	expect(t, researchTurn(bg, s, v.ID, v.Head, nil, p, approvalFor(v, b)) != nil)
	got := current(t, s, v.ID).Research
	expect(t, got.InputTokens == 320 && got.Calls == 2 && got.Pending != "")
}
