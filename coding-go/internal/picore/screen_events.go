package picore

import "strings"

// The adapter runs on the turn goroutine. Forward only the same public fields
// as visibleMessage, never hidden reasoning, raw tool arguments or login input.
type viewStream struct {
	output          chan<- update
	assistant, tool bool
}

func (s *viewStream) emit(text string) {
	switch {
	case s.tool:
		if strings.HasPrefix(text, "\n→ ") {
			s.output <- update{kind: "action", chunk: text}
		}
	case !s.assistant:
		s.output <- update{chunk: text}
	}
}
func (s *viewStream) event(e record) {
	m, _ := e["message"].(record)
	switch e["type"] {
	case "message_start":
		s.assistant = m["role"] == "assistant"
	case "message_update":
		ev, _ := e["assistantMessageEvent"].(record)
		if d, ok := ev["delta"].(string); ok && ev["type"] == "text_delta" {
			s.output <- update{kind: "delta", chunk: d}
		}
	case "message_end":
		s.assistant = false
		if m["role"] != "assistant" {
			return
		}
		if m["stopReason"] == "error" {
			s.output <- update{kind: "interrupted"}
			return
		}
		s.output <- update{kind: "assistant", chunk: screenText(m)}
	case "tool_execution_start":
		s.tool = true
	case "tool_execution_end":
		s.tool = false
		result, _ := e["result"].(record)
		kind := "tool"
		if e["isError"] == true {
			kind = "failed"
		}
		s.output <- update{kind: kind, chunk: screenText(result)}
	}
}
func screenText(m record) string {
	parts, _ := m["content"].([]record)
	var b strings.Builder
	for _, p := range parts {
		if p["type"] == "text" {
			if t, ok := p["text"].(string); ok {
				b.WriteString(t)
			}
		}
	}
	return b.String()
}
