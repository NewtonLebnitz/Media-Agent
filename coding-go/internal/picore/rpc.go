package picore

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
)

// The caller, never an RPC message, chooses the provider, project, key and
// one task's maximum permissions. The protocol has no apply or rollback.
type command struct {
	Images             []ImageContent
	ID                 string `json:"id"`
	Type               string `json:"type"`
	Message            string
	Level              string
	Name               string
	SessionPath        string
	EntryID            string
	Path               string
	ModelID            string
	Provider           string
	CustomInstructions string
	StreamingBehavior  string
	Mode               string
	Enabled            *bool
	Command            string
	ExcludeFromContext bool
}

func (w *Workspace) inspect(ctx context.Context, c command) (record, error) {
	switch c.Type {
	case "set_steering_mode", "set_follow_up_mode":
		if c.Mode != "all" && c.Mode != "one-at-a-time" {
			return nil, errScope
		}
		if c.Type == "set_steering_mode" {
			w.steerAll = c.Mode == "all"
		} else {
			w.followAll = c.Mode == "all"
		}
		return record{"mode": c.Mode}, nil
	case "set_auto_compaction", "set_auto_retry":
		if c.Enabled == nil {
			return nil, errScope
		}
		if c.Type == "set_auto_compaction" {
			w.noCompact = !*c.Enabled
		} else {
			w.noRetry = !*c.Enabled
		}
		return record{"enabled": *c.Enabled}, nil
	case "get_state", "get_session_stats":
		return w.state(), nil
	case "get_messages":
		messages := []record{}
		for _, m := range w.History {
			messages = append(messages, visibleMessage(m))
		}
		return record{"messages": messages}, nil
	case "get_tree", "get_entries":
		if !w.validTree() || len(w.History)+len(w.Other) > 2000 && c.Type == "get_tree" {
			return nil, errScope
		}
		return w.entries(c.Type == "get_tree"), nil
	case "get_last_assistant_text":
		s, _ := w.navigate("/copy", "", false)
		return record{"text": s}, nil
	case "get_fork_messages":
		messages := []record{}
		for i, m := range w.History {
			if m.Role == "user" {
				messages = append(messages, record{"entryId": strconv.Itoa(w.Path[i]), "text": w.inputText(w.Path[i], m)})
			}
		}
		return record{"messages": messages}, nil
	case "get_commands":
		return record{"commands": w.commandList()}, nil
	case "get_available_models":
		return record{"models": []record{modelInfo(model), modelInfo(proModel)}}, nil
	case "get_available_thinking_levels":
		return record{"levels": []string{"off", "low", "high", "max"}}, nil
	case "set_thinking_level", "cycle_thinking_level":
		level := c.Level
		if c.Type == "cycle_thinking_level" {
			level = map[string]string{"high": "max", "max": "off", "off": "low", "low": "high"}[w.effort]
		}
		if !validEffort(level) {
			return nil, errScope
		}
		w.effort = level
		return record{"level": level}, nil
	case "set_model", "cycle_model":
		var e error
		if c.Type == "cycle_model" {
			e = w.cycle()
		} else if c.Provider == "deepseek" {
			e = w.selectModel(c.ModelID)
		} else {
			e = errScope
		}
		if e != nil {
			return nil, e
		}
		return record{"model": modelInfo(w.modelID())}, nil
	case "set_session_name":
		if c.Name == "" {
			return nil, errScope
		}
		_, e := w.navigate("/name", c.Name, true)
		return record{}, e
	case "new_session", "switch_session":
		id := ""
		if c.Type == "switch_session" {
			id = c.SessionPath
			if id == "" {
				return nil, errScope
			}
		}
		if e := w.start(id, false); e != nil {
			return nil, e
		}
		return record{"cancelled": false, "sessionId": w.ID}, nil
	case "clone", "fork":
		if c.Type == "fork" && c.EntryID == "" {
			return nil, errScope
		}
		_, e := w.navigate("/"+c.Type, c.EntryID, true)
		if e != nil {
			return nil, e
		}
		return record{"cancelled": false, "sessionId": w.ID, "text": w.draft}, nil
	case "export_html":
		if c.Path != "" && !strings.HasSuffix(c.Path, ".html") {
			return nil, errScope
		}
		name, e := w.exportSession(c.Path)
		return record{"path": name}, e
	default:
		return nil, errors.New("unsupported command")
	}
}

func wire(ctx context.Context, w *Workspace, provider Provider, p Permit, mode, prompt string, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	enc := json.NewEncoder(out)
	var mu sync.Mutex
	var failed error
	send := func(r record) {
		mu.Lock()
		defer mu.Unlock()
		if failed == nil {
			failed = enc.Encode(r)
			if failed != nil {
				cancel()
			}
		}
	}
	w.events = send
	defer func() { w.events = nil }()
	if mode == "json" {
		send(w.header())
		if provider == nil {
			text, e := w.local(ctx, prompt, false)
			if e != nil {
				return e
			}
			send(record{"type": "result", "text": text})
			return failed
		}
		if e := (turn{w, p, provider, func(string) {}, nil}).runInput(ctx, prompt, w.initialInput); e != nil {
			return e
		}
		return failed
	}
	input := make(chan command)
	errorsIn := make(chan error, 1)
	go func() {
		defer close(input)
		scan := bufio.NewScanner(in)
		maxLine := promptLimit + 4096
		if w.images {
			maxLine += 4 << 20
		}
		scan.Buffer(make([]byte, 4096), maxLine)
		for scan.Scan() {
			var c command
			if json.Unmarshal(scan.Bytes(), &c) != nil || len(c.ID) > 256 || !textOK(c.ID) || len(c.Type) > 96 || !textOK(c.Type) {
				c = command{}
			}
			select {
			case input <- c:
			case <-ctx.Done():
				return
			}
		}
		errorsIn <- scan.Err()
	}()
	var stop context.CancelFunc
	var steering, follow chan string
	var done chan error
	var shell bool
	var shellReply record
	var last error
	defer func() {
		if stop != nil {
			stop()
			<-done
		}
	}()
	var busy record
	authorizedID := w.ID
	paid := provider != nil
	for input != nil || stop != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case last = <-done:
			stop()
			stop = nil
			done = nil
			w.follow = nil
			if shell {
				send(shellReply)
				shellReply = nil
			}
			shell = false
			if last != nil {
				send(record{"type": "error", "error": last.Error()})
			}
		case c, ok := <-input:
			if !ok {
				input = nil
				continue
			}
			response := record{"type": "response", "id": c.ID, "command": c.Type, "success": true}
			fail := func(msg string) { response["success"] = false; response["error"] = msg; send(response) }
			if len(c.Images) > 0 && (stop != nil || c.Type != "prompt" || !w.images) {
				fail("only a new prompt with --images can attach pictures")
				continue
			}
			if c.Type == "abort_retry" {
				response["data"] = record{"aborted": w.abortRetry()}
				send(response)
				continue
			}
			if c.Type == "abort_bash" {
				if shell && stop != nil {
					stop()
				}
				response["data"] = record{"aborted": shell}
				send(response)
				continue
			}
			if stop != nil {
				switch c.Type {
				case "abort":
					stop()
				case "get_state":
					response["data"] = busy
				case "clear_queue":
					for len(steering) > 0 {
						select {
						case <-steering:
						default:
						}
					}
					for len(follow) > 0 {
						select {
						case <-follow:
						default:
						}
					}
				case "steer", "follow_up", "prompt":
					if c.Type == "prompt" && c.StreamingBehavior != "followUp" && c.StreamingBehavior != "steer" {
						fail("choose an active queue")
						continue
					}
					if steering == nil || userMessage(c.Message) != nil {
						fail("invalid guidance")
						continue
					}
					ch := steering
					if c.Type == "follow_up" || c.StreamingBehavior == "followUp" {
						ch = follow
					}
					select {
					case ch <- c.Message:
					default:
						fail("queue full")
						continue
					}
				default:
					fail("busy")
					continue
				}
				send(response)
				continue
			}
			if c.Type == "bash" {
				arg := strings.TrimSpace(c.Command)
				if !w.rpcShell || !w.permittedTool("bash") || w.ID != authorizedID || w.Unknown > 0 || w.Pending || userMessage(arg) != nil || strings.ContainsAny(arg, "\r\n") || strings.HasPrefix(arg, "!") || !p.Commands && (strings.HasPrefix(arg, "gofmt ") || isRun(arg)) {
					fail("command not authorized for this session")
					continue
				}
				shell = true
				shellReply = response
				steering = nil
				follow = nil
				busy = w.state()
				busy["isBashRunning"] = true
				work, stopTask := context.WithCancel(ctx)
				stop = stopTask
				done = make(chan error, 1)
				go func(ch chan error) {
					prefix := "!"
					if c.ExcludeFromContext {
						prefix = "!!"
					}
					before := len(w.Checks)
					out, e := w.bang(work, prefix+arg)
					if e != nil && !errors.Is(e, context.Canceled) {
						response["success"] = false
						response["error"] = e.Error()
					} else {
						exit := 0
						if len(w.Checks) > before {
							exit = w.Checks[len(w.Checks)-1].Exit
						}
						if e != nil {
							exit = -1
						}
						response["data"] = record{"output": out, "exitCode": exit, "cancelled": e != nil, "truncated": strings.Contains(out, "[truncated]")}
					}
					ch <- nil
				}(done)
				continue
			}
			if c.Type == "prompt" || c.Type == "compact" {
				if !paid || w.ID != authorizedID || w.Pending || w.Unknown > 0 {
					fail("no task authorization for this session")
					continue
				}
				manual := c.Type == "compact"
				if manual && w.manualCut() == 0 {
					fail("nothing to compact")
					continue
				}
				msg := c.CustomInstructions
				if !manual && c.Message == "/continue" {
					if w.Task == nil || len(c.Images) != 0 {
						fail("continuation requires a recorded task and no new images")
						continue
					}
					msg = c.Message
				} else if !manual {
					var e error
					msg, e = w.prepareParts(c.Message, c.Images)
					if e != nil {
						fail(e.Error())
						continue
					}
				}
				busy = w.state()
				busy["isStreaming"] = !manual
				busy["isCompacting"] = manual
				paid = false
				steering, follow = make(chan string, 8), make(chan string, 8)
				if manual {
					steering = nil
					follow = nil
				}
				w.follow = follow
				work, stopTask := context.WithCancel(ctx)
				stop = stopTask
				done = make(chan error, 1)
				t := turn{w, p, provider, func(string) {}, steering}
				send(response)
				go func(ch chan error) {
					if manual {
						ch <- t.summarize(work, msg)
					} else {
						ch <- t.runInput(work, msg, c.Message)
					}
				}(done)
				continue
			}
			data, e := w.inspect(ctx, c)
			if e != nil {
				fail(e.Error())
				continue
			}
			response["data"] = data
			send(response)
		}
	}
	if e := <-errorsIn; e != nil {
		return fmt.Errorf("RPC input: %w", e)
	}
	if failed != nil {
		return failed
	}
	return last
}

func queueMode(all bool) string {
	if all {
		return "all"
	}
	return "one-at-a-time"
}
