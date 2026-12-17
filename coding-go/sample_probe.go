//go:build ignore

// Build with the named protocol files only. This portable public-sample probe
// has no workspace reader, SQL driver, terminal, credential store or edit tools.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"
)

func record(f *os.File, value any) error {
	if e := json.NewEncoder(f).Encode(value); e != nil {
		return e
	}
	return f.Sync()
}

// A continuation requires exactly one legacy reservation, without a result.
// Never parse or transmit the contents of an arbitrary receipt.
func legacyReservation() ([]byte, error) {
	b, e := (deepSeek{}).prepare(inquiry{Goal: trialGoal, Remaining: trialCalls})
	if e != nil {
		return nil, e
	}
	line, e := json.Marshal(map[string]any{"request": 1, "sha256": digest(b), "bytes": len(b), "model": flash})
	return append(line, '\n'), e
}

func priorMatches(path string) bool {
	expected, e := legacyReservation()
	if e != nil {
		return false
	}
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() != int64(len(expected)) {
		return false
	}
	f, e := os.Open(path)
	if e != nil {
		return false
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, int64(len(expected)+1)))
	return e == nil && string(b) == string(expected)
}

func sampleRun(ctx context.Context, p analyst, f *os.File) error {
	return boundedSample(ctx, p, f, false)
}
func boundedSample(ctx context.Context, p analyst, f *os.File, continuation bool) error {
	files := publicSample()
	i := investigation{Goal: trialGoal, PublicTrial: true, Inputs: trialInputs()}
	if continuation {
		i.Calls = 1
		first := finding{Action: readAction{Name: "read_file", File: 1, Start: 1, Count: 4}, LastLine: 4}
		if e := record(f, map[string]any{"previous_unknown": 1, "initial_public_observation": first.Action}); e != nil {
			return e
		}
		i.History = []finding{first}
	}
	for i.Calls < trialCalls {
		in, e := i.context(files)
		if e != nil {
			return e
		}
		body, e := p.prepare(in)
		if e != nil {
			return e
		}
		if ctx.Err() != nil || len(body) > maxBody || len(body) == 0 {
			return errProvider
		}
		i.Calls++
		if e = record(f, map[string]any{"request": i.Calls, "sha256": digest(body), "bytes": len(body), "model": flash}); e != nil {
			return e
		}
		start := time.Now()
		d, e := p.exchange(ctx, body)
		if e != nil || ctx.Err() != nil {
			var cause *providerFailure
			if !errors.As(e, &cause) {
				cause = &providerFailure{Stage: "unconfirmed"}
			}
			if err := record(f, map[string]any{"failure": cause, "elapsed_ms": time.Since(start).Milliseconds()}); err != nil {
				return err
			}
			return cause
		}
		a := d.Action
		step := finding{Action: a, Millis: int(time.Since(start).Milliseconds()), Usage: d.Usage}
		if a.valid() && a.Name == "read_file" && a.File <= len(files) {
			step.LastLine = min(len(linesOf(files[a.File-1])), a.Start+a.Count-1)
		}
		if !i.accept(step) {
			// Preserve known usage even when the action could not be admitted.
			if d.Usage.valid() {
				if e = record(f, map[string]any{"rejected": d.Usage}); e != nil {
					return e
				}
			}
			return errAction
		}
		if _, e = perform(files, a); e != nil {
			return errAction
		}
		if e = record(f, step); e != nil {
			return e
		}
		i.History = append(i.History, step)
		i.Tools += i.cost(a)
		if a.Name == "finish" || a.Name == "ask_user" {
			return nil
		}
	}
	return errors.New("sample request budget exhausted")
}

func probe() error {
	if len(os.Args) != 2 {
		return errAction
	}
	switch os.Args[1] {
	case "--preview":
		b, e := (deepSeek{}).prepare(inquiry{Goal: trialGoal, Remaining: trialCalls})
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"Endpoint": endpoint, "Model": flash, "Goal": trialGoal, "Files": []string{string(publicSample()[0]), string(publicSample()[1])}, "MaxRequests": trialCalls, "MaxBody": maxBody, "MaxOutput": maxOutput, "FirstRequest": string(b), "SHA256": digest(b)})
	case "--approve-public-sample", "--continue-public-sample":
		continuation := os.Args[1] == "--continue-public-sample"
		receiptPath := "public-trial.jsonl"
		limit := trialCalls
		if continuation {
			if !priorMatches(receiptPath) {
				return errors.New("expected one unresolved first request")
			}
			receiptPath = "public-continuation.jsonl"
			limit--
		}
		if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
			return errors.New("interactive terminal required")
		}
		if _, e := os.Lstat(receiptPath); !os.IsNotExist(e) {
			return errors.New("existing trial or inaccessible location")
		}
		fmt.Println("Media Agent | One public sample only | DeepSeek API")
		fmt.Println(endpoint, flash)
		fmt.Printf("Two embedded Go examples. Maximum %d requests, 512 output tokens each.\n", limit)
		fmt.Println("No private files. The key stays in this process and goes to DeepSeek over HTTPS.")
		fmt.Println("Leave blank to cancel. Do not use your login password.")
		fmt.Print("DeepSeek API key (hidden): ")
		raw, e := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		defer clear(raw)
		if e != nil || len(raw) > 258 {
			return errors.New("invalid input")
		}
		key := strings.TrimSpace(string(raw))
		if !keyOK(key) {
			return errors.New("no valid key supplied")
		}
		clear(raw)
		fmt.Println("Running the public trial. This window will close when done.")
		f, e := os.OpenFile(receiptPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return errors.New("cannot reserve a new public trial; inspect existing receipts")
		}
		defer f.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		return boundedSample(ctx, deepSeek{key: key}, f, continuation)
	default:
		return errAction
	}
}

func main() {
	if e := probe(); e != nil {
		fmt.Fprintln(os.Stderr, "Stopped:", e)
		os.Exit(2)
	}
}
