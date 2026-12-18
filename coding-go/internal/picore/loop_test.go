package picore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestStream(t *testing.T) {
	good := "data: " + `{"choices":[{"delta":{"role":"assistant","tool_calls":[{"id":"x","type":"function","index":0,"function":{"name":"read","arguments":"{\"path\":"}}]}}]}` + "\n" +
		"data: " + `{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"x.md\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":8,"completion_tokens":4}}` + "\n" + "data: [DONE]\n"
	a, e := parseStream(strings.NewReader(good), func(string) {})
	if e != nil || a.Input != 8 || a.Message.Calls[0].Function.Arguments != `{"path":"x.md"}` {
		t.Fatal(e, good)
	}
	for _, s := range []string{"", good[:len(good)-10], strings.Replace(good, `"finish_reason":"tool_calls"`, `"finish_reason":"length"`, 1), strings.Replace(good, "prompt_tokens", "bad", 1), strings.Replace(good, "index\":0", "index\":9", 1)} {
		if _, e := parseStream(strings.NewReader(s), func(string) {}); e == nil {
			t.Fatal("partial executed")
		}
	}
	var text string
	a, e = parseStream(strings.NewReader("data: "+`{"choices":[{"delta":{"content":"你好"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`+"\ndata: [DONE]\n"), func(s string) { text += s })
	if e != nil || a.Message.Content != text || text != "你好" {
		t.Fatal(e)
	}
}
func TestPiLoop(t *testing.T) {
	w, _, _ := fixture(t)
	ops := []Function{{"read", `{"path":"x.md"}`}, {"edit", `{"path":"x.md","oldText":"base","newText":"fixed"}`}, {"write", `{"path":"another.go","content":"package other"}`}, {"bash", `{"command":"grep fixed"}`}}
	i := 0
	provider := func(_ context.Context, b []byte, _ func(string)) (answer, error) {
		var r struct{ Messages []Message }
		if len(b) > requestMax || json.Unmarshal(b, &r) != nil {
			t.Fatal("request")
		}
		if i > 0 && r.Messages[len(r.Messages)-1].ID != "op" {
			t.Fatal("unpaired call")
		}
		a := answer{Message: Message{Role: "assistant"}, Input: 20, Output: 4}
		if i < len(ops) {
			a.Message.Calls = []Call{{"op", "function", ops[i]}}
		} else {
			a.Message.Content = "done"
		}
		i++
		return a, nil
	}
	run := turn{w, Permit{Edit: true}, provider, func(string) {}, nil}
	if e := run.run(context.Background(), "work"); e != nil || i != 5 || w.Input != 100 || w.View["x.md"] != "fixed" || len(changes(w.Base, w.View)) != 2 {
		t.Fatal(e, i)
	}
	if e := w.start(w.ID, false); e != nil || w.View["x.md"] != "fixed" || w.Requests != 5 {
		t.Fatal(e)
	}
}
func TestCancellationAndUnknownCharge(t *testing.T) {
	w, _, _ := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	run := turn{w, Permit{Edit: true}, func(context.Context, []byte, func(string)) (answer, error) {
		cancel()
		return answer{Message: Message{Role: "assistant", Calls: []Call{{"op", "function", Function{"write", `{"path":"late.md","content":"late"}`}}}}}, nil
	}, func(string) {}, nil}
	if e := run.run(ctx, "try"); !errors.Is(e, context.Canceled) || w.Unknown != 1 || len(w.View) != 1 {
		t.Fatal(e)
	}
	if e := run.run(context.Background(), "again"); e == nil || w.Requests != 1 {
		t.Fatal("unexpected resend")
	}
}
