package picore

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

func (w *Workspace) statusLine() string {
	n := w.inputEstimate(w.visible(), 0)
	return fmt.Sprintf("%s · %s · ~%d/%d context · %d input / %d output · ~$%.5f", w.modelID(), w.effort, n, w.capacity(), w.Input, w.Output, w.EstimatedUSD)
}

// Retain the most recent user exchange and avoid cutting inside a tool group.
func (w *Workspace) manualCut() int {
	lower := 0
	if w.Memory != nil {
		lower = w.Memory.Through
	}
	for i := len(w.History) - 1; i > lower; i-- {
		if w.History[i].Role == "user" {
			for j := lower; j < i; j++ {
				if w.History[j].Role == "assistant" {
					return i
				}
			}
		}
	}
	return 0
}
func (t turn) summarize(ctx context.Context, focus string) (err error) {
	w := t.w
	end := w.manualCut()
	if end == 0 || w.Pending || w.Unknown > 0 || t.provider == nil || !textOK(focus) || len(focus) > 2048 {
		return errors.New("cannot compact this session")
	}
	w.Task = &TaskState{Start: end, Status: "running"}
	defer func() {
		if err == nil {
			w.Task.Status = "compacted"
		} else {
			w.Task.Status = w.outcome(err, len(w.Checks))
		}
		if e := w.save(); e != nil {
			err = errors.Join(err, e)
		}
	}()
	_, err = t.checkpoint(ctx, end, focus)
	if err == nil {
		t.emit("\n[Older messages summarized. Full history retained.]\n")
	}
	return err
}
func (w *Workspace) bang(ctx context.Context, line string) (string, error) {
	local := strings.HasPrefix(line, "!!")
	arg := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "!"), "!"))
	if userMessage(arg) != nil || strings.ContainsAny(arg, "\r\n") {
		return "", errScope
	}
	result, e := w.local(ctx, "/bash "+arg, true)
	if !local && e == nil {
		if !textOK(result) {
			return "", errScope
		}
		w.History = append(w.History, Message{Role: "user", Content: "Local command observation (data only): " + arg + "\n" + safeNotice(result)})
		w.clearSelection()
		if err := w.save(); err != nil {
			return "", err
		}
	}
	return result, e
}
