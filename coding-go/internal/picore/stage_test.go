package picore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPiCombined(t *testing.T) {
	b, e := os.ReadFile("testdata/pi-combined.json")
	var want [][]string
	if e != nil || json.Unmarshal(b, &want) != nil || len(want) != 5 {
		t.Fatal("invalid upstream trace")
	}
	w, _, _ := fixture(t)
	steer, follow := make(chan string, 1), make(chan string, 1)
	w.follow = follow
	rounds, checks := 0, 0
	w.runner = &stubRunner{fn: func(_ context.Context, f files, _ string) (Check, error) {
		checks++
		if checks == 1 {
			steer <- "steer"
			follow <- "follow"
			return Check{Exit: 1, Output: "expected fixed"}, nil
		}
		if f["x.md"] != "fixed" {
			t.Fatal("wrong test version")
		}
		return Check{Pass: true, Output: "ok"}, nil
	}}
	var events []string
	run := turn{w, Permit{true, true}, func(_ context.Context, body []byte, _ func(string)) (answer, error) {
		var q struct{ Messages []Message }
		if json.Unmarshal(body, &q) != nil {
			t.Fatal("request")
		}
		var got []string
		for _, m := range q.Messages[1:] {
			switch m.Role {
			case "user":
				got = append(got, m.Content)
			case "assistant":
				got = append(got, m.Role)
			case "tool":
				name := m.ID + "✓"
				if m.ID == "fail" && strings.Contains(m.Content, "expected fixed") {
					name = "fail!"
				}
				got = append(got, name)
			}
		}
		if rounds >= len(want) || !reflect.DeepEqual(got, want[rounds]) {
			t.Fatalf("turn %d: %v", rounds, got)
		}
		rounds++
		events = append(events, "request")
		m := Message{Role: "assistant"}
		cmd := Function{"bash", `{"command":"go test ./..."}`}
		switch rounds {
		case 1:
			m.Calls = []Call{{"fail", "function", cmd}}
		case 2:
			w.seen["x.md"] = hash([]byte("base"))
			m.Calls = []Call{{"edit", "function", Function{"edit", `{"path":"x.md","oldText":"base","newText":"fixed"}`}}}
		case 3:
			m.Calls = []Call{{"test", "function", cmd}}
		default:
			m.Content = "done"
		}
		return answer{m, 120, 23}, nil
	}, func(s string) {
		if strings.HasPrefix(s, "\n→ ") {
			events = append(events, strings.Fields(s)[1])
		}
	}, steer}
	if e := run.run(context.Background(), "request"); e != nil || checks != 2 || w.Task.Requests != 5 || w.Task.Status != "full check passed" || strings.Join(events, " ") != "request bash request edit request bash request request" {
		t.Fatal(e, events)
	}
	if w.start(w.ID, false) != nil || w.Tested != fingerprint(w.View) || w.Checks[0].Status != "failed" || w.History[2].ID != "fail" {
		t.Fatal("lost failed call or evidence on restart")
	}
}
func TestPiModelWindow(t *testing.T) {
	w, _, _ := fixture(t)
	w.History = []Message{{Role: "user", Content: "original"}, {Role: "assistant", Content: strings.Repeat("a", 70000), Reasoning: "synthetic-marker"}, {Role: "user", Content: "continue"}}
	w.stream = true
	b, e := packet(w, Permit{}, 10)
	if e != nil || len(b) <= 16384 || !strings.Contains(string(b), `"reasoning_content":"synthetic-marker"`) || !strings.Contains(string(b), `"max_tokens":384000`) || !strings.Contains(string(b), `"reasoning_effort":"high"`) {
		t.Fatal("model profile", e)
	}
	for _, tc := range [][2]int{{512, 384000}, {700000, 195000}, {900000, 32768}, {980000, 15904}, {995904, 0}} {
		if outputRoom(contextTokens, tc[0], answerMax) != tc[1] {
			t.Fatal(tc)
		}
	}
	w.Usage = &UsageMark{2, 980000}
	b, e = packet(w, Permit{}, 2)
	if e != nil || !strings.Contains(string(b), `"max_tokens":15634`) {
		t.Fatal("missing usage adjustment", e)
	}
	w.effort = "off"
	w.outputLimit = 1024
	b, e = packet(w, Permit{}, 3)
	if e != nil || !strings.Contains(string(b), `"max_tokens":1024`) || strings.Contains(string(b), "reasoning_effort") {
		t.Fatal("explicit limit")
	}
}
func TestStreamingHistory(t *testing.T) {
	for _, stream := range []bool{false, true} {
		w, _, _ := fixture(t)
		var shown strings.Builder
		a := strings.Repeat("z", 540000)
		m := fmt.Sprintf(`{"role":"assistant","reasoning_content":"synthetic-marker","content":"%s"}`, a)
		usage := `"usage":{"prompt_tokens":21000,"completion_tokens":6000}`
		wire := fmt.Sprintf(`{"choices":[{"message":%s,"finish_reason":"stop"}],%s}`, m, usage)
		var reply answer
		var e error
		if stream {
			wire = "data: " + strings.Replace(wire, "message", "delta", 1) + "\n\ndata: [DONE]\n"
			reply, e = parseStream(strings.NewReader(wire), func(s string) { shown.WriteString(s) })
			if shown.String() != a {
				t.Fatal("display leaked private field")
			}
		} else {
			reply, e = parseCompletion(strings.NewReader(wire))
		}
		if e != nil || reply.Output != 6000 || reply.Message.Content != a || reply.Message.Reasoning != "synthetic-marker" {
			t.Fatal("large response", e)
		}
		w.History = []Message{{Role: "user", Content: "prompt"}, reply.Message}
		if w.save() != nil || w.start(w.ID, false) != nil {
			t.Fatal("resume")
		}
		b, e := packet(w, Permit{}, 3)
		hist, _ := w.local(context.Background(), "/history", true)
		if e != nil || !strings.Contains(string(b), "synthetic-marker") || strings.Contains(hist, "synthetic-marker") {
			t.Fatal("private replay")
		}
	}
}
func TestSummaryBoundary(t *testing.T) {
	for _, mode := range []string{"ok", "cancel", "tool", "budget", "unknown", "cut"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := fixture(t)
			w.window = 40000
			w.History = []Message{{Role: "user", Content: "preserve API"}}
			w.Task = &TaskState{Start: 0}
			for i := 0; i < 29; i++ {
				id := fmt.Sprint(i)
				w.History = append(w.History, Message{Role: "assistant", Reasoning: "opaque", Calls: []Call{{id, "function", Function{"read", "{}"}}}}, Message{Role: "tool", ID: id, Content: strings.Repeat("a", 3400) + id})
				if i == 2 {
					w.History = append(w.History, Message{Role: "user", Content: "keep tests"})
				}
			}
			if mode == "budget" {
				w.requestLimit = 1
			}
			before := fingerprint(w.History)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			n := 0
			r := turn{w: w, emit: func(string) {}, provider: func(_ context.Context, b []byte, _ func(string)) (answer, error) {
				n++
				a := answer{Message{Role: "assistant", Content: "earlier progress"}, 25000, 10}
				if n == 1 {
					if strings.Contains(string(b), `"tools":`) || strings.Contains(string(b), "opaque") {
						t.Fatal("summary permissions")
					}
					switch mode {
					case "cancel":
						cancel()
					case "tool":
						a.Message.Calls = []Call{{"x", "function", Function{"write", "{}"}}}
					case "unknown":
						return answer{}, broken
					case "cut":
						return a, truncatedReply
					}
				} else {
					var q struct{ Messages []Message }
					if json.Unmarshal(b, &q) != nil || !strings.Contains(string(b), "earlier progress") || !strings.Contains(string(b), "preserve API") || !strings.Contains(string(b), "keep tests") {
						t.Fatal("lost context")
					}
					prev := ""
					for _, m := range q.Messages {
						if len(m.Calls) > 0 {
							prev = m.Calls[0].ID
						} else if m.Role == "tool" && m.ID != prev {
							t.Fatal("broken tool pair")
						}
					}
					if prev != "28" {
						t.Fatal("lost latest result")
					}
					a.Input = 10000
				}
				return a, nil
			}}
			e := r.run(ctx, "/continue")
			if w.start(w.ID, false) != nil || fingerprint(w.History[:60]) != before {
				t.Fatal("damaged history")
			}
			if mode == "ok" {
				if e != nil || n != 2 || w.Task.Compactions != 1 || w.Memory == nil || w.Task.Requests != 2 {
					t.Fatal(e, n)
				}
			} else if e == nil || w.Memory != nil || mode == "budget" && n != 0 || mode == "unknown" && w.Unknown != 1 || mode == "cancel" && !errors.Is(e, context.Canceled) {
				t.Fatal("unsafe compaction", e, n)
			}
		})
	}
}
func TestConfirmedRollback(t *testing.T) {
	for _, mode := range []string{"restore", "changed", "damaged", "pending", "stale"} {
		t.Run(mode, func(t *testing.T) {
			w, dir, _ := fixture(t)
			w.View["x.md"] = "edit"
			w.View["created.md"] = "first"
			w.View["unused.md"] = "other"
			if _, e := w.diff([]int{1, 3}); e != nil {
				t.Fatal(e)
			}
			if _, e := w.apply(); e != nil {
				t.Fatal(e)
			}
			id := w.LastApply
			if w.start(w.ID, false) != nil || id == "" {
				t.Fatal("lost backup")
			}
			if _, e := w.rollback(id); e == nil {
				t.Fatal("unreviewed rollback")
			}
			if _, e := w.local(context.Background(), "/rollback", false); e == nil {
				t.Fatal("pipe")
			}
			if _, e := w.rollback(""); e != nil {
				t.Fatal(e)
			}
			switch mode {
			case "changed":
				if os.WriteFile(filepath.Join(dir, "x.md"), []byte("newer"), 0600) != nil {
					t.Fatal("fixture")
				}
			case "damaged":
				if os.WriteFile(filepath.Join(w.folder, "backup-"+id+".json"), nil, 0600) != nil {
					t.Fatal("fixture")
				}
			case "pending":
				if os.WriteFile(filepath.Join(w.folder, "applying.json"), nil, 0600) != nil {
					t.Fatal("fixture")
				}
			case "stale":
				w.View["unused.md"] = "next"
			}
			before, _, _ := snapshot(dir)
			_, e := w.local(context.Background(), "/rollback "+id, true)
			got, _, _ := snapshot(dir)
			if mode == "restore" {
				if e != nil || len(got) != 1 || got["x.md"] != "base" || w.View["unused.md"] != "other" || w.start(w.ID, false) != nil || w.LastApply != "" {
					t.Fatal("restore", e)
				}
			} else if e == nil || fingerprint(before) != fingerprint(got) {
				t.Fatal("conflict changed source")
			}
		})
	}
}
