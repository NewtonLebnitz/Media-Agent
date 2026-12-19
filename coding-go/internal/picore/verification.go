package picore

import (
	"fmt"
	"strings"
)

// Verification describes runner observations on this turn. It has no authority
// to approve a patch, and makes no inference about the quality of assertions.
type Verification struct {
	Snapshot                   string
	Checks, Failed, Unverified int
	Status                     string
	PendingBuild               string `json:",omitempty"`
	NewTest                    string `json:",omitempty"`
	RegressionMatched          bool   `json:",omitempty"`
}

func (w *Workspace) checkScope() string {
	return fmt.Sprintf("%s/%t/%t", fingerprint(w.Base), w.NeedsNewTest, w.NeedsReplay)
}

// Align manual application with the turn report. A test binary cannot
// establish that a previously failed build of these same bytes links.
func (w *Workspace) pendingBuild(snapshot string) string {
	seen := map[string]bool{}
	for i := len(w.Checks) - 1; i >= 0; i-- {
		c := w.Checks[i]
		if c.Snapshot != snapshot || !strings.HasPrefix(c.Command, "go build ") || seen[c.Command] {
			continue
		}
		if c.Status != "passed" {
			return c.Command
		}
		seen[c.Command] = true
	}
	return ""
}

func (w *Workspace) verification(start int) Verification {
	v := Verification{Snapshot: fingerprint(w.View), Status: "unchecked"}
	// A passing narrower command cannot clear a failure of a different command.
	// A full test run covers narrower tests. Builds must pass separately.
	full := false
	pending := make(map[string]string)
	for _, c := range w.Checks[start:] {
		if c.Snapshot != v.Snapshot {
			continue
		}
		v.Checks++
		switch c.Status {
		case "passed":
			delete(pending, c.Command)
			if c.Command == fullTest {
				// Test binaries do not exercise every build or link step.
				for cmd := range pending {
					if strings.HasPrefix(cmd, "go test ") {
						delete(pending, cmd)
					}
				}
				if c.Snapshot == w.Tested && w.currentPass == w.Tested {
					full = true
					v.NewTest = c.NewTest
					v.RegressionMatched = c.Replay != nil && c.Replay.Matched
				}
			}
		case "failed":
			v.Failed++
			pending[c.Command] = "failed"
		default:
			v.Unverified++
			pending[c.Command] = "unverified"
		}
	}
	if v.Checks == 0 {
		return v
	}
	v.Status = "partial"
	if full {
		v.Status = "full suite passed"
		v.PendingBuild = w.pendingBuild(v.Snapshot)
		if v.PendingBuild != "" {
			v.Status = "unverified"
		}
	}
	if len(pending) > 0 {
		v.Status = "unverified"
		for _, s := range pending {
			if s == "failed" {
				v.Status = s
				break
			}
		}
	}
	if v.Status != "full suite passed" {
		v.NewTest = ""
		v.RegressionMatched = false
	}
	return v
}

func (v Verification) summary() string {
	s := fmt.Sprintf("Host checks %s: %s", v.Snapshot[:12], v.Status)
	if v.PendingBuild != "" {
		s += " · unresolved build: " + safeNotice(v.PendingBuild)
	}
	if v.NewTest != "" {
		s += " · observed " + safeNotice(v.NewTest)
	}
	if v.RegressionMatched {
		s += " · reproduced on original"
	}
	return s
}

// Let the model choose the counterexample. The host must not leak a
// benchmark answer or prescribe an extra model call for every edit.
const investigate = " Trace the most important user-visible behavior from input through downstream transformations to its final consumer. Inspect relevant callers and post-processing, including unchanged code. Derive a counterexample from what you find: could two distinct inputs collapse, boundaries shift, or state leak? Verify at the public boundary using an independent expectation. Prefer a focused regression with a normal control. Do not copy the implementation into the expected result or weaken a test to pass. If investigating a report, confirm the defect before changing correct code. Avoid unrelated work."

const verifyHandoff = " In your answer identify the concrete risk and triggering input, what you fixed or ruled out, which checks actually ran and what remains unverified. Separate runtime evidence from inference. A passing suite alone does not establish the requested behavior."
