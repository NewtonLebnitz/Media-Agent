//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestAgentRealPathWithoutNetwork(t *testing.T) {
	t.Chdir(t.TempDir())
	// No task is allowed to include this directory, private goal, or credential.
	marker := "LOCAL_MARKER_NOT_IN_PUBLIC_TASK"
	must(t, os.WriteFile("private.go", []byte(marker), 0600))
	config, e := previewInvestigation()
	must(t, e)
	before := config.Grant
	other := publicInvestigation()
	other.Files[0].Code += "\n"
	expect(t, agentGrant(other) != before)
	other = publicInvestigation()
	other.Goal += " changed"
	expect(t, agentGrant(other) != before)
	var out, progress bytes.Buffer
	var connected, calls int
	open := func() (deepSeek, error) {
		connected++
		return deepSeek{testKey, fakeTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			data, e := io.ReadAll(req.Body)
			must(t, e)
			body := string(data)
			expect(t, req.URL.String() == endpoint && req.Method == "POST" && req.Header.Get("Authorization") == "Bearer "+testKey && len(data) <= maxBody)
			expect(t, !strings.Contains(body, marker) && !strings.Contains(body, testKey) && !strings.Contains(body, "private.go"))
			events, e := loadAgentEvents(agentReceiptName)
			must(t, e)
			last := events[len(events)-1]
			expect(t, last.Stage == "reserve" && last.Turn == calls && last.RequestHash == digest(data) && last.Bytes == len(data))
			id := fmt.Sprintf("trial-%d", calls)
			switch calls {
			case 1:
				expect(t, bytes.Equal(data, config.FirstRequest) && !strings.Contains(body, "render.go"))
				return fakeResponse(200, wireReply(id, "list_files", `{"plan":"Check the visibility calculation"}`)), nil
			case 2:
				expect(t, strings.Contains(body, "render.go") && strings.Contains(body, "clock.go"))
				response := wireReply(id, "read_file", `{"file":2,"start":1,"count":4}`)
				return fakeResponse(200, strings.Replace(response, `]},"finish_reason"`, `,{"type":"function","id":"b","function":{"name":"list_files","arguments":"{}"}}]},"finish_reason"`, 1)), nil
			case 3:
				expect(t, strings.Contains(body, "rejected multiple calls") && !strings.Contains(body, "nowMS"))
				return fakeResponse(200, wireReply(id, "read_file", `{"file":2,"start":1,"count":4}`)), nil
			case 4:
				expect(t, strings.Contains(body, "nowMS") && !strings.Contains(body, "int64(seconds)"))
				return fakeResponse(200, wireReply(id, "finish", `{"text":"Conversion before scaling loses fractional seconds. Inspect 2749 and 2750 ms.","evidence":[{"file":2,"line":3},{"file":4,"line":3}]}`)), nil
			case 5:
				expect(t, strings.Contains(body, "Unverified citations"))
				return fakeResponse(200, wireReply(id, "read_file", `{"file":4,"start":1,"count":4}`)), nil
			case 6:
				expect(t, strings.Contains(body, "int64(seconds)"))
				return fakeResponse(200, wireReply(id, "finish", `{"text":"Conversion before scaling loses fractional seconds. Inspect 2749 and 2750 ms.","evidence":[{"file":2,"line":3},{"file":4,"line":3}]}`)), nil
			default:
				t.Fatal("unexpected request")
				return nil, errSession
			}
		})}, nil
	}
	run := func(args ...string) error { out.Reset(); return agentCLI(bg, args, open, &out, &progress) }
	must(t, run("preview"))
	must(t, run("mock"))
	for _, args := range [][]string{{"public-run", "wrong"}, {"public-run", before, "private.go"}, {"replay"}, {"preview", "override"}} {
		expect(t, run(args...) != nil)
	}
	expect(t, connected == 0)
	must(t, run("public-run", before))
	var result investigationReport
	must(t, json.Unmarshal(out.Bytes(), &result))
	expect(t, calls == 6 && connected == 1 && result.Status == "finish" && result.Unknown == 0 && result.KnownInput == 1920 && result.KnownOutput == 258 && len(result.Evidence) == 2)
	expect(t, result.Steps[1].Status == "rejected" && result.Steps[3].Status == "rejected" && !result.BehaviorVerified)
	must(t, run("replay"))
	expect(t, strings.Contains(out.String(), "offline-replay"))
	expect(t, run("public-run", before) != nil && connected == 1 && calls == 6)
	raw, e := os.ReadFile(agentReceiptName)
	must(t, e)
	for _, x := range []string{testKey, marker, "private.go", "Authorization", "nowMS"} {
		expect(t, !bytes.Contains(raw, []byte(x)) && !strings.Contains(progress.String(), x))
	}
	must(t, os.WriteFile(agentReceiptName, raw[:len(raw)-1], 0600))
	expect(t, run("replay") != nil && run("public-run", before) != nil && connected == 1)
}

func TestAgentProviderBoundaries(t *testing.T) {
	for _, how := range []string{"invalid-id", "malformed", "not-found", "key-echo", "escaped", "invalid-usage", "repeated-response", "over-limit", "redirect", "wrong-model", "cancelled", "invalid-action"} {
		t.Run(how, func(t *testing.T) {
			ctx, cancel := context.WithCancel(bg)
			defer cancel()
			count := 0
			client := deepSeek{testKey, fakeTransport(func(req *http.Request) (*http.Response, error) {
				count++
				wire := wireReply("fixed", "list_files", "{}")
				switch how {
				case "invalid-id":
					wire = strings.Replace(wire, `"id":"a"`, `"id":""`, 1)
				case "malformed":
					wire = "{"
				case "not-found":
					return fakeResponse(404, "sensitive body"), nil
				case "key-echo":
					wire = wireReply("fixed", "ask_user", encodeAgent(proposal{Text: testKey}))
				case "escaped":
					wire = wireReply("fixed", "ask_user", `{"text":"\u0073ynthetic-key-never-sent"}`)
				case "invalid-usage":
					wire = strings.Replace(wire, "363", "0", 1)
				case "over-limit":
					wire = strings.Repeat("x", maxReply+1)
				case "redirect":
					r := fakeResponse(302, wire)
					r.Header.Set("Location", "https://invalid.invalid")
					return r, nil
				case "wrong-model":
					wire = strings.Replace(wire, flash, "different", 1)
				case "cancelled":
					cancel()
				case "invalid-action":
					wire = wireReply("fixed", "exec", `{"query":"fake"}`)
				}
				return fakeResponse(200, wire), nil
			})}
			var events []agentEvent
			r, e := runPublicAgent(ctx, agentGrant(publicInvestigation()), client, func(event agentEvent) error { events = append(events, event); return nil })
			expect(t, e != nil && count <= 2 && !r.BehaviorVerified && len(r.Evidence) == 0)
			if how == "repeated-response" {
				expect(t, count == 2 && r.Unknown == 1)
			}
			expect(t, !strings.Contains(encodeAgent(events), testKey) && !strings.Contains(encodeAgent(r), testKey))
		})
	}
}
func TestAgentAdaptedView(t *testing.T) {
	// A different in-memory fixture must change the observed evidence and the
	// grant. A real dispatch cannot select this test source.
	v := publicInvestigation()
	v.Goal = "Review a different handler"
	v.Files[1], v.Files[3] = v.Files[3], v.Files[1]
	v.Files[3].Name = "handler.go"
	v.Files[1].Name = "newname.go"
	expect(t, agentGrant(v) != agentGrant(publicInvestigation()))
	_, e := runPublicAgent(bg, agentGrant(v), deepSeek{testKey, fakeTransport(func(*http.Request) (*http.Response, error) { t.Fatal("unapproved"); return nil, nil })}, discardAgentEvent)
	expect(t, e != nil)
	calls := 0
	adapter := decideFunc(func(ctx context.Context, body []byte) (modelChoice, error) {
		calls++
		question := string(body)
		expect(t, strings.Contains(question, v.Goal))
		switch calls {
		case 1:
			return choice(calls, "glob", `{"query":"*.go"}`), nil
		case 2:
			expect(t, strings.Contains(question, "handler.go"))
			return choice(calls, "grep", `{"query":"cutoff"}`), nil
		case 3:
			expect(t, strings.Contains(question, "positions"))
			return choice(calls, "read_file", `{"file":2,"start":1,"count":6}`), nil
		default:
			expect(t, strings.Contains(question, "int64(seconds)"))
			return choice(calls, "ask_user", `{"text":"What is the expected end time?"}`), nil
		}
	})
	r, e := runDecisions(bg, v, adapter, "fake", discardAgentEvent)
	must(t, e)
	expect(t, r.Status == "ask_user" && r.Evidence[0].Name == "newname.go" && calls == 4)
}
func FuzzAgentProposal(f *testing.F) {
	f.Add("list_files", "{}")
	f.Add("grep", `{"query":"x"}`)
	f.Add("finish", `{"text":"test","evidence":[{"file":3,"line":1},{"file":1,"line":1}]}`)
	f.Add("read_file", `{"file":6,"start":1,"count":3}`)
	f.Fuzz(func(t *testing.T, name, args string) {
		a, e := parseProposal(name, args)
		if e != nil {
			return
		}
		r := executeProposal(publicInvestigation(), a, nil)
		if name == "finish" {
			expect(t, r.Rejected)
		}
		expect(t, len(r.Observation) <= 4096)
	})
}
