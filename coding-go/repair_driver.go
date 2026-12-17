//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"
)

type draftReview struct {
	Before, Expression, After string
}
type repairOutput struct {
	observation
	Draft *draftReview `json:",omitempty"`
}

// Bounded local rules. No model or hidden cases are used to select a rule.
func localExpression(r *repairTask) string {
	switch r.Goal {
	case "deadline":
		return "ms"
	case "frame-index":
		return "ms / 40"
	case clip:
		return "start <= t && t < end"
	case overlap:
		m := r.Baseline
		if len(r.Attempts) > 0 {
			m = r.Attempts[0].Feedback
		}
		x := m.Input
		if x[0] == x[1] || x[2] == x[3] {
			return "a < b && c < d && a < d && c < b"
		}
		return "a < d && c < b"
	}
	return ""
}

// A repair trial uses new consent. No file, local output, secret test, prior
// chat, provider text or path can enter this request.
func repairPacket(v state) ([]byte, error) {
	r := v.Repair
	if r == nil || !r.Public || !r.repairStart.valid() || v.Phase != "proposing" || v.Paused || v.Cancelled || r.Pending != "" || len(r.Attempts) >= 2 {
		return nil, stale
	}
	src := publicSample()[1]
	_, base, err := baseline(context.Background(), r.Goal, src)
	if err != nil || base != r.Baseline {
		return nil, invalid
	}
	const system = `Repair the return expression of deadline in the public Go sample. The subtitle must disappear exactly at its end in nonnegative integer milliseconds. Return only JSON {"expression":"one Go expression"}. Use only ms, decimal integers, parentheses and arithmetic. No calls, comments, assignments or extra statements. Never claim test results.`
	text := string(publicSample()[0]) + "\n" + string(src)
	if len(r.Attempts) == 1 {
		a := r.Attempts[0]
		if a.Status != "public-failure" || !publicMismatch(r.Goal, a.Feedback) {
			return nil, invalid
		}
		info, _ := json.Marshal(a.Feedback)
		text += "\nYour prior suggestion failed this public check (Input[0] is ms). Try once more.\n" + string(info)
	}
	body, err := json.Marshal(map[string]any{
		"model": flash, "max_tokens": maxOutput, "stream": false, "thinking": map[string]string{"type": "disabled"},
		"response_format": map[string]string{"type": "json_object"},
		"messages":        []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": text}},
	})
	if err != nil || len(body) > maxBody {
		return nil, invalid
	}
	return body, nil
}
func repairResponse(b []byte, only bool) (decision, error) {
	if !only {
		return decision{}, errProvider
	}
	return decodeCompletion(b, true, func(text string) (readAction, error) {
		var wire struct {
			Expression string `json:"expression"`
		}
		raw := []byte(text)
		if !uniqueObject(raw) || json.Unmarshal(raw, &wire) != nil || !plain(wire.Expression, 256) {
			return readAction{}, errScope
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || len(fields) != 1 {
			return readAction{}, errScope
		}
		return readAction{Name: "expression", Text: wire.Expression}, nil
	})
}

func activeRepair(s *store, id, head string) (state, error) {
	v, e := s.get(id)
	if e != nil {
		return state{}, e
	}
	if v.Head != head || v.Repair == nil || v.Repair.Pending != "" || v.Phase != "proposing" || v.Cancelled || v.Paused || len(v.Repair.Attempts) >= 2 {
		return state{}, stale
	}
	if _, e = observe(s.root, v); e != nil {
		return state{}, e
	}
	return v, nil
}

type repairMode struct {
	automatic            bool
	expression, approval string
	remote               *deepSeek
}

// Reserve before dispatch. A dropped or malformed response leaves an
// outstanding request, which can only be inspected or cancelled.
func repairTurn(ctx context.Context, s *store, v state, mode repairMode) (state, *draftReview, error) {
	r := v.Repair
	if r.Public != (mode.remote != nil) || r.Public && (mode.automatic || mode.expression != "") || !r.Public && (mode.approval != "" || mode.automatic == (mode.expression != "")) {
		return v, nil, stale
	}
	src, e := r.snapshot(s.root)
	if e != nil {
		return v, nil, e
	}
	pos, m, e := baseline(ctx, r.Goal, src)
	if e != nil || m != r.Baseline {
		return v, nil, stale
	}
	body := []byte("offline")
	if r.Public {
		body, e = repairPacket(v)
		if e != nil || mode.approval != digest(body) || !keyOK(mode.remote.key) {
			return v, nil, errors.New("approve this exact public request first")
		}
	}
	if e = ctx.Err(); e != nil {
		return v, nil, e
	}
	a := attempt{Request: nonce(), BodyHash: digest(body)}
	v, e = s.append(v.ID, v.Head, event{Kind: "reserve-repair", Repair: &repairEvent{Request: a.Request, Hash: a.BodyHash}})
	if e != nil {
		return v, nil, e
	}
	run := newRunner(s)
	if e = run.guard(ctx, v); e != nil {
		return v, nil, e
	}
	start := time.Now()
	expr := mode.expression
	if mode.automatic {
		expr = localExpression(r)
	}
	if r.Public {
		e = run.watch(ctx, v, func(work context.Context) error {
			d, err := mode.remote.exchangeWith(work, body, repairResponse)
			if err != nil {
				return errProvider
			}
			a.Usage = d.Usage
			expr = d.Action.Text
			return work.Err()
		})
		if e != nil {
			return v, nil, e
		}
	}
	if e = run.guard(ctx, v); e != nil {
		return v, nil, e
	}
	verdict, e := judge(ctx, r.Goal, src, expr)
	if e != nil {
		if !errors.Is(e, errScope) && !errors.Is(e, errArithmetic) {
			return v, nil, e
		}
		verdict.Status = "rejected"
		verdict.Seed = ""
		verdict.After = ""
		verdict.Feedback = mismatch{}
	}
	a.ElapsedMS = time.Since(start).Milliseconds()
	a.ExpressionHash = digest([]byte(expr))
	a.Status = verdict.Status
	a.After = verdict.After
	a.Feedback = verdict.Feedback
	data := &repairEvent{Request: a.Request, Result: &a}
	var draft *draftReview
	if a.Status == "accepted" {
		data.Seed = verdict.Seed
		data.Checked = verdict.Checked
		draft = &draftReview{string(src[pos.start:pos.end]), expr, a.After}
	}
	if _, e = r.snapshot(s.root); e != nil {
		return v, nil, e
	}
	if e = run.guard(ctx, v); e != nil {
		return v, nil, e
	}
	v, e = s.append(v.ID, v.Head, event{Kind: "grade", Repair: data})
	if e != nil {
		return v, nil, e
	}
	return v, draft, nil
}

func proposeRepair(ctx context.Context, s *store, id, head string, mode repairMode) (state, *draftReview, error) {
	unlock, e := s.acquire()
	if e != nil {
		return state{}, nil, e
	}
	defer unlock()
	for {
		v, e := activeRepair(s, id, head)
		if e != nil {
			return state{}, nil, e
		}
		v, draft, e := repairTurn(ctx, s, v, mode)
		if e != nil || !mode.automatic || v.Phase != "proposing" {
			return v, draft, e
		}
		head = v.Head
	}
}

func repairCLI(ctx context.Context, s *store, cmd string, args []string) error {
	switch cmd {
	case "repair", "repair-trial":
		public := cmd == "repair-trial"
		if public {
			args = []string{"deadline", ""}
		}
		v, e := beginRepair(ctx, s, args[0], args[1], public)
		if e != nil {
			return e
		}
		return show(s, v.ID)
	}
	id, head := args[0], args[1]
	mode := repairMode{}
	switch cmd {
	case "unpause-repair":
		_, e := s.append(id, head, event{Kind: cmd, Repair: &repairEvent{}})
		if e != nil {
			return e
		}
		return show(s, id)
	case "repair-preview":
		v, e := activeRepair(s, id, head)
		if e != nil {
			return e
		}
		body, e := repairPacket(v)
		if e != nil {
			return e
		}
		return emit(map[string]any{"Body": string(body), "SHA256": digest(body), "Bytes": len(body), "Model": flash, "Endpoint": endpoint, "CallsRemaining": 2 - len(v.Repair.Attempts), "MaxOutputTokens": maxOutput})
	case "repair-send":
		stat, err := os.Stdin.Stat()
		if err != nil || stat.Mode()&os.ModeNamedPipe == 0 {
			return errors.New("use a private credential pipe")
		}
		key, e := readPrompt(258)
		if e != nil || !keyOK(key) {
			return errProvider
		}
		mode.remote = &deepSeek{key: key}
		mode.approval = args[2]
	case "approve", "submit":
		expr, e := readPrompt(258)
		if e != nil || !plain(expr, 256) {
			return errScope
		}
		if cmd == "approve" {
			if e = newRunner(s).runWith(ctx, id, head, false, expr); e != nil {
				return e
			}
			return show(s, id)
		}
		mode.expression = expr
	case "solve":
		mode.automatic = true
	default:
		return invalid
	}
	v, draft, e := proposeRepair(ctx, s, id, head, mode)
	if e != nil {
		return e
	}
	o, e := observe(s.root, v)
	if e != nil {
		return e
	}
	redact(&o.Task)
	if e = emit(repairOutput{o, draft}); e != nil {
		return e
	}
	if v.Phase == "stopped" {
		return errors.New("repair rejected; no candidate written")
	}
	return nil
}
