package picore

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

//go:embed wsl.sh
var wslDriver string

var memoryStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

func headroom() (uint64, uint64) {
	var m struct {
		Length, Load                                                 uint32
		Total, Free, Commit, Remaining, Virtual, Available, Extended uint64
	}
	m.Length = uint32(unsafe.Sizeof(m))
	ok, _, _ := memoryStatus.Call(uintptr(unsafe.Pointer(&m)))
	if ok == 0 {
		return 0, 0
	}
	return m.Free >> 20, m.Remaining >> 20
}
func linuxMount(path string) (string, error) {
	abs, e := filepath.Abs(path)
	if e != nil || !filepath.IsAbs(path) || len(abs) < 4 || !strings.EqualFold(abs[:3], "F:\\") || strings.ContainsAny(abs, "\r\n\"") {
		return "", errors.New("WSL tools and state need absolute paths on F:")
	}
	return "/mnt/f/" + filepath.ToSlash(abs[3:]), nil
}

type windowsRunner struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   *bufio.Reader
	dir   string
	lease windows.Handle
	done  chan error
}

func (r *windowsRunner) close() {
	if r.in != nil {
		_ = r.in.Close()
	}
	if r.done != nil {
		select {
		case <-r.done:
		case <-time.After(3 * time.Second):
			_ = r.cmd.Process.Kill()
			<-r.done
		}
		r.done = nil
	}
	if r.dir != "" {
		_ = os.RemoveAll(r.dir)
		r.dir = ""
	}
	if r.lease != 0 {
		_ = windows.CloseHandle(r.lease)
		r.lease = 0
	}
}

func (r *windowsRunner) receive(ctx context.Context, phase string) (Check, error) {
	type response struct {
		c   Check
		err error
	}
	ready := make(chan response, 1)
	go func() {
		line, e := r.out.ReadString('\n')
		if phase != "" {
			if e != nil || line != phase+"\n" {
				e = errors.New("WSL boundary or pinned tool check failed. No project command ran")
			}
			ready <- response{err: e}
			return
		}
		var exit, size int
		n, parse := fmt.Sscanf(line, "RESULT %d %d", &exit, &size)
		if e != nil || parse != nil || n != 2 || size < 1 || size > 256<<10 || exit < 0 || exit > 1 {
			ready <- response{err: errors.New("isolated command interrupted, unavailable or timed out")}
			return
		}
		data := make([]byte, size)
		if _, e = io.ReadFull(r.out, data); e != nil {
			ready <- response{err: errors.New("truncated runner output")}
			return
		}
		ready <- response{c: Check{Output: string(data), Pass: exit == 0, Exit: exit}}
	}()
	poll := time.NewTicker(350 * time.Millisecond)
	defer poll.Stop()
	limit := time.NewTimer(85 * time.Second)
	defer limit.Stop()
	for {
		select {
		case <-ctx.Done():
			return Check{}, ctx.Err()
		case <-limit.C:
			return Check{}, context.DeadlineExceeded
		case <-poll.C:
			ram, commit := headroom()
			if unsafePressure(ram, commit) {
				return Check{}, errors.New("insufficient memory during isolated check")
			}
		case v := <-ready:
			return v.c, v.err
		}
	}
}
func newRunner(ctx context.Context, folder string) (commandRunner, error) {
	wrap, sdk := os.Getenv("MEDIA_CODE_BWRAP"), os.Getenv("MEDIA_CODE_GO_ARCHIVE")
	if wrap == "" || sdk == "" {
		return nil, errors.New("isolated WSL kit not configured. No command ran")
	}
	b, e := linuxMount(wrap)
	if e != nil {
		return nil, e
	}
	a, e := linuxMount(sdk)
	if e != nil {
		return nil, e
	}
	if _, e = linuxMount(folder); e != nil {
		return nil, e
	}
	for _, path := range []string{wrap, sdk} {
		st, err := os.Lstat(path)
		if err != nil || !st.Mode().IsRegular() {
			return nil, errors.New("missing pinned WSL kit file")
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	system, e := windows.GetSystemDirectory()
	if e != nil {
		return nil, e
	}
	ram, commit := headroom()
	if !startAllowed(ram, commit) {
		return nil, fmt.Errorf("WSL deferred: %d MiB free, %d MiB commit headroom", ram, commit)
	}
	name, _ := windows.UTF16PtrFromString("Local\\MediaCodeIsolatedGo")
	handle, e := windows.CreateMutex(nil, false, name)
	if e != nil {
		if handle != 0 {
			windows.CloseHandle(handle)
		}
		return nil, errors.New("another WSL check is active or the lock is unavailable")
	}
	r := &windowsRunner{lease: handle}
	started := false
	defer func() {
		if !started {
			r.close()
		}
	}()
	r.dir, e = os.MkdirTemp(folder, "wsl-")
	if e != nil {
		return nil, e
	}
	wd, e := linuxMount(r.dir)
	if e != nil {
		return nil, e
	}
	if e = os.Mkdir(filepath.Join(r.dir, "ram"), 0700); e != nil {
		return nil, e
	}
	if e = os.WriteFile(filepath.Join(r.dir, "driver.sh"), []byte(strings.ReplaceAll(wslDriver, "\r\n", "\n")), 0600); e != nil {
		return nil, e
	}
	p := exec.Command(filepath.Join(system, "wsl.exe"), "-d", "Ubuntu-20.04", "--cd", wd, "--exec", "/usr/bin/env", "-i", "LC_ALL=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin", "/usr/bin/unshare", "--user", "--map-root-user", "--mount", "--net", "--fork", "--kill-child", "--propagation", "private", "/bin/bash", "--noprofile", "--norc", "driver.sh", b, a)
	p.Dir = r.dir
	p.Env = []string{"SystemRoot=" + filepath.Dir(system), "WINDIR=" + filepath.Dir(system)}
	r.cmd = p
	r.in, e = p.StdinPipe()
	if e != nil {
		return nil, e
	}
	pipe, e := p.StdoutPipe()
	if e != nil {
		return nil, e
	}
	r.out = bufio.NewReader(pipe)
	if e = p.Start(); e != nil {
		return nil, e
	}
	r.done = make(chan error, 1)
	go func() { r.done <- p.Wait() }()
	if _, e = r.receive(ctx, "BOOT"); e != nil {
		return nil, e
	}
	// Sample memory again after the guest starts, before unpacking any tools.
	for i := 0; ; i++ {
		ram, commit = headroom()
		if canCompile(ram, commit) {
			break
		}
		if i >= 40 || unsafePressure(ram, commit) {
			return nil, fmt.Errorf("WSL started but Go deferred: %d MiB free and %d MiB commit headroom", ram, commit)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(350 * time.Millisecond):
		}
	}
	if _, e = io.WriteString(r.in, "prepare\n"); e != nil {
		return nil, e
	}
	_, e = r.receive(ctx, "READY")
	if e != nil {
		return nil, e
	}
	started = true
	return r, nil
}
func (r *windowsRunner) run(ctx context.Context, view files, cmd string) (Check, error) {
	op := map[string]string{fullTest: "all", "go test .": "one", "go build ./...": "build"}[cmd]
	if op == "" {
		return Check{}, errScope
	}
	if e := view.validate(); e != nil {
		return Check{}, e
	}
	id := nonce()
	stage := filepath.Join(r.dir, id)
	if e := os.Mkdir(stage, 0700); e != nil {
		return Check{}, e
	}
	defer os.RemoveAll(stage)
	for n, v := range view {
		if e := ctx.Err(); e != nil {
			return Check{}, e
		}
		dst := filepath.Join(stage, filepath.FromSlash(n))
		if os.MkdirAll(filepath.Dir(dst), 0700) != nil || os.WriteFile(dst, []byte(v), 0600) != nil {
			return Check{}, errors.New("cannot stage snapshot")
		}
	}
	verify := func() bool {
		got, skipped, err := snapshot(stage)
		return err == nil && skipped == 0 && fingerprint(got) == fingerprint(view)
	}
	if !verify() {
		return Check{}, errors.New("staging mismatch")
	}
	if _, e := fmt.Fprintf(r.in, "%s %s\n", id, op); e != nil {
		return Check{}, errors.New("WSL session ended")
	}
	result, e := r.receive(ctx, "")
	if e != nil {
		return Check{}, e
	}
	if !verify() {
		return Check{}, errors.New("snapshot changed during execution")
	}
	report := testReport([]byte(result.Output), cmd, result.Pass)
	report.Exit = result.Exit
	return report, nil
}
