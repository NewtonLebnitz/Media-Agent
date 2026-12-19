package picore

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
		// Remove only our freshly allocated staging tree. VM handle
		// release can lag behind Wait on Windows. Retry the empty root
		// only, never recursively remove files that appeared afterwards.
		if err := os.RemoveAll(r.dir); err != nil {
			for _, pause := range []time.Duration{40, 100, 240, 480} {
				time.Sleep(pause * time.Millisecond)
				if err = os.Remove(r.dir); err == nil || os.IsNotExist(err) {
					break
				}
			}
			if err != nil && !os.IsNotExist(err) {
				fmt.Fprintln(os.Stderr, "WSL staging cleanup incomplete. Inspect the private session folder.")
			}
		}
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
				e = errors.New("WSL boundary, probe or pinned tool/cache check failed. No project command ran")
			}
			ready <- response{err: e}
			return
		}
		var exit, size int
		n, parse := fmt.Sscanf(line, "RESULT %d %d", &exit, &size)
		if e != nil || parse != nil || n != 2 || size < 0 || size > 256<<10 || exit < 0 || exit > 1 {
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
				return Check{}, fmt.Errorf("%w: check stopped at %d MiB RAM and %d MiB commit available", errPressure, ram, commit)
			}
		case v := <-ready:
			return v.c, v.err
		}
	}
}
func newRunner(ctx context.Context, folder string) (commandRunner, error) {
	r, err := startWorker(ctx, folder, false)
	if err != nil {
		return nil, err
	}
	return r, nil
}

// Only the host probe runs in export mode. Save its cache in a new file,
// never under the checkout and never after the worker accepts a project.
func prepareCache(ctx context.Context, home string, out io.Writer) error {
	if _, err := linuxMount(home); err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(home)
	if err != nil || !strings.EqualFold(real, filepath.Clean(home)) {
		return errScope
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(cwd, real)
	if err == nil && (rel == "." || filepath.IsLocal(rel)) {
		return errors.New("choose an existing private folder outside the current project")
	}
	r, err := startWorker(ctx, real, true)
	if err != nil {
		return err
	}
	defer r.close()
	src := filepath.Join(r.dir, "seed.tgz")
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > 48<<20 || !singleFile(f) {
		return errScope
	}
	h := sha256.New()
	if n, err := io.Copy(h, io.LimitReader(f, (48<<20)+1)); err != nil || n != st.Size() {
		return errors.New("invalid cache size")
	}
	if e := f.Close(); e != nil {
		return e
	}
	path := filepath.Join(real, "go-probe-"+nonce()+".tar.gz")
	from, e := windows.UTF16PtrFromString(src)
	if e != nil {
		return e
	}
	to, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return e
	}
	if e := windows.MoveFileEx(from, to, 0); e != nil {
		return e
	}
	fmt.Fprintf(out, "MEDIA_CODE_GO_SEED=%s\nMEDIA_CODE_GO_SEED_SHA256=%x\n", path, h.Sum(nil))
	return nil
}

func startWorker(ctx context.Context, folder string, export bool) (*windowsRunner, error) {
	mode, seed := "none", "-"
	input, digest := os.Getenv("MEDIA_CODE_GO_SEED"), os.Getenv("MEDIA_CODE_GO_SEED_SHA256")
	if export {
		mode = "export"
	} else if input != "" || digest != "" {
		p, e := linuxMount(input)
		if e != nil || !regexp.MustCompile("^[0-9a-f]{64}$").MatchString(digest) {
			return nil, errors.New("seed needs an absolute path on F: and a pinned SHA-256")
		}
		st, e := os.Lstat(input)
		if e != nil || !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > 48<<20 {
			return nil, errors.New("invalid probe cache")
		}
		mode, seed = digest, p
	}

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
	p := exec.Command(filepath.Join(system, "wsl.exe"), "-d", "Ubuntu-20.04", "--cd", wd, "--exec", "/usr/bin/env", "-i", "LC_ALL=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin", "/usr/bin/unshare", "--user", "--map-root-user", "--mount", "--net", "--fork", "--kill-child", "--propagation", "private", "/bin/bash", "--noprofile", "--norc", "driver.sh", b, a, mode, seed)
	// wsl.exe may keep its Windows cwd open after the client exits.
	// --cd already selects the fresh Linux staging directory.
	p.Dir = filepath.Dir(wrap)
	p.Env = []string{"SystemRoot=" + filepath.Dir(system), "WINDIR=" + filepath.Dir(system)}
	r.cmd = p
	if e = launchWSL.wait(ctx, headroom, 350*time.Millisecond); e != nil {
		return nil, e
	}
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
	if e = prepareGo.wait(ctx, headroom, 350*time.Millisecond); e != nil {
		return nil, e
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
	plan, ok := parseGo(cmd)
	if !ok {
		return Check{}, errScope
	}
	if e := view.validate(); e != nil {
		return Check{}, e
	}
	if ram, commit := headroom(); unsafePressure(ram, commit) {
		return Check{}, fmt.Errorf("%w: staging stopped at %d MiB RAM and %d MiB commit available", errPressure, ram, commit)
	}
	id := nonce()
	stage := filepath.Join(r.dir, id)
	if e := os.Mkdir(stage, 0700); e != nil {
		return Check{}, e
	}
	defer os.RemoveAll(stage)
	deps := stage + "-modules"
	defer os.RemoveAll(deps)
	modules, err := stageModules(ctx, view, deps)
	if err != nil {
		return Check{}, err
	}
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
	// Model turns can be long. Even a reused worker needs a fresh check
	// immediately before the command, after staging the isolated inputs.
	if err := runGo.wait(ctx, headroom, 350*time.Millisecond); err != nil {
		return Check{}, err
	}
	if _, e := fmt.Fprintf(r.in, "%s %s %s %s\n", id, plan.Op, plan.Target, plan.Focus); e != nil {
		return Check{}, errors.New("WSL session ended")
	}
	result, e := r.receive(ctx, "")
	if e != nil {
		return Check{}, e
	}
	if !verify() {
		return Check{}, errors.New("snapshot changed during execution")
	}
	report := testReport(moduleOutput([]byte(result.Output), view, modules), cmd, result.Pass)
	report.Exit = result.Exit
	return report, nil
}
