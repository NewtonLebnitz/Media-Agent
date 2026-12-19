//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

func safePath(root *os.Root, path string, dir bool) error {
	parts := strings.Split(path, "/")
	for i := range parts {
		info, err := root.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("symlinks not allowed")
		}
		if i < len(parts)-1 || dir {
			if !info.IsDir() {
				return errors.New("expected a directory")
			}
		} else if !regular(info) {
			return errors.New("expected single-link regular file")
		}
	}
	return nil
}
func regular(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return info.Mode().IsRegular() && ok && st.Nlink == 1
}
func readFile(root *os.Root, path string) ([]byte, error) {
	if err := safePath(root, path, false); err != nil {
		return nil, err
	}
	f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !regular(stat) || stat.Size() > maxBytes {
		return nil, errors.New("unexpected file type or size")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(b) > maxBytes || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, errors.New("expected a small UTF-8 file")
	}
	return b, nil
}
func source(root *os.Root, p Plan) ([]byte, error) {
	if goal, _, ok := repairKey(p.Check); ok {
		if p.File == "" && goal == "deadline" {
			return publicSample()[1], nil
		}
		if validPath(p.File) && !strings.HasSuffix(strings.ToLower(p.File), "_test.go") {
			return readFile(root, p.File)
		}
		return nil, errScope
	}
	if f, ok := example(p.Check); ok && p.File == "" {
		return []byte(f.source), nil
	}
	if p.Check != syntax || !validPath(p.File) {
		return nil, errors.New("use a relative, non-hidden .go file inside this workspace")
	}
	return readFile(root, p.File)
}
func candidate(root *os.Root, p Plan) ([]byte, error) {
	src, err := source(root, p)
	if err != nil || digest(src) != p.Before {
		return nil, errors.New("source changed or unavailable")
	}
	if goal, _, ok := repairKey(p.Check); ok {
		t, e := parseTarget(goal, src)
		if e != nil || string(src[t.start:t.end]) != p.Old {
			return nil, invalid
		}
		dst, _, e := replacement(goal, src, t, p.New)
		if e != nil || digest(dst) != p.After {
			return nil, invalid
		}
		return dst, nil
	}
	dst, err := edit(src, p.Old, p.New)
	if err != nil || digest(dst) != p.After {
		return nil, invalid
	}
	return dst, nil
}

type observation struct {
	Requests                                []requestState `json:",omitempty"`
	AccountingIssue                         string         `json:",omitempty"`
	ToolResults                             []reading      `json:",omitempty"`
	Explanation                             string         `json:",omitempty"`
	Control, Outcome, Conflict              string
	BehaviorVerified                        bool
	Task                                    state
	Original, Candidate, Verification, Next string
	Location                                string
}

func observe(root *os.Root, v state) (observation, error) {
	o, err := inspectFiles(root, v)
	if v.Loop != nil && v.Loop.Lines != nil {
		for _, line := range v.Loop.Lines {
			if line > 0 {
				o.Explanation = lesson(v.Loop.Goal).Reason
				break
			}
		}
	}
	o.Control = "active"
	if v.Paused {
		o.Control = "paused"
	}
	if v.Cancelled {
		o.Control = "cancelled"
	}
	o.Outcome = "unverified"
	switch {
	case err != nil:
		o.Conflict = err.Error()
		o.Outcome = "conflict"
	case v.Phase == "complete" && v.Plan.Check == syntax:
		o.Outcome = "syntax-only"
	case v.Phase == "complete" && v.Proof != nil && v.Proof.valid(v.Plan.Check, v.Plan.After, false):
		o.Outcome = "example-verified"
		if v.Repair != nil {
			o.Outcome = "contract-verified"
			o.Verification = "verified candidate on recorded cases only"
		}
		o.BehaviorVerified = true
	}
	if v.Phase == "reported" && err == nil {
		o.Outcome = "inspection-only"
		o.Control = "finished"
	}
	if v.Phase == "stopped" {
		o.Control = "finished"
		if err == nil {
			o.Outcome = "rejected"
		}
	}
	if v.Phase == "complete" {
		o.Control = "finished"
	}
	return o, err
}

func inspectFiles(root *os.Root, v state) (observation, error) {
	if v.Repair != nil && v.Plan.Run == "" {
		return v.Repair.inspect(root, v)
	}
	if v.Research != nil {
		return v.Research.inspect(root, v)
	}
	if v.Loop != nil && v.Plan.Run == "" {
		return v.Loop.inspect(root, v)
	}
	o := observation{Task: v, Original: "unchanged", Candidate: "absent", Verification: "not verified", Location: output(v.ID), Next: "review the proposed replacement"}
	_, err := candidate(root, v.Plan)
	if err == nil {
		err = v.Loop.check(root)
	}
	if err != nil {
		o.Original = "changed or unavailable"
	}
	b, e := readFile(root, o.Location)
	switch {
	case e == nil && digest(b) == v.Plan.After:
		o.Candidate = "matches"
	case e == nil:
		o.Candidate = "different"
	case !errors.Is(e, os.ErrNotExist):
		o.Candidate = "unreadable"
	}
	if safePath(root, stateDir+"/candidates", true) != nil {
		return o, errors.New("candidate directory missing or unsafe")
	}
	if err != nil || o.Candidate == "different" || o.Candidate == "unreadable" ||
		(v.Phase == "synced" || v.Phase == "complete") && o.Candidate != "matches" ||
		(v.Phase == "ready" || v.Phase == "approved") && o.Candidate != "absent" {
		o.Next = "inspect conflict; no automatic write"
		return o, errors.New("workspace does not match recorded evidence")
	}
	if v.Cancelled {
		o.Next = "cancelled; inspect any existing candidate"
		return o, nil
	}
	switch v.Phase {
	case "ready", "approved":
		o.Next = "new authorization required: apply " + v.ID + " " + v.Head
		if v.Repair != nil {
			o.Next = "fresh approval with expression on stdin: approve " + v.ID + " " + v.Head
		}
		if v.Epoch >= maxGrants || !hasRoom(v.Seq, maxEvents, "grant") {
			o.Next = "authorization limit reached; cancel and make a fresh plan"
		}
	case "pending", "synced":
		if o.Candidate == "absent" {
			o.Next = "unknown write outcome; inspect and make a fresh plan"
			if v.Paused {
				return o, nil
			}
			return o, errors.New("no candidate; refusing to recreate")
		}
		if v.Phase == "pending" {
			o.Verification = "bytes match; sync unconfirmed"
		}
		o.Next = "reconcile existing bytes only: resume " + v.ID
	case "complete":
		o.Next = "review independent candidate"
		o.Verification = "example checks passed"
		if v.Plan.Check == syntax {
			o.Verification = "syntax only; behavior untested"
		}
	}
	return o, nil
}

type runner struct {
	s        *store
	check    func(context.Context, string, []byte) (Evidence, error)
	syncFile func(*os.File) error
	hook     func(string)
}

func newRunner(s *store) runner {
	return runner{s, verify, func(f *os.File) error { return f.Sync() }, func(string) {}}
}
func (r runner) guard(ctx context.Context, v state) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	current, err := r.s.get(v.ID)
	if err != nil {
		return err
	}
	if current.Head != v.Head || current.Cancelled || current.Paused {
		return stale
	}
	return ctx.Err()
}

// Irreversible boundary: create an empty, exclusive candidate under a short lock.
// All slow I/O and child processes run after releasing the SQLite write lock.
func (r runner) create(ctx context.Context, v state) (*os.File, error) {
	tx, err := r.s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	fresh, err := r.s.replay(tx, v.ID)
	if err != nil {
		return nil, err
	}
	if fresh.Head != v.Head || fresh.Phase != "pending" || fresh.Cancelled || fresh.Paused {
		return nil, stale
	}
	if err = safePath(r.s.root, stateDir+"/candidates", true); err != nil {
		return nil, err
	}
	if _, err = candidate(r.s.root, v.Plan); err != nil {
		return nil, err
	}
	if err = v.Loop.check(r.s.root); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return r.s.root.OpenFile(output(v.ID), os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
}

func (r runner) checkFiles(v state) error {
	if err := v.Loop.check(r.s.root); err != nil {
		return err
	}
	if _, err := candidate(r.s.root, v.Plan); err != nil {
		return err
	}
	b, err := readFile(r.s.root, output(v.ID))
	if err != nil || digest(b) != v.Plan.After {
		return errors.New("candidate missing or changed; no automatic retry")
	}
	return nil
}

// Keep the first failed sync in history. If the ledger is also unavailable
// or the user revoked the action, return both errors and leave the intent open.
func (r runner) syncFailure(v state, cause error) error {
	if !v.HadSyncFailure {
		_, err := r.s.append(v.ID, v.Head, event{Kind: "sync-failed", Epoch: v.Epoch})
		if err != nil {
			return errors.Join(cause, fmt.Errorf("cannot record sync failure: %w", err))
		}
	}
	return cause
}
func (r runner) reconcile(ctx context.Context, v state) error {
	if err := r.guard(ctx, v); err != nil {
		return err
	}
	if err := r.checkFiles(v); err != nil {
		return err
	}
	if v.Phase == "pending" {
		// Read-only descriptor. A failed sync is retried even if the bytes look right.
		f, err := r.s.root.OpenFile(output(v.ID), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		err = r.syncFile(f)
		cerr := f.Close()
		if err != nil {
			return r.syncFailure(v, fmt.Errorf("file sync unconfirmed: %w", err))
		}
		if cerr != nil {
			return cerr
		}
		dir, err := r.s.root.Open(stateDir + "/candidates")
		if err != nil {
			return err
		}
		err = r.syncFile(dir)
		cerr = dir.Close()
		if err != nil {
			return r.syncFailure(v, fmt.Errorf("directory sync unconfirmed: %w", err))
		}
		if cerr != nil {
			return cerr
		}
		r.hook("after-sync")
		if err = r.checkFiles(v); err != nil {
			return err
		}
		v, err = r.s.append(v.ID, v.Head, event{Kind: "synced", Epoch: v.Epoch})
		if err != nil {
			return err
		}
	}
	if v.Phase != "synced" {
		return stale
	}
	r.hook("before-check")
	if err := r.guard(ctx, v); err != nil {
		return err
	}
	b, err := readFile(r.s.root, output(v.ID))
	if err != nil || digest(b) != v.Plan.After {
		return invalid
	}
	proof, err := r.interruptibleCheck(ctx, v, b)
	if err != nil {
		return err
	}
	if !proof.valid(v.Plan.Check, v.Plan.After, false) {
		return errors.New("check results do not match candidate")
	}
	r.hook("after-check")
	if err = r.checkFiles(v); err != nil {
		return err
	}
	if err = r.guard(ctx, v); err != nil {
		return err
	}
	_, err = r.s.append(v.ID, v.Head, event{Kind: "verified", Epoch: v.Epoch, Proof: &proof})
	if err == nil {
		r.hook("complete")
	}
	return err
}

// No transaction spans a tool call. A separate CLI can revoke it while it waits.
func (r runner) interruptibleCheck(ctx context.Context, v state, b []byte) (Evidence, error) {
	var proof Evidence
	err := r.watch(ctx, v, func(work context.Context) error {
		var err error
		proof, err = r.check(work, v.Plan.Check, b)
		return err
	})
	return proof, err
}
func (r runner) watch(ctx context.Context, v state, call func(context.Context) error) error {
	work, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(70 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-tick.C:
				if r.guard(work, v) != nil {
					stop()
					return
				}
			}
		}
	}()
	defer func() { stop(); <-done }()
	return call(work)
}

func (r runner) run(ctx context.Context, id, head string, resume bool) error {
	return r.runWith(ctx, id, head, resume, "")
}
func (r runner) runWith(ctx context.Context, id, head string, resume bool, expr string) error {
	release, err := r.s.acquire()
	if err != nil {
		return err
	}
	defer release()
	v, err := r.s.get(id)
	if err != nil {
		return err
	}
	if v.Cancelled {
		return errors.New("cancelled; no further actions")
	}
	if resume {
		if v.Phase == "complete" {
			return r.checkFiles(v)
		}
		if v.Phase != "pending" && v.Phase != "synced" {
			return errors.New("resume never creates files; review and authorize a new apply")
		}
		if v.Paused {
			v, err = r.s.append(id, v.Head, event{Kind: "continue", Epoch: v.Epoch})
			if err != nil {
				return err
			}
		}
		return r.reconcile(ctx, v)
	}
	if v.Head != head || (v.Phase != "ready" && v.Phase != "approved" && v.Phase != "awaiting-review") || v.Epoch >= maxGrants || (v.Repair != nil) != (expr != "") {
		return stale
	}
	if _, err = observe(r.s.root, v); err != nil {
		return err
	}
	grant := event{Kind: "grant", Epoch: v.Epoch + 1}
	if v.Repair != nil {
		p, e := v.Repair.approvedPlan(ctx, r.s, v, expr)
		if e != nil {
			return e
		}
		v.Plan = p
		grant.Plan = &p
		grant.Repair = &repairEvent{}
	}
	dst, err := candidate(r.s.root, v.Plan)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	v, err = r.s.append(id, head, grant)
	if err != nil {
		return err
	}
	r.hook("after-grant")
	if err = r.guard(ctx, v); err != nil {
		return err
	}
	v, err = r.s.append(id, v.Head, event{Kind: "intent", Epoch: v.Epoch})
	if err != nil {
		return err
	}
	r.hook("before-create")
	f, err := r.create(ctx, v)
	if err != nil {
		return err
	}
	defer f.Close()
	r.hook("after-create")
	if err = r.guard(ctx, v); err != nil {
		return err
	}
	half := len(dst) / 2
	if _, err = f.Write(dst[:half]); err != nil {
		return err
	}
	r.hook("partial")
	if err = r.guard(ctx, v); err != nil {
		return err
	}
	if _, err = f.Write(dst[half:]); err != nil {
		return err
	}
	r.hook("after-write")
	if err = r.syncFile(f); err != nil {
		return r.syncFailure(v, fmt.Errorf("sync failed; inspect before resume: %w", err))
	}
	if err = f.Close(); err != nil {
		return err
	}
	r.hook("after-close")
	return r.reconcile(ctx, v)
}
