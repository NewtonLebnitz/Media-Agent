//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func discardAgentEvent(agentEvent) error { return nil }
func TestAgentLoopSmall(t *testing.T) {
	var events []agentEvent
	report, e := runDecisions(bg, publicInvestigation(), offlineDecisions(), "synthetic", func(evt agentEvent) error { events = append(events, evt); return nil })
	must(t, e)
	expect(t, report.Status == "finish" && report.Attempts == 6 && report.KnownInput == 600 && report.Unknown == 0 && len(report.Evidence) == 2 && len(report.References) == 2 && !report.BehaviorVerified)
	again, e := replayDecisions(bg, events)
	must(t, e)
	expect(t, again.Mode == "offline-replay" && again.Summary == report.Summary)
	for i := range events {
		copied := append([]agentEvent(nil), events...)
		copied[i].RequestHash = digest([]byte("different"))
		_, e = replayDecisions(bg, copied)
		expect(t, e != nil)
	}
	_, e = replayDecisions(bg, events[:len(events)-1])
	expect(t, e != nil)
}

type decideFunc func(context.Context, []byte) (modelChoice, error)

func (decideFunc) Prepare(goal, plan string, h []exchangePair, remaining int) ([]byte, error) {
	return agentPacket(goal, plan, h, remaining)
}
func (f decideFunc) Decide(ctx context.Context, b []byte) (modelChoice, error) { return f(ctx, b) }
func choice(n int, name, args string) modelChoice {
	id := "id_" + string(rune('a'+n))
	return modelChoice{id, name, args, receipt{digest([]byte(id)), 22, 11}}
}
func TestAgentLimits(t *testing.T) {
	for _, how := range []string{"invalid", "duplicate", "lost", "cancel", "late", "bad-usage", "ask", "insufficient", "last", "unread", "pre-write", "post-write", "timeout"} {
		t.Run(how, func(t *testing.T) {
			ctx, cancel := context.WithCancel(bg)
			defer cancel()
			if how == "timeout" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, time.Second)
				defer stop()
			}
			count := 0
			p := decideFunc(func(_ context.Context, b []byte) (modelChoice, error) {
				count++
				c := choice(count, "list_files", "{}")
				switch how {
				case "invalid":
					c.Name = "shell"
				case "duplicate":
					c = choice(0, "list_files", "{}")
				case "lost":
					return modelChoice{}, errProvider
				case "late":
					cancel()
				case "bad-usage":
					c.Usage.InputTokens = 0
				case "ask":
					c = choice(count, "ask_user", `{"text":"Which unit?"}`)
				case "insufficient":
					c = choice(count, "report_insufficient", `{"text":"Need a sample."}`)
				case "last":
					if count == agentTurns {
						expect(t, !strings.Contains(string(b), `"name":"grep"`) && strings.Contains(string(b), "Remaining decisions including this one: 1."))
						c = choice(count, "ask_user", `{"text":"Who?"}`)
					} else {
						c = choice(count, "read_file", encodeAgent(proposal{File: 1 + (count-1)%5, Start: 1 + (count-1)/5, Count: 1}))
					}
				case "unread":
					c = choice(count, "finish", `{"text":"done","evidence":[{"file":3,"line":2},{"file":4,"line":3}]}`)
				}
				return c, nil
			})
			report, e := runDecisions(ctx, publicInvestigation(), p, "fake", func(ev agentEvent) error {
				if how == "cancel" && ev.Stage == "reserve" {
					cancel()
				}
				if how == "pre-write" && ev.Stage == "reserve" || how == "post-write" && ev.Stage == "settle" {
					return errors.New("disk full")
				}
				return nil
			})
			expect(t, count <= agentTurns && !report.BehaviorVerified)
			switch how {
			case "invalid", "unread":
				expect(t, e == nil && count == 3 && report.Status == "no-progress" && report.KnownOutput == 33)
			case "duplicate":
				expect(t, e != nil && count == 2 && report.Unknown == 1 && report.KnownOutput == 11)
			case "cancel":
				expect(t, e != nil && count == 0 && report.Unknown == 1)
			case "lost", "bad-usage":
				expect(t, e != nil && count == 1 && report.Unknown == 1 && report.Status == "unknown-retained")
			case "late":
				expect(t, e != nil && count == 1 && report.KnownOutput == 11 && len(report.Steps) == 0)
			case "ask":
				expect(t, e == nil && count == 1 && report.Status == "ask_user")
			case "insufficient":
				expect(t, e == nil && count == 1 && report.Status == "report_insufficient")
			case "last":
				expect(t, e == nil && count == 8 && report.Status == "turn-limit")
			case "pre-write":
				expect(t, e != nil && count == 0)
			case "post-write":
				expect(t, e != nil && count == 1 && len(report.Steps) == 0)
			case "timeout":
				expect(t, e == nil && count == 0 && report.Status == "time-limit")
			}
		})
	}
}
func TestAgentContext(t *testing.T) {
	h := make([]exchangePair, 7)
	for i := range h {
		h[i] = exchangePair{choice(i, "list_files", "{}"), actionResult{Observation: strings.Repeat("a", 3600)}}
	}
	h[0].Result.Read = &inspectionLine{}
	h[0].Result.Observation = "protected evidence"
	h[6].Result.Observation = "latest result"
	b, e := agentPacket("original question", "new plan", h, 1)
	must(t, e)
	expect(t, len(b) <= maxBody && strings.Contains(string(b), "protected evidence") && strings.Contains(string(b), "latest result") && strings.Contains(string(b), "new plan"))
	var data struct {
		Messages []struct {
			Role  string
			ID    string                `json:"tool_call_id"`
			Calls []struct{ ID string } `json:"tool_calls"`
		}
		Tools []any
	}
	must(t, json.Unmarshal(b, &data))
	expect(t, len(data.Tools) == 2)
	for i, m := range data.Messages {
		if m.Role == "tool" {
			expect(t, i > 0 && len(data.Messages[i-1].Calls) == 1 && data.Messages[i-1].Calls[0].ID == m.ID)
		}
	}
	for i := range h {
		h[i].Result.Read = &inspectionLine{}
	}
	_, e = agentPacket("original question", "", h, 1)
	expect(t, e != nil)
}

func TestAgentRecheckAfterRead(t *testing.T) {
	s := sessionState{seen: map[string]bool{}}
	v := publicInvestigation()
	claim := encodeAgent(proposal{Text: "Check the rounding boundary.", Evidence: []citation{{2, 3}, {4, 3}}})
	try := func(n int, name, args string) actionResult { return s.observe(v, choice(n, name, args), n, 200) }
	expect(t, try(1, "finish", claim).Rejected)
	expect(t, try(2, "read_file", `{"file":2,"start":2,"count":2}`).Read != nil)
	expect(t, try(3, "finish", claim).Rejected)
	expect(t, try(4, "read_file", `{"file":4,"start":2,"count":2}`).Read != nil)
	expect(t, try(5, "read_file", `{"file":4,"start":2,"count":2,"plan":"A new plan"}`).Rejected)
	expect(t, try(6, "finish", claim).Stop == "finish" && !s.reports.BehaviorVerified && len(s.reports.Evidence) == 2)
}
