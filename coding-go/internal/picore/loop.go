package picore

import (
	"context"
	"errors"
	"fmt"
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

func (t turn) run(parent context.Context, prompt string) error {
	w := t.w
	defer w.endCommands()
	if e := userMessage(prompt); e != nil {
		return e
	}
	if w.Pending || w.Unknown > 0 {
		return errors.New("unsettled provider charge. Inspect /session before using a new session")
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	w.clearSelection()
	if w.challenge {
		w.Test = fullTest
	}
	w.History = append(w.History, Message{Role: "user", Content: prompt})
	limit := taskCap
	if w.requestLimit > 0 && w.requestLimit < limit {
		limit = w.requestLimit
	}
	shortened := false
	for left := limit; left > 0; left-- {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		body, e := packet(w, t.permissions, left)
		if e != nil {
			return e
		}
		w.Requests++
		w.Pending = true
		if e = w.save(); e != nil {
			return e
		}
		a, issue := t.provider(ctx, body, t.emit)
		w.Pending = false
		if a.Input > 0 && a.Output > 0 {
			w.Input += a.Input
			w.Output += a.Output
		} else {
			w.Unknown++
			if issue == nil {
				issue = broken
			}
		}
		if ctx.Err() != nil {
			issue = ctx.Err()
		}
		if left == 1 && len(a.Message.Calls) != 0 {
			issue = errors.New("tools requested on final turn")
		}
		// Truncated arguments must never become tool calls. At most one fresh
		// decision may follow a fully metered truncation within this task.
		if errors.Is(issue, truncatedReply) && !shortened && left > 1 && ctx.Err() == nil && a.Input > 0 && a.Output > 0 && a.Output <= answerMax && w.Unknown == 0 {
			shortened = true
			t.emit("\n[Output limit reached. Discarded the incomplete response. Asking for a shorter decision within budget.]\n")
			msg := "[Host] Previous response was truncated. No call in it ran. Reply in under 150 tokens."
			if left == 2 {
				msg += " Final answer only. No tools. Report any unfinished work."
			} else {
				msg += " If needed, use one small tool call."
			}
			w.History = append(w.History, Message{Role: "user", Content: msg})
			if e = w.save(); e != nil {
				return e
			}
			continue
		}
		if issue != nil {
			if e = w.save(); e != nil {
				return e
			}
			return issue
		}
		w.History = append(w.History, a.Message)
		if e = w.save(); e != nil {
			return e
		}
		for _, call := range a.Message.Calls {
			if ctx.Err() != nil {
				closeCalls(w.Session)
				if e = w.save(); e != nil {
					return e
				}
				return ctx.Err()
			}
			args, parseErr := parseArgs(call)
			label := args.Path
			if call.Function.Name == "bash" {
				label = args.Command
			}
			t.emit("\n→ " + safeNotice(call.Function.Name+" "+label) + "\n")
			var result string
			if parseErr != nil || !textOK(call.Function.Arguments) {
				issue = errors.New("invalid or sensitive arguments")
			} else {
				result, issue = w.execute(ctx, call, t.permissions)
			}
			if issue != nil {
				result = "Tool refused or failed: " + issue.Error()
			}
			if result == "" {
				result = "(empty)"
			}
			result = safeNotice(result)
			t.emit(short(result, 640) + "\n")
			w.History = append(w.History, Message{Role: "tool", ID: call.ID, Content: result})
			if e = w.save(); e != nil {
				return e
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case msg := <-t.steer:
			if e = userMessage(msg); e != nil {
				return e
			}
			if left == 1 {
				return fmt.Errorf("cannot process extra instruction within the task budget")
			}
			w.History = append(w.History, Message{Role: "user", Content: msg})
			t.emit("\n[additional instruction received]\n")
		default:
			if len(a.Message.Calls) == 0 {
				if t.permissions.Commands && (w.challenge || len(changes(w.Base, w.View)) > 0) && w.Tested != fingerprint(w.View) {
					return errors.New("unverified: no matching full test pass. Check /checks and /diff")
				}
				return nil
			}
		}
	}
	return errors.New("request limit reached")
}
