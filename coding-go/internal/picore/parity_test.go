package picore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestActiveGoalSurvivesTruncation(t *testing.T) {
	w, _, _ := fixture(t)
	goal := strings.Repeat("界", 930) + " preserve the public API and add tests"
	for i := 0; i < 4; i++ {
		if i == 0 {
			w.History = append(w.History, Message{Role: "user", Content: goal})
		}
		w.History = append(w.History, Message{Role: "assistant", Calls: []Call{{"a", "function", Function{"read", `{"path":"x.md"}`}}}}, Message{Role: "tool", ID: "a", Content: strings.Repeat("x", 3850)})
	}
	w.Task = &TaskState{Start: 0}
	w.recovering = true
	b, err := packet(w, Permit{true, true}, 1)
	if err != nil || len(b) > requestMax || !strings.Contains(string(b), goal) || !strings.Contains(string(b), "truncated") || !strings.Contains(string(b), "tool_call_id") {
		t.Fatalf("lost user goal or recent exchange (bytes=%d err=%v)", len(b), err)
	}
}

func TestLastRequestCanVerify(t *testing.T) {
	w, _, _ := fixture(t)
	w.requestLimit = 1
	w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) { return Check{Pass: true, Output: "tested"}, nil }}
	sent := 0
	r := turn{w, Permit{true, true}, func(_ context.Context, b []byte, _ func(string)) (answer, error) {
		sent++
		var req struct{ Tools []any }
		if json.Unmarshal(b, &req) != nil || len(req.Tools) != 4 {
			t.Errorf("last request lacks tools")
		}
		return answer{Message{Role: "assistant", Calls: []Call{{"a", "function", Function{"bash", `{"command":"go test ./..."}`}}}}, 10, 4}, nil
	}, func(string) {}, nil}
	err := r.run(context.Background(), "Run the suite")
	if err != nil || sent != 1 || w.Tested != fingerprint(w.View) {
		t.Fatalf("missing final test, sent=%d err=%v", sent, err)
	}
}
