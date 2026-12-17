//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

const agentReceiptName = "agent-public-v1.jsonl"

type demoConfig struct {
	Protocol, Model, Endpoint, Grant        string
	MaxCalls, MaxBodyBytes, MaxOutputTokens int
	PublicData                              investigationView
	FirstRequest                            json.RawMessage
	FinalReportInstruction                  string
}

func previewInvestigation() (demoConfig, error) {
	v := publicInvestigation()
	b, e := agentPacket(v.Goal, "", nil, agentTurns)
	return demoConfig{agentProtocol, flash, endpoint, agentGrant(v), agentTurns, maxBody, maxOutput, v, b, closingInstruction}, e
}
func appendAgentReceipt(f *os.File, ev agentEvent) error {
	data, e := json.Marshal(ev)
	if e != nil || len(data) > 32768 {
		return errSession
	}
	if _, e = f.Write(append(data, '\n')); e != nil {
		return errSession
	}
	if e = f.Sync(); e != nil {
		return errSession
	}
	return nil
}
func loadAgentEvents(name string) ([]agentEvent, error) {
	info, e := os.Lstat(name)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, errSession
	}
	f, e := os.Open(name)
	if e != nil {
		return nil, errSession
	}
	defer f.Close()
	current, e := f.Stat()
	if e != nil || !os.SameFile(info, current) || !current.Mode().IsRegular() {
		return nil, errSession
	}
	data, e := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if e != nil || len(data) > 1<<20 || !bytes.HasSuffix(data, []byte("\n")) {
		return nil, errSession
	}
	var events []agentEvent
	for _, raw := range bytes.Split(data[:len(data)-1], []byte("\n")) {
		var ev agentEvent
		if len(raw) > 32768 || len(events) >= 3*agentTurns+1 || json.Unmarshal(raw, &ev) != nil || encodeAgent(ev) != string(raw) {
			return nil, errSession
		}
		events = append(events, ev)
	}
	return events, nil
}

type getAgentClient func() (deepSeek, error)

func agentCLI(ctx context.Context, args []string, connect getAgentClient, out, progress io.Writer) error {
	emit := func(data any) error { return json.NewEncoder(out).Encode(data) }
	if len(args) == 1 {
		switch args[0] {
		case "preview":
			config, e := previewInvestigation()
			if e != nil {
				return e
			}
			return emit(config)
		case "mock":
			var events []agentEvent
			report, e := runDecisions(ctx, publicInvestigation(), offlineDecisions(), "synthetic", func(ev agentEvent) error { events = append(events, ev); return nil })
			if e != nil {
				return e
			}
			replay, e := replayDecisions(ctx, events)
			if e != nil {
				return e
			}
			return emit(map[string]any{"Demo": report, "Replayed": replay.Status, "NetworkRequests": 0})
		case "replay":
			events, e := loadAgentEvents(agentReceiptName)
			if e != nil {
				return e
			}
			r, e := replayDecisions(ctx, events)
			if e != nil {
				return e
			}
			return emit(map[string]any{"Result": r, "NetworkRequests": 0})
		}
	}
	if len(args) != 2 || args[0] != "public-run" || args[1] != agentGrant(publicInvestigation()) || connect == nil {
		return errors.New("use agent preview, mock, replay, or public-run GRANT for the built-in example only")
	}
	if _, e := os.Lstat(agentReceiptName); !os.IsNotExist(e) {
		return errSession
	}
	client, e := connect()
	if e != nil || !keyOK(client.key) || ctx.Err() != nil {
		return errors.New("no valid interactive credential or command cancelled")
	}
	f, e := os.OpenFile(agentReceiptName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return errSession
	}
	defer f.Close()
	report, e := runPublicAgent(ctx, args[1], client, func(ev agentEvent) error {
		if err := appendAgentReceipt(f, ev); err != nil {
			return err
		}
		if ev.Stage == "reserve" {
			fmt.Fprintf(progress, "Request %d/%d, %d bytes reserved.\n", ev.Turn, agentTurns, ev.Bytes)
		}
		if ev.Stage == "settle" && ev.Call != nil {
			fmt.Fprintf(progress, "Decision %d: %s, %d input and %d output tokens.\n", ev.Turn, ev.Call.Name, ev.Call.Usage.InputTokens, ev.Call.Usage.OutputTokens)
		}
		return nil
	})
	if e == errSession {
		return errSession
	}
	if writeErr := emit(report); writeErr != nil {
		return errSession
	}
	if e == nil && report.Status != "finish" && report.Status != "report_insufficient" && report.Status != "ask_user" {
		return errors.New("investigation stopped without a report; inspect the receipt")
	}
	return e
}
