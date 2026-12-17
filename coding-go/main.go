//go:build linux

// media-code is a local, single-executor Go editing assistant. No network or shell.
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
)

const usage = `media-code 0.1.0 | Linux / WSL
  inspect FILE.go                    check syntax without creating history
  init                               initialize this trusted workspace once
  plan FILE.go OLD NEW               propose one literal change
  demo [clip-boundary|overlap]       propose a scripted example
  list                               list recorded task IDs and phases
  status ID                          read history and files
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
func show(s *store, id string) error {
	v, err := s.get(id)
	if err != nil {
		return err
	}
	o, issue := observe(s.root, v)
	if err := emit(o); err != nil {
		return err
	}
	return issue
}
func cli(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println(usage)
		return nil
	}
	action := args[0]
	args = args[1:]
	if action == "__check" && len(args) == 1 {
		return worker(args[0])
	}
	count, known := map[string]int{"init": 0, "inspect": 1, "plan": 3, "demo": 1, "status": 1, "audit": 0, "list": 0, "apply": 2, "resume": 1, "cancel": 1, "pause": 1}[action]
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
	s, err := openStore(root, action != "status" && action != "audit" && action != "list")
	if err != nil {
		return err
	}
	defer s.close()
	switch action {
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
		return show(s, p.Run)
	case "cancel", "pause":
		if _, err = s.append(args[0], "", event{Kind: action}); err != nil {
			return err
		}
		return show(s, args[0])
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
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := cli(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Stopped:", err)
		os.Exit(2)
	}
}
