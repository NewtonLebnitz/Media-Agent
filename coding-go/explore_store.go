//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"media-agent/coding/internal/repository"
	"path/filepath"
	"time"
)

// An independent state directory protects old executables from writing
// into a store that contains an unfamiliar event format.
const exploreSchema = 3
const maxExploreSteps = 12
const maxExploreMS = 180000
const scanMS = 3000

var taskCapacity = scanCost{256, 8 << 20, 1024}
var errReview = errors.New("source view changed or unavailable; retain the record and start a new investigation")

type stepReceipt struct {
	Token, Key, Result string
	Page               pageInfo
	Cursor             string `json:",omitempty"`
	QueryKey           string
}
type pendingScan struct {
	Token, Key string
	Limit      scanCost
}
type survey struct {
	ID, Head            string
	Seq                 int
	Phase, Reason, Mode string
	Root, Goal, Scope   string
	Files, Excluded     int
	Spent               scanCost
	Millis, Steps, Idle int
	Pending             *pendingScan `json:",omitempty"`
	Receipts            []stepReceipt
	Queue               []inquiryAction
	Proposed            *inquiryAction `json:",omitempty"`
	Question, Answer    string
	Notes               []string
}

// Store only bounded metadata snapshots. There is no file content, model
// response or API credential in these records. User notes are local plaintext.
func (s *store) saveSurvey(v survey) (survey, error) {
	if s.version != exploreSchema || !hexID(v.ID, 32) || v.Seq >= maxEvents || !v.Spent.fits(taskCapacity) || v.Millis > maxExploreMS || v.Steps > maxExploreSteps {
		return survey{}, errExplore
	}
	tx, e := s.db.Begin()
	if e != nil {
		return survey{}, e
	}
	defer tx.Rollback()
	prev := v.Head
	v.Head = ""
	v.Seq++
	raw, e := json.Marshal(v)
	if e != nil || len(raw) > 64<<10 {
		return survey{}, invalid
	}
	v.Head = chain(s.project, v.ID, prev, v.Seq, raw)
	if v.Seq == 1 {
		if prev != "" {
			return survey{}, stale
		}
		_, e = tx.Exec("INSERT INTO heads VALUES(?,?,?)", v.ID, v.Seq, v.Head)
	} else {
		change, err := tx.Exec("UPDATE heads SET seq=?,hash=? WHERE run=? AND seq=? AND hash=?", v.Seq, v.Head, v.ID, v.Seq-1, prev)
		if err != nil {
			return survey{}, err
		}
		n, err := change.RowsAffected()
		if err != nil || n != 1 {
			return survey{}, stale
		}
	}
	if e != nil {
		return survey{}, e
	}
	_, e = tx.Exec("INSERT INTO events VALUES(?,?,?,?)", v.ID, v.Seq, raw, v.Head)
	if e != nil {
		return survey{}, e
	}
	return v, tx.Commit()
}
func (s *store) loadSurvey(id string) (survey, error) {
	var v survey
	if s.version != exploreSchema || !hexID(id, 32) {
		return v, errExplore
	}
	tx, e := s.db.Begin()
	if e != nil {
		return v, e
	}
	defer tx.Rollback()
	var seq int
	var head string
	if tx.QueryRow("SELECT seq,hash FROM heads WHERE run=?", id).Scan(&seq, &head) != nil || seq < 1 || seq > maxEvents {
		return v, invalid
	}
	rows, e := tx.Query("SELECT seq,body,hash FROM events WHERE run=? ORDER BY seq LIMIT ?", id, maxEvents+1)
	if e != nil {
		return v, e
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var n int
		var h string
		if rows.Scan(&n, &raw, &h) != nil || n != v.Seq+1 || len(raw) > 64<<10 || chain(s.project, id, v.Head, n, raw) != h {
			return survey{}, invalid
		}
		var next survey
		if strict(raw, &next) != nil || next.ID != id || next.Head != "" || next.Seq != n || !next.Spent.fits(taskCapacity) || next.Millis < 0 || next.Steps < 0 || next.Millis > maxExploreMS || next.Steps > maxExploreSteps || len(next.Receipts) > next.Steps {
			return survey{}, invalid
		}
		if n > 1 && (v.Root != next.Root || v.Mode != next.Mode || v.Scope != next.Scope || v.Phase == "cancelled" || v.Phase == "reported") {
			return survey{}, invalid
		}
		next.Head = h
		v = next
	}
	if rows.Err() != nil || v.Seq != seq || head != v.Head {
		return survey{}, invalid
	}
	return v, nil
}
func (s *store) freshSurvey(id, head string) (survey, error) {
	v, e := s.loadSurvey(id)
	if e != nil {
		return survey{}, e
	}
	if v.Head != head {
		return survey{}, stale
	}
	return v, nil
}
func (s *store) discover(ctx context.Context, v survey, limit int) (*repository.Scope, error) {
	dir, e := filepath.Abs(s.root.Name())
	if e != nil {
		return nil, errExplore
	}
	view, e := repository.Discover(ctx, v.Root, dir, v.ID, limit)
	if e != nil {
		return nil, e
	}
	if v.Scope != "" && view.Key != v.Scope {
		view.Close()
		return nil, errReview
	}
	return view, nil
}
func (s *store) startSurvey(ctx context.Context, root, mode, goal string) (survey, error) {
	if !plain(goal, 1024) || (mode != "manual" && mode != "trace") {
		return survey{}, errExplore
	}
	v := survey{ID: nonce(), Phase: "ready", Mode: mode, Root: root, Goal: goal}
	if mode == "trace" {
		a := inquiryAction{Name: "grep", Query: goal}
		if !a.valid() {
			return survey{}, errExplore
		}
		v.Proposed = &a
	}
	unlock, e := s.acquire()
	if e != nil {
		return survey{}, e
	}
	defer unlock()
	ctx, stop := context.WithTimeout(ctx, scanMS*time.Millisecond)
	defer stop()
	started := time.Now()
	view, e := s.discover(ctx, v, repository.MaxEntries)
	if e != nil {
		return survey{}, e
	}
	defer view.Close()
	v.Scope = view.Key
	v.Files = len(view.Items)
	v.Excluded = view.Excluded
	v.Spent.Entries = view.Entries
	v.Millis = int(time.Since(started).Milliseconds())
	if e = ctx.Err(); e != nil {
		return survey{}, e
	}
	return s.saveSurvey(v)
}
func (v survey) terminal() bool { return v.Phase == "cancelled" || v.Phase == "reported" }
func (s *store) surveyControl(v survey, op, value string) (survey, error) {
	if v.terminal() || v.Seq >= maxEvents-5 && op != "cancel" && op != "finish" {
		return survey{}, stale
	}
	switch op {
	case "cancel":
		v.Phase = "cancelled"
		v.Reason = "cancel requested; pending scans cannot commit"
	case "pause":
		if v.Phase != "ready" {
			return survey{}, stale
		}
		v.Phase = "paused"
	case "resume":
		unlock, e := s.acquire()
		if e != nil {
			return survey{}, e
		}
		defer unlock()
		if v.Phase != "paused" && v.Pending == nil {
			return survey{}, stale
		}
		v.Phase = "ready"
		if v.Pending != nil {
			v.Receipts = append(v.Receipts, stepReceipt{Token: v.Pending.Token, Key: v.Pending.Key, Result: "interrupted-reservation-retained"})
			v.Pending = nil
			v.Proposed = nil
			v.Reason = "interrupted; no automatic replay"
			if v.Mode == "trace" {
				v.Phase = "reported"
			}
		}
	case "ask":
		if v.Phase != "ready" || v.Pending != nil || !plain(value, 512) || v.Mode != "manual" || v.Steps >= maxExploreSteps {
			return survey{}, stale
		}
		v.Steps++
		v.Question = value
		v.Answer = ""
		v.Phase = "waiting"
		if v.Steps == maxExploreSteps {
			v.Phase = "reported"
			v.Reason = "question saved, no steps left"
		}
	case "answer":
		if v.Phase != "waiting" || !plain(value, 512) {
			return survey{}, stale
		}
		v.Answer = value
		v.Idle = 0
		v.Phase = "ready"
	case "revise":
		if v.Mode != "manual" || v.Pending != nil || (v.Phase != "ready" && v.Phase != "waiting") || !plain(value, 1024) || v.Steps >= maxExploreSteps {
			return survey{}, stale
		}
		v.Goal = value
		v.Idle = 0
		v.Question = ""
		v.Answer = ""
		v.Phase = "ready"
		v.Reason = "revised local goal; recheck earlier evidence"
	case "finish":
		if v.Pending != nil || v.Phase != "ready" || !plain(value, 1024) {
			return survey{}, stale
		}
		read := false
		for _, r := range v.Receipts {
			if r.Page.Evidence != nil {
				read = true
			}
		}
		if !read {
			return survey{}, errExplore
		}
		v.Notes = []string{value}
		v.Phase = "reported"
		v.Reason = "local assessment only; no execution or completeness claim"
	default:
		return survey{}, errExplore
	}
	return s.saveSurvey(v)
}
