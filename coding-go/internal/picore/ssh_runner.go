package picore

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// An operator-supplied profile is loaded once, never from session or project settings.
type sshProfile struct {
	// Prepared pins files outside the model's visible index. Only the
	// versioned, compressed delta worker supports this extension.
	Prepared                                             string
	Delta                                                bool
	CompareFuzzSeeds                                     bool
	Project, Base, User, Host, Directory, Python, Digest string
	Port                                                 int
}

var errSSHUnavailable = errors.New("SSH worker unavailable")

func leaseWorker(ctx context.Context, path string) (*os.File, error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	timeout := time.NewTimer(75 * time.Second)
	defer timeout.Stop()
	for {
		if ctx.Err() != nil {
			f.Close()
			return nil, ctx.Err()
		}
		if lock(f) == nil {
			return f, nil
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-timeout.C:
			f.Close()
			return nil, errors.New("timed out waiting for SSH worker")
		case <-tick.C:
		}
	}
}

type sshRunner struct {
	leasePath string
	index     *manifest
	reference *Check
	config    sshProfile
	base      files
}

var remotePath = regexp.MustCompile(`^(/[A-Za-z0-9_][A-Za-z0-9_+.-]*)+$`)
var remoteName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,252}$`)
var digestRE = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (p sshProfile) valid(dir string, base files) bool {
	return p.Prepared == "" && !p.Delta && p.validPin(dir, fingerprint(base))
}
func (p sshProfile) validPin(dir, pin string) bool {
	return filepath.IsAbs(p.Project) && p.Project == dir && digestRE.MatchString(p.Base) && p.Base == pin &&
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
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || !w.acceptsProfile(p) {
		return errors.New("invalid SSH runner profile or project baseline mismatch")
	}
	if p.Prepared != "" {
		if e := checkWorkerInputs(context.Background(), w.dir, w.index, p.Prepared); e != nil {
			return e
		}
		w.Omissions = GoOmissions{}
		w.Test = fullTest
		w.Tested = ""
	}
	w.remote = &p
	return nil
}
func (w *Workspace) consentLabel() string {
	if w.remote != nil {
		if w.remote.Delta {
			return "send edits to SSH " + w.remote.Host + " for Go checks"
		}
		return "send copy to SSH " + w.remote.Host + " for Go checks"
	}
	return goConsent
}
func (w *Workspace) deltaEnabled() bool { return w.remote != nil && w.remote.Delta }
func (w *Workspace) acceptsProfile(p sshProfile) bool {
	if w.index != nil {
		return (p.Prepared == "" || digestRE.MatchString(p.Prepared)) && p.Delta && !p.CompareFuzzSeeds && p.validPin(w.dir, w.index.id)
	}
	return p.valid(w.dir, w.Base)
}
func (w *Workspace) openRunner(ctx context.Context) (commandRunner, error) {

	if w.remote == nil {
		return newRunner(ctx, w.folder)
	}
	if !w.acceptsProfile(*w.remote) {
		return nil, errScope
	}
	base := w.Base.clone()
	if w.index != nil {
		base = w.index.hashes
	}
	endpoint := strings.ToLower(w.remote.Host) + ":" + strconv.Itoa(w.remote.Port)
	path := filepath.Join(filepath.Dir(w.folder), "ssh-"+hash([]byte(endpoint))+".lock")
	return &sshRunner{leasePath: path, config: *w.remote, base: base, index: w.index}, nil
}
func (*sshRunner) close() {}
func (r *sshRunner) run(ctx context.Context, v files, cmd string) (Check, error) {
	if r.config.Prepared != "" && cmd == fullTest {
		if r.reference == nil {
			original, e := r.execute(ctx, nil, cmd, nil, false)
			if e != nil {
				return Check{}, e
			}
			if !original.Pass {
				return Check{}, errors.New("prepared original suite failed or incomplete")
			}
			r.reference = &original
			if r.pristine(v) {
				return original, nil
			}
		}
		return r.execute(ctx, v, cmd, r.reference, false)
	}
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

func (r *sshRunner) request(v files, cmd string) ([]byte, error) {
	p, ok := parseGo(cmd)
	c := r.config
	if !ok || v.validate() != nil {
		return nil, errScope
	}
	req := map[string]any{"op": p.Op, "target": p.Target, "focus": p.Focus}
	if c.Delta {
		if r.index == nil || !c.validPin(c.Project, r.index.id) || !p.in(v) && !p.in(r.index.hashes) {
			return nil, errScope
		}
		delta := files{}
		for n, b := range v {
			if hash([]byte(b)) == r.index.hashes[n] {
				continue
			}
			if protected(r.index.hashes, n) {
				return nil, errScope
			}
			delta[n] = b
		}
		req["base"] = c.Base
		req["changes"] = delta
	} else {
		if !p.in(v) || protect(r.base, v) != nil || !c.valid(c.Project, r.base) {
			return nil, errScope
		}
		req["files"] = v
	}
	return json.Marshal(req)
}

func (r *sshRunner) execute(ctx context.Context, v files, cmd string, baseline *Check, pristine bool) (result Check, err error) {
	c := r.config
	b, err := r.request(v, cmd)
	if err != nil {
		return Check{}, err
	}
	defer func() {
		if err != nil && ctx.Err() == nil {
			err = fmt.Errorf("%w: %w", errSSHUnavailable, err)
		}
	}()
	lease, err := leaseWorker(ctx, r.leasePath)
	if err != nil {
		return Check{}, err
	}
	defer lease.Close()
	seconds := 120
	if c.Prepared != "" && cmd == fullTest && r.pristine(v) {
		seconds = 480
	}
	child, cancel := context.WithTimeout(ctx, time.Duration(seconds+20)*time.Second)
	defer cancel()
	command := "cd " + c.Directory + " && echo '" + c.Digest + "  review.py' | sha256sum --quiet -c - && exec timeout -k 4 " + strconv.Itoa(seconds) + " " + c.Python + " -IBS review.py || exit 125"
	job := sshJob(child, c, command)
	out := capped{limit: 4 << 20}
	var diag capped
	job.Stdin = bytes.NewReader(b)
	job.Stdout = &out
	job.Stderr = &diag
	job.WaitDelay = 2 * time.Second
	err = job.Run()
	if child.Err() != nil {
		return Check{}, child.Err()
	}
	if job.ProcessState == nil || out.overflow || diag.overflow {
		return Check{}, errors.New("SSH check incomplete")
	}
	code := job.ProcessState.ExitCode()
	if code == 0 && err != nil {
		return Check{}, errors.New("SSH transport failed")
	}
	return r.report(b, code, out.data.Bytes(), diag.data.Bytes(), cmd, baseline, pristine)
}
func (r *sshRunner) report(b []byte, code int, data, diag []byte, cmd string, baseline *Check, pristine bool) (Check, error) {
	if code != 0 && code != 1 {
		return Check{}, fmt.Errorf("SSH check unverified (exit %d)", code)
	}
	c := r.config
	if c.Delta {
		var valid bool
		data, valid = bytes.CutPrefix(data, []byte("verified "+hash(b)+"\n"))
		if !valid {
			return Check{}, errors.New("SSH delta receipt missing or mismatched")
		}
	}
	if c.Prepared != "" {
		if !c.Delta {
			return Check{}, errScope
		}
		source := bytes.NewReader(data)
		z, err := gzip.NewReader(source)
		if err != nil {
			return Check{}, errors.New("missing compressed SSH result")
		}
		z.Multistream(false)
		defer z.Close()
		if strings.HasPrefix(cmd, "go build ") {
			data, err = io.ReadAll(io.LimitReader(z, 1))
			if err != nil || len(data) != 0 || source.Len() != 0 {
				return Check{}, errors.New("invalid prepared build stream")
			}
		} else {
			const limit = 24 << 20
			stream := &io.LimitedReader{R: z, N: limit + 1}
			result, e := scanTests(stream, code == 0, baseline, pristine)
			if e != nil || stream.N == 0 || source.Len() != 0 {
				return Check{}, errors.New("incomplete or oversized compressed SSH result")
			}
			size := limit + 1 - stream.N
			if size == 0 || code == 0 && len(diag) > 0 {
				return Check{}, errors.New("invalid prepared test stream")
			}
			if result.Pass {
				result.Output = fmt.Sprintf("TESTS PASSED (%d passed) · %d bytes verified", result.PassCount, size)
			}
			return finishRemote(result, code, diag), nil
		}
	}
	return checkedRemoteReport(code, data, diag, cmd, baseline, pristine)
}

func remoteReport(code int, out, diag []byte, cmd string) (Check, error) {
	return checkedRemoteReport(code, out, diag, cmd, nil, false)
}
func checkedRemoteReport(code int, out, diag []byte, cmd string, baseline *Check, pristine bool) (Check, error) {
	if code != 0 && code != 1 || code == 0 && len(diag) != 0 || code == 1 && len(out)+len(diag) == 0 {
		return Check{}, fmt.Errorf("SSH check unverified (exit %d)", code)
	}
	result := compareReport(out, cmd, code == 0, baseline, pristine)
	return finishRemote(result, code, diag), nil
}
func finishRemote(result Check, code int, diag []byte) Check {
	result.Exit = code
	result.Output = "SSH Go check\n" + result.Output
	if len(diag) > 0 {
		result.FailedKeys = nil
		result.Output += "\n" + short(safeNotice(string(diag)), 800)
	}
	return result
}
