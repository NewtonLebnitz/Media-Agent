package picore

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCompleteToolRoundTrip(t *testing.T) {
	w, _, _ := fixture(t)
	var sent int
	transport := fakeWire(func(r *http.Request) (*http.Response, error) {
		sent++
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if !strings.Contains(string(b), `"stream":false`) || strings.Contains(string(b), "stream_options") {
			t.Fatal("unexpected stream")
		}
		if sent == 2 && !strings.Contains(string(b), `"tool_call_id":"abc"`) {
			t.Fatal("result not linked")
		}
		message := Message{Role: "assistant", Content: "done"}
		finish := "stop"
		if sent == 1 {
			finish = "tool_calls"
			message = Message{Role: "assistant", Calls: []Call{{"abc", "function", Function{"read", `{"path":"x.md"}`}}}}
		}
		reply, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "finish_reason": finish, "message": message}}, "usage": map[string]int{"prompt_tokens": 20, "completion_tokens": 12}})
		response := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(reply)))}
		response.Header.Set("Content-Type", "application/json; charset=utf-8")
		return response, nil
	})
	run := turn{w, Permit{}, httpProvider("local-dummy-key-only", transport), func(string) {}, nil}
	if e := run.run(context.Background(), "inspect"); e != nil || sent != 2 || w.Input != 40 || w.Output != 24 || w.seen["x.md"] == "" {
		t.Fatal(e, sent)
	}
}
func TestBadCompletion(t *testing.T) {
	valid := `{"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":9,"completion_tokens":1}}`
	for _, bad := range []string{valid[:len(valid)-1], valid + valid, strings.Replace(valid, "prompt_tokens", "unknown", 1), strings.Replace(valid, "stop", "length", 1), strings.Replace(valid, "stop", "tool_calls", 1), strings.Replace(valid, "assistant", "system", 1), strings.Repeat("a", 512<<10+1)} {
		if _, err := parseCompletion(strings.NewReader(bad)); err == nil {
			t.Fatal("invalid completion")
		}
	}
}
func TestLowerLimit(t *testing.T) {
	w, _, _ := fixture(t)
	w.requestLimit = 1
	count := 0
	run := turn{w, Permit{}, func(_ context.Context, b []byte, _ func(string)) (answer, error) {
		count++
		if !strings.Contains(string(b), `"tools":`) || strings.Contains(string(b), `"name":"edit"`) {
			t.Fatal("read-only tools missing or elevated")
		}
		return answer{Message: Message{Role: "assistant", Content: "ok"}, Input: 10, Output: 1}, nil
	}, func(string) {}, nil}
	if run.run(context.Background(), "check") != nil || count != 1 {
		t.Fatal("cap")
	}
}

func TestTruncationNeverExecutesPartialCalls(t *testing.T) {
	for _, known := range []bool{false, true} {
		w, _, _ := fixture(t)
		calls := 0
		run := turn{w, Permit{Edit: true}, func(ctx context.Context, b []byte, _ func(string)) (answer, error) {
			calls++
			if calls == 2 && !strings.Contains(string(b), "truncated") {
				t.Fatal("missing limit feedback")
			}
			a := answer{Message: Message{Role: "assistant", Calls: []Call{{"danger", "function", Function{"write", `{"path":"bad.go","content":"package wrong"}`}}}}}
			if known {
				a.Input = 20
				a.Output = answerMax
			}
			return a, truncatedReply
		}, func(string) {}, nil}
		if run.run(context.Background(), "work") == nil || len(w.View) != 1 || calls != map[bool]int{true: 2, false: 1}[known] {
			t.Fatal(known, calls)
		}
		want := "usage unresolved"
		if known {
			want = "output limit reached"
		}
		if err := w.start(w.ID, false); err != nil || w.Task.Status != want {
			t.Fatalf("expected %q after restart, got %q (%v)", want, w.Task.Status, err)
		}
	}
}
