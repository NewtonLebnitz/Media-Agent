package picore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"time"
)

// An operator-supplied profile is loaded once, never from session or project settings.
type sshProfile struct {
	CompareFuzzSeeds                                     bool
	Project, Base, User, Host, Directory, Python, Digest string
	Port                                                 int
}
type sshRunner struct {
	reference *Check
	config    sshProfile
	base      files
}

var remotePath = regexp.MustCompile(`^(/[A-Za-z0-9_][A-Za-z0-9_+.-]*)+$`)
var remoteName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,252}$`)
var digestRE = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (p sshProfile) valid(dir string, base files) bool {
	return filepath.IsAbs(p.Project) && p.Project == dir && p.Base == fingerprint(base) &&
		remoteName.MatchString(p.Host) && remoteName.MatchString(p.User) && p.Port > 0 && p.Port <= 65535 &&
		remotePath.MatchString(p.Directory) && remotePath.MatchString(p.Python) && digestRE.MatchString(p.Digest)
}
func (w *Workspace) loadSSH(name string) error {
	if !filepath.IsAbs(name) {
		return errScope
	}
	path, err := filepath.EvalSymlinks(name)
	if err != nil {
		return errScope
	}
	root, err := filepath.EvalSymlinks(w.dir)
	if err != nil {
		return errScope
	}
	if rel, e := filepath.Rel(root, path); e == nil && filepath.IsLocal(rel) {
		return errScope
	}
	f, e := os.Open(path)
	if e != nil {
		return errScope
	}
	defer f.Close()
	stat, e := f.Stat()
	if e != nil || !stat.Mode().IsRegular() || stat.Size() > 8192 {
		return errScope
	}
	dec := json.NewDecoder(io.LimitReader(f, 8193))
	dec.DisallowUnknownFields()
	var p sshProfile
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || !p.valid(w.dir, w.Base) {
		return errors.New("invalid SSH runner profile or project baseline mismatch")
	}
	w.remote = &p
	return nil
}
func (w *Workspace) consentLabel() string {
	if w.remote != nil {
		return "send copy to SSH " + w.remote.Host + " for Go checks"
	}
	return goConsent
}
func (w *Workspace) openRunner(ctx context.Context) (commandRunner, error) {
	if w.remote == nil {
		return newRunner(ctx, w.folder)
	}
	if !w.remote.valid(w.dir, w.Base) {
		return nil, errScope
	}
	return &sshRunner{config: *w.remote, base: w.Base.clone()}, nil
}
func (*sshRunner) close() {}
func (r *sshRunner) run(ctx context.Context, v files, cmd string) (Check, error) {
	if r.config.CompareFuzzSeeds && (cmd == fullTest || cmd == "go test ." && rootPackageOnly(r.base) && rootPackageOnly(v)) {
		if r.reference == nil || fingerprint(v) == r.config.Base {
			original, err := r.execute(ctx, r.base, fullTest, nil, true)
			if err != nil {
				return Check{}, err
			}
			if !original.Pass {
				return Check{}, errors.New("pristine SSH suite incomplete")
			}
			r.reference = &original
		}
		if fingerprint(v) == r.config.Base {
			return *r.reference, nil
		}
		return r.execute(ctx, v, cmd, r.reference, false)
	}
	return r.execute(ctx, v, cmd, nil, false)
}

func rootPackageOnly(v files) bool {
	for n := range v {
		if filepath.Ext(n) == ".go" && filepath.Dir(n) != "." {
			return false
		}
	}
	return true
}

func (r *sshRunner) execute(ctx context.Context, v files, cmd string, baseline *Check, pristine bool) (Check, error) {
	p, ok := parseGo(cmd)
	c := r.config
	if !ok || !p.in(v) || v.validate() != nil || protect(r.base, v) != nil || !c.valid(c.Project, r.base) {
		return Check{}, errScope
	}
	b, err := json.Marshal(map[string]any{"files": v, "op": p.Op, "target": p.Target, "focus": p.Focus})
	if err != nil {
		return Check{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 140*time.Second)
	defer cancel()
	ssh := "/usr/bin/ssh"
	if runtime.GOOS == "windows" {
		ssh = `C:\Windows\System32\OpenSSH\ssh.exe`
	}
	command := "cd " + c.Directory + " && echo '" + c.Digest + "  review.py' | sha256sum --quiet -c - && exec timeout -k 4 120 " + c.Python + " -IBS review.py || exit 125"
	job := exec.CommandContext(ctx, ssh, "-F", "none", "-T", "-p", strconv.Itoa(c.Port), "-o", "BatchMode=yes", "-o", "PreferredAuthentications=publickey", "-o", "StrictHostKeyChecking=yes", "-o", "UpdateHostKeys=no", "-o", "ForwardAgent=no", "-o", "ClearAllForwardings=yes", "-o", "ConnectTimeout=10", "-o", "ConnectionAttempts=1", "-o", "ServerAliveInterval=12", "-o", "ServerAliveCountMax=3", c.User+"@"+c.Host, command)
	out := capped{limit: 4 << 20}
	var diag capped
	job.Stdin = bytes.NewReader(b)
	job.Stdout = &out
	job.Stderr = &diag
	job.WaitDelay = 2 * time.Second
	err = job.Run()
	if ctx.Err() != nil {
		return Check{}, ctx.Err()
	}
	if job.ProcessState == nil || out.overflow || diag.overflow {
		return Check{}, errors.New("SSH check incomplete")
	}
	code := job.ProcessState.ExitCode()
	if code == 0 && err != nil {
		return Check{}, errors.New("SSH transport failed")
	}
	return checkedRemoteReport(code, out.data.Bytes(), diag.data.Bytes(), cmd, baseline, pristine)
}

func remoteReport(code int, out, diag []byte, cmd string) (Check, error) {
	return checkedRemoteReport(code, out, diag, cmd, nil, false)
}
func checkedRemoteReport(code int, out, diag []byte, cmd string, baseline *Check, pristine bool) (Check, error) {
	if code != 0 && code != 1 || code == 0 && len(diag) != 0 || code == 1 && len(out)+len(diag) == 0 {
		return Check{}, fmt.Errorf("SSH check unverified (exit %d)", code)
	}
	result := compareReport(out, cmd, code == 0, baseline, pristine)
	result.Exit = code
	result.Output = "SSH Go check\n" + result.Output
	if len(diag) > 0 {
		result.FailedKeys = nil
		result.Output += "\n" + short(safeNotice(string(diag)), 800)
	}
	return result, nil
}
