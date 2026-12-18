package picore

import (
	"bufio"
	"context"
	"fmt"
	"golang.org/x/term"
	"io"
	"os"
	"strings"
	"unicode"
)

func display(s string) string {
	return strings.Map(func(r rune) rune {
		if (unicode.IsControl(r) && r != '\n' && r != '\t') || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

type input struct {
	key                 string
	text                string
	queue, cancel, quit bool
}
type update struct {
	chunk string
	done  bool
	err   error
}

func keys(in io.Reader, ch chan<- rune) {
	defer close(ch)
	r := bufio.NewReader(in)
	for {
		c, _, e := r.ReadRune()
		if e != nil {
			return
		}
		ch <- c
	}
}

func consent(s string) (Permit, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "read":
		return Permit{}, true
	case "2", "work":
		return Permit{Edit: true}, true
	case "3", "test":
		return Permit{Edit: true, Commands: true}, true
	}
	return Permit{}, false
}
func console(parent context.Context, w *Workspace, provider Provider, tty bool, once string) error {
	ctx, cancelAll := context.WithCancel(parent)
	defer cancelAll()
	if tty {
		fd := int(os.Stdin.Fd())
		old, e := term.MakeRaw(fd)
		if e != nil {
			return e
		}
		defer term.Restore(fd, old)
		fmt.Fprint(os.Stderr, "\x1b[?2004h")
		defer fmt.Fprint(os.Stderr, "\x1b[?2004l")
	}
	inputs := make(chan input, 16)
	go lines(os.Stdin, tty, inputs)
	output := make(chan update, 16)
	current := ""
	var ed editor
	var menu *picker
	leaveMenu := func() {
		if menu != nil {
			fmt.Fprint(os.Stderr, "\x1b[?25h\x1b[?1049l")
			menu = nil
		}
	}
	defer leaveMenu()
	actions := desk{managed: w.managedLogin}
	defer actions.close()
	theme := w.options.Theme
	w.verbose.Store(false)
	ed.restore(w)
	waiting := ""
	typed := ""
	var queued []string
	var stop context.CancelFunc
	var steering, follow chan string
	quitting := false
	stream := ""
	write := func(s string) {
		if tty {
			s = strings.ReplaceAll(s, "\n", "\r\n")
		}
		fmt.Fprint(os.Stderr, s)
	}
	show := func(s string) {
		if tty {
			write("\r\x1b[2K")
		}
		s = display(s)
		if tty {
			s = paint(s, theme)
		}
		write(s + "\n")
	}
	prompt := func() {
		if !tty {
			return
		}
		label := "› "
		if stop != nil {
			label = "working › "
		} else if waiting != "" {
			label = "allow › "
		}
		write("\r\x1b[2K" + label + display(current))
	}
	limit := w.limit()
	confirm := func(s string) {
		typed = ""
		waiting = s
		show(w.statusLine())
		if once != "" {
			show(fmt.Sprintf("DeepSeek · read-only · up to %d requests, up to %d output tokens each including reasoning. The text copy may be shared. /scope to inspect. 1 read/search, Esc cancels", limit, w.outputCap()))
			return
		}
		show(fmt.Sprintf("DeepSeek · up to %d requests, up to %d output tokens each including reasoning. The entire text copy, history and tool results are eligible. /scope to inspect.\n1 read/search   2 + edit copy   3 + run Go tests/build   Esc cancels", limit, w.outputCap()))
	}
	if once == "" {
		show("media-code · 0.6.0-rc.1   /help   /diff   /session   /quit")
		show(w.info())
		show(w.resources.list())
		show(w.statusLine())
		if provider == nil && w.online {
			show("Use /login deepseek to enter a key privately.")
		} else if provider == nil {
			show("Offline · local commands only. Use --live for DeepSeek.")
		}
	} else {
		confirm(once)
		typed = w.initialInput
	}
	prompt()
	for {
		if stop == nil && quitting {
			return nil
		}
		if stop == nil && waiting == "" && len(queued) > 0 {
			s := queued[0]
			queued = queued[1:]
			confirm(s)
			prompt()
		}
		select {
		case <-ctx.Done():
			if stop != nil {
				stop()
				for u := range output {
					if u.done {
						break
					}
				}
			}
			return ctx.Err()
		case event, open := <-inputs:
			if !open || event.quit {
				if stop == nil {
					return nil
				}
				quitting = true
				stop()
				inputs = nil
				continue
			}
			if tty && menu != nil {
				result, done := menu.input(event)
				if !done {
					write(menu.render())
					continue
				}
				leaveMenu()
				if result == "" {
					prompt()
					continue
				}
				ed.set(result)
				event = input{key: "submit"}
			}
			if tty && actions.capture != "" {
				if msg := actions.input(w, event, &provider); msg != "" {
					write("\n")
					show(msg)
					prompt()
				}
				continue
			}
			s := event.text
			if tty && !event.cancel {
				switch event.key {
				case "submit":
					s = string(ed.line)
					if waiting == "" && !deskCommand(s) {
						ed.remember(s)
					}
				case "tools":
					w.verbose.Store(!w.verbose.Load())
					show(fmt.Sprintf("Full tool output: %t", w.verbose.Load()))
					prompt()
					continue
				case "model", "cycle", "tab":
					if stop == nil && waiting == "" {
						if event.key == "model" {
							if e := w.cycle(); e != nil {
								show(e.Error())
							} else {
								show(w.statusLine())
							}
						} else if event.key == "cycle" {
							next := map[string]string{"off": "low", "low": "high", "high": "max", "max": "off"}[w.effort]
							out, e := w.configureCommand("/thinking", next, true)
							if e != nil {
								show(e.Error())
							} else {
								show(out)
							}
						} else if out := ed.complete(w); out != "" {
							show(out)
						}
					}
					current = ed.render()
					prompt()
					continue
				default:
					if event.key == "overflow" || event.key == "add" && len(ed.line)+len([]rune(event.text)) > promptLimit {
						ed.set("")
						show("Input too long. Discarded.")
					} else {
						ed.edit(event)
					}
					current = ed.render()
					prompt()
					continue
				}
			}
			ed.set("")
			ed.back = 0
			current = ""
			if event.cancel {
				if stop != nil {
					stop()
				}
				if once != "" && waiting != "" {
					return context.Canceled
				}
				waiting = ""
				queued = nil
				if stop != nil {
					show("Stopping the active task...")
				} else {
					show("Stopped. Inspect /diff for changes already made.")
				}
				prompt()
				continue
			}
			if tty {
				write("\n")
			}
			if strings.TrimSpace(s) == "" {
				prompt()
				continue
			}
			if tty && stop == nil && waiting == "" && once == "" {
				if next := w.choices(s); next != nil {
					menu = next
					write("\x1b[?1049h\x1b[?25l" + menu.render())
					continue
				}
			}
			if stop != nil {
				if steering == nil || strings.HasPrefix(s, "!") || strings.HasPrefix(s, "/") || s == "应用" || s == "应用。" {
					show("Wait for the current action or press Esc. No command queued.")
				} else if userMessage(s) != nil {
					show("Input refused.")
				} else if event.queue {
					if len(follow) < cap(follow) {
						follow <- s
						show("Queued after the answer under this task’s permissions and budget.")
					} else {
						show("Queue full.")
					}
				} else {
					select {
					case steering <- s:
						show("Will guide the next response.")
					default:
						show("Steering queue full.")
					}
				}
			} else if s == "/quit" || s == "/exit" {
				return nil
			} else if s == "/scope" || s == "/help" {
				text, e := w.local(ctx, s, tty)
				if e != nil {
					show(e.Error())
				} else {
					show(text)
				}
			} else if waiting != "" {
				permission, yes := consent(s)
				if (once != "" || waiting == "/compact" || strings.HasPrefix(waiting, "/compact ")) && (!yes || permission.Edit) {
					show("Single prompt is read-only. Enter 1 or press Esc.")
					prompt()
					continue
				}
				if !yes {
					show("Not authorized. Enter 1, 2, 3 or press Esc.")
					prompt()
					continue
				}
				var live context.Context
				live, stop = context.WithCancel(ctx)
				steering = make(chan string, 4)
				follow = make(chan string, 8)
				w.follow = follow
				t := turn{w, permission, provider, func(text string) { output <- update{chunk: text} }, steering}
				manual := strings.HasPrefix(waiting, "/compact ") || waiting == "/compact"
				if manual {
					steering = nil
					follow = nil
				}
				go func(q, original string) {
					var err error
					if manual {
						err = t.summarize(live, strings.TrimSpace(strings.TrimPrefix(q, "/compact")))
					} else {
						err = t.runInput(live, q, original)
					}
					output <- update{done: true, err: err}
				}(waiting, typed)
				waiting = ""
			} else if tty && deskCommand(s) {
				msg, e := actions.action(ctx, w, s, &provider)
				if e != nil {
					show("! " + e.Error())
				} else {
					show(msg)
				}
				if actions.capture != "" {
					write("hidden › ")
					continue
				}
			} else if tty && (strings.HasPrefix(s, "!") || strings.Fields(s)[0] == "/test" || strings.Fields(s)[0] == "/bash") {
				var localCtx context.Context
				localCtx, stop = context.WithCancel(ctx)
				steering = nil
				follow = nil
				go func(line string) {
					response, e := w.local(localCtx, line, true)
					if response != "" {
						output <- update{chunk: response + "\n"}
					}
					output <- update{done: true, err: e}
				}(s)
			} else if s == "/continue" && provider != nil && once == "" {
				if w.Task == nil {
					show("No recorded task to continue. Send a new instruction.")
				} else {
					show("Continue with prior instructions: " + display(short(w.History[w.Task.Start].Content, 220)))
					confirm("/continue")
				}
			} else if s == "/compact" || strings.HasPrefix(s, "/compact ") {
				if provider == nil || once != "" {
					show("Use --live for a metered summary.")
				} else if w.manualCut() == 0 {
					show("No older complete exchange to summarize.")
				} else {
					show("Summarize earlier context with at most one request. Enter 1 to confirm.")
					confirm(s)
				}
			} else if _, ok := w.projectCommand(s); provider == nil || strings.HasPrefix(s, "/") && !ok || s == "应用" || s == "应用。" {
				if s == "/new" || strings.HasPrefix(s, "/resume ") {
					queued = nil
				}
				text, e := w.local(ctx, s, tty)
				if e != nil {
					show("! " + e.Error())
				} else {
					show(text)
				}
				theme = w.options.Theme
				if e == nil && w.draft != "" {
					if !w.editableInput(w.draft) {
						show("Prior text: " + short(w.draft, 512))
					} else {
						ed.set(w.draft)
						current = ed.render()
					}
					w.draft = ""
				}
				if e == nil && (s == "/new" || strings.HasPrefix(s, "/resume ") || strings.HasPrefix(s, "/import ") || s == "/clone" || strings.HasPrefix(s, "/tree ") || strings.HasPrefix(s, "/fork ")) {
					ed.restore(w)
				}
			} else if expanded, e := w.expand(s); e != nil {
				show(e.Error())
			} else {
				if expanded != s {
					show("Expanded input: " + short(expanded, 800))
				}
				confirm(expanded)
				typed = s
			}
		case u := <-output:
			if !u.done {
				if once == "" {
					stream += display(u.chunk)
					for strings.Contains(stream, "\n") {
						var part string
						part, stream, _ = strings.Cut(stream, "\n")
						show(part)
					}
					if len(stream) > 2048 {
						show(stream)
						stream = ""
					}
					if tty {
						write("\r\x1b[2K" + stream)
						if current != "" {
							write("   › " + display(current))
						}
					}
				}
				continue
			}
			stop()
			stop = nil
			show(w.statusLine())
			if stream != "" {
				show(stream)
				stream = ""
			}
			if once != "" {
				if u.err != nil {
					return u.err
				}
				fmt.Println(display(w.History[len(w.History)-1].Content))
				return nil
			}
			if steering != nil && w.Task != nil {
				show(fmt.Sprintf("Task: %s · %d/%d requests", w.Task.Status, w.Task.Requests, limit))
			}
			if u.err != nil {
				show("! " + u.err.Error())
				queued = nil
				if len(steering)+len(follow) > 0 {
					show("Some guidance was not processed. Review /history before continuing.")
				}
			} else {
				var extra []string
				for len(steering) > 0 {
					extra = append(extra, <-steering)
				}
				for len(follow) > 0 {
					extra = append(extra, <-follow)
				}
				if len(extra) > 0 {
					show("Late messages require new consent.")
				}
				queued = append(extra, queued...)
			}
			if w.Test != "" {
				if w.Tested == fingerprint(w.View) {
					show("Host check: full suite passed on the current copy.")
				} else {
					show("Host check: no full pass for the current copy. Application requires /test.")
				}
			}
			if n := len(changes(w.Base, w.View)); n > 0 {
				show(fmt.Sprintf("Copy: %d changed. Inspect /diff or /select before applying.", n))
			}
		}
		prompt()
	}
}

// A transcript can come from a text import. Never recall local commands
// (including application and shell commands) as editable imported history.
func (w *Workspace) editableInput(text string) bool {
	s := strings.TrimSpace(text)
	if s == "" || strings.HasPrefix(s, "!") || strings.HasPrefix(s, "应用") {
		return false
	}
	if strings.HasPrefix(s, "/") {
		_, ok := w.projectCommand(s)
		return ok
	}
	return true
}
func (ed *editor) restore(w *Workspace) {
	ed.history = nil
	ed.back = 0
	for i, m := range w.History {
		if m.Role == "user" && i < len(w.Path) {
			text := w.inputText(w.Path[i], m)
			if w.editableInput(text) {
				ed.remember(text)
			}
		}
	}
}
