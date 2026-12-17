//go:build linux

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

func (s *store) currentStudy(id, head string) (state, error) {
	v, e := s.get(id)
	if e != nil {
		return state{}, e
	}
	if v.Research == nil || v.Head != head || v.Cancelled {
		return state{}, stale
	}
	return v, nil
}

func packet(s *store, v state, p analyst) ([]byte, error) {
	i := v.Research
	if i == nil || !i.allowedTrial() || v.Paused || v.Cancelled || v.Phase != "investigating" || i.Pending != "" || i.Calls >= i.limit() || v.Seq >= maxEvents-8 {
		return nil, stale
	}
	files, e := i.snapshot(s.root)
	if e != nil {
		return nil, e
	}
	in, e := i.context(files)
	if e != nil {
		return nil, e
	}
	return p.prepare(in)
}

func preview(s *store, id, head string) error {
	v, e := s.currentStudy(id, head)
	if e != nil {
		return e
	}
	body, e := packet(s, v, deepSeek{})
	if e != nil {
		return e
	}
	return emit(map[string]any{"Endpoint": endpoint, "Model": flash, "Bytes": len(body), "SHA256": digest(body), "Body": string(body), "CallsRemaining": trialCalls - v.Research.Calls, "MaxOutputTokens": maxOutput, "Scope": "one public sample request; no automatic retries"})
}

// Both local rehearsals and network decisions pass the same transition and tool checks.
// Local actions cannot be injected into a public trial, even with the current head.
func researchTurn(ctx context.Context, s *store, id, head string, local *readAction, p analyst, approval string) error {
	unlock, e := s.acquire()
	if e != nil {
		return e
	}
	defer unlock()
	v, e := s.currentStudy(id, head)
	if e != nil {
		return e
	}
	i := v.Research
	if v.Paused || i.Pending != "" || v.Phase != "investigating" || i.PublicTrial != (p != nil) || i.PublicTrial == (local != nil) {
		return stale
	}
	files, e := i.snapshot(s.root)
	if e != nil {
		return e
	}
	var body []byte
	var result decision
	if i.PublicTrial {
		body, e = packet(s, v, p)
		if e != nil {
			return e
		}
		if approval != digest(body) || len(body) > maxBody {
			return errors.New("review this exact request first")
		}
	} else {
		result.Action = *local
		if !local.valid() || approval != "" {
			return errAction
		}
		body = []byte("offline")
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	req := nonce()
	v, e = s.append(id, head, event{Kind: "reserve", Research: &investigationEvent{Request: req, Hash: digest(body)}})
	if e != nil {
		return e
	}
	r := newRunner(s)
	if e = r.guard(ctx, v); e != nil {
		return e
	}
	started := time.Now()
	if i.PublicTrial {
		work, stop := context.WithTimeout(ctx, 20*time.Second)
		defer stop()
		e = r.watch(work, v, func(call context.Context) error {
			var fail error
			result, fail = p.exchange(call, body)
			if fail != nil {
				return errProvider
			}
			return call.Err()
		})
		if e != nil {
			return e
		}
	}
	if e = r.guard(ctx, v); e != nil {
		return e
	}
	f := finding{Action: result.Action, Usage: result.Usage, Millis: int(time.Since(started).Milliseconds())}
	a := f.Action
	if a.valid() && a.Name == "read_file" && a.File <= len(files) {
		f.LastLine = min(len(linesOf(files[a.File-1])), a.Start+a.Count-1)
	}
	if !v.Research.accept(f) {
		return errAction
	}
	if _, e = perform(files, a); e != nil {
		return e
	}
	if _, e = v.Research.snapshot(s.root); e != nil {
		return e
	}
	if e = r.guard(ctx, v); e != nil {
		return e
	}
	_, e = s.append(id, v.Head, event{Kind: "observation", Research: &investigationEvent{Request: req, Finding: &f}})
	return e
}

func readPrompt(n int) (string, error) {
	b, e := io.ReadAll(io.LimitReader(os.Stdin, int64(n)+1))
	if e != nil || len(b) > n || !utf8.Valid(b) {
		return "", errAction
	}
	return strings.TrimSpace(string(b)), nil
}

func researchCLI(ctx context.Context, s *store, cmd string, args []string) error {
	switch cmd {
	case "investigate", "trial":
		goal := trialGoal
		if cmd == "investigate" {
			var e error
			goal, e = readPrompt(1026)
			if e != nil {
				return e
			}
		}
		v, e := startInvestigation(s, goal, args, cmd == "trial")
		if e != nil {
			return e
		}
		return show(s, v.ID)
	case "preview":
		return preview(s, args[0], args[1])
	}
	id, head := args[0], args[1]
	var e error
	switch cmd {
	case "reply", "discard":
		unlock, err := s.acquire()
		if err != nil {
			return err
		}
		defer unlock()
		v, err := s.currentStudy(id, head)
		if err != nil {
			return err
		}
		data := &investigationEvent{Request: v.Research.Pending}
		if cmd == "reply" {
			if _, err = v.Research.snapshot(s.root); err != nil {
				return err
			}
			data.Reply, err = readPrompt(514)
			if err != nil {
				return err
			}
			cmd = "clarify"
		}
		_, e = s.append(id, head, event{Kind: cmd, Research: data})
	case "act":
		raw, err := readPrompt(4098)
		if err != nil {
			return err
		}
		a, err := decodeTool(args[2], raw)
		if err != nil {
			return err
		}
		e = researchTurn(ctx, s, id, head, &a, nil, "")
	case "send":
		stat, err := os.Stdin.Stat()
		if err != nil || stat.Mode()&os.ModeNamedPipe == 0 {
			return errors.New("send requires a private credential pipe")
		}
		key, err := readPrompt(258)
		if err != nil || !keyOK(key) {
			return errors.New("missing or invalid process credential")
		}
		e = researchTurn(ctx, s, id, head, nil, deepSeek{key: key}, args[2])
	default:
		return invalid
	}
	if e != nil {
		return e
	}
	return show(s, id)
}
