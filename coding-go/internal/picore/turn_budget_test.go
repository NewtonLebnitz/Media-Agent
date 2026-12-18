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
			if len(request.Tools) != 4 || !strings.Contains(instructions, "Last turn with tools") {
				t.Fatal("tool budget not visible")
			}
			return a, truncatedReply
		}
		msg := request.Messages[len(request.Messages)-1].Content
		if count != 2 || len(request.Tools) != 0 || !strings.Contains(instructions, "Tools are disabled") || !strings.Contains(msg, "No tools") || strings.Contains(msg, "small tool call") {
			t.Fatal("incorrect recovery instructions", msg)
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
