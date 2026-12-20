package picore

import (
	"strconv"
	"strings"
	"time"
)

type record = map[string]any

func (w *Workspace) event(kind string, data record) {
	if w.events == nil {
		return
	}
	if data == nil {
		data = record{}
	}
	data["type"] = kind
	w.events(data)
}
func (w *Workspace) message(m Message) {
	if w.events == nil {
		return
	}
	w.event("message_start", record{"message": visibleMessage(m)})
	w.event("message_end", record{"message": visibleMessage(m)})
}
func visibleMessage(m Message) record {
	// Rebuild from a positive list. Never serialize provider-only history.
	if m.Role == "user" {
		return record{"role": "user", "content": m.Content}
	}
	parts := []record{}
	if m.Content != "" {
		parts = append(parts, record{"type": "text", "text": m.Content})
	}
	if m.Role == "tool" {
		return record{"role": "toolResult", "content": parts, "toolCallId": m.ID}
	}
	stop := "stop"
	for _, c := range m.Calls {
		parts = append(parts, record{"type": "toolCall", "name": c.Function.Name, "id": c.ID})
		stop = "toolUse"
	}
	return record{"role": "assistant", "content": parts, "stopReason": stop}
}
func (w *Workspace) header() record {
	return record{"type": "session", "version": 1, "id": w.ID, "cwd": w.dir, "timestamp": time.Now().UTC().Format(time.RFC3339Nano)}
}
func (w *Workspace) entries(tree bool) record {
	var entries []record
	var roots []record
	nodes := map[int]record{}
	for _, n := range w.nodes()[1:] {
		var parent any
		if n.Parent > 0 {
			parent = strconv.Itoa(n.Parent)
		}
		entry := record{"type": "message", "id": strconv.Itoa(n.ID), "message": visibleMessage(n.Message), "parentId": parent}
		entries = append(entries, entry)
		if !tree {
			continue
		}
		node := record{"entry": entry, "children": []record{}}
		nodes[n.ID] = node
		if n.Parent == 0 {
			roots = append(roots, node)
		} else {
			p := nodes[n.Parent]
			p["children"] = append(p["children"].([]record), node)
		}
	}
	if tree {
		return record{"tree": roots}
	}
	return record{"entries": entries}
}
func (w *Workspace) state() record {
	return record{"steeringMode": queueMode(w.steerAll), "followUpMode": queueMode(w.followAll), "autoCompactionEnabled": !w.noCompact, "autoRetryEnabled": !w.noRetry, "sessionId": w.ID, "sessionName": w.Name, "model": modelInfo(w.modelID()), "estimatedUSD": w.EstimatedUSD, "thinkingLevel": w.effort, "isStreaming": false, "contextWindow": contextTokens, "messageCount": len(w.History), "tokens": record{"input": w.Input, "output": w.Output, "total": w.Input + w.Output}, "unknownUsage": w.Unknown, "requests": w.Requests, "pending": w.Pending}
}
func modelInfo(id string) record {
	input := []string{"text"}
	if id == model {
		input = append(input, "image")
	}
	return record{"input": input, "provider": "deepseek", "id": id, "contextWindow": contextTokens, "maxTokens": answerMax, "reasoning": true}
}
func (w *Workspace) commandList() []record {
	var out []record
	for _, c := range w.userCommands {
		out = append(out, record{"source": "extension", "name": c.Name, "description": c.Description})
	}
	for _, group := range [][]resource{w.resources.Templates, w.resources.Skills} {
		for _, x := range group {
			source := "prompt"
			if strings.HasPrefix(x.Name, "skill:") {
				source = "skill"
			}
			out = append(out, record{"name": x.Name, "description": x.Description, "source": source})
		}
	}
	return out
}
