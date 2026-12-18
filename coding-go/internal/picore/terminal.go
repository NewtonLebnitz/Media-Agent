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

// Keep terminal input out of the provider context until a line is committed.
func lines(in io.Reader, tty bool, out chan<- input) {
	defer close(out)
	if !tty {
		scanner := bufio.NewScanner(in)
		for scanner.Scan() {
			out <- input{text: scanner.Text()}
		}
		return
	}
	ch := make(chan rune, 32)
	go keys(in, ch)
	var line []rune
	for c := range ch {
		switch c {
		case 3:
			line = nil
			out <- input{cancel: true}
		case 4:
			out <- input{quit: true}
			return
		case 27:
			select {
			case next, ok := <-ch:
				if !ok {
					return
				}
				if next == '\r' || next == '\n' {
					out <- input{text: string(line), queue: true}
					line = nil
				} else if next == '[' || next == 'O' {
					for i := 0; i < 16; i++ {
						key, ok := <-ch
						if !ok {
							return
						}
						if key >= 64 && key <= 126 {
							break
						}
					}
				} else {
					line = nil
					out <- input{cancel: true}
				}
			case <-time.After(40 * time.Millisecond):
				line = nil
				out <- input{cancel: true}
			}
		case '\r', '\n':
			out <- input{text: string(line)}
			line = nil
		case 127, 8:
			if len(line) > 0 {
				line = line[:len(line)-1]
			}
		case 21:
			line = nil
		default:
			if unicode.IsPrint(c) && len(line) < 4096 {
				line = append(line, c)
			}
		}
		// A separate input event for rendering. NUL is never accepted as user text.
		out <- input{text: "\x00" + string(line)}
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
	}
	inputs := make(chan input, 16)
	go lines(os.Stdin, tty, inputs)
	output := make(chan update, 16)
	current := ""
	waiting := ""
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
		write(display(s) + "\n")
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
		waiting = s
		if once != "" {
			show(fmt.Sprintf("DeepSeek · read-only · up to %d requests, up to %d output tokens each including reasoning. The text copy may be shared. /scope to inspect. 1 read/search, Esc cancels", limit, w.outputCap()))
			return
		}
		show(fmt.Sprintf("DeepSeek · up to %d requests, up to %d output tokens each including reasoning. The entire text copy, history and tool results are eligible. /scope to inspect.\n1 read/search   2 + edit copy   3 + run Go tests/build   Esc cancels", limit, w.outputCap()))
	}
	if once == "" {
		show("media-code · 0.4.0-rc.1   /help   /diff   /session   /quit")
		show(w.info())
		if provider == nil {
			show("Offline · local commands only. Use --live for DeepSeek.")
		}
	} else {
		confirm(once)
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
			s := event.text
			if tty && strings.HasPrefix(s, "\x00") {
				current = s[1:]
				prompt()
				continue
			}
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
			if stop != nil {
				if steering == nil || strings.HasPrefix(s, "/") || s == "应用" || s == "应用。" {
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
				if once != "" && (!yes || permission.Edit) {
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
				go func(q string) { err := t.run(live, q); output <- update{done: true, err: err} }(waiting)
				waiting = ""
			} else if tty && (strings.Fields(s)[0] == "/test" || strings.Fields(s)[0] == "/bash") {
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
			} else if provider == nil || strings.HasPrefix(s, "/") || s == "应用" || s == "应用。" {
				if s == "/new" || strings.HasPrefix(s, "/resume ") {
					queued = nil
				}
				text, e := w.local(ctx, s, tty)
				if e != nil {
					show("! " + e.Error())
				} else {
					show(text)
				}
			} else if e := userMessage(s); e != nil {
				show(e.Error())
			} else {
				confirm(s)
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
