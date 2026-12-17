//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const reviewHelp = `repo start ROOT COMMIT one|cross FILE.go ...  (question on stdin)
repo preview|status|replay ID
repo step|answer|cancel ID HEAD
repo run ID GRANT  (one approved session only)`

type reviewExcerpt struct {
	Path            string
	Line            int
	Source          string
	DeclarationOnly bool
}

func citationExcerpts(t *reviewTask) []reviewExcerpt {
	var list []reviewExcerpt
	for _, ref := range t.Progress.References {
		file := t.Scope.Source.Files[ref.File-1]
		line := strings.TrimSpace(linesOf([]byte(file.Code))[ref.Line-1])
		list = append(list, reviewExcerpt{file.Name, ref.Line, line, strings.HasPrefix(line, "func ") && strings.HasSuffix(line, "{")})
	}
	return list
}
func reviewSummary(t *reviewTask) map[string]any {
	return map[string]any{"CitationExcerpts": citationExcerpts(t), "Correction": t.Correction, "ID": t.ID, "Head": t.Head, "Mode": t.Mode, "Commit": t.Scope.Commit, "Goal": t.Scope.Source.Goal, "Progress": t.Progress, "Requests": len(t.Account.Requests), "KnownInput": t.Account.KnownInput, "KnownOutput": t.Account.KnownOutput, "Unknown": t.Account.Unknown, "BodyBytes": t.Account.BodyBytes, "Remaining": t.Account.Left(), "BehaviorVerified": false}
}

func reviewPreview(t *reviewTask) (map[string]any, error) {
	if t.Legacy || t.Progress.Status != "ready" || t.Mode == "offline" {
		return nil, errReviewState
	}
	body, err := reviewPacket(t)
	if err != nil {
		return nil, err
	}
	if !t.Account.permits(len(body)) {
		return nil, errBudget
	}
	return map[string]any{"Task": reviewSummary(t), "Grant": reviewGrant(t), "Protocol": reviewProtocol, "Endpoint": endpoint, "Model": flash,
		"PermittedSource": t.Scope, "Clarification": t.Answer, "Question": t.Question,
		"NextRequest": json.RawMessage(body), "ClosingInstruction": reviewFinal + reviewGuidance,
		"MaxActionsPerTurn": reviewBatch, "MaxReadActions": reviewTools, "MaxScanBytes": reviewScan, "MaxBody": maxBody, "MaxOutput": maxOutput,
		"Notice": "This session may send the entire selected source, paths, goal, clarification and task observations. Limits apply to this task only."}, nil
}
func readReviewInput(in io.Reader, n int) (string, error) {
	b, e := io.ReadAll(io.LimitReader(in, int64(n+3)))
	s := strings.TrimSpace(string(b))
	if e != nil || len(b) > n+2 || !cleanReviewText(s, n) {
		return "", errAction
	}
	return s, nil
}

func runReview(ctx context.Context, t *reviewTask, client deepSeek, log io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	for t.Progress.Status == "ready" || t.Progress.Status == "running" {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		body, err := reviewPacket(t)
		if err != nil || !t.Account.permits(len(body)) || strings.Contains(string(body), client.key) {
			return errReviewState
		}
		if err = recordReview(t, reviewEvent{Kind: "reserve", BodyHash: digest(body), Bytes: len(body)}); err != nil {
			return err
		}
		fmt.Fprintf(log, "Reserved request %d/%d (%d bytes).\n", len(t.Account.Requests), agentTurns, len(body))
		// A competing cancellation can claim the next event. Never send again
		// after a missing, changed or already superseded reservation.
		var saved reviewEntry
		if readReviewFile(entryFile(t.ID, t.Sequence), 128<<10, &saved) != nil || saved.After != t.Head {
			return errReviewState
		}
		if _, e := os.Lstat(entryFile(t.ID, t.Sequence+1)); !os.IsNotExist(e) || ctx.Err() != nil {
			return errReviewState
		}
		turn, stop := context.WithTimeout(ctx, 20*time.Second)
		calls, used, e := reviewExchange(turn, client, body)
		expired := turn.Err()
		stop()
		if !used.valid() {
			return errProvider
		}
		if e != nil || expired != nil || ctx.Err() != nil {
			if recordReview(t, reviewEvent{Kind: "discard", Usage: used}) != nil {
				return errReviewState
			}
			return errProvider
		}
		if recordReview(t, reviewEvent{Kind: "settle", Usage: used, Calls: calls}) != nil {
			return errReviewState
		}
		fmt.Fprintf(log, "Turn %d, %d input and %d output tokens, %d reads, %d refused batches, %s.\n", t.Progress.Turns, used.InputTokens, used.OutputTokens, len(t.Progress.Reads), t.Progress.Refused, t.Progress.Status)
	}
	switch t.Progress.Status {
	case "finish", "ask_user", "report_insufficient":
		return nil
	}
	return errors.New("review stopped without a report. Check status and usage")
}

func reviewCLI(ctx context.Context, args []string, in io.Reader, out, log io.Writer, connect getAgentClient) error {
	emit := func(x any) error { return json.NewEncoder(out).Encode(x) }
	if len(args) >= 5 && args[0] == "start" {
		minFiles := 1
		if args[3] == "cross" {
			minFiles = 2
		} else if args[3] != "one" {
			return errAction
		}
		if err := checkStateLocation(args[1]); err != nil {
			return err
		}
		goal, e := readReviewInput(in, 1024)
		if e != nil {
			return e
		}
		s, e := snapshotReview(ctx, args[1], args[2], goal, minFiles, args[4:])
		if e != nil {
			return e
		}
		task, e := createReview(s)
		if e != nil {
			return e
		}
		return emit(reviewSummary(task))
	}
	if len(args) < 2 || len(args) > 3 {
		return errors.New(reviewHelp)
	}
	t, err := loadReview(args[1])
	if err != nil {
		return err
	}
	if len(args) == 2 {
		switch args[0] {
		case "preview":
			p, e := reviewPreview(t)
			if e != nil {
				return e
			}
			return emit(p)
		case "status", "replay":
			return emit(map[string]any{"Result": reviewSummary(t), "NetworkRequests": 0})
		}
		return errors.New(reviewHelp)
	}
	if t.Legacy {
		return errReviewState
	}
	if args[0] == "run" {
		if connect == nil || args[2] != reviewGrant(t) || ctx.Err() != nil {
			return errReviewState
		}
		if _, e := reviewPreview(t); e != nil {
			return e
		}
		client, e := connect()
		if e != nil || !keyOK(client.key) {
			return errors.New("no valid private credential")
		}
		current, e := loadReview(t.ID)
		if e != nil || current.Head != t.Head || ctx.Err() != nil {
			return errReviewState
		}
		err = runReview(ctx, current, client, log)
		result, e := loadReview(t.ID)
		if e != nil {
			return e
		}
		if e = emit(reviewSummary(result)); e != nil {
			return e
		}
		return err
	}
	if args[2] != t.Head {
		return errReviewState
	}
	var ev reviewEvent
	switch args[0] {
	case "cancel":
		ev.Kind = "cancel"
	case "answer":
		ev.Kind = "answer"
		ev.Text, err = readReviewInput(in, 720)
	case "step":
		ev.Kind = "offline"
		var line string
		line, err = readReviewInput(in, 16384)
		var packet struct {
			Calls []struct {
				ID, Name  string
				Arguments json.RawMessage
			}
		}
		d := json.NewDecoder(strings.NewReader(line))
		d.DisallowUnknownFields()
		if err != nil || !uniqueObject([]byte(line)) || d.Decode(&packet) != nil || len(packet.Calls) == 0 || len(packet.Calls) > reviewBatch {
			return errAction
		}
		for _, c := range packet.Calls {
			if !plain(c.ID, 160) || !plain(c.Name, 48) || !uniqueObject(c.Arguments) {
				return errAction
			}
			ev.Calls = append(ev.Calls, reviewCall{c.ID, c.Name, string(c.Arguments)})
		}
	default:
		return errors.New(reviewHelp)
	}
	if err != nil {
		return err
	}
	if e := recordReview(t, ev); e != nil {
		return e
	}
	return emit(reviewSummary(t))
}
