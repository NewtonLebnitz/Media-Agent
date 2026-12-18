package picore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestLastTurnAfterTruncation(t *testing.T) {
	w, _, _ := fixture(t)
	w.requestLimit = 2
	count := 0
	run := turn{w, Permit{Edit: true, Commands: true}, func(ctx context.Context, b []byte, _ func(string)) (answer, error) {
		count++
		var request struct {
			Messages []Message
			Tools    []any
		}
		if err := json.Unmarshal(b, &request); err != nil || len(request.Messages) < 2 {
			t.Fatal(err)
		}
		a := answer{Input: 8, Output: answerMax, Message: Message{Role: "assistant"}}
		instructions := request.Messages[0].Content
		if count == 1 {
			if len(request.Tools) != 4 || strings.Contains(instructions, "Last request.") {
				t.Fatal("tool budget not visible")
			}
			return a, truncatedReply
		}
		if count != 2 || len(request.Tools) != 4 || !strings.Contains(instructions, "truncated") || !strings.Contains(instructions, "Last request.") || request.Messages[1].Content != "Add a test" {
			t.Fatal("lost task or tools on recovery")
		}
		if strings.Contains(instructions, "Batch") || strings.Contains(instructions, "Group independent") || strings.Contains(instructions, "32 ordered calls") || !strings.Contains(instructions, "single small complete action") {
			t.Fatal("conflicting instructions after the output limit")
		}
		a.Message.Content = "I could not finish the change."
		return a, nil
	}, func(string) {}, nil}
	if err := run.run(context.Background(), "Add a test"); err != nil || count != 2 || w.Unknown != 0 || len(w.Checks) != 0 {
		t.Fatal(err)
	}
}

func TestPlainTextToolMarkupIsInert(t *testing.T) {
	a := answer{Input: 10, Output: 20, Message: Message{Role: "assistant", Content: "<｜｜DSML｜｜ calls>go test ./...</｜｜DSML｜｜ calls>"}}
	r, err := validateCompletion(a, "stop")
	if err == nil || r.Output != 20 || r.Input != 10 || r.Message.Content != "" || len(r.Message.Calls) != 0 {
		t.Fatal("accepted malformed tool markup or lost usage")
	}
	if _, err = validateCompletion(a, "length"); !errors.Is(err, truncatedReply) {
		t.Fatal(err)
	}
}
func TestUnsupportedCompoundFeedback(t *testing.T) {
	view := files{"go.mod": "module demo\n"}
	for _, cmd := range []string{"cat go.mod; go version", "go test ./... && go build .", "cat go.mod | head"} {
		if _, err := shellRead(view, view, cmd); err == nil || !strings.Contains(err.Error(), "separate tool calls") {
			t.Error(cmd)
		}
	}
	if _, err := shellRead(view, view, "go version"); err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Fatal(err)
	}
}

func TestRecoveryGuidance(t *testing.T) {
	w, _, _ := fixture(t)
	w.History = []Message{{Role: "user", Content: "Check the file"}}
	for _, perm := range []Permit{{}, {Edit: true}, {Edit: true, Commands: true}} {
		for _, challenge := range []bool{false, true} {
			w.challenge = challenge
			for _, recovering := range []bool{false, true, false} {
				w.recovering = recovering
				b, err := packet(w, perm, 4)
				if err != nil {
					t.Fatal(err)
				}
				s := string(b)
				single := strings.Contains(s, "single small complete action")
				if single != recovering || strings.Contains(s, "32 ordered calls") == recovering {
					t.Fatal("lost or stale guidance")
				}
				if recovering && (strings.Contains(s, "Group independent") || strings.Contains(s, "Batch") || strings.Contains(s, "in one response")) {
					t.Fatal("contradictory batch guidance")
				}
				if challenge && perm.Commands && !strings.Contains(s, "No write, imports") {
					t.Fatal("lost exercise restrictions")
				}
			}
		}
	}
}
