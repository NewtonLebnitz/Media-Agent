//go:build linux

// media-code is a local, single-executor Go editing assistant. The terminal needs explicit live mode and task consent.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"media-agent/coding/internal/picore"
)

const usage = `media-code | Linux / WSL workflows
  --version                          show the terminal version
  chat [--live] [-c | -r ID] [-p question]   interactive coding workspace
  --demo                             run the offline coding demonstration
  repo start|preview|run|step|answer|cancel|status|replay  investigate selected Git blobs
  agent preview|mock|replay          inspect the fixed trial or run without a network
  agent public-run GRANT             one public question, private credential pipe
  explore init                      create separate offline investigation state
  explore start ROOT manual|trace   read a goal or literal on stdin
  explore step ID HEAD TOKEN         read one JSON tool request on stdin
  explore run ID HEAD               follow an offline literal trace
  explore status|review ID           inspect metadata or verify excerpts
  explore pause|resume|cancel ID HEAD
  explore ask|answer|revise|finish ID HEAD  read local text on stdin
  rehearse mock|replay               check one embedded action offline
  batch-open CALLS BYTES OUTPUT      open a shared public request budget
  batch ID                           inspect usage and unknown reservations
  batch-close ID HEAD                block new requests from this batch
  repair GOAL FILE.go                reproduce a failure offline before editing
  solve ID HEAD                      try bounded offline timing rules
  submit ID HEAD                     evaluate one expression on stdin offline
  approve ID HEAD                    confirm reviewed expression on stdin
  unpause-repair ID HEAD             resume planning without making a request
  Repair goals: deadline, frame-index, clip-boundary, overlap
  repair-trial [BATCH]               public repair, preview only without batch
  repair-preview ID HEAD             inspect one optional public repair request
  repair-send ID HEAD APPROVAL       approve one public request via private pipe
  investigate FILE.go [MORE.go ...]  offline investigation, question on stdin
  act ID HEAD TOOL                   rehearse one tool with JSON on stdin
  trial [BATCH]                      public investigation, preview only without batch
  preview ID HEAD                    show the exact next public request
  send ID HEAD APPROVAL              approve one DeepSeek API call for that trial
  reply ID HEAD                      answer a question via stdin
  discard ID HEAD                    clear pause or abandon a pending request
  inspect FILE.go                    check syntax without creating history
  init                               initialize this trusted workspace once
  start GOAL FILE.go [MORE.go ...]   register an offline task before dispatch
  run ID HEAD                        run scripted turns until review or question
  answer ID HEAD NUMBER|explain      select a matching input, or stop at analysis
  resolve ID HEAD                    discard an interrupted turn or clear loop pause
  Goals: frame-index, clip-boundary, overlap
  plan FILE.go OLD NEW               propose one literal change
  demo [clip-boundary|overlap]       propose a scripted example
  list                               list recorded task IDs and phases
  status ID                          read history and files
  review ID                          show the local replacement text
  audit                              verify every stored history chain
  apply ID HEAD                      authorize a separate candidate
  pause ID | cancel ID               revoke the current action
  resume ID                          recheck an existing candidate only
Actions are relative to the current directory. No original is overwritten.`

func emit(x any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(x)
}
func report(s *store, id string, reveal bool) error {
	v, err := s.get(id)
	if err != nil {
		return err
	}
	if v.Budget != nil {
		return batchReport(v)
	}
	o, issue := observe(s.root, v)
	if v.BatchID != "" {
		requests, b, e := s.accounting(v)
		if e != nil {
			o.AccountingIssue = e.Error()
			o.Next = "inspect inconsistent history; do not send"
			issue = e
		} else {
			o.Requests = requests
			if v.Phase == "clarifying" && !v.Cancelled && !v.Paused && !b.permits(1) {
				o.Next = "question saved; batch cannot continue, review or cancel"
			}
			if len(requests) > 0 && !v.Cancelled {
				p := requests[len(requests)-1]
				if p.Metering == "known" && p.Action == "not-adopted" {
					o.Next = "usage recorded, no action adopted; review before discard or cancellation; never resend automatically"
					if v.Repair != nil {
						o.Next = "usage recorded, no action adopted; inspect or cancel, never resend"
					}
				}
			}
		}
	}
	if !reveal {
		redact(&o.Task)
	} else if issue == nil && v.Research != nil {
		files, e := v.Research.snapshot(s.root)
		if e != nil {
			return e
		}
		transcript, e := v.Research.context(files)
		if e != nil {
			return e
		}
		o.ToolResults = transcript.History
	}
	if err := emit(o); err != nil {
		return err
	}
	return issue
}
func show(s *store, id string) error { return report(s, id, false) }
func cli(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println(usage)
		return nil
	}
	action := args[0]
	args = args[1:]
	if action == "repo" {
		return reviewCLI(ctx, args, os.Stdin, os.Stdout, os.Stderr, func() (deepSeek, error) { return privateProvider(ctx) })
	}
	if action == "agent" {
		return agentCLI(ctx, args, func() (deepSeek, error) { return privateProvider(ctx) }, os.Stdout, os.Stderr)
	}
	if action == "explore" {
		return exploreCLI(ctx, args)
	}
	if action == "rehearse" && len(args) == 1 {
		result, err := rehearse(ctx, args[0], historicalStep(), []byte(mockResponse))
		if err != nil {
			return err
		}
		return emit(result)
	}
	if action == "__check" && len(args) == 1 {
		return worker(args[0])
	}
	count, known := map[string]int{"init": 0, "inspect": 1, "plan": 3, "demo": 1, "status": 1, "audit": 0, "list": 0, "apply": 2, "resume": 1, "cancel": 1, "pause": 1}[action]
	switch action {
	case "batch-open":
		count, known = 3, true
	case "batch":
		count, known = 1, true
	case "batch-close":
		count, known = 2, true
	case "repair-trial":
		count, known = len(args), len(args) <= 1
	case "repair", "solve", "submit", "approve", "unpause-repair", "repair-preview":
		count, known = 2, true
	case "repair-send":
		count, known = 3, true
	case "investigate":
		count, known = len(args), len(args) >= 1 && len(args) <= maxSources
	case "trial":
		count, known = len(args), len(args) <= 1
	case "act", "send":
		count, known = 3, true
	case "preview", "reply", "discard":
		count, known = 2, true
	case "review":
		count, known = 1, true
	case "start":
		count, known = len(args), len(args) >= 2 && len(args) <= 1+maxSources
	case "answer":
		count, known = 3, true
	case "run", "resolve":
		count, known = 2, true
	}
	if action == "demo" && len(args) == 0 {
		args = []string{clip}
	}
	if !known || count != len(args) {
		return errors.New(usage)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(cwd)
	if err != nil {
		return err
	}
	defer root.Close()
	if action == "inspect" {
		b, err := source(root, Plan{Check: syntax, File: args[0]})
		if err != nil {
			return err
		}
		result, err := verify(ctx, syntax, b)
		if err != nil {
			return err
		}
		if !result.valid(syntax, digest(b), true) {
			return invalid
		}
		return emit(map[string]any{"File": args[0], "Bytes": len(b), "Lines": strings.Count(string(b), "\n") + btoi(len(b) > 0 && b[len(b)-1] != '\n'), "SHA256": result.Digest, "Check": "Go syntax only"})
	}
	if action == "init" {
		if err = initialize(root); err != nil {
			return err
		}
		action = "audit"
	}
	s, err := openStore(root, action != "batch" && action != "preview" && action != "repair-preview" && action != "status" && action != "review" && action != "audit" && action != "list")
	if err != nil {
		return err
	}
	defer s.close()
	switch action {
	case "batch-open", "batch", "batch-close":
		return batchCLI(s, action, args)
	case "repair", "solve", "submit", "approve", "unpause-repair", "repair-trial", "repair-preview", "repair-send":
		return repairCLI(ctx, s, action, args)
	case "investigate", "trial", "preview", "act", "send", "reply", "discard":
		return researchCLI(ctx, s, action, args)
	case "start":
		v, err := beginLoop(s, args[0], args[1:])
		if err != nil {
			return err
		}
		return show(s, v.ID)
	case "run", "answer", "resolve":
		switch action {
		case "run":
			err = drive(ctx, s, args[0], args[1], scripted{})
		case "answer":
			_, err = answer(s, args[0], args[1], args[2])
		case "resolve":
			err = resolve(s, args[0], args[1])
		}
		if err != nil {
			return err
		}
		return show(s, args[0])
	case "list":
		tasks, e := s.list()
		if e != nil {
			return e
		}
		return emit(tasks)
	case "audit":
		n, err := s.audit()
		if err != nil {
			return err
		}
		return emit(map[string]any{"Project": s.project, "Tasks": n, "Result": "history chains valid; use status to check individual files"})
	case "status":
		return show(s, args[0])
	case "review":
		return report(s, args[0], true)
	case "plan", "demo":
		unlock, err := s.acquire()
		if err != nil {
			return err
		}
		defer unlock()
		var p Plan
		if action == "plan" {
			p, err = prepare(ctx, root, s.project, args[0], syntax, exact{args[1], args[2]})
		} else {
			ex, ok := example(args[0])
			if !ok {
				return errors.New("unknown example")
			}
			p, err = prepare(ctx, root, s.project, "", args[0], exact{ex.old, ex.new})
		}
		if err != nil {
			return err
		}
		if _, err = candidate(root, p); err != nil {
			return err
		}
		if _, err = s.append(p.Run, "", event{Kind: "plan", Plan: &p}); err != nil {
			return err
		}
		return report(s, p.Run, true)
	case "cancel", "pause":
		v, e := s.append(args[0], "", event{Kind: action})
		if e != nil {
			return e
		}
		o, _ := observe(s.root, v)
		redact(&o.Task)
		return emit(o)
	case "apply", "resume":
		id := args[0]
		head := ""
		if action == "apply" {
			head = args[1]
		}
		err = newRunner(s).run(ctx, id, head, action == "resume")
		result := show(s, id)
		if err != nil {
			return err
		}
		return result
	}
	return errors.New(usage)
}
func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if picore.IsCommand(os.Args[1:]) {
		if e := picore.Run(ctx, os.Args[1:]); e != nil {
			fmt.Fprintln(os.Stderr, "Stopped:", e)
			os.Exit(2)
		}
		return
	}
	limit := 30 * time.Second
	if len(os.Args) > 2 && os.Args[1] == "explore" && os.Args[2] == "run" {
		limit = 60 * time.Second
	}
	if len(os.Args) > 2 && os.Args[1] == "agent" && os.Args[2] == "public-run" {
		limit = 200 * time.Second
	}
	if len(os.Args) > 2 && os.Args[1] == "repo" && os.Args[2] == "run" {
		limit = 200 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if err := cli(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Stopped:", err)
		os.Exit(2)
	}
}
