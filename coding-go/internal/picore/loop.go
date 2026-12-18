package picore

import (
	"context"
	"errors"
	"strings"
	"time"
)

func safeNotice(s string) string {
	if !textOK(s) {
		return "[output withheld]"
	}
	return short(s, 4096)
}
func userMessage(s string) error {
	if strings.TrimSpace(s) == "" || len(s) > 3000 || !textOK(s) {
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
	if w.requestLimit > 0 && w.requestLimit < taskCap {
		return w.requestLimit
	}
	return taskCap
}

// The request ceiling controls admissions. A response already paid for can
// still use the same tools, even when no more requests may follow.
func (t turn) run(parent context.Context, prompt string) (result error) {
	w := t.w
	defer w.endCommands()
	if e := userMessage(prompt); e != nil {
		return e
	}
	if w.Pending || w.Unknown > 0 {
		return errors.New("unsettled provider charge. Inspect /session before using a new session")
	}
	if e := parent.Err(); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	w.clearSelection()
	if w.challenge {
		w.Test = fullTest
	}
	if w.requireNew && t.permissions.Commands {
		w.NeedsNewTest = true
		w.Test = fullTest
		w.Tested = ""
	}
	w.recovering = false
	start := len(w.History)
	if prompt == "/continue" && w.Task != nil {
		start = w.Task.Start
		prompt = "Continue the previous task from the current copy. Inspect existing changes and check results first. Do not replay completed work."
	}
	w.Task = &TaskState{Start: start, Status: "running"}
	w.History = append(w.History, Message{Role: "user", Content: prompt})
	initialChecks := len(w.Checks)
	defer func() {
		w.recovering = false
		closeCalls(w.Session)
		w.Task.Status = w.outcome(result, initialChecks)
		if e := w.save(); e != nil {
			result = errors.Join(result, e)
		}
	}()
	shortened := false
	for left := w.limit(); left > 0; left-- {
		if e := ctx.Err(); e != nil {
			return e
		}
		b, e := packet(w, t.permissions, left)
		if e != nil {
			return e
		}
		w.recovering = false
		w.Requests++
		w.Task.Requests++
		w.Pending = true
		if e = w.save(); e != nil {
			return e
		}
		a, issue := t.provider(context.WithValue(ctx, exchangeSink{}, w.Task), b, t.emit)
		w.Pending = false
		if a.Input > 0 && a.Output > 0 {
			w.Input += a.Input
			w.Output += a.Output
		} else if !errors.Is(issue, errNotSent) {
			w.Unknown++
			if issue == nil {
				issue = broken
			}
		}
		if e := ctx.Err(); e != nil {
			return e
		}
		if a.Output > w.outputCap() {
			return broken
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
		if len(a.Message.Calls) == 0 {
			if t.permissions.Commands && (w.challenge || w.NeedsNewTest || len(changes(w.Base, w.View)) > 0) && w.Tested != fingerprint(w.View) {
				if w.lastFailed(initialChecks) {
					return errCheckFailed
				}
				return errUnverified
			}
			return nil
		}
		if left == 1 {
			if w.lastFailed(before) {
				return errCheckFailed
			}
			// A successful last test establishes that property only. The host
			// cannot invent a model answer or decide whether the user likes the diff.
			if !failed && len(w.Checks) > before && w.Tested == fingerprint(w.View) {
				last := w.Checks[len(w.Checks)-1]
				if last.Command == fullTest && last.Status == "passed" && last.Snapshot == w.Tested {
					t.emit("\n[Last request used. Full suite passed on this copy. Review the diff.]\n")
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
	return c.Snapshot == fingerprint(w.View) && c.Status == "failed"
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
	case errors.Is(e, errUnverified):
		return "unverified"
	case e != nil:
		return "interrupted"
	case len(w.Checks) > initialChecks && w.Tested == fingerprint(w.View):
		return "full check passed"
	case len(changes(w.Base, w.View)) > 0:
		return "review required"
	default:
		return "answered"
	}
}

func (t turn) guide() (bool, error) {
	guided := false
	for i := 0; i < 4; i++ {
		select {
		case msg, ok := <-t.steer:
			if !ok {
				return guided, nil
			}
			if e := userMessage(msg); e != nil {
				return guided, e
			}
			t.w.History = append(t.w.History, Message{Role: "user", Content: msg})
			guided = true
			t.emit("\n[Additional instruction recorded.]\n")
		default:
			return guided, nil
		}
	}
	return guided, nil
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
		label := args.Path
		if call.Function.Name == "bash" {
			label = args.Command
		}
		t.emit("\n→ " + safeNotice(call.Function.Name+" "+label) + "\n")
		var result string
		var issue error
		mutate := call.Function.Name == "write" || call.Function.Name == "edit" || strings.HasPrefix(args.Command, "gofmt ")
		count := len(w.Checks)
		switch {
		case parseErr != nil || !textOK(call.Function.Arguments):
			issue = errors.New("invalid or sensitive arguments")
		case len(t.steer) > 0 && (mutate || isRun(args.Command)):
			issue = errors.New("skipped pending new user guidance")
		case blocked && (mutate || isRun(args.Command)):
			issue = errors.New("skipped after a failed change. Inspect the copy and retry")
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
		result = safeNotice(result)
		t.emit(short(result, 640) + "\n")
		w.History = append(w.History, Message{Role: "tool", ID: call.ID, Content: result})
		if e := w.save(); e != nil {
			return failed, e
		}
	}
	return failed, nil
}
