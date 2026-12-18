package picore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestRPCControl(t *testing.T) {
	w, _, _ := fixture(t)
	in, writer := io.Pipe()
	output, stream := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	defer writer.Close()
	defer output.Close()
	fn := func(c context.Context, b []byte, emit func(string)) (answer, error) {
		emit("partial")
		<-c.Done()
		return answer{}, errNotSent
	}
	done := make(chan error, 1)
	go func() { done <- wire(ctx, w, fn, Permit{}, "rpc", "", in, stream); stream.Close() }()
	defer in.Close()
	send := func(s string) {
		if _, e := io.WriteString(writer, s+"\n"); e != nil {
			t.Fatal(e)
		}
	}
	dec := json.NewDecoder(output)
	get := func(kind string) record {
		for {
			var row record
			if e := dec.Decode(&row); e != nil {
				t.Fatal(e)
			}
			if row["type"] == kind {
				return row
			}
		}
	}
	send(`{"type":"prompt","message":"inspect","id":"one"}`)
	if get("response")["id"] != "one" {
		t.Fatal("correlation")
	}
	get("message_update")
	for _, s := range []string{`{"type":"steer","message":"stay"}`, `{"type":"follow_up","message":"then"}`, `{"type":"clear_queue"}`, `{"type":"get_state"}`, `{"type":"abort"}`} {
		send(s)
		if get("response")["success"] != true {
			t.Fatal(s)
		}
	}
	if get("agent_end")["status"] != "cancelled" {
		t.Fatal("cancel")
	}
	writer.Close()
	io.Copy(io.Discard, output)
	if !errors.Is(<-done, context.Canceled) || w.Unknown != 0 {
		t.Fatal("cancel failed")
	}
}
func TestJSONEvents(t *testing.T) {
	w, _, _ := fixture(t)
	n := 0
	fn := func(c context.Context, b []byte, emit func(string)) (answer, error) {
		n++
		a := answer{Message{Role: "assistant", Reasoning: "private-field"}, 12, 2}
		if n == 1 {
			a.Message.Calls = []Call{{"x", "function", Function{"read", `{"path":"x.md"}`}}}
		} else {
			a.Message.Content = "ok"
			emit("ok")
		}
		return a, nil
	}
	var out bytes.Buffer
	if e := wire(context.Background(), w, fn, Permit{}, "json", "test", nil, &out); e != nil {
		t.Fatal(e)
	}
	if strings.Contains(out.String(), "private-field") {
		t.Fatal("private response exposed")
	}
	var events []string
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var row record
		if json.Unmarshal([]byte(line), &row) != nil {
			t.Fatal("invalid JSON")
		}
		events = append(events, row["type"].(string))
	}
	want := "session agent_start turn_start message_start message_end message_start message_end tool_execution_start tool_execution_end message_start message_end turn_end turn_start message_start message_update message_end turn_end agent_end"
	if strings.Join(events, " ") != want {
		t.Fatal(events)
	}
}
func TestRPCOfflineAndRequestGate(t *testing.T) {
	w, _, _ := fixture(t)
	fixtureHistory(w)
	if w.save() != nil {
		t.Fatal("save")
	}
	input := "not-json\n" + `{"type":"apply"}` + "\n" + `{"type":"prompt","message":"pay"}` + "\n"
	for _, k := range strings.Fields("get_state get_messages get_tree get_entries get_last_assistant_text get_fork_messages get_commands get_session_stats get_available_models get_available_thinking_levels cycle_thinking_level clone") {
		input += "{\"type\":\"" + k + "\"}\r\n"
	}
	var out bytes.Buffer
	if wire(context.Background(), w, nil, Permit{}, "rpc", "", strings.NewReader(input), &out) != nil || strings.Count(out.String(), `"success":false`) != 3 || strings.Count(out.String(), `"success":true`) != 12 || strings.Contains(out.String(), "private-field") {
		t.Fatal("offline commands or redaction", out.String())
	}
	trial := 0
	fn := func(c context.Context, b []byte, emit func(string)) (answer, error) {
		trial++
		return answer{Message{Role: "assistant", Content: "ok"}, 8, 1}, nil
	}
	out.Reset()
	input = strings.Repeat("{\"type\":\"prompt\",\"message\":\"task\"}\n", 3)
	if e := wire(context.Background(), w, fn, Permit{}, "rpc", "", strings.NewReader(input), &out); e != nil || trial != 1 {
		t.Fatal(e, trial)
	}
}
func TestPiEditorKeys(t *testing.T) {
	w, _, _ := fixture(t)
	var ed editor
	ch := make(chan input, 40)
	lines(strings.NewReader("名🙂\x1b[D文\x1b[C\x1b[200~\n/quit\r\n\x1b[201~\x1b\r"), true, ch)
	submitted := 0
	for ev := range ch {
		if ev.key == "submit" {
			submitted++
			if !ev.queue {
				t.Fatal("pasted newline submitted")
			}
		} else {
			ed.edit(ev)
		}
	}
	if submitted != 1 || string(ed.line) != "名文🙂\n/quit\n" {
		t.Fatal(submitted, string(ed.line))
	}
	ed.remember("history")
	ed.edit(input{key: "up"})
	if string(ed.line) != "history" {
		t.Fatal("history")
	}
	ed.set("read @x")
	ed.complete(w)
	if string(ed.line) != "read @x.md " {
		t.Fatal("file completion")
	}
	ed.set("/clo")
	ed.complete(w)
	if string(ed.line) != "/clone " {
		t.Fatal("command completion")
	}
	if !strings.Contains(paint("+ change", "dark"), "\x1b[32m") {
		t.Fatal("diff color")
	}
}
func TestManualSummaryAndBang(t *testing.T) {
	w, _, _ := fixture(t)
	fixtureHistory(w)
	ctx := context.Background()
	if _, e := w.local(ctx, "!!ls", true); e != nil || len(w.History) != 7 {
		t.Fatal("private command", e)
	}
	if _, e := w.local(ctx, "!ls", true); e != nil || len(w.History) != 8 {
		t.Fatal("shared observation", e)
	}
	fn := func(c context.Context, b []byte, _ func(string)) (answer, error) {
		if !strings.Contains(string(b), "keep timeline") || strings.Contains(string(b), "private-field") || strings.Contains(string(b), `"tools":`) {
			t.Fatal("summary context")
		}
		return answer{Message{Role: "assistant", Content: "summary"}, 25, 3}, nil
	}
	before := fingerprint(w.History)
	r := turn{w, Permit{}, fn, func(string) {}, nil}
	if e := r.summarize(ctx, "keep timeline"); e != nil || w.Memory == nil || w.Requests != 1 || fingerprint(w.History) != before || w.start(w.ID, false) != nil {
		t.Fatal(e)
	}
}
func TestFormatMultiple(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["a.go"] = "package a\nfunc X()int{return 1}\n"
	w.View["b.go"] = "package a\nfunc B()int{return 2}\n"
	before := fingerprint(w.View)
	if _, e := w.formatGo(context.Background(), "gofmt -w a.go absent.go", Permit{true, true}); e == nil || before != fingerprint(w.View) {
		t.Fatal("partial format")
	}
	if _, e := w.formatGo(context.Background(), "gofmt -w a.go b.go", Permit{true, true}); e != nil || !strings.Contains(w.View["a.go"], "X() int") || !strings.Contains(w.View["b.go"], "B() int") {
		t.Fatal(e)
	}
}

func TestRPCDraft(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["x.md"] = "body as data"
	w.resources.Templates = []resource{{Name: "inspect", Body: "review $1"}}
	const typed = "/inspect @x.md"
	fn := func(_ context.Context, b []byte, emit func(string)) (answer, error) {
		if !bytes.Contains(b, []byte("body as data")) || bytes.Contains(b, []byte(typed)) {
			return answer{}, errors.New("input leak or missing attachment")
		}
		return answer{Message{Role: "assistant", Content: "ok"}, 9, 2}, nil
	}
	var out bytes.Buffer
	in := strings.NewReader(`{"type":"prompt","message":"/inspect @x.md"}` + "\n")
	if e := wire(context.Background(), w, fn, Permit{}, "rpc", "", in, &out); e != nil {
		t.Fatal(e)
	}
	if w.Inputs[1] != typed || len(w.History) != 2 || !strings.Contains(w.History[0].Content, "body as data") {
		t.Fatal("missing editor input")
	}
	if _, e := w.navigate("/fork", "1", true); e != nil || w.draft != typed {
		t.Fatal("rpc draft", e)
	}
}
