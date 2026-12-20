package picore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func safeNotice(s string) string {
	if !textOK(s) {
		return "[output withheld]"
	}
	return short(s, 4096)
}
func userMessage(s string) error {
	if strings.TrimSpace(s) == "" || len(s) > promptLimit || !textOK(s) {
		return errors.New("empty, sensitive or oversized prompt")
	}
	return nil
}

type turn struct {
	w           *Workspace
	permissions Permit
	provider    Provider
	emit        func(string)
	steer       <-chan string
}

var errBudget = errors.New("request limit reached. Inspect /checks and /diff for unfinished work")
var errUnverified = errors.New("unverified: no matching full test pass. Check /checks and /diff")
var errCheckFailed = errors.New("checks failed. Inspect /checks before continuing")

func (w *Workspace) limit() int {
	if w.requestLimit > 0 {
		return w.requestLimit
	}
	return defaultRequests
}

// The request ceiling controls admissions. A response already paid for can
// still use the same tools, even when no more requests may follow.
func (t turn) run(parent context.Context, prompt string) error {
	return t.runInput(parent, prompt, "")
}
func (t turn) runInput(parent context.Context, prompt, typed string) (result error) {
	w := t.w
	defer w.endCommands()
	pending := w.pendingImage
	w.pendingImage = nil
	if pending != nil {
		if pending.prompt != prompt || w.modelID() != model {
			return errScope
		}
		pending.index = len(w.History)
		w.activeImage = pending
		defer func() { w.activeImage = nil }()
	}
	if e := userMessage(prompt); e != nil {
		return e
	}
	if w.Pending || w.Unknown > 0 {
		return errors.New("unsettled provider charge. Inspect /session before using a new session")
	}
	if e := parent.Err(); e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	w.clearSelection()
	if w.challenge {
		w.Test = fullTest
	}
	w.currentPass = ""
	if w.requireReplay && t.permissions.Commands {
		w.NeedsReplay = true
	}
	if (w.requireNew || w.NeedsNewTest || w.NeedsReplay) && t.permissions.Commands {
		if prompt != "/continue" || w.Task == nil {
			w.captureStart()
		} else if _, err := w.regressionBase(); err != nil {
			return err
		}
		w.NeedsNewTest = true
		w.Test = fullTest
		w.Tested = ""
	}
	w.recovering = false
	start := len(w.History)
	promptIsContinuation := prompt == "/continue" && w.Task != nil
	if promptIsContinuation {
		start = w.Task.Start
		prompt = "Continue the previous task from the current copy. Inspect existing changes and check results first. Do not replay completed work."
		if w.needsReview(t.permissions) {
			prompt += " Prior test and review receipts do not count on this turn. Run go test ./... again before answering and inspect the new review packet."
		}
	}
	w.Task = &TaskState{Start: start, Status: "running"}
	w.addPrompt(prompt, typed)
	initialChecks := len(w.Checks)
	w.turnChecks, w.ledReview = initialChecks, false
	hostReport := ""
	w.event("agent_start", nil)
	cursor := len(w.History) - 1
	first := true
	defer func() {
		w.recovering = false
		closeCalls(w.Session)
		w.Task.Status = w.outcome(result, initialChecks)
		if e := w.save(); e != nil {
			result = errors.Join(result, e)
		}
		if !first {
			w.event("turn_end", nil)
		}
		data := record{"status": w.Task.Status, "requests": w.Task.Requests}
		if len(w.Checks) > initialChecks {
			facts := w.verification(initialChecks)
			data["verification"] = facts
			if !w.trialProfile && !w.challenge {
				t.emit("\n[" + facts.summary() + "]\n")
			}
		}
		if result != nil {
			data["error"] = result.Error()
		}
		if hostReport != "" {
			data["hostReport"] = hostReport
		}
		if w.needsReview(t.permissions) {
			if w.Task.Assessment != nil {
				data["assessment"] = *w.Task.Assessment
			}
			data["review"] = "incomplete"
			if r := w.currentReview(); r != nil {
				data["review"] = *r
			}
		}
		w.event("agent_end", data)
	}()
	shortened := false
	reminded := false
	for left := w.limit(); left > 0; left-- {
		if e := ctx.Err(); e != nil {
			return e
		}
		if done, err := t.assess(ctx, left); err != nil {
			return err
		} else if done {
			continue
		}
		did, err := t.compact(ctx, left)
		if err != nil {
			return err
		}
		if did {
			continue
		}
		final := w.finalOnly(t.permissions, left)
		b, e := packet(w, t.permissions, left)
		if e != nil {
			return e
		}
		w.recovering = false
		if !first {
			w.event("turn_end", nil)
		}
		first = false
		w.event("turn_start", nil)
		for _, m := range w.History[cursor:] {
			if m.Role == "user" {
				w.message(m)
			}
		}
		w.event("message_start", record{"message": record{"role": "assistant", "content": []any{}, "stopReason": "pending"}})
		a, issue := t.exchange(ctx, b, func(s string) {
			t.emit(s)
			w.event("message_update", record{"assistantMessageEvent": record{"type": "text_delta", "contentIndex": 0, "delta": display(s)}})
		})
		if final && issue == nil && len(a.Message.Calls) != 0 {
			issue = errReview
		}
		if issue == nil {
			w.event("message_end", record{"message": visibleMessage(a.Message), "usage": record{"input": a.Input, "output": a.Output}})
		} else {
			w.event("message_end", record{"message": record{"role": "assistant", "stopReason": "error"}})
		}
		if errors.Is(issue, truncatedReply) && w.Unknown == 0 {
			w.recordCut(a.Message)
		}
		if errors.Is(issue, truncatedReply) && !shortened && left > 1 && w.Unknown == 0 && a.Output <= answerMax {
			// No partial arguments are put on disk or replayed. A host diagnostic
			// belongs to the next request only, never to the user's task history.
			shortened = true
			w.recovering = true
			t.emit("\n[Output limit reached. No calls ran. Asking for a smaller response within budget.]\n")
			if _, e = t.guide(); e != nil {
				return e
			}
			continue
		}
		if issue != nil {
			return issue
		}
		w.History = append(w.History, a.Message)
		cursor = len(w.History)
		w.Usage = &UsageMark{len(w.History), a.Input + a.Output}
		if e = w.save(); e != nil {
			return e
		}
		before := len(w.Checks)
		failed, e := t.batch(ctx, a.Message.Calls)
		if e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		guided, e := t.guide()
		if e != nil {
			return e
		}
		if guided {
			continue
		}
		if (len(a.Message.Calls) == 0 || left == 1) && t.permissions.Commands && len(w.Checks) > initialChecks {
			facts := w.verification(initialChecks)
			if len(a.Message.Calls) == 0 && left > 1 && !reminded && w.needsReview(t.permissions) && facts.PendingBuild != "" {
				reminded = true
				t.emit("\n[Unresolved build. One reminder within the current allowance.]\n")
				continue
			}
			switch facts.Status {
			case "failed":
				return errCheckFailed
			case "unverified":
				return errUnverified
			}
		}
		if len(a.Message.Calls) == 0 {
			if t.permissions.Commands && (w.challenge || w.NeedsNewTest || len(changes(w.Base, w.View)) > 0) && w.Tested != w.version(w.View) {
				if left > 1 && !reminded && w.needsReview(t.permissions) && (w.verification(initialChecks).Status == "partial" || promptIsContinuation && w.verification(initialChecks).Status == "unchecked") {
					reminded = true
					t.emit("\n[Only partial checks current. One reminder within the current allowance.]\n")
					continue
				}
				if w.lastFailed(initialChecks) {
					return errCheckFailed
				}
				return errUnverified
			}
			if w.needsReview(t.permissions) && !w.acknowledge(a.Message.Content) {
				if left > 1 && !reminded {
					reminded = true
					t.emit("\n[Review incomplete. One reminder within the current allowance.]\n")
					continue
				}
				return errReview
			}
			if left > 1 {
				again, e := t.takeMany(w.follow, w.followAll, "Follow-up started.")
				if e != nil {
					return e
				}
				if again {
					continue
				}
			}
			return nil
		}
		if left == 1 {
			if w.lastFailed(before) {
				return errCheckFailed
			}
			// A successful last test establishes that property only. The host
			// cannot invent a model answer or decide whether the user likes the diff.
			if !failed && len(w.Checks) > before && w.Tested == w.version(w.View) {
				last := w.Checks[len(w.Checks)-1]
				if last.Command == fullTest && last.Status == "passed" && last.Snapshot == w.Tested {
					hostReport = w.checkHandoff(last)
					if w.needsReview(t.permissions) {
						hostReport += "\nModel review incomplete. Inspect /diff."
						t.emit("\n" + hostReport + "\n")
						return errReview
					}
					t.emit("\n" + hostReport + "\n")
					return nil
				}
			}
		}
	}
	return errBudget
}

func (w *Workspace) lastFailed(since int) bool {
	if len(w.Checks) <= since {
		return false
	}
	c := w.Checks[len(w.Checks)-1]
	return c.Snapshot == w.version(w.View) && c.Status == "failed"
}
func (w *Workspace) outcome(e error, initialChecks int) string {
	switch {
	case w.Unknown > 0 || w.Pending:
		return "usage unresolved"
	case errors.Is(e, context.Canceled):
		return "cancelled"
	case errors.Is(e, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(e, errNotSent):
		return "not sent"
	case errors.Is(e, truncatedReply):
		return "output limit reached"
	case errors.Is(e, errBudget):
		return "budget exhausted"
	case errors.Is(e, contextFull):
		return "context full"
	case errors.Is(e, errCheckFailed):
		return "checks failed"
	case errors.Is(e, errReview):
		return "review incomplete"
	case errors.Is(e, errUnverified), errors.Is(e, errPressure), errors.Is(e, errSSHUnavailable):
		return "unverified"
	case e != nil:
		return "interrupted"
	}
	if len(w.Checks) > initialChecks {
		switch w.verification(initialChecks).Status {
		case "snapshot only":
			return "snapshot only"
		case "full suite passed":
			return "full check passed"
		}
	}
	if len(changes(w.Base, w.View)) > 0 {
		return "review required"
	}
	return "answered"
}

// Every paid operation, including compaction, gets the same durable pre-send
// marker, receipt checks and cancellation handling. Never retry an unknown POST.
func (t turn) exchange(ctx context.Context, b []byte, emit func(string)) (answer, error) {
	w := t.w
	var meta struct {
		Max int `json:"max_tokens"`
	}
	if json.Unmarshal(b, &meta) != nil || meta.Max < 1 || meta.Max > w.outputCap() || w.Task.Requests >= w.limit() {
		return answer{}, errBudget
	}
	if err := ctx.Err(); err != nil {
		return answer{}, err
	}
	w.Requests++
	w.Task.Requests++
	w.Pending = true
	if e := w.save(); e != nil {
		return answer{}, e
	}
	requestCtx := context.WithValue(ctx, exchangeSink{}, w.Task)
	requestCtx = context.WithValue(requestCtx, retrySettings{}, w)
	a, issue := t.provider(requestCtx, b, emit)
	w.Pending = false
	if a.Input > 0 && a.Output > 0 {
		w.EstimatedUSD += w.estimateCost(a.Input, a.Output)
		w.Input += a.Input
		w.Output += a.Output
	} else if !errors.Is(issue, errNotSent) {
		w.Unknown++
		if issue == nil {
			issue = broken
		}
	}
	if e := ctx.Err(); e != nil {
		return answer{}, e
	}
	if a.Output > meta.Max {
		return answer{}, broken
	}

	return a, issue
}

// Preserve pairing without persisting or executing even syntactically valid
// arguments from an unfinished batch. Missing IDs cannot be safely linked.
func (w *Workspace) recordCut(m Message) {
	if len(m.Calls) == 0 || len(m.Calls) > callMax {
		return
	}
	stub := Message{Role: "assistant", Reasoning: m.Reasoning}
	ids := map[string]bool{}
	for _, c := range m.Calls {
		if ids[c.ID] || len(c.ID) == 0 || len(c.ID) > 160 || !textOK(c.ID) || len(c.Function.Name) == 0 || len(c.Function.Name) > 60 || !textOK(c.Function.Name) {
			return
		}
		ids[c.ID] = true
		stub.Calls = append(stub.Calls, Call{c.ID, "function", Function{c.Function.Name, "{}"}})
	}
	w.History = append(w.History, stub)
	for _, c := range stub.Calls {
		w.History = append(w.History, Message{Role: "tool", ID: c.ID, Content: "Reply truncated. This call did not run."})
	}
}
func (t turn) guide() (bool, error) {
	return t.takeMany(t.steer, t.w.steerAll, "Additional instruction recorded.")
}
func (t turn) takeMany(q <-chan string, all bool, notice string) (bool, error) {
	count := 1
	if all {
		count = max(1, len(q))
	}
	any := false
	for i := 0; i < count; i++ {
		ok, e := t.take(q, notice)
		if e != nil || !ok {
			return any, e
		}
		any = true
	}
	return any, nil
}
func (t turn) take(q <-chan string, notice string) (bool, error) {
	select {
	case msg, ok := <-q:
		if !ok {
			return false, nil
		}
		if e := userMessage(msg); e != nil {
			return false, e
		}
		t.w.History = append(t.w.History, Message{Role: "user", Content: msg})
		t.emit("\n[" + notice + "]\n")
		return true, nil
	default:
		return false, nil
	}
}

// Reads remain independent. Once a mutation fails, do not test an unintended
// version or perform further dependent mutations in this reply.
func (t turn) batch(ctx context.Context, calls []Call) (bool, error) {
	w := t.w
	blocked, failed := false, false
	for _, call := range calls {
		if e := ctx.Err(); e != nil {
			return failed, e
		}
		args, parseErr := parseArgs(call)
		tool, custom := w.extension(call.Function.Name)
		if custom {
			parseErr = nil
		}
		w.event("tool_execution_start", record{"toolCallId": call.ID, "toolName": call.Function.Name})
		label := args.Path
		if call.Function.Name == "bash" {
			label = args.Command
		}
		t.emit("\n→ " + safeNotice(call.Function.Name+" "+label) + "\n")
		var result string
		var issue error
		mutate := custom || call.Function.Name == "write" || call.Function.Name == "edit" || strings.HasPrefix(args.Command, "gofmt ")
		count := len(w.Checks)
		switch {
		case !w.permittedTool(call.Function.Name):
			issue = errScope
		case parseErr != nil || !textOK(call.Function.Arguments):
			issue = errors.New("invalid or sensitive arguments")
		case len(t.steer) > 0 && (mutate || isRun(args.Command)):
			issue = errors.New("skipped pending new user guidance")
		case blocked && (mutate || isRun(args.Command)):
			issue = errors.New("skipped after a failed change. Inspect the copy and retry")
		case w.beforeTool != nil && w.beforeTool(ctx, call) != nil:
			issue = errors.New("tool blocked by the host extension")
		case custom:
			raw := json.RawMessage(call.Function.Arguments)
			var obj map[string]any
			if !t.permissions.Commands || !t.permissions.Edit || len(raw) > 64<<10 || json.Unmarshal(raw, &obj) != nil || obj == nil {
				issue = errScope
			} else {
				result, issue = tool.Run(ctx, raw)
			}
		default:
			result, issue = w.execute(ctx, call, t.permissions)
		}
		if issue != nil {
			result = "Tool refused or failed: " + issue.Error()
			if mutate {
				blocked = true
			}
			failed = true
		}
		if len(w.Checks) > count && w.Checks[len(w.Checks)-1].Status != "passed" {
			failed = true
		}
		if result == "" {
			result = "(empty)"
		}
		if issue == nil && !custom && !w.ledReview && (call.Function.Name == "write" || call.Function.Name == "edit") && w.needsReview(t.permissions) {
			if leads := w.transformLeads(); leads != "" {
				result += leads + "\nBefore final verification, trace a relevant operation and test its effect on two distinct public inputs. Ignore unrelated leads."
				w.ledReview = true
			}
		}
		result = safeNotice(result)
		if issue == nil && call.Function.Name == "bash" && !custom {
			passed := len(w.Checks) > count && w.Checks[len(w.Checks)-1].Status == "passed" && w.Checks[len(w.Checks)-1].Command == fullTest
			result = w.reviewBatch(t.permissions, args.Command, result, passed)
			if (passed || isDiff(args.Command) || len(w.Checks) > count) && w.currentPass != "" {
				if step := w.handoffStep(t.permissions); step != "" {
					result += "\n[Host verification] " + step
				}
			}
		}
		if w.verbose.Load() {
			t.emit(result + "\n")
		} else {
			t.emit(short(result, 640) + "\n")
		}
		w.History = append(w.History, Message{Role: "tool", ID: call.ID, Content: result})
		status := "completed"
		if issue != nil {
			status = "tool_error"
		}
		event := record{"toolCallId": call.ID, "toolName": call.Function.Name, "result": record{"content": []record{{"type": "text", "text": result}}}}
		if len(w.Checks) > count {
			last := w.Checks[len(w.Checks)-1]
			status = "check_" + last.Status
			if last.Omissions != (GoOmissions{}) {
				event["omissions"] = last.Omissions
			}
			event["snapshot"] = last.Snapshot
			event["exit"] = last.Exit
			event["command"] = last.Command
			if last.Replay != nil {
				event["replay"] = last.Replay
			}
		}
		event["status"] = status
		event["isError"] = issue != nil || (len(w.Checks) > count && status != "check_passed")
		w.event("tool_execution_end", event)
		w.message(w.History[len(w.History)-1])
		if e := w.save(); e != nil {
			return failed, e
		}
		// The runner cannot restart during this task. Do not spend more
		// requests asking the model to retry an unavailable command.
		if errors.Is(w.runnerBlocked, errSSHUnavailable) {
			return true, fmt.Errorf("%w. Checks paused. Resume with /continue when the worker is available", w.runnerBlocked)
		}
		if errors.Is(w.runnerBlocked, errPressure) {
			return true, fmt.Errorf("%w. Checks paused. Resume with /continue when memory is available", w.runnerBlocked)
		}
	}
	return failed, nil
}

// Never insert host evidence into the assistant's history as a model reply.
func (w *Workspace) checkHandoff(last CheckRecord) string {
	if msg := last.Omissions.notice(); msg != "" {
		return "[Host report] " + msg
	}
	s := "[Host report: request limit reached without a model summary]\nFull suite passed on this copy: " + last.Snapshot[:12] + " (" + last.Command + ")."
	if last.Replay != nil && last.Replay.Matched {
		s += "\nFailed on task baseline and passed here: " + last.NewTest
	}
	return display(s + "\n" + statusOf(w.View, w.Base) + "\nNothing applied. Review /checks and /diff. Requirements still need independent review.")
}
