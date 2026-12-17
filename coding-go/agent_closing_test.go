//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Mirror the shape of an exhausted investigation with synthetic data. The
// provider responses here are fixtures, never a claimed live success.
func TestAgentClosing(t *testing.T) {
	for _, how := range []string{"supported", "insufficient", "unread", "repeated-call", "bad-json", "extra-plan", "empty-evidence", "escaped-key"} {
		t.Run(how, func(t *testing.T) {
			count := 0
			t.Chdir(t.TempDir())
			client := deepSeek{testKey, fakeTransport(func(req *http.Request) (*http.Response, error) {
				count++
				raw, e := io.ReadAll(req.Body)
				must(t, e)
				body := string(raw)
				id := fmt.Sprintf("synthetic-%d", count)
				read := func(n int) string {
					return wireReply(id, "read_file", encodeAgent(proposal{File: n, Start: 1, Count: 5, Plan: "prior-plan-marker"}))
				}
				var wire string
				switch count {
				case 1:
					wire = wireReply(id, "list_files", "{}")
				case 2:
					wire = strings.Replace(read(1), `]},"finish_reason"`, `,{"type":"function","id":"b","function":{"name":"list_files","arguments":"{}"}}]},"finish_reason"`, 1)
				case 3:
					wire = read(5)
				case 4:
					wire = read(4)
				case 5:
					wire = wireReply(id, "grep", `{"query":"cutoff"}`)
				case 6:
					wire = read(2)
				case 7:
					for _, x := range []string{"Already read:", "4 clock.go lines 1-4", "2 render.go lines 1-4", "finish now"} {
						expect(t, strings.Contains(body, x))
					}
					wire = read(4)
				case 8:
					var final struct {
						Messages       []map[string]string
						Tools          []any
						ResponseFormat map[string]string `json:"response_format"`
					}
					must(t, json.Unmarshal(raw, &final))
					expect(t, len(final.Messages) == 2 && final.ResponseFormat["type"] == "json_object" && len(final.Tools) == 0)
					for _, x := range []string{"prior-plan-marker", "read_file", "tool_choice", "tool_calls", "style.go", "layout.go", "list_files", "This exact action"} {
						expect(t, !strings.Contains(body, x))
					}
					for _, x := range []string{publicInvestigation().Goal, "clock.go", "render.go", "cue.go", "int64(seconds)", "nowMS", "JSON"} {
						expect(t, strings.Contains(body, x))
					}
					wire = reportReply(`{"text":"The conversion truncates fractional seconds. Check 2749 and 2750 ms. Inspection only.","evidence":[{"file":4,"line":3},{"file":2,"line":3}]}`)
					switch how {
					case "insufficient":
						wire = reportReply(`{"text":"Need another source."}`)
					case "unread":
						wire = reportReply(`{"text":"Guess","evidence":[{"file":1,"line":1},{"file":2,"line":1}]}`)
					case "repeated-call":
						wire = read(5)
					case "bad-json":
						wire = reportReply(`{"text":"missing","text":"duplicate"}`)
					case "extra-plan":
						wire = reportReply(`{"text":"missing","plan":"continue"}`)
					case "empty-evidence":
						wire = reportReply(`{"text":"missing","evidence":[]}`)
					case "escaped-key":
						wire = reportReply(`{"text":"\u0073ynthetic-key-never-sent"}`)
					}
				default:
					t.Fatal("extra exchange")
				}
				return fakeResponse(200, wire), nil
			})}
			var out bytes.Buffer
			e := agentCLI(bg, []string{"public-run", agentGrant(publicInvestigation())}, func() (deepSeek, error) { return client, nil }, &out, io.Discard)
			events, err := loadAgentEvents(agentReceiptName)
			must(t, err)
			var r investigationReport
			must(t, json.Unmarshal(out.Bytes(), &r))
			expect(t, count == 8 && r.Attempts == 8 && r.Unknown == 0 && r.KnownOutput == 8*43 && !r.BehaviorVerified && len(r.Evidence) == 3)
			expect(t, r.Steps[1].Status == "rejected" && r.Steps[6].Status == "rejected" && !strings.Contains(encodeAgent(events), testKey))
			switch how {
			case "supported":
				expect(t, e == nil && r.Status == "finish" && len(r.References) == 2)
			case "insufficient":
				expect(t, e == nil && r.Status == "report_insufficient" && len(r.References) == 0)
			case "unread":
				expect(t, e != nil && r.Status == "turn-limit" && r.Summary == "")
			default:
				expect(t, e != nil && r.Status == "known-not-adopted" && r.Summary == "")
			}
			if e == nil || r.Status == "turn-limit" {
				replay, err := replayDecisions(bg, events)
				must(t, err)
				expect(t, replay.Status == r.Status && replay.Summary == r.Summary)
			}
		})
	}
}

func TestAgentLegacyReplayOnly(t *testing.T) {
	view := publicInvestigation()
	prior := legacyGrant(view)
	expect(t, prior != agentGrant(view))
	_, err := runPublicAgent(bg, prior, deepSeek{testKey, fakeTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("legacy grant allowed")
		return nil, nil
	})}, discardAgentEvent)
	expect(t, err != nil)
	p := offlineDecisions()
	p.legacy = true
	var events []agentEvent
	result, err := runMetered(context.Background(), view, p, "synthetic", func(event agentEvent) error { events = append(events, event); return nil }, prior)
	must(t, err)
	replay, err := replayDecisions(bg, events)
	must(t, err)
	expect(t, replay.Status == result.Status && replay.Grant == prior)
}
