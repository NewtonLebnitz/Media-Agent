//go:build ignore

package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type probeTransport func(*http.Request) (*http.Response, error)

func (fn probeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestPublicProbe(t *testing.T) {
	for _, kind := range []string{"success", "lost", "over-budget", "premature", "clarify", "repeat", "cancel", "unsynced"} {
		t.Run(kind, func(t *testing.T) {
			f, e := os.CreateTemp(t.TempDir(), "receipt")
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			if kind == "unsynced" {
				f.Close()
			}
			calls := 0
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			p := deepSeek{key: "only-a-fake-key", transport: probeTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				b, _ := io.ReadAll(r.Body)
				if len(b) > maxBody || bytes.Contains(b, []byte("only-a-fake-key")) || r.URL.String() != endpoint {
					t.Fatal("unexpected request")
				}
				if kind == "lost" {
					return nil, io.EOF
				}
				if kind == "cancel" {
					stop()
				}
				name, args := "read_file", `{\"file\":1,\"start\":1,\"count\":4}`
				if calls == 2 && kind != "repeat" {
					args = `{\"file\":2,\"start\":1,\"count\":4}`
				}
				if calls == 3 || kind == "premature" {
					name, args = "finish", `{\"file\":2,\"line\":3,\"text\":\"check truncation\"}`
				}
				if kind == "over-budget" {
					name, args = "search_text", `{\"query\":\"word`+string(rune('a'+calls))+`\"}`
				}
				if kind == "clarify" {
					name, args = "ask_user", `{\"text\":\"Units?\"}`
				}
				reply := `{"id":"r` + string(rune('a'+calls)) + `","model":"deepseek-flash","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"type":"function","id":"id","function":{"name":"` + name + `","arguments":"` + args + `"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":50,"completion_tokens":10,"total_tokens":60}}`
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
			})}
			err := sampleRun(ctx, p, f)
			want := map[string]int{"success": 3, "lost": 1, "over-budget": 4, "premature": 1, "clarify": 1, "repeat": 2, "cancel": 1, "unsynced": 0}
			if calls != want[kind] || (err == nil) != (kind == "success" || kind == "clarify") {
				t.Fatalf("got %d, %v", calls, err)
			}
			data, e := os.ReadFile(f.Name())
			if e != nil || bytes.Contains(data, []byte(p.key)) || bytes.Count(data, []byte(`"request":`)) != calls {
				t.Fatal("wrong receipt")
			}
		})
	}
}

func TestRecoveryLimits(t *testing.T) {
	dir := t.TempDir()
	b, e := legacyReservation()
	if e != nil {
		t.Fatal(e)
	}
	path := dir + "/old"
	if e = os.WriteFile(path, b, 0600); e != nil || !priorMatches(path) {
		t.Fatal("expected original reservation")
	}
	for _, other := range [][]byte{nil, b[:len(b)-1], append(b, 'x'), bytes.Replace(b, []byte(`"request":1`), []byte(`"request":2`), 1)} {
		if e = os.WriteFile(path, other, 0600); e != nil || priorMatches(path) {
			t.Fatal("accepted an invalid reservation")
		}
	}
	for _, n := range []int{401, 200} {
		f, e := os.CreateTemp(dir, "second")
		if e != nil {
			t.Fatal(e)
		}
		calls := 0
		p := deepSeek{key: "synthetic-key-here", transport: probeTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			body, _ := io.ReadAll(r.Body)
			if !bytes.Contains(body, []byte("return nowMS")) || bytes.Contains(body, []byte("synthetic-key-here")) {
				t.Fatal("wrong scope")
			}
			reply := `{"id":"r` + string(rune('a'+calls)) + `","model":"deepseek-flash","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"type":"function","id":"id","function":{"name":"search_text","arguments":"{\"query\":\"word` + string(rune('a'+calls)) + `\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":50,"completion_tokens":10,"total_tokens":60}}`
			if n == 401 {
				reply = "sensitive provider detail"
			}
			return &http.Response{StatusCode: n, Body: io.NopCloser(strings.NewReader(reply)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
		})}
		err := boundedSample(context.Background(), p, f, true)
		if err == nil || f.Close() != nil {
			t.Fatal("unexpected success")
		}
		data, e := os.ReadFile(f.Name())
		if e != nil || bytes.Contains(data, []byte("sensitive provider detail")) || bytes.Contains(data, []byte(p.key)) {
			t.Fatal("unsafe log")
		}
		if n == 401 && (calls != 1 || !bytes.Contains(data, []byte(`"Status":401`))) {
			t.Fatal("missing classification")
		}
		if n == 200 && (calls != 3 || !bytes.Contains(data, []byte(`"request":4`))) {
			t.Fatal("wrong request count")
		}
	}
}
