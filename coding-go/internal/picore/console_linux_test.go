package picore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Run the production raw terminal in a child process with a deterministic
// provider. A pipe releases the first answer only after both keys arrive.
func TestActiveTerminal(t *testing.T) {
	if os.Getenv("MEDIA_TEST_PTY") == "child" {
		w, _, _ := fixture(t)
		gate := os.NewFile(3, "gate")
		defer gate.Close()
		n := 0
		fn := func(ctx context.Context, b []byte, emit func(string)) (answer, error) {
			n++
			a := answer{Message{Role: "assistant", Content: "ok"}, 10, 4}
			switch n {
			case 1:
				emit("partial-visible")
				if _, e := gate.Read(make([]byte, 1)); e != nil {
					return answer{}, e
				}
			case 2:
				if !strings.Contains(string(b), "steer-now") || strings.Contains(string(b), "follow-later") {
					return answer{}, errors.New("bad steer")
				}
			case 3:
				if !strings.Contains(string(b), "follow-later") {
					return answer{}, errors.New("lost follow")
				}
			case 4:
				emit("provider-blocked")
				<-ctx.Done()
				return answer{}, fmt.Errorf("cancelled before post: %w", errNotSent)
			default:
				return answer{}, broken
			}
			emit("reply\n")
			return a, nil
		}
		if e := console(context.Background(), w, fn, true, ""); e != nil || n != 4 || w.Unknown != 0 || w.Task.Status != "cancelled" {
			t.Fatal(e, n, w.Task.Status)
		}
		if w.start(w.ID, false) != nil || w.Task.Status != "cancelled" {
			t.Fatal("lost cancellation")
		}
		return
	}
	master, e := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer master.Close()
	if e = unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); e != nil {
		t.Fatal(e)
	}
	id, e := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if e != nil {
		t.Fatal(e)
	}
	slave, e := os.OpenFile(filepath.Join("/dev/pts", fmt.Sprint(id)), os.O_RDWR|unix.O_NOCTTY, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer slave.Close()
	if e := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 100, Row: 30}); e != nil {
		t.Fatal(e)
	}
	gate, release, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer gate.Close()
	defer release.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestActiveTerminal$")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.ExtraFiles = []*os.File{gate}
	cmd.Env = append(os.Environ(), "MEDIA_TEST_PTY=child", "TERM=xterm-256color")
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	slave.Close()
	defer func() {
		cancel()
		if cmd.ProcessState == nil {
			cmd.Wait()
		}
	}()
	send := func(s string) {
		t.Helper()
		if _, e = master.WriteString(s); e != nil {
			t.Fatal(e)
		}
	}
	var data string
	wait := func(s string) {
		t.Helper()
		for !strings.Contains(data, s) {
			buf := make([]byte, 2048)
			n, e := master.Read(buf)
			if e != nil || len(data) > 65536 {
				t.Fatal("terminal", s, e, tail(data, 400))
			}
			data += string(buf[:n])
		}
		_, data, _ = strings.Cut(data, s)
	}
	wait("\x1b[?1049h")
	wait("media-code")
	send("\x1b[200~first line\nsecond line\x1b[201~")
	wait("second line▏")
	if e := unix.IoctlSetWinsize(int(master.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 88, Row: 26}); e != nil {
		t.Fatal(e)
	}
	wait("second line▏")
	send("\x03")
	wait("Stopped.")
	send("first\r")
	wait("1 read/search")
	send("1\r")
	wait("partial-visible")
	send("follow-later\x1b\r")
	wait("Queued after")
	send("steer-now\r")
	wait("Will guide")
	if _, e = release.WriteString("1"); e != nil {
		t.Fatal(e)
	}
	wait("instruction recorded")
	wait("Follow-up started")
	wait("answered · 3/")
	send("cancel me\r")
	wait("1 read/search")
	send("1\r")
	wait("provider-blocked")
	send("\x1b")
	wait("Task: cancelled")
	send("/quit\r")
	if e = cmd.Wait(); e != nil {
		t.Fatal(e)
	}
}
