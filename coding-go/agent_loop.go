//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// The journal is append-only. The events before and after the exchange are
// intentionally separate. A missing or duplicate receipt never restores credit.
type agentEvent struct {
	Stage              string
	Turn, Bytes        int
	RequestHash, Grant string
	Call               *modelChoice `json:",omitempty"`
	ObservationHash    string       `json:",omitempty"`
	Status             string       `json:",omitempty"`
}
type agentSink func(agentEvent) error
type publicStep struct {
	Turn, Bytes  int
	Tool, Status string
	Plan         string          `json:",omitempty"`
	Read         *inspectionLine `json:",omitempty"`
}
type investigationReport struct {
	Mode, Status, Grant                                   string
	Budget                                                limits
	Attempts, KnownInput, KnownOutput, BodyBytes, Unknown int
	Steps                                                 []publicStep
	Evidence                                              []inspectionLine
	References                                            []citation
	Summary, Plan                                         string
	BehaviorVerified                                      bool
}
type sessionState struct {
	reports investigationReport
	account allowance
	history []exchangePair
	seen    map[string]bool
	idle    int
}

func (s *sessionState) observe(v investigationView, c modelChoice, n, size int) actionResult {
	step := publicStep{Turn: n, Bytes: size, Tool: c.Name, Status: "observed"}
	defer func() { s.reports.Steps = append(s.reports.Steps, step) }()
	a, e := parseProposal(c.Name, c.Arguments)
	var result actionResult
	switch {
	case c.Name == "multiple-refused":
		result = correction("Host rejected multiple calls. Nothing was executed. Choose exactly one function per turn.")
	case e != nil:
		result = correction("Invalid function or arguments. Choose one declared tool and follow its schema.")
	case n == agentTurns && a.Name != "finish" && a.Name != "report_insufficient":
		result = correction("No remaining turns. Answer not adopted.")
	default:
		step.Plan = a.Plan
		// A new plan does not make the same tool action new.
		a.Plan = ""
		key := a.Name + "/" + encodeAgent(a)
		if s.seen[key] {
			result = correction("This exact action already ran. Use its observation or change strategy.")
		} else {
			result = executeProposal(v, a, s.reports.Evidence)
			// A rejected finish may become valid after another source read.
			// A rejection still counts toward the no-progress limit.
			if !result.Rejected {
				s.seen[key] = true
			}
		}
	}
	if result.Rejected {
		step.Status = "rejected"
		s.idle++
	} else {
		if step.Plan != "" {
			s.reports.Plan = step.Plan
		}
		if result.Read != nil {
			step.Read = result.Read
			s.reports.Evidence = append(s.reports.Evidence, *result.Read)
		}
		if result.Stop != "" {
			step.Status = result.Stop
			s.reports.Status = result.Stop
			s.reports.Summary = a.Text
			s.reports.References = a.Evidence
		}
		progress := true
		for _, prior := range s.history {
			if prior.Result.Observation == result.Observation {
				progress = false
				break
			}
		}
		if progress {
			s.idle = 0
		} else {
			s.idle++
		}
	}
	if result.Stop == "" && s.idle >= 3 {
		s.reports.Status = "no-progress"
	}
	if result.Stop == "" && s.idle == 2 {
		result.Observation += " No new evidence for two turns. Change strategy or report missing information."
	}
	s.history = append(s.history, exchangePair{c, result})
	return result
}

func runDecisions(ctx context.Context, v investigationView, provider decisionProvider, mode string, save agentSink) (investigationReport, error) {
	return runMetered(ctx, v, provider, mode, save, agentGrant(v))
}
func runMetered(ctx context.Context, v investigationView, provider decisionProvider, mode string, save agentSink, grant string) (investigationReport, error) {
	if !v.valid() || provider == nil || save == nil {
		return investigationReport{}, errSession
	}
	s := sessionState{seen: map[string]bool{}}
	s.account.Limit = limits{agentTurns, agentTurns * maxBody, agentTurns * maxOutput}
	report := &s.reports
	report.Mode = mode
	report.Status = "running"
	report.Grant = grant
	report.Budget = s.account.Limit
	end := func(reason string, e error) (investigationReport, error) {
		if reason != "" {
			report.Status = reason
		}
		b := s.account
		report.Attempts = len(b.Requests)
		report.KnownInput = b.KnownInput
		report.KnownOutput = b.KnownOutput
		report.Unknown = b.Unknown
		report.BodyBytes = b.BodyBytes
		if save(agentEvent{Stage: "end", Turn: report.Attempts, Grant: report.Grant, Status: report.Status, ObservationHash: digest([]byte(encodeAgent(report)))}) != nil {
			return *report, errSession
		}
		return *report, e
	}
	for n := 1; n <= agentTurns; n++ {
		if ctx.Err() != nil {
			return end("interrupted", ctx.Err())
		}
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < 20*time.Second {
			return end("time-limit", nil)
		}
		body, e := provider.Prepare(v.Goal, report.Plan, s.history, agentTurns-n+1)
		if e != nil {
			return end("context-limit", nil)
		}
		hash := digest(body)
		id := digest([]byte(fmt.Sprintf("%s/%d", report.Grant, n)))[:32]
		q := charge{Kind: "investigate", Request: id, Task: report.Grant[:32], BodyHash: hash, Bytes: len(body)}
		if e = s.account.hold(q); e != nil {
			return end("budget-limit", e)
		}
		event := agentEvent{Stage: "reserve", Turn: n, Bytes: len(body), RequestHash: hash, Grant: report.Grant}
		if save(event) != nil {
			return *report, errSession
		}
		if ctx.Err() != nil {
			return end("interrupted", ctx.Err())
		}
		request, stop := context.WithTimeout(ctx, 20*time.Second)
		call, e := provider.Decide(request, body)
		expired := request.Err()
		stop()
		event.Stage = "settle"
		if !call.Usage.valid() || s.account.record(id, call.Usage) != nil {
			return end("unknown-retained", errProvider)
		}
		if e != nil || expired != nil || ctx.Err() != nil {
			event.Call = &modelChoice{Usage: call.Usage}
			event.Status = "not-adopted"
			if save(event) != nil {
				return *report, errSession
			}
			return end("known-not-adopted", errProvider)
		}
		event.Call = &call
		if save(event) != nil {
			return *report, errSession
		}
		if ctx.Err() != nil {
			return end("interrupted", ctx.Err())
		}
		result := s.observe(v, call, n, len(body))
		event.Stage = "observe"
		event.Call = nil
		event.ObservationHash = digest([]byte(encodeAgent(result)))
		event.Status = report.Steps[n-1].Status
		if save(event) != nil {
			return *report, errSession
		}
		if report.Status != "running" {
			return end("", nil)
		}
	}
	return end("turn-limit", nil)
}

// Only this entry constructs a real transport. No parameter can provide a
// workspace, custom goal, endpoint, previous conversation or tool output.
func runPublicAgent(ctx context.Context, approval string, client deepSeek, save agentSink) (investigationReport, error) {
	v := publicInvestigation()
	if approval != agentGrant(v) || !keyOK(client.key) {
		return investigationReport{}, errSession
	}
	ctx, stop := context.WithTimeout(ctx, 180*time.Second)
	defer stop()
	return runDecisions(ctx, v, flashDecisions{client}, "public-deepseek", save)
}

type scriptedDecisions struct {
	Choices []modelChoice
	Offset  int
	legacy  bool
}

func (p *scriptedDecisions) Prepare(goal, plan string, h []exchangePair, remaining int) ([]byte, error) {
	return buildAgentPacket(goal, plan, h, remaining, p.legacy)
}
func (p *scriptedDecisions) Decide(ctx context.Context, _ []byte) (modelChoice, error) {
	if p.Offset >= len(p.Choices) || ctx.Err() != nil {
		return modelChoice{}, errSession
	}
	c := p.Choices[p.Offset]
	p.Offset++
	return c, nil
}
func offlineDecisions() *scriptedDecisions {
	actions := []proposal{
		{Name: "list_files", Plan: "Find the display condition and follow its time conversion."},
		{Name: "grep", Query: "EndSeconds"},
		{Name: "read_file", File: 2, Start: 1, Count: 4},
		{Name: "find_symbol", Query: "cutoff"},
		{Name: "read_file", File: 4, Start: 1, Count: 4},
		{Name: "finish", Text: "Synthetic example. Conversion before multiplication truncates 2.75 s to 2000 ms. Check 2749 and 2750 ms. No tests executed.", Evidence: []citation{{2, 3}, {4, 3}}},
	}
	p := &scriptedDecisions{}
	for i, a := range actions {
		name := fmt.Sprintf("mock_%d", i+1)
		p.Choices = append(p.Choices, modelChoice{name, a.Name, encodeAgent(a), receipt{digest([]byte(name)), 100, 20}})
	}
	return p
}
func replayDecisions(ctx context.Context, events []agentEvent) (investigationReport, error) {
	// Recompute every request, tool observation and receipt in memory.
	// The verification includes the source grant, exact bytes and action order.
	p := &scriptedDecisions{}
	for _, e := range events {
		if e.Stage == "settle" && e.Call != nil {
			p.Choices = append(p.Choices, *e.Call)
		}
	}
	if len(events) < 4 || len(events) > 3*agentTurns+1 {
		return investigationReport{}, errSession
	}
	// The first public exercise is reproducible offline only. Its grant
	// cannot authorize a new network run.
	grant := agentGrant(publicInvestigation())
	if events[0].Grant == legacyGrant(publicInvestigation()) {
		grant = events[0].Grant
		p.legacy = true
	}
	for _, mode := range []string{"public-deepseek", "synthetic"} {
		pos := 0
		p.Offset = 0
		result, err := runMetered(ctx, publicInvestigation(), p, mode, func(e agentEvent) error {
			if pos >= len(events) || encodeAgent(e) != encodeAgent(events[pos]) {
				return errSession
			}
			pos++
			return nil
		}, grant)
		if err == nil && pos == len(events) {
			result.Mode = "offline-replay"
			return result, nil
		}
	}
	return investigationReport{}, errors.New("receipt incomplete or replay mismatch; no request sent")
}
