//go:build linux

package main

import (
	"context"
	"os"
	"strings"
	"syscall"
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

func packet(s *store, v state, p liveProvider) ([]byte, error) {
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
	return previewCall(s, v, body, trialCalls-v.Research.Calls)
}

// Both local rehearsals and network decisions pass the same transition and tool checks.
// Local actions cannot be injected into a public trial, even with the current head.
func researchTurn(ctx context.Context, s *store, id, head string, local *readAction, p liveProvider, approval string) error {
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
	var result decision
	started := time.Now()
	if i.PublicTrial {
		v, result, e = modelTurn(ctx, s, v, p, approval)
		if e != nil {
			return e
		}
	} else {
		result.Action = *local
		if !local.valid() || approval != "" {
			return errAction
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// A local rejection has no remote side effect. Prepare both events
		// without touching the chain, then commit them together.
		if i.Tools+i.cost(*local) > toolLimit || i.Calls >= i.limit() || v.Seq >= maxEvents-8 {
			return errAction
		}
		f := finding{Action: *local}
		if _, e = i.evaluate(files, &f); e != nil {
			return e
		}
		if _, e = i.snapshot(s.root); e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		request := nonce()
		reserved, err := s.appendTx(tx, id, head, event{Kind: "reserve", Research: &investigationEvent{Request: request, Hash: digest([]byte("offline"))}})
		if err != nil {
			return err
		}
		if _, err = s.appendTx(tx, id, reserved.Head, event{Kind: "observation", Research: &investigationEvent{Request: request, Finding: &f}}); err != nil {
			return err
		}
		return tx.Commit()
	}
	req := v.Research.Pending
	r := newRunner(s)
	if e = r.guard(ctx, v); e != nil {
		return e
	}
	f := finding{Action: result.Action, Usage: result.Usage, Millis: int(time.Since(started).Milliseconds())}
	if _, e = v.Research.evaluate(files, &f); e != nil {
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

// The CLI owns stdin. Poll for data or EOF so a stalled pipe cannot
// outlive the command deadline or leave a goroutine reading a later reply.
func readPrompt(ctx context.Context, n int) (string, error) {
	fd := int(os.Stdin.Fd())
	const width = 32 << (^uint(0) >> 63)
	if fd < 0 || fd >= len(syscall.FdSet{}.Bits)*width {
		return "", errAction
	}
	buf := make([]byte, n+1)
	used := 0
	for used <= n {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		var set syscall.FdSet
		set.Bits[fd/width] |= 1 << uint(fd%width)
		ready, e := syscall.Select(fd+1, &set, nil, nil, &syscall.Timeval{Usec: 50000})
		if e == syscall.EINTR {
			continue
		}
		if e != nil {
			return "", errAction
		}
		if ready == 0 {
			continue
		}
		k, e := syscall.Read(fd, buf[used:])
		if e == syscall.EINTR || e == syscall.EAGAIN {
			continue
		}
		if e != nil {
			return "", errAction
		}
		if k == 0 {
			if !utf8.Valid(buf[:used]) {
				return "", errAction
			}
			return strings.TrimSpace(string(buf[:used])), ctx.Err()
		}
		used += k
	}
	return "", errAction
}

func researchCLI(ctx context.Context, s *store, cmd string, args []string) error {
	switch cmd {
	case "investigate", "trial":
		goal := trialGoal
		if cmd == "investigate" {
			var e error
			goal, e = readPrompt(ctx, 1026)
			if e != nil {
				return e
			}
		}
		batch := ""
		if cmd == "trial" && len(args) == 1 {
			batch = args[0]
			args = nil
		}
		v, e := startStudy(s, goal, args, cmd == "trial", batch)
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
		var reply string
		if cmd == "reply" {
			prior, err := s.currentStudy(id, head)
			if err != nil {
				return err
			}
			if prior.Paused || prior.Phase != "clarifying" {
				return stale
			}
			reply, err = readPrompt(ctx, 514)
			if err != nil {
				return err
			}
		}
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
			if v.Phase != "clarifying" || v.Paused {
				return stale
			}
			if err = ctx.Err(); err != nil {
				return err
			}
			data.Reply = reply
			cmd = "clarify"
		}
		_, e = s.append(id, head, event{Kind: cmd, Research: data})
	case "act":
		raw, err := readPrompt(ctx, 4098)
		if err != nil {
			return err
		}
		a, err := decodeTool(args[2], raw)
		if err != nil {
			return err
		}
		e = researchTurn(ctx, s, id, head, &a, nil, "")
	case "send":
		p, err := privateProvider(ctx)
		if err != nil {
			return err
		}
		e = researchTurn(ctx, s, id, head, nil, p, args[2])
	default:
		return invalid
	}
	if e != nil {
		return e
	}
	return show(s, id)
}
