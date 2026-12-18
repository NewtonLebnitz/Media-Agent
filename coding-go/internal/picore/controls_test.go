package picore

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSteerAndStop(t *testing.T) {
	w, _, _ := fixture(t)
	ch := make(chan string, 1)
	ch <- "keep the old output"
	calls := 0
	run := turn{w: w, steer: ch, emit: func(string) {}, provider: func(ctx context.Context, body []byte, _ func(string)) (answer, error) {
		calls++
		if calls == 2 && !strings.Contains(string(body), "keep the old output") {
			t.Fatal("missing steer")
		}
		return answer{Message{Role: "assistant", Content: "noted"}, 22, 3}, nil
	}}
	if e := run.run(context.Background(), "explain"); e != nil || calls != 2 {
		t.Fatal(e, calls)
	}
}
func TestWindowBound(t *testing.T) {
	w, _, _ := fixture(t)
	for i := 0; i < 50; i++ {
		w.History = append(w.History, Message{Role: "user", Content: "start"}, Message{Role: "assistant", Calls: []Call{{"q", "function", Function{"bash", "{}"}}}}, Message{Role: "tool", ID: "q", Content: strings.Repeat("a", 3800)})
	}
	w.History = append(w.History, Message{Role: "user", Content: "latest"})
	packet, e := packet(w, Permit{Edit: true, Commands: true}, 4)
	if e != nil || len(packet) > requestMax {
		t.Fatal(e)
	}
	var req struct{ Messages []Message }
	if json.Unmarshal(packet, &req) != nil || req.Messages[1].Role != "user" || req.Messages[len(req.Messages)-1].Content != "latest" {
		t.Fatal("trimmed request")
	}
	for i, m := range req.Messages {
		if m.Role == "tool" && (i == 0 || len(req.Messages[i-1].Calls) == 0) {
			t.Fatal("orphaned result")
		}
	}
}
func TestReadOnlyAndMissingDiff(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["x.md"] = "first"
	if _, e := w.diff(nil); e != nil {
		t.Fatal(e)
	}
	w.View["x.md"] = "second"
	if _, e := w.apply(); e == nil {
		t.Fatal("outdated review")
	}
	if _, e := w.local(context.Background(), "/apply", false); e == nil {
		t.Fatal("piped application")
	}
	if display("ok\x1b\u0007\u202e") != "ok" {
		t.Fatal("terminal escapes")
	}
}
func TestPartialApplyReport(t *testing.T) {
	w, d, _ := fixture(t)
	b := backup{Project: d, Session: w.ID, ID: nonce(), Before: files{"x.md": "base"}, After: files{"x.md": "one", "y.md": "two"}, Created: []string{"y.md"}}
	if persist(filepath.Join(w.folder, "applying.json"), b) != nil {
		t.Fatal("journal")
	}
	if os.WriteFile(filepath.Join(d, "x.md"), []byte("one"), 0600) != nil {
		t.Fatal("partial")
	}
	report, e := w.recovery()
	if e != nil || !strings.Contains(report, "written  x.md") || !strings.Contains(report, "original  y.md") {
		t.Fatal(report, e)
	}
	if e = w.install(b); e == nil {
		t.Fatal("second apply")
	}
}
