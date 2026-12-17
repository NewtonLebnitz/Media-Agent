//go:build linux

package main

import (
	"context"
	"errors"
	"os"
	"strings"
)

// V1 binds a finite set of public and fresh checks to a specific contract.
// The challenge is reproducible for approval and readback, never a retry hint.
const checkPrefix = "repair-v1/"

func isRepair(k string) bool { return strings.HasPrefix(k, checkPrefix) }
func repairKey(k string) (string, string, bool) {
	goal, seed, ok := strings.Cut(strings.TrimPrefix(k, checkPrefix), "/")
	_, known := contracts[goal]
	return goal, seed, isRepair(k) && ok && known && hexID(seed, 32)
}
func checkRepair(ctx context.Context, kind string, b []byte) (Evidence, error) {
	goal, seed, ok := repairKey(kind)
	if !ok {
		return Evidence{}, invalid
	}
	t, err := parseTarget(goal, b)
	if err != nil {
		return Evidence{}, err
	}
	pub, extra := publicCases(goal), challenge(goal, seed)
	for _, set := range [][]inputs{pub, extra} {
		m, e := compareCases(ctx, goal, t.run, set)
		if e != nil || m != (mismatch{}) {
			return Evidence{}, errors.New("contract checks incomplete or failed")
		}
	}
	return Evidence{Tool: kind, Digest: digest(b), Checks: []int{len(pub), len(extra)}}, nil
}
func (v Evidence) validRepair(kind, hash string, original bool) bool {
	goal, _, ok := repairKey(kind)
	if !ok || v.Tool != kind || v.Digest != hash {
		return false
	}
	if original {
		return len(v.Checks) == 1 && v.Checks[0] == 1
	}
	return len(v.Checks) == 2 && v.Checks[0] == len(publicCases(goal)) && v.Checks[1] == challengeSize(goal)
}

// Replay runs inside a database transaction. Verify counts without rebuilding
// thousands of inputs under that lock. The worker must return both counts.
func challengeSize(goal string) int {
	switch goal {
	case clip:
		return 15*5 + 96
	case overlap:
		return 15*15 + 96
	default:
		return 3002 + 5 + 96
	}
}

type repairStart struct {
	Goal, File, Before string
	Baseline           mismatch
	Public             bool
}
type attempt struct {
	Request, BodyHash, ExpressionHash, After, Status string
	Feedback                                         mismatch
	Usage                                            receipt
	ElapsedMS                                        int64
}
type repairTask struct {
	repairStart
	Attempts                   []attempt
	Pending, PayloadHash, Seed string
	Checked                    int
}
type repairEvent struct {
	Start               *repairStart `json:",omitempty"`
	Request, Hash, Seed string
	Result              *attempt `json:",omitempty"`
	Checked             int
}

func (a repairStart) snapshot(root *os.Root) ([]byte, error) {
	var b []byte
	var err error
	if a.Public {
		if a.File != "" || a.Goal != "deadline" {
			return nil, invalid
		}
		b = publicSample()[1]
	} else {
		b, err = source(root, Plan{Check: syntax, File: a.File})
	}
	if err != nil || digest(b) != a.Before {
		return nil, errors.New("repair source changed or unavailable")
	}
	return b, nil
}
func publicMismatch(goal string, m mismatch) bool {
	for _, x := range publicCases(goal) {
		if m.Input == x && m.Want == expected(goal, x) && m.Want != m.Got {
			return true
		}
	}
	return false
}
func (a repairStart) valid() bool {
	if _, ok := contracts[a.Goal]; !ok || !hexID(a.Before, 64) || !publicMismatch(a.Goal, a.Baseline) {
		return false
	}
	if a.Public {
		return a.Goal == "deadline" && a.File == "" && a.Before == trialInputs()[1].Hash
	}
	return validPath(a.File) && !strings.HasSuffix(strings.ToLower(a.File), "_test.go")
}
func (r *repairTask) kind() string { return checkPrefix + r.Goal + "/" + r.Seed }
func (r *repairTask) matches(p Plan, project, id string) bool {
	if len(r.Attempts) == 0 || p.Before != r.Before || p.Check != r.kind() || p.File != r.File || !p.valid(project, id) {
		return false
	}
	a := r.Attempts[len(r.Attempts)-1]
	return a.Status == "accepted" && a.After == p.After && digest([]byte(p.New)) == a.ExpressionHash
}

func (s *state) repairTransition(e event, project string) error {
	d := e.Repair
	if s.Research != nil || s.Loop != nil || e.Step != nil || e.Research != nil || e.Proof != nil || (e.Kind == "grant") != (e.Plan != nil) {
		return invalid
	}
	if e.Kind == "repair" {
		if s.Seq != 0 || e.Epoch != 0 || d.Start == nil || !d.Start.valid() || *d != (repairEvent{Start: d.Start}) {
			return invalid
		}
		s.Repair = &repairTask{repairStart: *d.Start}
		s.Phase = "proposing"
		return nil
	}
	r := s.Repair
	if r == nil || d.Start != nil {
		return invalid
	}
	if e.Kind == "grant" {
		if *d != (repairEvent{}) || s.Phase != "awaiting-review" && s.Phase != "approved" || e.Epoch != s.Epoch+1 || e.Epoch > maxGrants || !r.matches(*e.Plan, project, s.ID) {
			return invalid
		}
		s.Plan = *e.Plan
		s.Epoch = e.Epoch
		s.Paused = false
		s.Phase = "approved"
		return nil
	}
	if e.Epoch != 0 || s.Plan.Run != "" || s.Phase != "proposing" {
		return invalid
	}
	if e.Kind == "unpause-repair" {
		if !s.Paused || r.Pending != "" || *d != (repairEvent{}) {
			return stale
		}
		s.Paused = false
		return nil
	}
	if s.Paused || !hexID(d.Request, 32) || len(r.Attempts) >= 2 {
		return stale
	}
	switch e.Kind {
	case "reserve-repair":
		if s.Seq >= maxEvents-10 || r.Pending != "" || !hexID(d.Hash, 64) || *d != (repairEvent{Request: d.Request, Hash: d.Hash}) {
			return invalid
		}
		for _, a := range r.Attempts {
			if a.Request == d.Request {
				return stale
			}
		}
		r.Pending = d.Request
		r.PayloadHash = d.Hash
	case "grade":
		a := d.Result
		if d.Hash != "" || a == nil || d.Request != r.Pending || a.Request != r.Pending || a.BodyHash != r.PayloadHash || a.ElapsedMS < 0 || a.ElapsedMS > 300000 {
			return invalid
		}
		if r.Public {
			if !a.Usage.valid() {
				return invalid
			}
			for _, prev := range r.Attempts {
				if prev.Usage.ResponseHash == a.Usage.ResponseHash {
					return stale
				}
			}
		} else if a.Usage != (receipt{}) {
			return invalid
		}
		if !hexID(a.ExpressionHash, 64) || (a.Status != "rejected" && (!hexID(a.After, 64) || a.After == r.Before)) {
			return invalid
		}
		if a.Status != "accepted" && (d.Seed != "" || d.Checked != 0) || a.Status != "public-failure" && a.Feedback != (mismatch{}) {
			return invalid
		}
		switch a.Status {
		case "public-failure":
			if !publicMismatch(r.Goal, a.Feedback) {
				return invalid
			}
			if len(r.Attempts) > 0 {
				s.Phase = "stopped"
			}
		case "accepted":
			if !hexID(d.Seed, 32) || d.Checked != len(publicCases(r.Goal))+challengeSize(r.Goal) {
				return invalid
			}
			r.Seed = d.Seed
			r.Checked = d.Checked
			s.Phase = "awaiting-review"
		case "rejected", "final-failure":
			if a.Status == "rejected" && a.After != "" {
				return invalid
			}
			s.Phase = "stopped"
		default:
			return invalid
		}
		r.Attempts = append(r.Attempts, *a)
		r.Pending = ""
		r.PayloadHash = ""
	default:
		return invalid
	}
	return nil
}
func beginRepair(ctx context.Context, s *store, goal, file string, public bool) (state, error) {
	return beginRepairInBatch(ctx, s, goal, file, public, "")
}
func beginRepairInBatch(ctx context.Context, s *store, goal, file string, public bool, batch string) (state, error) {
	unlock, e := s.acquire()
	if e != nil {
		return state{}, e
	}
	defer unlock()
	start := repairStart{Goal: goal, File: file, Public: public}
	var src []byte
	if public {
		if goal != "deadline" || file != "" {
			return state{}, invalid
		}
		src = publicSample()[1]
	} else {
		if strings.HasSuffix(strings.ToLower(file), "_test.go") {
			return state{}, errScope
		}
		src, e = source(s.root, Plan{Check: syntax, File: file})
		if e != nil {
			return state{}, e
		}
	}
	_, start.Baseline, e = baseline(ctx, goal, src)
	if e != nil {
		return state{}, e
	}
	start.Before = digest(src)
	return s.append(nonce(), "", event{Kind: "repair", BatchID: batch, Repair: &repairEvent{Start: &start}})
}
func (r *repairTask) inspect(root *os.Root, v state) (observation, error) {
	o := observation{Task: v, Original: "unchanged", Candidate: "absent", Verification: "public failure reproduced", Location: output(v.ID)}
	if _, err := r.snapshot(root); err != nil {
		o.Original = "changed or unavailable"
		o.Next = "inspect conflict"
		return o, err
	}
	if _, err := root.Lstat(o.Location); !errors.Is(err, os.ErrNotExist) || safePath(root, stateDir+"/candidates", true) != nil {
		o.Candidate = "unexpected"
		o.Next = "inspect conflict"
		return o, stale
	}
	key := v.ID + " " + v.Head
	switch {
	case v.Cancelled:
		o.Next = "cancelled"
	case r.Pending != "":
		o.Next = "unfinished request, outcome unknown; cancel and inspect, never resend"
	case v.Phase == "stopped":
		o.Next = "stopped without approval"
		o.Verification = "repair failed"
	case v.Phase == "awaiting-review":
		o.Next = "verify the reviewed expression on stdin: approve " + key
		o.Verification = "in-memory contract checks passed"
	case v.Paused:
		o.Next = "unpause-repair " + key
	case r.Public && v.BatchID == "":
		o.Next = "preview-only; no batch attached"
	case r.Public:
		o.Next = "repair-preview " + key
	default:
		o.Next = "solve " + key + " or submit " + key + " with an expression on stdin"
	}
	return o, nil
}

// Before approval, only hashes and bounded evidence are durable. The reviewer
// supplies the exact expression again, which must reproduce the frozen bytes.
func (r *repairTask) approvedPlan(ctx context.Context, s *store, v state, expr string) (Plan, error) {
	src, e := r.snapshot(s.root)
	if e != nil {
		return Plan{}, e
	}
	t, m, e := baseline(ctx, r.Goal, src)
	if e != nil || m != r.Baseline {
		return Plan{}, stale
	}
	dst, _, e := replacement(r.Goal, src, t, expr)
	if e != nil {
		return Plan{}, e
	}
	p := Plan{Run: v.ID, Project: s.project, File: r.File, Before: r.Before, After: digest(dst), Old: string(src[t.start:t.end]), New: expr, Check: r.kind(), Baseline: Evidence{Tool: r.kind(), Digest: r.Before, Checks: []int{1}}}
	if !r.matches(p, s.project, v.ID) {
		return Plan{}, stale
	}
	if _, e = checkRepair(ctx, p.Check, dst); e != nil {
		return Plan{}, e
	}
	return p, nil
}
