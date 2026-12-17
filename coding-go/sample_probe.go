//go:build ignore

// Build with the named protocol files only. This portable public-sample probe
// has no workspace reader, SQL driver, terminal, credential store or edit tools.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/term"
	"os"
	"strings"
	"time"
)

func record(f *os.File, value any) error {
	if e := json.NewEncoder(f).Encode(value); e != nil {
		return e
	}
	return f.Sync()
}

func sampleRun(ctx context.Context, p analyst, f *os.File) error {
	files := publicSample()
	i := investigation{Goal: trialGoal, PublicTrial: true, Inputs: trialInputs()}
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
			return errProvider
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
	case "--approve-public-sample":
		if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
			return errors.New("interactive terminal required")
		}
		if _, e := os.Lstat("public-trial.jsonl"); !os.IsNotExist(e) {
			return errors.New("existing trial or inaccessible location")
		}
		fmt.Println("Media Agent | One public sample only | DeepSeek API")
		fmt.Println(endpoint, flash)
		fmt.Println("Two embedded Go examples. Maximum 4 requests, 512 output tokens each.")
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
		f, e := os.OpenFile("public-trial.jsonl", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return errors.New("cannot reserve a new public trial; inspect existing receipts")
		}
		defer f.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		return sampleRun(ctx, deepSeek{key: key}, f)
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
