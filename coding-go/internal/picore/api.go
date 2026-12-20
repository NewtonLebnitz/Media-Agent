package picore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

type Tool struct {
	Name, Description string
	Schema            json.RawMessage
	Run               func(context.Context, json.RawMessage) (string, error)
}

func (w *Workspace) extension(name string) (Tool, bool) {
	for _, t := range w.extra {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

type Reply = answer
type Options struct {
	Commands                         []Command
	BeforeTool                       func(context.Context, Call) error
	Images                           bool
	Project, Home, Session, Thinking string
	Requests, MaxOutput              int
	Stream                           bool
	Provider                         Provider
	OnEvent                          func(map[string]any)
	Tools                            []Tool
}
type Agent struct {
	mu sync.Mutex
	w  *Workspace
	fn Provider
}

func Open(opts Options) (*Agent, error) {
	if opts.Project == "" || opts.Home == "" || opts.Requests < 0 || opts.MaxOutput < 0 || opts.MaxOutput > answerMax || opts.Thinking != "" && !validEffort(opts.Thinking) || len(opts.Tools) > 32 {
		return nil, errScope
	}
	w, e := openWorkspace(opts.Project, opts.Home)
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			w.close()
		}
	}()
	for _, t := range opts.Tools {
		var schema struct{ Type string }
		_, duplicate := w.extension(t.Name)
		if duplicate || reserved(t.Name) || !safeTitle.MatchString(t.Name) || !textOK(t.Description) || len(t.Description) > 1024 || t.Run == nil || len(t.Schema) > 32<<10 || !textOK(string(t.Schema)) || json.Unmarshal(t.Schema, &schema) != nil || schema.Type != "object" {
			return nil, errScope
		}
		t.Schema = append(json.RawMessage(nil), t.Schema...)
		w.extra = append(w.extra, t)
	}
	w.requestLimit = opts.Requests
	w.outputLimit = opts.MaxOutput
	w.images = opts.Images
	w.stream = opts.Stream
	w.effort = opts.Thinking
	w.pinEffort = opts.Thinking != ""
	w.events = opts.OnEvent
	if e := w.start(opts.Session, false); e != nil {
		return nil, e
	}
	if err := w.registerCommands(opts.Commands); err != nil {
		return nil, err
	}
	w.beforeTool = opts.BeforeTool
	ok = true
	return &Agent{w: w, fn: opts.Provider}, nil
}
func (a *Agent) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.w != nil {
		a.w.close()
		a.w = nil
		a.fn = nil
	}
}
func (a *Agent) Query(ctx context.Context, cmd string) (string, error) {
	if !a.mu.TryLock() {
		return "", errors.New("agent busy")
	}
	defer a.mu.Unlock()
	if a.w == nil || !strings.HasPrefix(cmd, "/") {
		return "", errScope
	}
	return a.w.local(ctx, cmd, false)
}
func (a *Agent) Prompt(ctx context.Context, text string, permit Permit) (string, error) {
	return a.PromptWithImages(ctx, text, nil, permit)
}
func (a *Agent) PromptWithImages(ctx context.Context, text string, images []ImageContent, permit Permit) (string, error) {
	if !a.mu.TryLock() {
		return "", errors.New("agent busy")
	}
	defer a.mu.Unlock()
	if a.w == nil || a.fn == nil || permit.Commands && !permit.Edit {
		return "", errScope
	}
	s, e := a.w.prepareParts(text, images)
	if e != nil {
		return "", e
	}
	fn := func(c context.Context, b []byte, emit func(string)) (answer, error) {
		v, e := a.fn(c, b, emit)
		if e != nil {
			return v, e
		}
		reason := "stop"
		if len(v.Message.Calls) > 0 {
			reason = "tool_calls"
		}
		if !textOK(v.Message.Content) || !textOK(v.Message.Reasoning) {
			return answer{Input: v.Input, Output: v.Output}, errScope
		}
		return validateCompletion(v, reason)
	}
	r := turn{a.w, permit, fn, func(string) {}, nil}
	if e = r.runInput(ctx, s, text); e != nil {
		return "", e
	}
	last := a.w.History[len(a.w.History)-1]
	if last.Role != "assistant" {
		return "", nil
	}
	return last.Content, nil
}
func FromKeyFile(path string) (Provider, error) { return providerFromFile(path) }
