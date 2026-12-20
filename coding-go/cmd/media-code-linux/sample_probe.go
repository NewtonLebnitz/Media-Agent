//go:build ignore

// Build with the named protocol files only. This portable public-sample probe
// has no workspace reader, SQL driver, terminal, credential store or edit tools.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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

// Reconstruct only the known legacy transcript, never send a receipt as input.
// An arbitrary source path, model answer or query cannot become part of the report.
func reportState(path string) (investigation, error) {
	i := investigation{Goal: trialGoal, PublicTrial: true, Inputs: trialInputs(), Calls: 3}
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return i, errAction
	}
	f, e := os.Open(path)
	if e != nil {
		return i, errAction
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 4097))
	lines := bytes.Split(b, []byte{'\n'})
	if e != nil || len(b) > 4096 || len(lines) != 6 || len(lines[5]) != 0 {
		return i, errAction
	}
	first := readAction{Name: "read_file", File: 1, Start: 1, Count: 4}
	i.History = []finding{{Action: first, LastLine: 4}}
	var second finding
	var failure struct {
		Elapsed int64           `json:"elapsed_ms"`
		Failure providerFailure `json:"failure"`
	}
	if json.Unmarshal(lines[2], &second) != nil || second.Action != (readAction{Name: "read_file", File: 2, Start: 1, Count: 4}) || !i.accept(second) || second.LastLine != 4 {
		return i, errAction
	}
	if json.Unmarshal(lines[4], &failure) != nil || failure.Elapsed < 0 || failure.Elapsed > 300000 || failure.Failure.Stage != "multiple-tool-calls" || failure.Failure.Status != 200 ||
		!failure.Failure.Tokens.valid() || failure.Failure.Tokens.ResponseHash == second.Usage.ResponseHash {
		return i, errAction
	}
	var check bytes.Buffer
	enc := json.NewEncoder(&check)
	if enc.Encode(map[string]any{"previous_unknown": 1, "initial_public_observation": first}) != nil {
		return i, errAction
	}
	for n := 2; n <= 3; n++ {
		in, e := i.context(publicSample())
		if e != nil {
			return i, e
		}
		in.Remaining = trialCalls - n + 1
		payload, e := toolPacket(in)
		if e != nil || enc.Encode(map[string]any{"request": n, "sha256": digest(payload), "bytes": len(payload), "model": flash}) != nil {
			return i, errAction
		}
		if n == 2 {
			if enc.Encode(second) != nil {
				return i, errAction
			}
			i.History = append(i.History, second)
		}
	}
	if enc.Encode(failure) != nil || !bytes.Equal(check.Bytes(), b) {
		return i, errAction
	}
	return i, nil
}

func sampleRun(ctx context.Context, p analyst, f *os.File) error {
	return boundedSample(ctx, p, f, false)
}
func boundedSample(ctx context.Context, p analyst, f *os.File, continuation bool) error {
	i := investigation{Goal: trialGoal, PublicTrial: true, Inputs: trialInputs()}
	if continuation {
		i.Calls = 1
		first := finding{Action: readAction{Name: "read_file", File: 1, Start: 1, Count: 4}, LastLine: 4}
		if e := record(f, map[string]any{"previous_unknown": 1, "initial_public_observation": first.Action}); e != nil {
			return e
		}
		i.History = []finding{first}
	}
	return executeSample(ctx, p, f, i, "")
}
func executeSample(ctx context.Context, p analyst, f *os.File, i investigation, pin string) error {
	files := publicSample()
	n := trialCalls - i.Calls
	if n <= 0 || n > trialCalls || !i.allowedTrial() {
		return errAction
	}
	batch := allowance{Limit: limits{n, n * maxBody, n * maxOutput}}
	for i.Calls < trialCalls {
		in, e := i.context(files)
		if e != nil {
			return e
		}
		body, e := p.prepare(in)
		if e != nil {
			return e
		}
		if pin != "" && (i.Calls != trialCalls-1 || !completeSample(in.History) || digest(body) != pin) {
			return errAction
		}
		if ctx.Err() != nil || len(body) > maxBody || len(body) == 0 {
			return errProvider
		}
		i.Calls++
		c := charge{Task: digest([]byte("public-sample"))[:32], Request: digest([]byte(fmt.Sprint(i.Calls)))[:32], Kind: "investigate", Bytes: len(body), BodyHash: digest(body)}
		if e = batch.hold(c); e != nil {
			return e
		}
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
		if _, e = i.evaluate(files, &step); e != nil || batch.record(c.Request, d.Usage) != nil {
			// Preserve known usage even when the action could not be admitted.
			if d.Usage.valid() {
				if e = record(f, map[string]any{"rejected": d.Usage}); e != nil {
					return e
				}
			}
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

// The portable program never opens the Linux ledger. Require an explicit
// independent batch and reject a managed working directory before key input.
func probeArgs(args []string) ([]string, error) {
	if len(args) == 1 && (args[0] == "--preview" || args[0] == "--preview-report") {
		return args, nil
	}
	if len(args) < 2 || args[0] != "--standalone-batch" {
		return nil, errors.New("send requires --standalone-batch in a separate directory")
	}
	args = args[1:]
	if !(len(args) == 1 && (args[0] == "--approve-public-sample" || args[0] == "--continue-public-sample") || len(args) == 2 && args[0] == "--finish-public-sample" && hexID(args[1], 64)) {
		return nil, errAction
	}
	if _, e := os.Lstat(filepath.Join(".runtime", "media-code-v1")); !os.IsNotExist(e) {
		return nil, errors.New("use a separate sample directory outside the managed workspace")
	}
	return args, nil
}
func probe() error {
	args, err := probeArgs(os.Args[1:])
	if err != nil {
		return err
	}
	switch args[0] {
	case "--preview":
		b, e := (deepSeek{}).prepare(inquiry{Goal: trialGoal, Remaining: trialCalls})
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"Endpoint": endpoint, "Model": flash, "Goal": trialGoal, "Files": []string{string(publicSample()[0]), string(publicSample()[1])}, "Scope": "standalone receipt only, independent of workspace budgets", "MaxRequests": trialCalls, "MaxBody": maxBody, "MaxOutput": maxOutput, "FirstRequest": string(b), "SHA256": digest(b)})
	case "--approve-public-sample", "--continue-public-sample", "--preview-report", "--finish-public-sample":
		var final investigation
		reportOnly := args[0] == "--preview-report" || args[0] == "--finish-public-sample"
		continuation := args[0] == "--continue-public-sample"
		receiptPath := "public-trial.jsonl"
		limit := trialCalls
		if continuation {
			if !priorMatches(receiptPath) {
				return errors.New("expected one unresolved first request")
			}
			receiptPath = "public-continuation.jsonl"
			limit--
		}
		if reportOnly {
			if !priorMatches("public-trial.jsonl") {
				return errAction
			}
			var e error
			final, e = reportState("public-continuation.jsonl")
			if e != nil {
				return e
			}
			in, e := final.context(publicSample())
			if e != nil || !completeSample(in.History) {
				return errAction
			}
			body, e := (deepSeek{}).prepare(in)
			if e != nil {
				return e
			}
			if args[0] == "--preview-report" {
				return json.NewEncoder(os.Stdout).Encode(map[string]any{"Endpoint": endpoint, "Body": string(body), "SHA256": digest(body), "Remaining": 1})
			}
			if digest(body) != args[1] {
				return errors.New("preview and check the final request digest")
			}
			receiptPath = "public-report.jsonl"
			limit = 1
		}
		if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
			return errors.New("interactive terminal required")
		}
		if _, e := os.Lstat(receiptPath); !os.IsNotExist(e) {
			return errors.New("existing trial or inaccessible location")
		}
		fmt.Println("Media Agent | Separate budget outside the workspace ledger | DeepSeek API")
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
		if reportOnly {
			return executeSample(ctx, deepSeek{key: key}, f, final, args[1])
		}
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
