//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (fn fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

const testKey = "synthetic-key-never-sent"

func fakeResponse(n int, b string) *http.Response {
	return &http.Response{StatusCode: n, Body: io.NopCloser(strings.NewReader(b)), Header: http.Header{"Content-Type": {"application/json; charset=utf-8"}}}
}
func wireReply(id, name, arguments string) string {
	arg, _ := json.Marshal(arguments)
	return fmt.Sprintf(`{"id":%q,"object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"type":"function","id":"a","function":{"name":%q,"arguments":%s}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":320,"completion_tokens":43,"total_tokens":363}}`, id, name, arg)
}
func parseCompletion(b []byte) (decision, error) { return parseResponse(b, false) }

func TestDeepSeekProtocol(t *testing.T) {
	valid := wireReply("sample", "list_files", "{}")
	d, e := parseCompletion([]byte(valid))
	must(t, e)
	expect(t, d.Action.Name == "list_files" && d.Usage.InputTokens == 320)
	for n := 0; n < len(valid); n++ {
		_, e = parseCompletion([]byte(valid[:n]))
		expect(t, e != nil)
	}
	for _, tc := range [][2]string{
		{"320", "0"}, {"363", "365"}, {"363", "null"}, {"43", "-5"}, {"deepseek-flash", "wrong"},
		{`"index":0`, `"index":0,"index":0`}, {`"index":0`, `"Index":0`},
		{`"message":{`, `"message":{"server_tool_calls":[{}],`},
		{`"role":"assistant"`, `"role":"system"`},
		{`"tool_calls":[`, `"tool_calls":[{},`}, {`"choices":[`, `"choices":[{},`},
		{`"finish_reason":"tool_calls"`, `"finish_reason":"length"`},
		{"list_files", "exec"}, {"chat.completion", "chat.completion.chunk"},
		{`"usage":`, `"missing":`}, {`"id":"sample"`, `"id":"sample","error":{}`},
	} {
		_, e := parseCompletion([]byte(strings.Replace(valid, tc[0], tc[1], 1)))
		if e == nil {
			t.Fatal("accepted", tc)
		}
	}
	_, e = parseCompletion([]byte(valid + valid))
	expect(t, e != nil)
	_, e = parseCompletion([]byte(wireReply("a", "read_file", `{"file":1,"file":2,"count":1,"start":1}`)))
	expect(t, e != nil)
	expect(t, !uniqueObject([]byte(`{"x":`+strings.Repeat("[", 25)+strings.Repeat("]", 25)+"}")))
	expect(t, !uniqueObject([]byte{123, 34, 255, 34, 58, 49, 125}))
	_, e = (deepSeek{}).prepare(inquiry{Goal: strings.Repeat("x", maxBody)})
	expect(t, e != nil)
}

func TestDeepSeekFailures(t *testing.T) {
	for _, kind := range []string{"redirect", "limit", "timeout", "invalid", "huge", "type", "lost", "echo", "unauthorized", "server", "encoded", "missing usage"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			p := deepSeek{testKey, fakeTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				b := wireReply("a", "list_files", "{}")
				r := fakeResponse(200, b)
				switch kind {
				case "redirect":
					r.StatusCode = 307
					r.Header.Set("Location", "https://example.invalid/")
				case "limit":
					r.StatusCode = 429
				case "unauthorized":
					r.StatusCode = 401
				case "server":
					r.StatusCode = 503
				case "timeout":
					<-req.Context().Done()
					return nil, req.Context().Err()
				case "invalid":
					return fakeResponse(200, b[:len(b)-2]), nil
				case "huge":
					return fakeResponse(200, b+strings.Repeat(" ", maxReply)), nil
				case "type":
					r.Header.Set("Content-Type", "text/html")
				case "lost":
					return nil, errors.New(testKey)
				case "echo":
					return fakeResponse(200, wireReply("a", "ask_user", `{"text":"`+testKey+`"}`)), nil
				case "encoded":
					r.Header.Set("Content-Encoding", "gzip")
				case "missing usage":
					return fakeResponse(200, strings.Replace(b, "usage", "other", 1)), nil
				}
				return r, nil
			})}
			ctx, cancel := context.WithTimeout(bg, 2*time.Second)
			defer cancel()
			if kind == "timeout" {
				ctx, cancel = context.WithTimeout(ctx, 100*time.Millisecond)
				defer cancel()
			}
			_, e := p.exchange(ctx, []byte("{}"))
			expect(t, errors.Is(e, errProvider) && calls == 1 && !strings.Contains(e.Error(), testKey))
			var diagnostic *providerFailure
			expect(t, errors.As(e, &diagnostic))
			if kind == "limit" {
				expect(t, diagnostic.Stage == "http" && diagnostic.Status == 429)
			}
			if kind == "missing usage" {
				expect(t, diagnostic.Stage == "usage")
			}
			if kind == "unauthorized" {
				expect(t, diagnostic.Stage == "http" && diagnostic.Status == 401)
			}
		})
	}
}

func TestDeepSeekTrial(t *testing.T) {
	s := env(t)
	must(t, s.root.WriteFile("visible.go", []byte("private_marker"), 0600))
	v, e := startStudy(s, trialGoal, nil, true, testBudget(t, s))
	must(t, e)
	calls := 0
	var expected []byte
	p := deepSeek{testKey, fakeTransport(func(r *http.Request) (*http.Response, error) {
		expect(t, r.Method == "POST" && r.URL.String() == endpoint && r.GetBody == nil && r.Header.Get("Authorization") == "Bearer "+testKey)
		b, e := io.ReadAll(r.Body)
		must(t, e)
		expect(t, bytes.Equal(b, expected) && !bytes.Contains(b, []byte(testKey)) && !bytes.Contains(b, []byte("private_marker")) && !bytes.Contains(b, []byte(s.project)))
		var req struct {
			Tools  []any
			Model  string
			Max    int `json:"max_tokens"`
			Stream bool
		}
		must(t, json.Unmarshal(b, &req))
		expect(t, req.Model == flash && req.Max == 512 && !req.Stream)
		if calls == 2 {
			expect(t, len(req.Tools) == 0 && bytes.Contains(b, []byte("json_object")) && !bytes.Contains(b, []byte("tool_choice")))
			calls++
			return fakeResponse(200, reportReply(`{"file":2,"line":3,"text":"check rounding"}`)), nil
		}
		expect(t, len(req.Tools) == 6)
		expect(t, strings.Contains(string(b), "return nowMS") == (calls > 0))
		expect(t, strings.Contains(string(b), "ms / 1000") == (calls > 1))
		replies := []string{wireReply("a", "read_file", `{"file":1,"start":1,"count":8}`), wireReply("b", "read_file", `{"file":2,"start":1,"count":8}`)}
		calls++
		return fakeResponse(200, replies[calls-1]), nil
	})}
	for n := 1; n <= 3; n++ {
		expected, e = packet(s, v, p)
		must(t, e)
		expect(t, researchTurn(bg, s, v.ID, v.Head, nil, p, "wrong") != nil && calls == n-1)
		expect(t, researchTurn(bg, s, v.ID, v.Head, &readAction{Name: "list_files"}, nil, "") != nil)
		must(t, researchTurn(bg, s, v.ID, v.Head, nil, p, approvalFor(v, expected)))
		expect(t, researchTurn(bg, s, v.ID, v.Head, nil, p, approvalFor(v, expected)) != nil && calls == n)
		v = current(t, s, v.ID)
	}
	expect(t, v.Phase == "reported" && v.Research.InputTokens == 960 && v.Research.OutputTokens == 129 && v.Research.Pending == "")
	_, e = packet(s, v, p)
	expect(t, e != nil)
	expect(t, newRunner(s).run(bg, v.ID, v.Head, false) != nil)
	o, e := observe(s.root, v)
	must(t, e)
	expect(t, o.Outcome == "inspection-only" && !o.BehaviorVerified)
	b, e := s.root.ReadFile(dbName)
	must(t, e)
	for _, x := range []string{testKey, "ms / 1000", "private_marker"} {
		expect(t, !bytes.Contains(b, []byte(x)))
	}
	_, e = s.audit()
	must(t, e)
}

func reportReply(text string) string {
	content, _ := json.Marshal(text)
	return fmt.Sprintf(`{"id":"response","object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":%s},"finish_reason":"stop"}],"usage":{"prompt_tokens":320,"completion_tokens":43,"total_tokens":363}}`, content)
}
func TestReportProtocol(t *testing.T) {
	a := `{"file":2,"line":3,"text":"test rounding"}`
	good := reportReply(a)
	tool := wireReply("c", "finish", a)
	v, e := parseResponse([]byte(good), true)
	must(t, e)
	expect(t, v.Action.Name == "finish" && v.Action.Line == 3)
	_, e = parseResponse([]byte(good), false)
	expect(t, e != nil)
	for _, bad := range []string{tool, reportReply(" "), reportReply(a + a), reportReply(`{"file":1,"line":1,"line":2,"text":"x"}`), reportReply(`{"file":1,"line":1,"text":"x","tool":"apply"}`), strings.Replace(good, "stop", "length", 1), strings.Replace(good, `"role":"assistant"`, `"role":"assistant","tool_calls":[{}]`, 1)} {
		_, e = parseResponse([]byte(bad), true)
		expect(t, e != nil)
	}
	many := strings.Replace(tool, `"tool_calls":[`, `"tool_calls":[{},`, 1)
	_, e = parseResponse([]byte(many), false)
	var f *providerFailure
	expect(t, errors.As(e, &f) && f.Stage == "multiple-tool-calls" && f.Tokens.OutputTokens == 43)
}
func TestCoverageForReport(t *testing.T) {
	files := publicSample()
	var history []reading
	for _, a := range []readAction{{Name: "read_file", File: 1, Start: 1, Count: 24}, {Name: "read_file", File: 2, Start: 1, Count: 2}, {Name: "read_file", File: 2, Start: 3, Count: 2}} {
		expect(t, !completeSample(history))
		got, e := perform(files, a)
		must(t, e)
		history = append(history, reading{a, got})
	}
	expect(t, completeSample(history))
	history[1].Result = "foreign"
	expect(t, !completeSample(history))
}
