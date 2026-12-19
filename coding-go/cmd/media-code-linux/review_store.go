//go:build linux

package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var errReviewState = errors.New("review state unavailable, changed or interrupted. Inspect the saved task before proceeding")

type reviewSeed struct {
	Protocol, Nonce string
	Scope           reviewScope
}
type reviewTask struct {
	Legacy                                    bool
	Queries                                   []string
	Correction                                string
	ID, Head, Mode, Question, Answer, Pending string
	Sequence                                  int
	Scope                                     reviewScope
	Progress                                  reviewProgress
	Account                                   allowance
}
type reviewEvent struct {
	Prev, Kind, Text, BodyHash string
	Bytes                      int
	Calls                      []reviewCall
	Usage                      receipt
}
type reviewEntry struct {
	Event reviewEvent
	After string
}

func taskFromSeed(seed reviewSeed) (*reviewTask, error) {
	if (seed.Protocol != reviewProtocol && seed.Protocol != priorReviewProtocol) || !hexID(seed.Nonce, 32) || !seed.Scope.valid() {
		return nil, errReviewState
	}
	h := digest([]byte(encodeAgent(seed)))
	return &reviewTask{Legacy: seed.Protocol == priorReviewProtocol, ID: h[:32], Head: h, Scope: seed.Scope, Progress: reviewProgress{Status: "ready"}, Account: allowance{Limit: limits{agentTurns, agentTurns * maxBody, agentTurns * maxOutput}}}, nil
}

func (t *reviewTask) decide(calls []reviewCall) {
	p := &t.Progress
	p.Status = "running"
	if len(calls) == 1 && calls[0].Name == "ask_user" && t.Question != "" {
		calls = nil
	}
	// A read that cannot fit even the closing packet must not silently
	// displace earlier evidence. Keep its work charge and reject the batch.
	before := *p
	before.seen = map[string]bool{}
	for k, v := range p.seen {
		before.seen[k] = v
	}
	p.apply(t.Scope, calls)
	if !t.Legacy {
		t.Correction = ""
		for i, c := range calls {
			x, err := parseReviewAction(c, t.Scope)
			if p.Refused > before.Refused {
				if err != nil && c.Name == "read_file" {
					t.Correction = fmt.Sprintf("Call %d: invalid read. Check file ID, start and count (1-24). No part of this batch was adopted.", i+1)
					break
				}
				if err == nil && before.seen[x.key] {
					t.Correction = fmt.Sprintf("Call %d repeats an earlier successful action. Remove it before retrying the other calls.", i+1)
					break
				}
			}
		}
	}
	if p.Status == "ask_user" {
		t.Question = p.Text
	}
	if p.Status == "running" && len(p.Reads) > len(before.Reads) {
		probe := *t
		probe.Progress.Turns = agentTurns - 1
		if _, e := reviewPacket(&probe); e != nil {
			before.Actions = p.Actions
			before.Scanned = p.Scanned
			before.Turns = p.Turns
			before.refuse("The combined evidence exceeds the final answer budget. Read fewer lines or finish now.")
			if before.Idle >= 3 {
				before.Status = "no-progress"
			}
			*p = before
		}
	}
	if !t.Legacy && p.Refused == before.Refused {
		for _, c := range calls {
			if c.Name == "grep" || c.Name == "find_symbol" || c.Name == "glob" {
				x, _ := parseReviewAction(c, t.Scope)
				t.Queries = append(t.Queries, fmt.Sprintf("%s %q offset %d", x.Name, x.Query, x.offset))
			}
		}
	}
}

func (t *reviewTask) reduce(e reviewEvent) error {
	if e.Prev != t.Head || t.Sequence >= 24 || len(e.Calls) > reviewBatch {
		return errReviewState
	}
	p := &t.Progress
	ready := p.Status == "ready" || p.Status == "running"
	if e.Kind != "reserve" && (e.BodyHash != "" || e.Bytes != 0) || e.Kind != "settle" && e.Kind != "discard" && e.Usage != (receipt{}) ||
		e.Kind != "settle" && e.Kind != "offline" && len(e.Calls) != 0 || e.Kind != "answer" && e.Text != "" {
		return errReviewState
	}
	switch e.Kind {
	case "cancel":
		if !ready && p.Status != "pending" && p.Status != "ask_user" {
			return errReviewState
		}
		p.Status = "cancelled"
	case "answer":
		if p.Status != "ask_user" || t.Answer != "" || !cleanReviewText(e.Text, 720) {
			return errReviewState
		}
		t.Answer = e.Text
		p.Text = ""
		p.Plan = ""
		p.Status = "ready"
	case "offline":
		if !ready || t.Mode == "live" || len(e.Calls) == 0 {
			return errReviewState
		}
		t.Mode = "offline"
		t.decide(e.Calls)
	case "reserve":
		if !ready || t.Mode == "offline" || t.Pending != "" {
			return errReviewState
		}
		body, err := reviewPacket(t)
		if err != nil || len(body) != e.Bytes || digest(body) != e.BodyHash {
			return errReviewState
		}
		id := digest([]byte(t.Head + e.BodyHash))[:32]
		if t.Account.hold(charge{Task: t.ID, Request: id, Kind: "investigate", BodyHash: e.BodyHash, Bytes: e.Bytes}) != nil {
			return errReviewState
		}
		t.Mode = "live"
		t.Pending = id
		p.Status = "pending"
	case "settle", "discard":
		if p.Status != "pending" || t.Pending == "" || t.Account.record(t.Pending, e.Usage) != nil {
			return errReviewState
		}
		t.Pending = ""
		if e.Kind == "discard" {
			p.Status = "not-adopted"
		} else {
			t.decide(e.Calls)
		}
	default:
		return errReviewState
	}
	t.Sequence++
	t.Head = digest([]byte(encodeAgent([]any{e, t.Progress, t.Account, t.Question, t.Answer})))
	return nil
}
func reviewDir(id string) string { return "review-" + id }
func entryFile(id string, n int) string {
	return filepath.Join(reviewDir(id), fmt.Sprintf("%02d.json", n))
}
func writeReviewFile(name string, value any) error {
	raw := []byte(encodeAgent(value) + "\n")
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errReviewState
	}
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); e != nil || err != nil {
		return errReviewState
	}
	return nil
}
func readReviewFile(name string, limit int64, target any) error {
	info, e := os.Lstat(name)
	if e != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return errReviewState
	}
	f, e := os.Open(name)
	if e != nil {
		return errReviewState
	}
	defer f.Close()
	same, e := f.Stat()
	if e != nil || !same.Mode().IsRegular() || !os.SameFile(info, same) {
		return errReviewState
	}
	data, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(data)) > limit || json.Unmarshal(data, target) != nil || string(data) != encodeAgent(target)+"\n" {
		return errReviewState
	}
	return nil
}
func createReview(s reviewScope) (*reviewTask, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, errReviewState
	}
	seed := reviewSeed{reviewProtocol, hex.EncodeToString(b[:]), s}
	t, e := taskFromSeed(seed)
	if e != nil || os.Mkdir(reviewDir(t.ID), 0700) != nil || writeReviewFile(entryFile(t.ID, 0), seed) != nil {
		return nil, errReviewState
	}
	return t, nil
}
func validReviewDir(id string) bool {
	if !hexID(id, 32) {
		return false
	}
	info, e := os.Lstat(reviewDir(id))
	return e == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}
func loadReview(id string) (*reviewTask, error) {
	if !validReviewDir(id) {
		return nil, errReviewState
	}
	f, err := os.Open(reviewDir(id))
	if err != nil {
		return nil, errReviewState
	}
	names, err := f.Readdirnames(26)
	f.Close()
	if (err != nil && err != io.EOF) || len(names) == 0 || len(names) > 25 {
		return nil, errReviewState
	}
	var seed reviewSeed
	if readReviewFile(entryFile(id, 0), 4<<20, &seed) != nil {
		return nil, errReviewState
	}
	t, e := taskFromSeed(seed)
	if e != nil || t.ID != id {
		return nil, errReviewState
	}
	for i := 1; i < len(names); i++ {
		var a reviewEntry
		if readReviewFile(entryFile(id, i), 128<<10, &a) != nil || t.reduce(a.Event) != nil || t.Head != a.After {
			return nil, errReviewState
		}
	}
	return t, nil
}

// Competing processes must claim the same next sequence number exclusively.
// No write replaces a receipt. A partial file blocks replay and dispatch.
func recordReview(t *reviewTask, event reviewEvent) error {
	if !validReviewDir(t.ID) {
		return errReviewState
	}
	event.Prev = t.Head
	if err := t.reduce(event); err != nil {
		return err
	}
	return writeReviewFile(entryFile(t.ID, t.Sequence), reviewEntry{event, t.Head})
}

func checkStateLocation(root string) error {
	wd, e := os.Getwd()
	if e != nil {
		return errReviewState
	}
	abs, e := filepath.Abs(root)
	if e != nil {
		return errReviewState
	}
	abs, e = filepath.EvalSymlinks(abs)
	if e != nil {
		return errReviewState
	}
	wd, e = filepath.EvalSymlinks(wd)
	if e != nil {
		return errReviewState
	}
	rel, e := filepath.Rel(abs, wd)
	if e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errReviewState
	}
	return nil
}
