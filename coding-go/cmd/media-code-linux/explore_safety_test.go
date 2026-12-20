//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The outer array quotes and brackets take four bytes. Measure the
// serialized size, not just the input string.
func TestOfflineResultThreshold(t *testing.T) {
	for _, size := range []int{4095, 4096, 4097} {
		s := env(t)
		must(t, s.root.WriteFile("long.go", []byte(strings.Repeat("x", size-4)), 0600))
		v, e := startInvestigation(s, "check", []string{"long.go"}, false)
		must(t, e)
		e = researchTurn(bg, s, v.ID, v.Head, &readAction{Name: "read_file", File: 1, Start: 1, Count: 1}, nil, "")
		after := current(t, s, v.ID)
		expect(t, (e == nil) == (size <= 4096) && after.Research.Pending == "")
		expect(t, (after.Head == v.Head) == (size > 4096))
	}
}
func TestCancelBetweenLocalEvents(t *testing.T) {
	s := env(t)
	v := localFiles(t, s, 1)
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	s.beforeCommit = func(kind string) {
		if kind == "reserve" {
			cancel()
		}
	}
	e := researchTurn(ctx, s, v.ID, v.Head, &readAction{Name: "list_files"}, nil, "")
	expect(t, e != nil && ctx.Err() != nil)
	peer, e := openStore(s.root, true)
	must(t, e)
	defer peer.close()
	expect(t, current(t, peer, v.ID).Head == v.Head)
}
func TestClarificationRefusals(t *testing.T) {
	for _, name := range []string{"empty", "changed", "answered", "paused", "valid", "key-pipe"} {
		t.Run(name, func(t *testing.T) {
			s := env(t)
			v := localFiles(t, s, 1)
			must(t, researchTurn(bg, s, v.ID, v.Head, &readAction{Name: "ask_user", Text: "Which units?"}, nil, ""))
			v = current(t, s, v.ID)
			r, w, e := os.Pipe()
			must(t, e)
			defer r.Close()
			defer w.Close()
			old := os.Stdin
			os.Stdin = r
			defer func() { os.Stdin = old }()
			if name == "key-pipe" {
				ctx, cancel := context.WithTimeout(bg, 150*time.Millisecond)
				defer cancel()
				_, e = privateProvider(ctx)
				expect(t, e != nil && ctx.Err() == context.DeadlineExceeded)
				return
			}
			if name != "empty" {
				_, e = w.WriteString("milliseconds")
				must(t, e)
			}
			must(t, w.Close())
			switch name {
			case "paused":
				control(t, s, v, "pause")
			case "answered":
				_, e = s.append(v.ID, v.Head, event{Kind: "clarify", Research: &investigationEvent{Reply: "seconds"}})
				must(t, e)
			case "changed":
				must(t, s.root.WriteFile("local0.go", []byte("package other"), 0600))
			}
			before := current(t, s, v.ID)
			e = researchCLI(bg, s, "reply", []string{v.ID, v.Head})
			after := current(t, s, v.ID)
			if name == "valid" {
				must(t, e)
				expect(t, after.Research.History[0].Answer == "milliseconds" && after.Seq == before.Seq+1)
			} else {
				expect(t, e != nil && before.Head == after.Head)
			}
		})
	}
}

func TestUnmatchedLedgerStopsDispatch(t *testing.T) {
	s := env(t)
	v, _ := pair(t, s, testBudget(t, s))
	// Both chains replay independently but the task hold has no batch hold.
	req := nonce()
	v, e := s.append(v.ID, v.Head, event{Kind: "reserve", Research: &investigationEvent{Request: req, Hash: digest([]byte("example"))}})
	must(t, e)
	v, e = s.append(v.ID, v.Head, event{Kind: "discard", Research: &investigationEvent{Request: req}})
	must(t, e)
	_, _, e = s.accounting(v)
	expect(t, errors.Is(e, errAssociation))
	_, _, e = s.reserveModel(v, []byte("next"))
	expect(t, errors.Is(e, errAssociation))
	expect(t, current(t, s, v.ID).Head == v.Head && len(current(t, s, v.BatchID).Budget.Requests) == 0)
}

func TestSeparateSourceRoots(t *testing.T) {
	s := surveyStore(t)
	left, right := scopeFiles(t), scopeFiles(t)
	secret := "test-marker-only-in-second-root"
	must(t, os.WriteFile(filepath.Join(right, "entry.go"), []byte(secret), 0600))
	a, e := s.startSurvey(bg, left, "manual", "left")
	must(t, e)
	b, e := s.startSurvey(bg, right, "manual", "right")
	must(t, e)
	b, q, e := s.surveyStep(bg, b.ID, b.Head, nonce(), inquiryAction{Name: "list"}, false)
	must(t, e)
	a, _, e = s.surveyStep(bg, a.ID, a.Head, nonce(), inquiryAction{Name: "read", File: q.Items[0].File, Start: 1, Count: 1}, false)
	expect(t, e != nil)
	a, p, e := s.surveyStep(bg, a.ID, a.Head, nonce(), inquiryAction{Name: "grep", Query: secret}, false)
	must(t, e)
	expect(t, p.Returned == 0 && a.ID != b.ID)
	raw, e := json.Marshal(a.status())
	must(t, e)
	db, e := s.root.ReadFile(dbName)
	must(t, e)
	expect(t, !strings.Contains(string(raw)+string(db), secret))
	// Metadata remains available without any source tree. Review must fail closed.
	must(t, os.Rename(left, left+"-moved"))
	defer os.Rename(left+"-moved", left)
	_, e = s.freshSurvey(a.ID, a.Head)
	must(t, e)
	_, e = s.inspectSurvey(bg, a)
	expect(t, e != nil)
}
func TestReadOnlyAndFutureSchema(t *testing.T) {
	s := surveyStore(t)
	v, e := s.startSurvey(bg, scopeFiles(t), "manual", "check")
	must(t, e)
	ro, e := openVersion(s.root, false, true)
	must(t, e)
	_, e = ro.surveyControl(v, "cancel", "")
	expect(t, e != nil)
	ro.close()
	_, e = s.freshSurvey(v.ID, v.Head)
	must(t, e)
	_, e = s.db.Exec("UPDATE meta SET version=99")
	must(t, e)
	_, e = openStore(s.root, true)
	expect(t, e != nil)
	_, e = openVersion(s.root, true, true)
	expect(t, e != nil)
}
