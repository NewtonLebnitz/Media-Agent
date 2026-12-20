//go:build linux

package main

import (
	"context"
	"errors"
)

// One synthetic wire response tests the real parser. The historical record
// contains only a parsed public action, never the original response or usage.
const mockResponse = `{"id":"synthetic","object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"type":"function","id":"a","function":{"name":"read_file","arguments":"{\"file\":2,\"start\":1,\"count\":4}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":320,"completion_tokens":43,"total_tokens":363}}`

type recordedStep struct {
	Version       int
	Model, SHA256 string
	Action        readAction
}

func historicalStep() recordedStep {
	return recordedStep{1, "deepseek-flash", "ed27f9e2c7069fedc7a63be10c5e5c744f4aac2e40f111fb0c28e41edf4b2ec4", readAction{Name: "read_file", File: 2, Start: 1, Count: 4}}
}

type rehearsal struct {
	Mode, Source, Model, SHA256 string
	Bytes, NetworkRequests      int
	Action                      readAction
	Result                      string
}

// Deliberately no provider, credentials, stored task or user-supplied file.
// Mismatch ends the rehearsal. There is no retry or alternative mode.
func rehearse(ctx context.Context, mode string, step recordedStep, wire []byte) (rehearsal, error) {
	var empty rehearsal
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	files := publicSample()
	first := finding{Action: readAction{Name: "read_file", File: 1, Start: 1, Count: 4}, LastLine: 4}
	i := investigation{Goal: trialGoal, PublicTrial: true, Inputs: trialInputs(), Calls: 1, History: []finding{first}}
	in, err := i.context(files)
	if err != nil {
		return empty, err
	}
	body, err := (deepSeek{}).prepare(in)
	if err != nil {
		return empty, err
	}
	out := rehearsal{Mode: mode, Model: flash, SHA256: digest(body), Bytes: len(body)}
	switch mode {
	case "mock":
		d, e := parseResponse(wire, false)
		if e != nil {
			return empty, e
		}
		out.Source = "synthetic protocol response"
		out.Action = d.Action
	case "replay":
		if step != historicalStep() || step.Model != flash || step.SHA256 != out.SHA256 {
			return empty, errors.New("no matching public behavior record")
		}
		out.Source = "alpha.2 public action only"
		out.Action = step.Action
	default:
		return empty, errAction
	}
	if err = ctx.Err(); err != nil {
		return empty, err
	}
	if out.Action.Name != "read_file" {
		return empty, errAction
	}
	// A new, local-only state checks the action without inventing a receipt.
	local := investigation{Goal: trialGoal, Inputs: trialInputs(), History: []finding{first}, Tools: 1}
	out.Result, err = local.evaluate(files, &finding{Action: out.Action})
	if err != nil {
		return empty, err
	}
	return out, nil
}
