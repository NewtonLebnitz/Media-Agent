package picore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var noSandbox = errors.New("no usable Linux bubblewrap sandbox or Go SDK; no host fallback")

type capped struct {
	bytes.Buffer
	overflow bool
}

func (b *capped) Write(p []byte) (int, error) {
	n := len(p)
	if b.Len()+n > 256<<10 {
		b.overflow = true
		return 0, errors.New("command output limit")
	}
	return b.Buffer.Write(p)
}
func testReport(data []byte, command string, success bool) Check {
	status := "FAILED"
	if success {
		status = "BUILD OK"
	}
	if command == "go build ./..." {
		return Check{status + "\n" + short(string(data), 3200), success}
	}
	var logs strings.Builder
	tests, packages := 0, 0
	bad := !success
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var ev struct{ Action, Test, Output, Package string }
		if json.Unmarshal(line, &ev) != nil {
			bad = true
			logs.Write(line)
			logs.WriteString("\n")
			continue
		}
		switch ev.Action {
		case "pass":
			if ev.Test != "" {
				tests++
			} else if ev.Package != "" {
				packages++
			}
		case "fail", "build-fail":
			bad = true
		case "output":
			logs.WriteString(ev.Output)
		}
	}
	pass := !bad && tests > 0 && packages > 0
	if pass {
		status = "TESTS PASSED"
	} else if !success || bad {
		status = "FAILED OR INCOMPLETE"
	} else {
		status = "NO PASSING TESTS"
	}
	return Check{fmt.Sprintf("%s (%d passed)\n%s", status, tests, short(logs.String(), 3200)), pass}
}
func commandScript(cmd string) string {
	// All shell input is fixed by the host. No model strings are interpolated.
	pre := "ulimit -c 0; ulimit -n 128; ulimit -t 25; ulimit -u 96; ulimit -f 65536; "
	switch cmd {
	case "go test ./...":
		return pre + "exec /sdk/bin/go test -json -count=1 -p=1 -timeout=12s ./..."
	case "go test .":
		return pre + "exec /sdk/bin/go test -json -count=1 -p=1 -timeout=12s ."
	case "go build ./...":
		return pre + "exec /sdk/bin/go build -p=1 -o /tmp/out/ ./..."
	}
	return ""
}
func sandbox(ctx context.Context, dir string, view files, cmd string) (Check, error) {
	script := commandScript(cmd)
	if script == "" {
		return Check{}, errScope
	}
	wrap := "/usr/bin/bwrap"
	if _, e := os.Stat(wrap); e != nil {
		return Check{}, noSandbox
	}
	bin, e := exec.LookPath("go")
	if e != nil || !filepath.IsAbs(bin) {
		return Check{}, noSandbox
	}
	bin, e = filepath.EvalSymlinks(bin)
	if e != nil {
		return Check{}, noSandbox
	}
	sdk := filepath.Dir(filepath.Dir(bin))
	if _, e = os.Stat(filepath.Join(sdk, "src", "runtime", "runtime.go")); e != nil {
		return Check{}, noSandbox
	}
	stage, e := os.MkdirTemp(dir, "check-")
	if e != nil {
		return Check{}, e
	}
	defer os.RemoveAll(stage)
	if e = view.validate(); e != nil {
		return Check{}, e
	}
	for name, content := range view {
		path := filepath.Join(stage, filepath.FromSlash(name))
		if os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path, []byte(content), 0600) != nil {
			return Check{}, errors.New("could not stage text project")
		}
	}
	// Only the immutable copy, Go SDK and system executable/library directories are mounted.
	args := []string{"--unshare-all", "--die-with-parent", "--new-session", "--cap-drop", "ALL", "--clearenv",
		"--ro-bind", "/usr/bin", "/usr/bin", "--symlink", "usr/bin", "/bin",
		"--ro-bind", "/usr/lib", "/usr/lib", "--symlink", "usr/lib", "/lib",
		"--ro-bind-try", "/usr/lib64", "/usr/lib64", "--symlink", "usr/lib64", "/lib64",
		"--ro-bind", sdk, "/sdk", "--ro-bind", stage, "/work", "--chdir", "/work",
		"--proc", "/proc", "--dev", "/dev", "--size", "268435456", "--tmpfs", "/tmp",
		"--setenv", "HOME", "/tmp", "--setenv", "PATH", "/sdk/bin:/usr/bin",
		"--setenv", "GOROOT", "/sdk", "--setenv", "GOTOOLCHAIN", "local", "--setenv", "GOPROXY", "off",
		"--setenv", "GOFLAGS", "-mod=readonly -buildvcs=false", "--setenv", "CGO_ENABLED", "0", "--setenv", "GOMAXPROCS", "1",
		"--setenv", "GOMEMLIMIT", "128MiB", "--setenv", "GOCACHE", "/tmp/cache",
		"/bin/bash", "--norc", "--noprofile", "-ec", script}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	p := exec.CommandContext(ctx, wrap, args...)
	p.Dir = dir
	p.Env = []string{"PATH=/usr/bin:/bin"}
	p.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	p.Cancel = func() error { return syscall.Kill(-p.Process.Pid, syscall.SIGKILL) }
	p.WaitDelay = 2 * time.Second
	var b capped
	p.Stdout = &b
	p.Stderr = &b
	e = p.Run()
	if ctx.Err() != nil {
		return Check{}, ctx.Err()
	}
	if b.overflow {
		return Check{}, errors.New("command output exceeded limit; result unverified")
	}
	if p.ProcessState == nil || strings.HasPrefix(b.String(), "bwrap:") {
		return Check{}, noSandbox
	}
	return testReport(b.Bytes(), cmd, e == nil), nil
}
