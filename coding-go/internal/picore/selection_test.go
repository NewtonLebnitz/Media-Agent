package picore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestScopedModelsAndTools(t *testing.T) {
	w, _, _ := fixture(t)
	if _, e := w.modelScope("deepseek-flash,deepseek-v4-pro"); e != nil || w.cycle() != nil || w.modelID() != proModel {
		t.Fatal("cycle")
	}
	w.modelLocked = true
	if w.selectModel(model) == nil || w.selectModel("unconfigured") == nil {
		t.Fatal("model lock")
	}
	if _, e := selectTools("read,invalid", false); e == nil {
		t.Fatal("invalid tool")
	}
	w.allowed, _ = selectTools("read,grep,find,ls", false)
	w.View["nested/foo.go"] = "package foo\n// SUMMARY\n"
	b, e := packet(w, Permit{true, true}, 3)
	var input struct {
		Model string
		Tools []any
	}
	if e != nil || json.Unmarshal(b, &input) != nil || input.Model != proModel || len(input.Tools) != 4 || strings.Contains(string(b), `"name":"write"`) {
		t.Fatal("declarations")
	}
	for _, tc := range []struct{ name, arg, part string }{
		{"grep", `{"pattern":"summary","ignoreCase":true}`, "nested/foo.go:2:"},
		{"find", `{"pattern":"**/*.go"}`, "nested/foo.go"},
		{"ls", "{}", "nested/"},
	} {
		got, e := w.execute(context.Background(), Call{"x", "function", Function{tc.name, tc.arg}}, Permit{})
		if e != nil || !strings.Contains(got, tc.part) {
			t.Fatal(tc.name, got, e)
		}
	}
	w.allowed, _ = selectTools("", true)
	b, e = packet(w, Permit{true, true}, 3)
	if e != nil || strings.Contains(string(b), `"tools":`) {
		t.Fatal("no-tools request")
	}
	if _, e := w.execute(context.Background(), Call{"x", "function", Function{"read", `{"path":"x.md"}`}}, Permit{}); e == nil {
		t.Fatal("unauthorized invocation")
	}
}
func TestCLIGates(t *testing.T) {
	for _, args := range [][]string{{"--rpc-commands", "test"}, {"--mode", "rpc", "--rpc-commands", "wrong"}, {"--mode", "rpc", "--live", "--rpc-commands", "read", "--key-file", "unused", "--allow", "test"}, {"--mode", "rpc", "--live"}, {"--mode", "rpc", "--allow", "test"}, {"--mode", "json"}, {"--model", "unknown"}, {"--tools", "ls", "--no-tools"}, {"--trial", "repair", "--model", proModel}} {
		if Run(context.Background(), args) == nil {
			t.Fatal("invalid options accepted", args)
		}
	}
}
