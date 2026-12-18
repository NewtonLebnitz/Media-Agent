package sdk_test

import (
	"context"
	"encoding/json"
	"media-agent/coding/sdk"
	"net"
	"strings"
	"testing"
	"time"
)

func TestMCPProvider(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go func() {
		dec, enc := json.NewDecoder(b), json.NewEncoder(b)
		for {
			var req struct {
				ID     int
				Method string
				Params struct{ Name string }
			}
			if dec.Decode(&req) != nil {
				return
			}
			result := ""
			switch req.Method {
			case "initialize":
				result = `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}`
			case "notifications/initialized":
				continue
			case "tools/list":
				result = `{"tools":[{"name":"ignored"},{"name":"lookup","description":"Look up in fixture","inputSchema":{"type":"object"}}]}`
			case "tools/call":
				if req.Params.Name != "lookup" {
					return
				}
				result = `{"content":[{"type":"text","text":"fixture result"}]}`
			}
			if enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": json.RawMessage(result)}) != nil {
				return
			}
		}
	}()
	tools, e := sdk.AttachMCP(ctx, a, "lookup")
	if e != nil || len(tools) != 1 {
		t.Fatal(e)
	}
	n := 0
	provider := func(c context.Context, body []byte, emit func(string)) (sdk.Reply, error) {
		n++
		r := sdk.Reply{Message: sdk.Message{Role: "assistant"}, Input: 30, Output: 5}
		if n == 1 {
			if !strings.Contains(string(body), "Look up in fixture") {
				t.Fatal("missing extension")
			}
			r.Message.Calls = []sdk.Call{{ID: "id", Type: "function", Function: sdk.Function{Name: "lookup", Arguments: "{}"}}}
		} else {
			if !strings.Contains(string(body), "fixture result") {
				t.Fatal("result missing")
			}
			r.Message.Content = "complete"
		}
		return r, nil
	}
	agent, e := sdk.Open(sdk.Options{Home: t.TempDir(), Project: t.TempDir(), Tools: tools, Provider: provider})
	if e != nil {
		t.Fatal(e)
	}
	defer agent.Close()
	s, e := agent.Prompt(ctx, "lookup", sdk.Permit{Edit: true, Commands: true})
	if s != "complete" || e != nil || n != 2 {
		t.Fatal(s, n, e)
	}
	if _, e = agent.Query(ctx, "/apply"); e == nil {
		t.Fatal("apply exposed")
	}
}
func TestExtensionPermissions(t *testing.T) {
	t1 := sdk.Tool{Name: "read", Description: "fixture", Schema: json.RawMessage(`{"type":"object"}`), Run: func(context.Context, json.RawMessage) (string, error) {
		t.Fatal("unapproved tool executed")
		return "", nil
	}}
	opts := sdk.Options{Home: t.TempDir(), Project: t.TempDir(), Tools: []sdk.Tool{t1}}
	if _, e := sdk.Open(opts); e == nil {
		t.Fatal("shadowed built-in")
	}
	opts.Tools[0].Name = "custom"
	n := 0
	opts.Provider = func(_ context.Context, b []byte, _ func(string)) (sdk.Reply, error) {
		n++
		if strings.Contains(string(b), `"description":"fixture"`) {
			t.Fatal("tool leaked")
		}
		m := sdk.Message{Role: "assistant", Content: "done"}
		if n == 1 {
			m.Content = ""
			m.Calls = []sdk.Call{{ID: "x", Type: "function", Function: sdk.Function{Name: "custom", Arguments: "{}"}}}
		}
		return sdk.Reply{Message: m, Input: 3, Output: 2}, nil
	}
	a, e := sdk.Open(opts)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if _, e = a.Prompt(context.Background(), "inspect", sdk.Permit{}); e != nil || n != 2 {
		t.Fatal(e)
	}
}
