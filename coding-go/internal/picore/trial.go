package picore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	Task, Model, Snapshot, Session string
	Requests                       []trialRequest
	Changes                        []string
	Unknown                        int
	ElapsedMS                      int64
	Completed                      bool
}

func runTrial(ctx context.Context, home, name string, provider Provider, out io.Writer) error {
	return boundedTrial(ctx, home, name, provider, out, taskCap)
}
func boundedTrial(ctx context.Context, home, name string, provider Provider, out io.Writer, limit int) error {
	if limit < 1 || limit > taskCap {
		return errors.New("invalid request limit")
	}
	q, p, e := trialQuestion(name)
	if e != nil {
		return e
	}
	base := captionProject()
	if e = base.validate(); e != nil {
		return e
	}
	if provider == nil {
		return json.NewEncoder(out).Encode(struct {
			Question string
			Files    files
			Edit     bool
		}{q, base, p.Edit})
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
	w := &Workspace{requestLimit: limit, Session: &Session{Project: "embedded:caption", ID: nonce(), Base: base, View: base.clone()}, folder: dir, seen: map[string]string{}}
	report := trialReport{Task: name, Model: model, Snapshot: fingerprint(base), Session: w.ID}
	start := time.Now()
	metered := func(ctx context.Context, body []byte, emit func(string)) (answer, error) {
		if len(report.Requests) >= limit || len(body) > requestMax {
			return answer{}, errors.New("trial limit reached")
		}
		before := time.Now()
		a, err := provider(ctx, body, emit)
		report.Requests = append(report.Requests, trialRequest{len(body), a.Input, a.Output, time.Since(before).Milliseconds()})
		return a, err
	}
	// Trials have no application, shell, process execution or state reload capability.
	t := turn{w, p, metered, func(string) {}, nil}
	e = t.run(ctx, q)
	report.ElapsedMS = time.Since(start).Milliseconds()
	report.Unknown = w.Unknown
	report.Changes = changes(w.Base, w.View)
	report.Completed = e == nil
	if saveErr := persist(filepath.Join(dir, "receipt.json"), report); saveErr != nil {
		return saveErr
	}
	fmt.Fprintf(out, "%s: %d requests, %d input, %d output, %d ms, %d changed files, %d unknown charges\n", name, w.Requests, w.Input, w.Output, report.ElapsedMS, len(report.Changes), report.Unknown)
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
