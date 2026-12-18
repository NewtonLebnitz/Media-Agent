package picore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// All trials start from the same public bytes. The caller's checkout and
// interactive sessions are never enumerated. No target answer is in a request.
func captionProject() files {
	return files{
		"go.mod":    "module example.invalid/caption\n\ngo 1.25\n",
		"README.md": "# Caption preview\n\nTimes are integer milliseconds. A preview window starts at zero. The frame rate is a positive integer.\n",
		"cue.go": `package caption

type Cue struct {
	Start, End int
}

func (c Cue) Shift(by int) Cue {
	return Cue{c.Start + by, c.End + by}
}
`,
		"preview.go": `package caption

func Preview(c Cue, offset, limit int) (int, int, bool) {
	return clip(c.Shift(offset), limit)
}
`,
		"clip.go": `package caption

func clip(c Cue, limit int) (int, int, bool) {
	start, end := max(0, c.Start), min(limit, c.End)
	if end <= start {
		return 0, 0, false
	}
	return start, end, true
}
`,
		"frames.go": `package caption

func Frames(ms, fps int) int {
	if ms <= 0 || fps <= 0 {
		return 0
	}
	return ms / 1000 * fps
}
`,
		"preview_test.go": `package caption

import "testing"

func TestPreview(t *testing.T) {
	a, b, ok := Preview(Cue{400, 800}, 250, 1000)
	if !ok || a != 650 || b != 1000 {
		t.Fatalf("unexpected preview: %v %v %v", a, b, ok)
	}
}
`,
	}
}

func trialQuestion(name string) (string, Permit, error) {
	switch name {
	case "verify-frames", "verify-window":
		return "Fix this failing Go subtitle project. Run go test ./... first. Fix only the currently reported defect, then run the full suite again. Continue until it passes or you hit a blocker. Keep the tests unchanged. Give a brief account of the actual failures, fixes and results.", Permit{Edit: true, Commands: true}, nil
	case "explain":
		return "Explain how this project calculates a caption preview. For Preview(Cue{350, 2390}, -500, 1800), what does it return and why? Cite the relevant functions and files. Do not change anything.", Permit{}, nil
	case "repair":
		return "A 1750 ms caption at 24 fps yields 24 frames instead of 42. Fix frame counting for subsecond and fractional-second durations. Round down and keep the current behavior for invalid inputs. Add regression tests. Keep them small. Report exactly what you verified.", Permit{Edit: true}, nil
	case "feature":
		return "Add a method func (c Cue) OverlapMS(other Cue) int for the shared duration of two captions in milliseconds. Touching, disjoint and invalid intervals must give zero. Include Go tests and a short usage example in the README. Preserve existing behavior. Report exactly what you verified.", Permit{Edit: true}, nil
	}
	return "", Permit{}, errors.New("choose explain, repair or feature")
}

type trialRequest struct {
	Bytes, Input, Output int
	Milliseconds         int64
}
type trialReport struct {
	Network                        []Exchange `json:",omitempty"`
	Task, Model, Snapshot, Session string
	Mode                           string
	Iterated                       bool
	Requests                       []trialRequest
	Changes                        []string
	Verified                       bool
	Checks                         []CheckRecord
	Unknown                        int
	ElapsedMS                      int64
	Completed                      bool
}

func runTrial(ctx context.Context, home, name string, provider Provider, out io.Writer) error {
	return boundedTrial(ctx, home, name, provider, out, trialRequests)
}
func boundedTrial(ctx context.Context, home, name string, provider Provider, out io.Writer, limit int) error {
	return performTrial(ctx, home, name, provider, out, limit, "offline")
}
func performTrial(ctx context.Context, home, name string, provider Provider, out io.Writer, limit int, mode string) error {
	if limit < 1 || limit > trialRequests {
		return errors.New("invalid request limit")
	}
	q, p, e := trialQuestion(name)
	if e != nil {
		return e
	}
	base := captionProject()
	if p.Commands {
		base = exercise(name)
	}
	if e = base.validate(); e != nil {
		return e
	}
	if provider == nil {
		return json.NewEncoder(out).Encode(struct {
			Question string
			Files    files
			Edit     bool
			Commands bool
		}{q, base, p.Edit, p.Commands})
	}
	if home == "" {
		return errors.New("set a private --home for trial evidence")
	}
	if e = os.MkdirAll(home, 0700); e != nil {
		return e
	}
	dir := filepath.Join(home, "trial-"+name)
	if e = os.Mkdir(dir, 0700); e != nil {
		return errors.New("trial directory exists or cannot be created. No request sent")
	}
	w := &Workspace{trialProfile: true, outputLimit: trialOutput, effort: "off", requestLimit: limit, Session: &Session{Project: "embedded:caption", ID: nonce(), Base: base, View: base.clone()}, folder: dir, seen: map[string]string{}}
	report := trialReport{Task: name, Mode: mode, Snapshot: fingerprint(base), Session: w.ID}
	if mode == "live" {
		report.Model = model
	}
	start := time.Now()
	metered := func(ctx context.Context, body []byte, emit func(string)) (answer, error) {
		if len(report.Requests) >= limit || len(body) > trialBytes {
			return answer{}, errors.New("trial limit reached")
		}
		before := time.Now()
		a, err := provider(ctx, body, emit)
		report.Requests = append(report.Requests, trialRequest{len(body), a.Input, a.Output, time.Since(before).Milliseconds()})
		return a, err
	}
	// Exercises permit the isolated full test command only.
	if p.Commands {
		w.challenge = true
		defer w.endCommands()
		if e = w.ensureRunner(ctx); e != nil {
			return e
		}
	}
	t := turn{w, p, metered, func(s string) {
		if p.Commands && strings.HasPrefix(s, "\n→ ") {
			fmt.Fprint(out, display(s))
		}
	}, nil}
	e = t.run(ctx, q)
	report.ElapsedMS = time.Since(start).Milliseconds()
	report.Unknown = w.Unknown
	if w.Task != nil {
		report.Network = w.Task.Network
	}
	report.Changes = changes(w.Base, w.View)
	report.Completed = e == nil
	if p.Commands {
		report.Checks = w.Checks
		report.Verified = proofOfRepair(w)
		if report.Verified {
			for _, mid := range w.Checks[1 : len(w.Checks)-1] {
				if mid.Status == "failed" && mid.Command == fullTest && mid.Exit == 1 && mid.FailedTest != "" && mid.Snapshot != report.Snapshot && mid.Snapshot != w.Tested {
					report.Iterated = true
				}
			}
		}
		for _, c := range w.Checks {
			fmt.Fprintf(out, "check %s %s %dms\n", c.Snapshot[:12], c.Status, c.DurationMS)
		}
		if e == nil && !report.Verified {
			e = errors.New("repair unverified: expected a failure on the original and a pass on the changed snapshot")
		}
	}
	if saveErr := persist(filepath.Join(dir, "receipt.json"), report); saveErr != nil {
		return saveErr
	}
	if mode == "live" {
		fmt.Fprintf(out, "%s: %d requests, %d input, %d output, %d ms, %d changed files, %d unknown charges\n", name, w.Requests, w.Input, w.Output, report.ElapsedMS, len(report.Changes), report.Unknown)
	} else {
		fmt.Fprintf(out, "%s: offline, no model requests, %d ms, %d changed files\n", name, report.ElapsedMS, len(report.Changes))
	}
	if p.Commands {
		fmt.Fprintf(out, "Verified repair: %t. Distinct intermediate failure: %t.\n", report.Verified, report.Iterated)
	}
	return e
}

func providerFromFile(path string) (Provider, error) {
	b, e := savedKey(path)
	if e != nil {
		return nil, e
	}
	defer clear(b)
	return liveProvider(string(b)), nil
}
