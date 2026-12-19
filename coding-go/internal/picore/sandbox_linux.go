package picore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var noSandbox = errors.New("no usable Linux sandbox or Go SDK; no host fallback")

func prepareCache(context.Context, string, io.Writer) error {
	return errors.New("probe cache export is Windows only")
}

// All shell text is constant. Pass validated targets and test names as
// positional parameters, never as executable shell text.
func commandScript(p goPlan) string {
	pre := "ulimit -c 0; ulimit -n 128; ulimit -t 25; ulimit -u 96; ulimit -f 65536; "
	if p.Op == "build" {
		return pre + "exec /sdk/bin/go build -p=1 -o /dev/null \"$1\""
	}
	pre += "exec /sdk/bin/go test -json -count=1 -p=1 -timeout=12s "
	if p.Focus != "-" {
		return pre + `-run "^$2$" "$1"`
	}
	return pre + `"$1"`
}
func sandbox(ctx context.Context, dir string, view files, cmd string) (Check, error) {
	plan, ok := parseGo(cmd)
	if !ok || !plan.in(view) {
		return Check{}, errScope
	}
	script := commandScript(plan)
	wrap := "/usr/bin/bwrap"
	// Optional, explicitly configured local image. Never pull or select an image from a repository.
	image := os.Getenv("MEDIA_CODE_TEST_IMAGE")
	if image != "" {
		if !regexp.MustCompile("^sha256:[0-9a-f]{64}$").MatchString(image) {
			return Check{}, noSandbox
		}
		wrap = "/usr/bin/docker"
	}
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
	job, e := os.MkdirTemp(dir, "check-")
	if e != nil {
		return Check{}, e
	}
	defer os.RemoveAll(job)
	stage := filepath.Join(job, "work")
	if e = os.Mkdir(stage, 0700); e != nil {
		return Check{}, e
	}
	if e = view.validate(); e != nil {
		return Check{}, e
	}
	for name, content := range view {
		path := filepath.Join(stage, filepath.FromSlash(name))
		if os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path, []byte(content), 0600) != nil {
			return Check{}, errors.New("could not stage text project")
		}
	}
	deps := filepath.Join(job, "modules")
	modules, e := stageModules(ctx, view, deps)
	if e != nil {
		return Check{}, e
	}
	proxy := "off"
	if modules {
		proxy = "file:///modules"
	}
	// Mount staged inputs only. The host download directory stays private.
	args := []string{"--unshare-all", "--die-with-parent", "--new-session", "--cap-drop", "ALL", "--clearenv",
		"--ro-bind", "/usr/bin", "/usr/bin", "--symlink", "usr/bin", "/bin",
		"--ro-bind", "/usr/lib", "/usr/lib", "--symlink", "usr/lib", "/lib",
		"--ro-bind-try", "/usr/lib64", "/usr/lib64", "--symlink", "usr/lib64", "/lib64",
		"--ro-bind", sdk, "/sdk", "--ro-bind", stage, "/work", "--chdir", "/work",
		"--proc", "/proc", "--dev", "/dev", "--size", "268435456", "--tmpfs", "/tmp",
		"--setenv", "HOME", "/tmp", "--setenv", "PATH", "/sdk/bin:/usr/bin",
		"--setenv", "GOROOT", "/sdk", "--setenv", "GOTOOLCHAIN", "local", "--setenv", "GOPROXY", proxy, "--setenv", "GOSUMDB", "off", "--setenv", "GOWORK", "off",
		"--setenv", "GOFLAGS", "-mod=readonly -buildvcs=false", "--setenv", "CGO_ENABLED", "0", "--setenv", "GOMAXPROCS", "1",
		"--setenv", "GOMEMLIMIT", "128MiB", "--setenv", "GOCACHE", "/tmp/cache"}
	if modules {
		args = append(args, "--ro-bind", deps, "/modules")
	}
	args = append(args, "/bin/bash", "--norc", "--noprofile", "-ec", script)
	container := ""
	if image != "" {
		if strings.ContainsAny(stage+sdk, ",\n\r") {
			return Check{}, errScope
		}
		container = "media-code-" + nonce()
		args = []string{"run", "--rm", "--name", container, "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
			"--pids-limit=96", "--cpus=1", "--memory=640m", "--memory-swap=640m", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
			"--mount", "type=bind,source=" + stage + ",target=/work,readonly", "--mount", "type=bind,source=" + sdk + ",target=/sdk,readonly",
			"--workdir=/work", "--tmpfs=/tmp:rw,exec,nosuid,nodev,size=320m,mode=1777",
			"-e", "HOME=/tmp", "-e", "PATH=/sdk/bin:/usr/bin", "-e", "GOROOT=/sdk", "-e", "GOTOOLCHAIN=local", "-e", "GOPROXY=" + proxy, "-e", "GOSUMDB=off", "-e", "GOWORK=off", "-e", "GOTELEMETRY=off",
			"-e", "GOFLAGS=-mod=readonly -buildvcs=false", "-e", "CGO_ENABLED=0", "-e", "GOMAXPROCS=1", "-e", "GOMEMLIMIT=128MiB", "-e", "GOCACHE=/tmp/cache"}
		if modules {
			args = append(args, "--mount", "type=bind,source="+deps+",target=/modules,readonly")
		}
		args = append(args, "--entrypoint=/bin/bash", image, "--noprofile", "--norc", "-ec", script)
	}
	args = append(args, "media-code", plan.Target, plan.Focus)
	ctx, cancel := context.WithTimeout(ctx, 85*time.Second)
	defer cancel()
	p := exec.CommandContext(ctx, wrap, args...)
	p.Dir = dir
	p.Env = []string{"PATH=/usr/bin:/bin"}
	p.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	p.Cancel = func() error {
		if container != "" {
			stop, finish := context.WithTimeout(context.Background(), 4*time.Second)
			defer finish()
			kill := exec.CommandContext(stop, wrap, "kill", container)
			kill.Env = p.Env
			kill.Dir = dir
			_ = kill.Run()
		}
		return syscall.Kill(-p.Process.Pid, syscall.SIGKILL)
	}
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
	if p.ProcessState == nil || p.ProcessState.ExitCode() == 125 || strings.HasPrefix(b.data.String(), "bwrap:") {
		return Check{}, noSandbox
	}
	result := testReport(moduleOutput(b.data.Bytes(), view, modules), cmd, e == nil)
	result.Exit = p.ProcessState.ExitCode()
	return result, nil
}

type localRunner struct{ folder string }

func newRunner(_ context.Context, folder string) (commandRunner, error) {
	return &localRunner{folder}, nil
}
func (r *localRunner) close() {}
func (r *localRunner) run(ctx context.Context, f files, cmd string) (Check, error) {
	return sandbox(ctx, r.folder, f, cmd)
}
