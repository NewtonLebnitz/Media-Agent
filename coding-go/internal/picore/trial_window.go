package picore

import (
	"encoding/json"
	"fmt"
)

// Only fixed legacy trials use the original byte-limited request profile.
// Pack actual wire bytes. Do not edit the persisted transcript or turn
// diagnostics into user instructions. Keep the most recent complete exchange
// and all active user messages in chronological order, including steering.
func trialWindow(w *Workspace, p Permit, pre string) ([]byte, error) {
	h := w.History
	start := w.activeStart()
	if start < 0 || start > len(h) || start == len(h) && start != 0 {
		return nil, contextFull
	}
	system := pre
	if w.recovering {
		system += "\nThe previous reply was truncated. No calls from it ran. Reissue a single small complete action if needed."
	}
	req := map[string]any{"model": model, "stream": w.stream, "thinking": map[string]string{"type": "disabled"}, "max_tokens": w.outputCap(), "tools": toolset(p)}
	if w.stream {
		req["stream_options"] = map[string]bool{"include_usage": true}
	}
	shortened := ""
	encode := func(history []Message, trimmed bool) ([]byte, error) {
		s := system
		if trimmed && shortened == "" {
			s += fmt.Sprintf("\nEarlier history shortened. %d changed paths. Inspect git diff before relying on old content.", len(changes(w.Base, w.View)))
			if w.Tested != "" && w.Tested == fingerprint(w.View) {
				s += " Full suite passed on this exact copy."
			} else {
				s += " No matching full pass."
			}
			if n := len(w.Checks); n > 0 {
				last := w.Checks[n-1]
				s += fmt.Sprintf(" Last check: %s on %s.", last.Status, last.Snapshot[:min(12, len(last.Snapshot))])
			}
			shortened = s
		}
		if trimmed {
			s = shortened
		}
		req["messages"] = append([]Message{{Role: "system", Content: s}}, history...)
		return json.Marshal(req)
	}
	// A normal task is small. Avoid serializing an arbitrarily long prior session.
	if len(h) <= 64 {
		if b, e := encode(h, false); e != nil || len(b) <= trialBytes {
			return b, e
		}
	}
	active := h[start:]
	if len(active) > 128 {
		return nil, contextFull
	}
	if w.Task != nil {
		w.Task.Compactions++
	}
	// Drop whole assistant/result groups, never a single orphaned result.
	recent := -1
	for i, m := range active {
		if m.Role == "assistant" {
			recent = i
		}
	}
	for {
		b, e := encode(active, true)
		if e != nil || len(b) <= trialBytes {
			return b, e
		}
		first := -1
		for i, m := range active {
			if m.Role == "assistant" {
				first = i
				break
			}
		}
		if first < 0 {
			return nil, contextFull
		}
		if first == recent {
			break
		}
		end := first + 1
		for end < len(active) && active[end].Role == "tool" {
			end++
		}
		active = append(append([]Message(nil), active[:first]...), active[end:]...)
		recent -= end - first
	}
	// Preserve tool IDs, names and arguments. Shorten only observations. A large
	// tool argument must never be silently rewritten into a different call.
	for _, limit := range []int{1200, 480, 160} {
		latest := append([]Message(nil), active...)
		for i, m := range latest {
			if m.Role == "tool" && len(m.Content) > limit {
				latest[i].Content = short(m.Content, limit*2/3) + "\n" + tail(m.Content, limit/3)
			}
		}
		b, e := encode(latest, true)
		if e != nil || len(b) <= trialBytes {
			return b, e
		}
	}
	return nil, contextFull
}
