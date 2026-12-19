package picore

import (
	"bufio"
	"context"
	"fmt"
	"golang.org/x/term"
	"io"
	"os"
	"strings"
	"time"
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
	alt                 string
	key                 string
	text                string
	queue, cancel, quit bool
}
type update struct {
	kind  string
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
	sink := w.events
	defer func() { w.events = sink }()
	if tty {
		restoreOutput := terminalOutput()
		defer restoreOutput()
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
	var v *screen
	var ticker *time.Ticker
	var tick <-chan time.Time
	if tty && once == "" && !w.plain && os.Getenv("TERM") != "dumb" {
		width, height := terminalSize()
		if width >= 17 && height >= 6 {
			v = &screen{}
			v.resize(width, height)
			v.restore(w)
			ticker = time.NewTicker(400 * time.Millisecond)
			tick = ticker.C
			defer ticker.Stop()
			fmt.Fprint(os.Stderr, "\x1b[?1049h\x1b[?25l")
			defer fmt.Fprint(os.Stderr, "\x1b[0m\x1b[?25h\x1b[?1049l")
		}
	}
	leaveMenu := func() {
		if menu != nil {
			if v != nil {
				v.previous = nil
			} else {
				fmt.Fprint(os.Stderr, "\x1b[?25h\x1b[?1049l")
			}
			menu = nil
		}
	}
	defer leaveMenu()
	actions := desk{managed: w.managedLogin}
	defer actions.close()
	theme := w.themeName()
	w.verbose.Store(false)
	ed.restore(w)
	if w.draft != "" {
		ed.set(w.draft)
		w.draft = ""
		current = ed.render()
	}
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
		if v != nil {
			v.add("notice", s)
			return
		}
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
		if v != nil {
			mode := ""
			switch {
			case actions.capture != "":
				mode = "hidden"
			case stop != nil:
				mode = "working"
			case waiting == "/compact" || strings.HasPrefix(waiting, "/compact "):
				mode = "compact"
			case waiting != "":
				mode = "allow"
			}
			if chunk := v.draw(&ed, mode); chunk != "" {
				write(chunk)
			}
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
		if notice := w.imageNotice(); notice != "" {
			show(notice)
		}
		show(w.statusLine())
		if once != "" {
			show(fmt.Sprintf("DeepSeek · read-only · up to %d requests, up to %d output tokens each including reasoning. The text copy may be shared. /scope to inspect. 1 read/search, Esc cancels", limit, w.outputCap()))
			return
		}
		show(fmt.Sprintf("DeepSeek · up to %d requests, up to %d output tokens each including reasoning. The entire text copy, history and tool results are eligible. /scope to inspect.\n1 read/search   2 + edit copy   3 + run Go tests/build   Esc cancels", limit, w.outputCap()))
	}
	if once == "" {
		show("media-code · 0.8.0-rc.1   /help   /diff   /session   /quit")
		show(w.info())
		if w.launch.verbose {
			show(fmt.Sprintf("Theme %s · images %t · session persistence %t · provider access %t", w.themeName(), w.images, !w.launch.noSession, w.online))
		}
		if w.images {
			show("@image enabled · PNG/JPEG · Flash only · task-scoped")
		}
		if w.launch.noSession {
			show("Ephemeral session · no saved conversation or apply · usage receipts only")
		}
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
		case <-tick:
			if menu == nil {
				if width, height := terminalSize(); width > 0 && height > 0 {
					v.resize(width, height)
				}
				if v.paint {
					prompt()
				}
			}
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
			if event.alt != "" {
				if stop == nil && waiting == "" && menu == nil && actions.capture == "" {
					if action := w.resources.Bindings[event.alt]; action != "" {
						event.key = action
					}
				}
				if event.key == "" {
					continue
				}
			}
			if v != nil && menu == nil && actions.capture == "" {
				switch event.key {
				case "page-up":
					v.scroll(1)
					prompt()
					continue
				case "page-down":
					v.scroll(-1)
					prompt()
					continue
				case "submit":
					if v.width < 16 || v.height < 6 {
						continue
					}
					v.offset = 0
				}
			}
			if event.key == "eof" && (actions.capture != "" || menu != nil) {
				event = input{cancel: true}
			}
			if event.key == "eof" {
				if len(ed.line) == 0 {
					event.quit = true
				} else {
					event.key = "delete"
				}
			}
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
					if v == nil {
						write("\n")
					}
					show(msg)
					prompt()
				}
				continue
			}
			if tty && v != nil && stop == nil && waiting == "" && ed.suggestKey(w, event) {
				prompt()
				continue
			}
			s := event.text
			if tty && !event.cancel {
				switch event.key {
				case "submit":
					s = string(ed.line)
					if strings.HasPrefix(s, "/") && len(strings.Fields(s)) == 1 {
						s = strings.TrimSpace(s)
					}
					if waiting == "" && !deskCommand(s) {
						ed.remember(s)
					}
				case "tools":
					w.verbose.Store(!w.verbose.Load())
					if v != nil {
						v.expanded = w.verbose.Load()
						v.dirty = true
					}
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
					if v != nil && stop == nil {
						v.snapshot(w)
					}
					current = ed.render()
					prompt()
					continue
				default:
					if event.key == "overflow" || event.key == "add" && !ed.fits(event.text) {
						ed.forget()
						show("Input too long. Discarded.")
					} else {
						ed.edit(event)
						if v != nil && stop == nil && waiting == "" && (event.key == "add" || event.key == "del") && !strings.ContainsAny(event.text, "\n\r") {
							ed.popup = ed.choices(w, false)
						}
					}
					current = ed.render()
					prompt()
					continue
				}
			}
			ed.forget()
			ed.back = 0
			current = ""
			if event.cancel {
				if stop == nil {
					w.pendingImage = nil
				}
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
				if v == nil {
					write("\n")
				}
			}
			if strings.TrimSpace(s) == "" {
				prompt()
				continue
			}
			if tty && stop == nil && waiting == "" && once == "" {
				if next := w.choices(s); next != nil {
					menu = next
					if v != nil {
						write(menu.render())
					} else {
						write("\x1b[?1049h\x1b[?25l" + menu.render())
					}
					continue
				}
			}
			if v != nil && waiting == "" && !deskCommand(s) && userMessage(s) == nil {
				v.add("user", s)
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
				emit := func(text string) { output <- update{chunk: text} }
				if v != nil {
					view := &viewStream{output: output}
					ticker.Reset(40 * time.Millisecond)
					w.events = func(r record) {
						view.event(r)
						if sink != nil {
							sink(r)
						}
					}
					emit = view.emit
				}
				t := turn{w, permission, provider, emit, steering}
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
					if v != nil {
						prompt()
					} else {
						write("hidden › ")
					}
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
				if e == nil && v != nil {
					v.checkReview(w, s, text)
				}
				theme = w.themeName()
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
					if v != nil {
						v.restore(w)
						show(text)
					}
				}
			} else if expanded, e := w.prepareInput(s); e != nil {
				show(e.Error())
			} else {
				if expanded != s {
					show("Expanded input: " + short(expanded, 800))
				}
				confirm(expanded)
				typed = s
			}
			if v != nil && stop == nil {
				v.snapshot(w)
			}
		case u := <-output:
			if !u.done {
				if v != nil {
					v.receive(u)
					continue
				}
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
			if v != nil {
				ticker.Reset(400 * time.Millisecond)
				w.events = sink
				v.snapshot(w)
			} else {
				show(w.statusLine())
			}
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
	ed.cuts = nil
	ed.popup = nil
	w.imageNames = w.picturePaths()
	ed.last = ""
	ed.undo = nil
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
