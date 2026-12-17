//go:build linux

package main

import (
	"context"
	"encoding/json"
	"media-agent/coding/internal/repository"
	"strings"
	"time"
)

func keyFor(v any) string { raw, _ := json.Marshal(v); return digest(raw) }
func (v survey) continuation(a inquiryAction) (position, string, error) {
	cursor := a.Cursor
	a.Cursor = ""
	key := keyFor(a)
	if cursor == "" {
		return position{}, key, nil
	}
	for _, r := range v.Receipts {
		if r.Cursor == cursor && r.Page.Next != nil && r.QueryKey == key {
			return *r.Page.Next, key, nil
		}
	}
	return position{}, "", errExplore
}

// The local trace policy is intentionally small. First locate the literal,
// then read the hit and follow nearby call names. Never claim a call resolves
// uniquely, even if only one declaration is visible.
func proposeTrace(v *survey, a inquiryAction, p sourcePage, cursor string) *inquiryAction {
	seen := func(next inquiryAction) bool {
		for _, r := range v.Receipts {
			if keyFor(next) == r.Key {
				return true
			}
		}
		for _, prior := range v.Queue {
			if next == prior {
				return true
			}
		}
		return false
	}
	push := func(next inquiryAction) {
		if len(v.Queue) < 12 && !seen(next) {
			v.Queue = append(v.Queue, next)
		}
	}
	if p.Evidence != nil {
		for _, name := range p.Calls {
			push(inquiryAction{Name: "symbol", Query: name})
		}
	} else if a.Name == "grep" || a.Name == "symbol" {
		// Preserve alternate declarations instead of silently picking the first one.
		later := v.Queue
		v.Queue = nil
		for _, hit := range p.Items {
			if strings.HasSuffix(hit.Path, "_test.go") {
				continue
			}
			push(inquiryAction{Name: "read", File: hit.File, Start: max(1, hit.Line-5), Count: 24, Focus: hit.Line})
		}
		if len(p.Items) == 0 && cursor != "" {
			a.Cursor = cursor
			push(a)
		}
		for _, item := range later {
			push(item)
		}
	}
	if len(v.Queue) == 0 {
		return nil
	}
	next := v.Queue[0]
	v.Queue = v.Queue[1:]
	return &next
}

func (s *store) surveyStep(ctx context.Context, id, head, token string, a inquiryAction, auto bool) (survey, sourcePage, error) {
	var empty sourcePage
	if !hexID(token, 32) || !a.valid() {
		return survey{}, empty, errExplore
	}
	unlock, e := s.acquire()
	if e != nil {
		return survey{}, empty, e
	}
	defer unlock()
	v, e := s.loadSurvey(id)
	if e != nil {
		return v, empty, e
	}
	key := keyFor(a)
	for _, r := range v.Receipts {
		if r.Token == token {
			if r.Key != key {
				return v, empty, errExplore
			}
			return v, sourcePage{pageInfo: r.Page}, nil
		}
	}
	if v.Head != head || v.Phase != "ready" || v.Pending != nil || v.Seq >= maxEvents-8 || v.Steps >= maxExploreSteps || auto != (v.Mode == "trace") || auto && (v.Proposed == nil || *v.Proposed != a) {
		return v, empty, stale
	}
	pos, query, e := v.continuation(a)
	if e != nil {
		return v, empty, e
	}
	before := v.Spent
	limit := scanCost{min(scanFiles, taskCapacity.Files-before.Files), min(scanBytes, taskCapacity.Bytes-before.Bytes), min(repository.MaxEntries, taskCapacity.Entries-before.Entries)}
	if a.Name == "read" {
		limit.Files = min(1, limit.Files)
		limit.Bytes = min(maxBytes, limit.Bytes)
	}
	if a.Name == "list" || a.Name == "glob" {
		limit.Files = 0
		limit.Bytes = 0
	}
	if v.Millis+scanMS > maxExploreMS || limit.Entries < 1 || limit.Files == 0 && a.Name != "list" && a.Name != "glob" {
		v.Phase = "reported"
		v.Reason = "resource limit; coverage incomplete"
		v, e = s.saveSurvey(v)
		return v, empty, e
	}
	if e = ctx.Err(); e != nil {
		return v, empty, e
	}
	v.Steps++
	v.Millis += scanMS
	v.Pending = &pendingScan{token, key, limit}
	v.Spent = scanCost{before.Files + limit.Files, before.Bytes + limit.Bytes, before.Entries + limit.Entries}
	v, e = s.saveSurvey(v)
	if e != nil {
		return survey{}, empty, e
	}
	// A crash from here until the observation leaves a visible reservation.
	started := time.Now()
	ctx, stop := context.WithTimeout(ctx, scanMS*time.Millisecond)
	defer stop()
	guard := func() error {
		if e := ctx.Err(); e != nil {
			return e
		}
		var revision string
		if s.db.QueryRowContext(ctx, "SELECT hash FROM heads WHERE run=?", id).Scan(&revision) != nil || revision != v.Head {
			return stale
		}
		return nil
	}
	if e = guard(); e != nil {
		return v, empty, e
	}
	scope, e := s.discover(ctx, v, limit.Entries)
	if e != nil {
		v.Pending = nil
		v.Proposed = nil
		v.Phase = "reported"
		v.Reason = "source view unavailable or limit reached; coverage incomplete"
		v.Receipts = append(v.Receipts, stepReceipt{Token: token, Key: key, Result: "unavailable"})
		saved, err := s.saveSurvey(v)
		if err != nil {
			return survey{}, empty, err
		}
		return saved, empty, e
	}
	defer scope.Close()
	p, scanErr := scanSource(ctx, scope, a, pos, limit, guard)
	if e = guard(); e != nil {
		return v, empty, e
	}
	if scanErr != nil {
		p = sourcePage{pageInfo: pageInfo{Scanned: p.Scanned, Reason: "unavailable"}}
	}
	p.Scanned.Entries = scope.Entries
	if !p.Scanned.fits(limit) {
		return v, empty, invalid
	}
	v.Spent = scanCost{before.Files + p.Scanned.Files, before.Bytes + p.Scanned.Bytes, before.Entries + p.Scanned.Entries}
	v.Millis += min(scanMS, int(time.Since(started).Milliseconds())) - scanMS
	v.Pending = nil
	receipt := stepReceipt{Token: token, Key: key, Result: "observed", Page: p.pageInfo, QueryKey: query}
	if p.Next != nil {
		receipt.Cursor = digest([]byte(v.ID + v.Scope + key + keyFor(p.Next)))[:32]
	}
	if scanErr != nil {
		receipt.Result = "rejected"
	}
	progress := p.Returned != 0 || p.Next != nil
	for _, r := range v.Receipts {
		if r.Key == key {
			progress = false
		}
	}
	if progress {
		v.Idle = 0
	} else {
		v.Idle++
	}
	v.Reason = ""
	if v.Idle >= 2 {
		v.Reason = "no new evidence; change strategy"
	}
	v.Receipts = append(v.Receipts, receipt)
	if auto {
		v.Proposed = proposeTrace(&v, a, p, receipt.Cursor)
		if v.Proposed == nil {
			v.Phase = "reported"
			v.Reason = "literal trace ended; review candidates, scope and missing evidence"
		}
	}
	if v.Idle >= 3 || v.Steps >= maxExploreSteps || v.Seq >= maxEvents-9 {
		v.Phase = "reported"
		v.Reason = "step or progress limit; coverage incomplete"
		v.Proposed = nil
	}
	next, err := s.saveSurvey(v)
	if err != nil {
		return survey{}, empty, err
	}
	return next, p, scanErr
}

func (s *store) trace(ctx context.Context, v survey) (survey, error) {
	if v.Mode != "trace" || v.Phase != "ready" || v.Pending != nil {
		return v, stale
	}
	for v.Proposed != nil && !v.terminal() {
		if e := ctx.Err(); e != nil {
			return v, e
		}
		var err error
		v, _, err = s.surveyStep(ctx, v.ID, v.Head, nonce(), *v.Proposed, true)
		if err != nil {
			return v, err
		}
	}
	if !v.terminal() {
		return v, errExplore
	}
	return v, nil
}
