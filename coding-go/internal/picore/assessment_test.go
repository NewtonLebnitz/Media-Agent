package picore

import (
	"context"
	"strings"
	"testing"
)

func TestSeparateReview(t *testing.T) {
	for _, mode := range []string{"ok", "ceiling", "tools"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := fixture(t)
			w.independent = true
			w.online = true
			w.requestLimit = 3
			if mode == "ceiling" {
				w.requestLimit = 2
			}
			w.View["x.md"] = "candidate"
			w.runner = &stubRunner{fn: func(context.Context, files, string) (Check, error) { return Check{Pass: true}, nil }}
			calls := 0
			tr := turn{w, Permit{true, true}, func(_ context.Context, data []byte, _ func(string)) (answer, error) {
				calls++
				m := Message{Role: "assistant"}
				switch calls {
				case 1:
					m.Reasoning = "private plan"
					m.Calls = []Call{{"c", "function", Function{"bash", `{"command":"go test ./..."}`}}}
				case 2:
					for _, s := range []string{"private plan", "tool_calls", "\"tools\""} {
						if strings.Contains(string(data), s) {
							t.Fatalf("leaked %s", s)
						}
					}
					if !strings.Contains(string(data), "candidate") || !strings.Contains(string(data), "actual request") {
						t.Fatal("missing review inputs")
					}
					m.Content = "Try zero input"
					if mode == "tools" {
						m.Calls = []Call{{"x", "function", Function{"write", `{"path":"bad.md","content":"x"}`}}}
					}
				case 3:
					if !strings.Contains(string(data), "Try zero input") {
						t.Fatal("review feedback missing")
					}
					m.Content = "Checked input.\n[review " + w.Tested[:12] + "]"
				}
				return answer{m, 20, 10}, nil
			}, func(string) {}, nil}
			err := tr.run(context.Background(), "actual request")
			if mode == "ok" {
				if err != nil || calls != 3 || w.Task.Assessment == nil || !w.Task.Review.Acknowledged {
					t.Fatal(err, calls)
				}
			} else if err == nil || calls > 2 || w.View["bad.md"] != "" || w.Task.Review.Acknowledged {
				t.Fatal("unsafe assessment", err, calls)
			}
		})
	}
}
