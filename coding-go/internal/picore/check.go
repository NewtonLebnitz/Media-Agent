package picore

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type capped struct {
	limit    int
	data     bytes.Buffer
	overflow bool
}

func (b *capped) Write(p []byte) (int, error) {
	n := len(p)
	limit := b.limit
	if limit == 0 {
		limit = 256 << 10
	}
	if b.data.Len()+n > limit {
		b.overflow = true
		return 0, errors.New("command output limit")
	}
	return b.data.Write(p)
}
func testReport(data []byte, command string, success bool) Check {
	return compareReport(data, command, success, nil, false)
}

var fuzzSeed = regexp.MustCompile(`^Fuzz[A-Za-z0-9_]+/seed#[0-9]+$`)

// Only a separately observed, successful pristine suite may establish
// expected fuzz seed skips. Ordinary test skips always block verification.
func compareReport(data []byte, command string, success bool, baseline *Check, pristine bool) Check {
	status := "FAILED"
	if success {
		status = "BUILD OK"
	}
	// Only a successful build can be silent. Tests still need JSON test events.
	if strings.HasPrefix(command, "go build ") {
		return Check{Output: status + "\n" + short(string(data), 3200), Pass: success}
	}
	result, _ := scanTests(bytes.NewReader(bytes.TrimSpace(data)), success, baseline, pristine)
	return result
}

// Consume events as they arrive. Keep only the tail and the first failing
// assertion, never a second copy of a large project's complete log.
func scanTests(src io.Reader, success bool, baseline *Check, pristine bool) (Check, error) {
	seeds := map[string]bool{}
	status := "FAILED"
	var logs, failure strings.Builder
	appendLog := func(s string) {
		if logs.Len()+len(s) > 8192 {
			last := tail(logs.String(), 3201)
			logs.Reset()
			logs.WriteString(last)
		}
		logs.WriteString(tail(s, 8192))
	}
	lines := map[string]string{}
	tests, packages := 0, 0
	bad := false
	failedKeys := map[string]bool{}
	failedPackages := map[string]bool{}
	abnormal := false
	skipped := false
	failedTest := ""
	var failedSeconds float64
	started := map[string]bool{}
	ran := map[string]bool{}
	passed := map[string]bool{}
	occurrences := map[string]int{}
	scanner := bufio.NewScanner(src)
	scanner.Buffer(make([]byte, 32<<10), 2<<20)
	events := 0
	for scanner.Scan() {
		events++
		if events > 500000 {
			return Check{Output: "too many Go events"}, errScope
		}
		line := scanner.Bytes()
		var ev struct {
			Action, Test, Output, Package string
			Elapsed                       float64
		}
		if json.Unmarshal(line, &ev) != nil {
			bad = true
			appendLog(string(line) + "\n")
			continue
		}
		switch ev.Action {
		case "start":
			if ev.Package == "" || started[ev.Package] {
				bad = true
			}
			started[ev.Package] = true
		case "run":
			if ev.Test != "" {
				if !started[ev.Package] {
					bad = true
				}
				ran[ev.Package+"\x00"+ev.Test] = true
			}
		case "skip":
			if ev.Test != "" {
				key := ev.Package + "\x00" + ev.Test
				if !ran[key] || !started[ev.Package] {
					bad = true
				}
				delete(ran, key)
				if fuzzSeed.MatchString(ev.Test) && (pristine || baseline != nil && baseline.SeedSkips[key]) {
					seeds[key] = true
				} else {
					skipped = true
				}
			} else {
				delete(started, ev.Package)
			}
		case "pass":
			if !started[ev.Package] {
				bad = true
			}
			if ev.Test != "" && !ran[ev.Package+"\x00"+ev.Test] {
				bad = true
			}
			if ev.Test != "" {
				passed[ev.Package+"\x00"+ev.Test] = true
				occurrences[ev.Package+"\x00"+ev.Test]++
				delete(ran, ev.Package+"\x00"+ev.Test)
				delete(lines, ev.Package+"\x00"+ev.Test)
				tests++
			} else if ev.Package != "" {
				delete(started, ev.Package)
				packages++
			}
		case "fail", "build-fail":
			if failedTest == "" && ev.Test != "" && ran[ev.Package+"\x00"+ev.Test] {
				failedTest = ev.Test
				failedSeconds = ev.Elapsed
				failure.WriteString(lines[ev.Package+"\x00"+ev.Test])
			}
			if ev.Action == "build-fail" || !started[ev.Package] {
				bad = true
			}
			if ev.Test != "" {
				k := ev.Package + "\x00" + ev.Test
				if !ran[k] {
					bad = true
				}
				failedKeys[k] = true
				delete(ran, k)
			} else {
				failedPackages[ev.Package] = true
				delete(started, ev.Package)
			}
		case "output", "build-output":
			if ev.Action == "build-output" || strings.HasPrefix(ev.Output, "panic:") || strings.HasPrefix(ev.Output, "fatal error:") {
				abnormal = true
			}
			appendLog(ev.Output)
			if ev.Test != "" && failedTest == "" {
				key := ev.Package + "\x00" + ev.Test
				lines[key] = tail(lines[key]+ev.Output, 1200)
			}
		case "pause", "cont", "bench", "attr":
			// Auxiliary events cannot establish a pass or a failed assertion.
		default:
			bad = true
		}
	}
	if err := scanner.Err(); err != nil {
		return Check{Output: "incomplete Go event stream"}, err
	}
	if baseline != nil {
		if !baseline.Pass || len(seeds) != len(baseline.SeedSkips) {
			bad = true
		}
		for k := range baseline.PassedTests {
			if !passed[k] || occurrences[k] < baseline.occurrences[k] {
				bad = true
				break
			}
		}
	}
	bad = bad || len(started) != 0 || len(ran) != 0
	if bad || skipped || abnormal || success || len(failedPackages) != 1 {
		failedKeys = nil
	}
	for k := range failedKeys {
		pkg, _, _ := strings.Cut(k, "\x00")
		if !failedPackages[pkg] {
			failedKeys = nil
			break
		}
	}
	bad = bad || abnormal || !success || len(failedPackages) > 0 || failedTest != ""
	pass := !bad && !skipped && tests > 0 && packages > 0
	if pass {
		status = "TESTS PASSED"
	} else if skipped {
		status = "INCOMPLETE: SKIPPED TESTS"
	} else if !success || bad {
		status = "FAILED OR INCOMPLETE"
	} else {
		status = "NO PASSING TESTS"
	}
	if failedTest != "" {
		status += " · " + short(failedTest, 160)
	}
	detail := logs.String()
	if len(detail) > 3200 {
		detail = "[earlier output truncated]\n" + tail(detail, 1700)
		if failure.Len() > 0 {
			detail = "First failure:\n" + failure.String() + "\n" + detail
		}
	}
	if len(seeds) > 0 {
		status += fmt.Sprintf(" · %d baseline fuzz seeds skipped (not passes)", len(seeds))
	}
	return Check{failedSeconds: failedSeconds, skipped: skipped, PassCount: tests, occurrences: occurrences, SeedSkips: seeds, Output: fmt.Sprintf("%s (%d passed)\n%s", status, tests, detail), Pass: pass, NoTests: !bad && !skipped && tests == 0, FailedTest: failedTest, PassedTests: passed, FailedKeys: failedKeys}, nil
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && s[i]&0xc0 == 0x80 {
		i++
	}
	return s[i:]
}

type commandRunner interface {
	run(context.Context, files, string) (Check, error)
	close()
}
type CheckRecord struct {
	SeedSkips                          int           `json:",omitempty"`
	Omissions                          GoOmissions   `json:",omitzero"`
	Replay                             *ReplayRecord `json:",omitempty"`
	NewTest                            string        `json:",omitempty"`
	Exit                               int
	FailedTest                         string
	Command, Snapshot, Status, Summary string
	DurationMS                         int64
}

const fullTest = "go test ./..."

func protected(base files, n string) bool {
	_, exists := base[n]
	return exists && strings.HasSuffix(strings.ToLower(n), "_test.go") || strings.EqualFold(filepath.Base(n), "go.mod") || strings.EqualFold(filepath.Base(n), "go.sum")
}
func protect(base, view files) error {
	for n, b := range base {
		if protected(base, n) {
			if v, ok := view[n]; !ok || v != b {
				return errors.New("original tests or module metadata changed")
			}
		}
	}
	for n := range view {
		if _, ok := base[n]; !ok && protected(base, n) {
			return errScope
		}
	}
	return nil
}
func (w *Workspace) endCommands() {
	w.passScope = ""
	w.runnerBlocked = nil
	if w.runner != nil {
		w.runner.close()
		w.runner = nil
	}
}
func (w *Workspace) ensureRunner(ctx context.Context) error {
	if w.runnerBlocked != nil {
		return w.runnerBlocked
	}
	if w.runner == nil {
		r, e := w.openRunner(ctx)
		if e != nil {
			if errors.Is(e, errPressure) || errors.Is(e, errSSHUnavailable) {
				w.runnerBlocked = e
			}
			return e
		}
		if w.index != nil && !w.deltaEnabled() {
			r = &materializingRunner{r, w.dir, w.index}
		}
		w.runner = r
	}
	return nil
}
func (w *Workspace) check(ctx context.Context, f files, cmd string) (text string, err error) {
	plan, ok := parseGo(cmd)
	if !ok || !plan.in(w.catalog(f)) {
		return "", errScope
	}
	started := time.Now()
	rec := CheckRecord{Exit: -1, Command: cmd, Snapshot: w.version(f), Status: "unverified"}
	defer func() {
		rec.Omissions = w.Omissions
		if msg := rec.Omissions.notice(); msg != "" && err == nil {
			text = msg + "\n" + text
		}
		rec.DurationMS = time.Since(started).Milliseconds()
		if err != nil {
			rec.Summary = safeNotice(err.Error())
		} else {
			rec.Summary = short(safeNotice(text), 900)
		}
		w.Checks = append(w.Checks, rec)
	}()
	// Invalidate durable evidence before starting a recheck. A crash,
	// failed build or interrupted replay must not revive the previous pass.
	scope := w.checkScope()
	keep := cmd != fullTest && w.runner != nil && w.Tested == rec.Snapshot &&
		w.currentPass == rec.Snapshot && w.passScope == scope
	review := w.currentReview()
	hadPass := w.Tested != ""
	w.Tested, w.currentPass, w.passScope = "", "", ""
	if w.Task != nil {
		w.Task.Review = nil
	}
	if strings.HasPrefix(cmd, "go test") {
		w.Test = fullTest
	}
	if hadPass && w.folder != "" {
		if e := w.save(); e != nil {
			return "", e
		}
	}
	if e := protect(w.Base, f); e != nil {
		return "", e
	}
	if e := ctx.Err(); e != nil {
		return "", e
	}
	if e := w.verifyIndex(ctx); e != nil {
		return "", e
	}
	if e := w.ensureRunner(ctx); e != nil {
		return "", e
	}
	result, e := w.runner.run(ctx, f, cmd)
	if e != nil {
		w.endCommands()
		// Do not cold-start again on a later tool call in this task.
		if errors.Is(e, errPressure) || errors.Is(e, errSSHUnavailable) {
			w.runnerBlocked = e
		}
		return "", e
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if w.version(f) != rec.Snapshot || w.checkScope() != scope {
		return "", errors.New("copy changed while checking")
	}
	rec.Status = "failed"
	if !result.Pass {
		w.observeFailure(f, result)
	}
	rec.Exit = result.Exit
	rec.SeedSkips = len(result.SeedSkips)
	rec.FailedTest = short(safeNotice(result.FailedTest), 160)
	if result.Pass {
		rec.Status = "passed"
		if cmd == fullTest {
			baseline, err := w.regressionBase()
			if err != nil {
				rec.Status = "unverified"
				return "", err
			}
			rec.NewTest = newPassingTest(baseline, f, result.PassedTests)
			if (w.NeedsNewTest || w.NeedsReplay) && rec.NewTest == "" {
				rec.Status = "unverified"
				return "", errors.New("suite passed but no new regression test was observed. Write a new _test.go file and run go test ./...")
			}
			if w.NeedsReplay {
				rec.Status = "unverified"
				if e := w.replay(ctx, f, &rec, result.PassedTests); e != nil {
					return "", e
				}
				if w.version(f) != rec.Snapshot || w.checkScope() != scope {
					return "", errors.New("copy changed during replay")
				}
				rec.Status = "passed"
				result.Output = "Regression replay matched: " + rec.NewTest + " failed at task start and passed here.\n" + result.Output
			}
			// Catch newly filtered files even when the visible fingerprint did
			// not change. Keep the original gap until a fresh workspace is opened.
			if e := w.verifyIndex(ctx); e != nil {
				rec.Status = "unverified"
				return "", e
			}
			if w.index == nil && w.dir != "" && w.Omissions == (GoOmissions{}) {
				var gaps GoOmissions
				if _, _, err := scanSnapshot(w.dir, &gaps); err != nil {
					rec.Status = "unverified"
					return "", errors.New("cannot verify project inventory")
				}
				w.Omissions = gaps
			}
			w.Tested = rec.Snapshot
			w.currentPass = rec.Snapshot
			w.passScope = scope
		} else if keep {
			// Reattach the same evidence only after an observed success.
			// No saved session or focused-only run can mint a full pass.
			w.Tested, w.currentPass, w.passScope = rec.Snapshot, rec.Snapshot, scope
			if review != nil {
				w.Task.Review = review
			}
		}
	}
	if plan.Focus != "-" && result.NoTests {
		result.Output = plan.focusHelp(f) + "\n" + result.Output
	}
	return fmt.Sprintf("Snapshot %s · %s · exit %d · %d ms\n%s", rec.Snapshot[:12], cmd, rec.Exit, time.Since(started).Milliseconds(), result.Output), nil
}
