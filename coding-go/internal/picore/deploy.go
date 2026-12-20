package picore

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

//go:embed worker/prepared.py
var workerTemplate string

type workerEndpoint struct {
	User, Host, Parent, Python string
	Port, UID                  int
}

func readEndpoint(name, dir string) (workerEndpoint, error) {
	var w workerEndpoint
	p, e := resolved(name)
	if e != nil || !filepath.IsAbs(name) || withinDir(dir, p) {
		return w, errScope
	}
	f, e := os.Open(p)
	if e != nil {
		return w, errScope
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || !singleFile(f) || info.Size() > 8192 {
		return w, errScope
	}
	dec := json.NewDecoder(io.LimitReader(f, 8193))
	dec.DisallowUnknownFields()
	if dec.Decode(&w) != nil || dec.Decode(new(any)) != io.EOF || !remoteName.MatchString(w.User) || !remoteName.MatchString(w.Host) || !remotePath.MatchString(w.Parent) || !remotePath.MatchString(w.Python) || w.Port < 1 || w.Port > 65535 || w.UID < 10000 || w.UID > 65533 {
		return w, errors.New("invalid operator endpoint")
	}
	return w, nil
}

func sshJob(ctx context.Context, c sshProfile, command string) *exec.Cmd {
	ssh := "/usr/bin/ssh"
	if runtime.GOOS == "windows" {
		ssh = `C:\Windows\System32\OpenSSH\ssh.exe`
	}

	job := exec.CommandContext(ctx, ssh, "-F", "none", "-T", "-p", strconv.Itoa(c.Port), "-o", "BatchMode=yes", "-o", "PreferredAuthentications=publickey", "-o", "StrictHostKeyChecking=yes", "-o", "UpdateHostKeys=no", "-o", "ForwardAgent=no", "-o", "ClearAllForwardings=yes", "-o", "ConnectTimeout=10", "-o", "ConnectionAttempts=1", "-o", "ServerAliveInterval=12", "-o", "ServerAliveCountMax=3", c.User+"@"+c.Host, command)

	return job
}

// Construct only regular archive entries from the pinned manifest. Do not
// archive the operator directory, project metadata or a cache by recursion.
func packWorker(out string, rep prepReport, script []byte, dest io.Writer) error {
	root, e := os.OpenRoot(out)
	if e != nil {
		return e
	}
	defer root.Close()
	b, ok, e := readProjectFile(root, "bundle.json", 64<<20, false)
	if e != nil || !ok || hash([]byte(b)) != rep.Bundle {
		return conflict
	}
	var meta bundle
	if json.Unmarshal([]byte(b), &meta) != nil || meta.Base != rep.Base || meta.Hidden != rep.Hidden {
		return conflict
	}
	z := gzip.NewWriter(dest)
	t := tar.NewWriter(z)
	add := func(n string, body []byte) error {
		if e := t.WriteHeader(&tar.Header{Name: n, Size: int64(len(body)), Mode: 0600, Typeflag: tar.TypeReg}); e != nil {
			return e
		}
		_, e := t.Write(body)
		return e
	}
	if e = add("review.py", script); e != nil {
		return e
	}
	if e = add("bundle.json", []byte(b)); e != nil {
		return e
	}
	for _, n := range meta.Files.sorted() {
		name := "upstream/" + n
		body, ok, e := readProjectFile(root, name, 16<<20, false)
		if e != nil || !ok || hash([]byte(body)) != meta.Files[n] {
			return conflict
		}
		if e = add(name, []byte(body)); e != nil {
			return e
		}
	}
	if e = t.Close(); e != nil {
		return e
	}
	return z.Close()
}

func deploy(ctx context.Context, dir, out string, endpoint workerEndpoint, rep *prepReport) error {
	rep.Status = "not-ready"
	script := []byte(strings.NewReplacer("@UID@", strconv.Itoa(endpoint.UID), "@BUNDLE@", rep.Bundle).Replace(strings.ReplaceAll(workerTemplate, "\r\n", "\n")))
	profile := sshProfile{Delta: true, Project: dir, Base: rep.Base, Prepared: rep.Hidden, User: endpoint.User, Host: endpoint.Host, Directory: endpoint.Parent + "/prepared-" + nonce(), Port: endpoint.Port, Python: endpoint.Python, Digest: hash(script)}
	if !profile.validPin(dir, rep.Base) {
		return errScope
	}
	rep.Worker = filepath.Base(profile.Directory)
	f, e := os.CreateTemp(out, ".upload-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	digest := sha256.New()
	if e = packWorker(out, *rep, script, io.MultiWriter(f, digest)); e != nil {
		return e
	}
	if _, e = f.Seek(0, 0); e != nil {
		return e
	}
	ctxUpload, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	command := "set -eu; umask 077; cd " + endpoint.Parent + "; test \"$(pwd -P)\" = " + endpoint.Parent + "; test -x tools/go/bin/go; test -d review/seed; mkdir " + profile.Directory + "; cd " + profile.Directory + "; cat > input.tgz; echo '" + fmt.Sprintf("%x", digest.Sum(nil)) + "  input.tgz' | sha256sum --quiet -c -; tar --no-same-owner -xzf input.tgz; rm -- input.tgz"
	job := sshJob(ctxUpload, profile, command)
	job.Stdin = f
	job.WaitDelay = 2 * time.Second
	if job.Run() != nil {
		return errors.New("worker upload failed: check the operator endpoint, SHA and workspace")
	}
	m, _, _, e := (*manifest)(nil).scan(ctx, dir, new(GoOmissions))
	if e != nil || m.id != rep.Base || checkWorkerInputs(ctx, dir, m, rep.Hidden) != nil {
		return conflict
	}
	r := sshRunner{leasePath: filepath.Join(out, "baseline.lock"), index: m, config: profile}
	check, e := r.execute(ctx, nil, fullTest, nil, false)
	if e != nil {
		return e
	}
	if reason := originalIssue(check); reason != "" {
		rep.Blockers = []string{reason}
		return errors.New(reason)
	}
	if checkWorkerInputs(ctx, dir, m, rep.Hidden) != nil {
		return conflict
	}
	rep.Baseline = check.PassCount
	rep.Receipt = check.Output
	b, e := json.MarshalIndent(profile, "", "  ")
	if e != nil {
		return e
	}
	dest := filepath.Join(out, "runner.json")
	if e = writeProfile(dest, b); e != nil {
		return e
	}
	rep.Status = "ready"
	return nil
}

func writeProfile(name string, b []byte) error {
	f, e := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	return e
}

// Report only structured facts from original tests. Logs and parameterized
// subtest names may include source contents or machine-specific paths.
func originalIssue(c Check) string {
	if c.Pass {
		return ""
	}
	if c.FailedTest != "" {
		name, _, _ := strings.Cut(c.FailedTest, "/")
		if len(name) > 128 || !token.IsIdentifier(name) || !textOK(name) {
			name = "(name withheld)"
		}
		return fmt.Sprintf("original test %s failed after %.3f s (%d passed)", name, c.failedSeconds, c.PassCount)
	}
	if c.Exit != 0 {
		return fmt.Sprintf("original build or suite exited %d (%d passed)", c.Exit, c.PassCount)
	}
	if c.skipped {
		return fmt.Sprintf("original suite skipped tests (%d passed)", c.PassCount)
	}
	if c.NoTests {
		return "no original tests passed"
	}
	return "original test events incomplete"
}
