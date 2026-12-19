//go:build ignore

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type probeTransport func(*http.Request) (*http.Response, error)

func TestStandaloneScope(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{nil, {"--approve-public-sample"}, {"--continue-public-sample"}, {"--finish-public-sample", digest(nil)}, {"--standalone-batch", "--preview"}, {"--standalone-batch", "--finish-public-sample", "bad"}} {
		if _, e := probeArgs(args); e == nil {
			t.Fatal("unexpected standalone authorization")
		}
	}
	a := []string{"--standalone-batch", "--approve-public-sample"}
	if _, e := probeArgs(a); e != nil {
		t.Fatal(e)
	}
	if e := os.MkdirAll(".runtime/media-code-v1", 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := probeArgs(a); e == nil {
		t.Fatal("accepted managed workspace")
	}
	if _, e := probeArgs([]string{"--preview"}); e != nil {
		t.Fatal(e)
	}
}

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
				if kind == "success" && calls == 3 {
					if !bytes.Contains(b, []byte("json_object")) || bytes.Contains(b, []byte("tool_choice")) {
						t.Fatal("expected only a report")
					}
					reply = probeReport
				}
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

const probeReport = `{"id":"new","model":"deepseek-flash","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"{\"file\":2,\"line\":3,\"text\":\"check rounding\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":60,"completion_tokens":10,"total_tokens":70}}`

func TestReportRecovery(t *testing.T) {
	path := t.TempDir() + "/receipt"
	first := readAction{Name: "read_file", File: 1, Start: 1, Count: 4}
	second := finding{Action: readAction{Name: "read_file", File: 2, Start: 1, Count: 4}, LastLine: 4, Millis: 100, Usage: receipt{digest([]byte("read")), 120, 25}}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	encode := func(v any) {
		if e := enc.Encode(v); e != nil {
			t.Fatal(e)
		}
	}
	encode(map[string]any{"previous_unknown": 1, "initial_public_observation": first})
	i := investigation{Goal: trialGoal, PublicTrial: true, Inputs: trialInputs(), History: []finding{{Action: first, LastLine: 4}}}
	for _, n := range []int{2, 3} {
		i.Calls = n - 1
		in, e := i.context(publicSample())
		if e != nil {
			t.Fatal(e)
		}
		old, e := toolPacket(in)
		if e != nil {
			t.Fatal(e)
		}
		encode(map[string]any{"request": n, "model": flash, "bytes": len(old), "sha256": digest(old)})
		if n == 2 {
			encode(second)
			i.History = append(i.History, second)
		}
	}
	encode(map[string]any{"failure": providerFailure{"multiple-tool-calls", 200, receipt{digest([]byte("failure")), 110, 20}}, "elapsed_ms": 123})
	original := b.Bytes()
	for _, bad := range [][]byte{nil, original[:len(original)-1], bytes.Replace(original, []byte(`"request":3`), []byte(`"request":4`), 1), bytes.Replace(original, []byte(`"Query":""`), []byte(`"Query":"foreign"`), 1), bytes.Replace(original, []byte("multiple-tool-calls"), []byte("http"), 1), append(bytes.Clone(original), original...)} {
		if e := os.WriteFile(path, bad, 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := reportState(path); e == nil {
			t.Fatal("accepted unrelated transcript")
		}
	}
	if e := os.WriteFile(path, original, 0600); e != nil {
		t.Fatal(e)
	}
	recovered, e := reportState(path)
	if e != nil {
		t.Fatal(e)
	}
	in, e := recovered.context(publicSample())
	if e != nil || in.Remaining != 1 {
		t.Fatal("budget")
	}
	calls := 0
	p := deepSeek{key: "synthetic-key-here", transport: probeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		payload, _ := io.ReadAll(r.Body)
		if bytes.Contains(payload, []byte("tools")) || bytes.Contains(payload, []byte(second.Usage.ResponseHash)) || !bytes.Contains(payload, []byte("json_object")) {
			t.Fatal("unexpected report inputs")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(probeReport))}, nil
	})}
	body, e := p.prepare(in)
	if e != nil {
		t.Fatal(e)
	}
	out, e := os.CreateTemp(t.TempDir(), "final")
	if e != nil {
		t.Fatal(e)
	}
	defer out.Close()
	if executeSample(context.Background(), p, out, recovered, "wrong") == nil || calls != 0 {
		t.Fatal("bad review digest")
	}
	if e = executeSample(context.Background(), p, out, recovered, digest(body)); e != nil || calls != 1 {
		t.Fatal(calls, e)
	}
	data, e := os.ReadFile(out.Name())
	if e != nil || !bytes.Contains(data, []byte(`"request":4`)) || !bytes.Contains(data, []byte(`"Name":"finish"`)) {
		t.Fatal("missing last receipt")
	}
}
