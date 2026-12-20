//go:build linux

package main

import (
	"context"
	"strings"
	"testing"
)

func TestGatewayOffline(t *testing.T) {
	step := historicalStep()
	a, err := rehearse(bg, "mock", recordedStep{}, []byte(mockResponse))
	must(t, err)
	b, err := rehearse(bg, "replay", step, nil)
	must(t, err)
	expect(t, a.Mode != b.Mode && a.Source != b.Source && a.Action == step.Action && b.Action == step.Action && a.Result == b.Result && strings.Contains(b.Result, "ms / 1000 * 1000") && a.NetworkRequests+b.NetworkRequests == 0)
	for _, k := range []string{"version", "model", "sha", "action", "mode", "malformed", "repeated", "cancelled"} {
		t.Run(k, func(t *testing.T) {
			r, mode, data := step, "replay", mockResponse
			ctx, cancel := context.WithCancel(bg)
			defer cancel()
			switch k {
			case "version":
				r.Version++
			case "model":
				r.Model = "other"
			case "sha":
				r.SHA256 = digest(nil)
			case "action":
				r.Action.Count = 1
			case "mode":
				mode = "live"
			case "malformed":
				mode, data = "mock", "{"
			case "repeated":
				mode, data = "mock", wireReply("sample", "read_file", `{"file":1,"start":1,"count":4}`)
			case "cancelled":
				cancel()
			}
			out, e := rehearse(ctx, mode, r, []byte(data))
			expect(t, e != nil && out == (rehearsal{}))
		})
	}
}
