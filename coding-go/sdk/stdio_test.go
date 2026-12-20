package sdk_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"
	"time"
	"unicode/utf8"

	"media-agent/coding/sdk"
)

// A real second process. This fixture serves a deterministic Unicode counter,
// never touches project files and has no third-party dependencies.
func TestStdioCounterProcess(t *testing.T) {
	if os.Getenv("MEDIA_TEST_COUNTER") != "stdio" {
		return
	}
	dec := json.NewDecoder(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for {
		var q struct {
			ID     int
			Method string
			Params struct {
				Name      string
				Arguments struct{ Text string }
			}
		}
		if e := dec.Decode(&q); e != nil {
			return
		}
		var result any
		switch q.Method {
		case "initialize":
			result = json.RawMessage(`{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"test-counter","version":"1"}}`)
		case "notifications/initialized":
			continue
		case "tools/list":
			result = json.RawMessage(`{"tools":[{"name":"count","description":"Count Unicode code points.","inputSchema":{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}}]}`)
		case "tools/call":
			if q.Params.Name != "count" {
				return
			}
			if q.Params.Arguments.Text == "wait" {
				time.Sleep(15 * time.Second)
			}
			n, _ := json.Marshal(utf8.RuneCountInString(q.Params.Arguments.Text))
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": string(n)}}}
		default:
			return
		}
		if enc.Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": result}) != nil {
			return
		}
	}
}
func TestStdioMCP(t *testing.T) {
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	cfg := sdk.StdioServer{Executable: exe, Directory: dir, Args: []string{"-test.run=^TestStdioCounterProcess$"}, Env: []string{"MEDIA_TEST_COUNTER=stdio", "TMPDIR=" + dir, "TMP=" + dir, "TEMP=" + dir, "GOMAXPROCS=1", "GOMEMLIMIT=48MiB"}}
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	if _, _, e := sdk.StartMCP(ctx, sdk.StdioServer{Executable: "relative.exe", Directory: dir}, "count"); e == nil {
		t.Fatal("relative server")
	}
	if _, _, e := sdk.StartMCP(ctx, cfg, "count", "count"); e == nil {
		t.Fatal("duplicate tool")
	}
	tools, handle, e := sdk.StartMCP(ctx, cfg, "count")
	if e != nil {
		t.Fatal(e)
	}
	defer handle.Close()
	run := tools[0].Run
	value, e := run(ctx, json.RawMessage(`{"text":"你好 Pi"}`))
	if e != nil || value != "5" {
		t.Fatal(e, value)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = run(cancelCtx, json.RawMessage(`{}`)); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if value, e = run(ctx, json.RawMessage(`{"text":"ok"}`)); e != nil || value != "2" {
		t.Fatal(e, value)
	}
	short, expire := context.WithTimeout(ctx, 150*time.Millisecond)
	defer expire()
	if _, e = run(short, json.RawMessage(`{"text":"wait"}`)); e == nil || short.Err() == nil {
		t.Fatal("missing timeout", e)
	}
	if handle.Close() != nil || handle.Close() != nil {
		t.Fatal("close")
	}
	if _, e = run(ctx, json.RawMessage(`{}`)); e == nil || e == io.EOF {
		t.Fatal("closed connection reused")
	}
}
