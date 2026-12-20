package picore

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type prepReport struct {
	Blockers                                                                   []string `json:",omitempty"`
	Worker, Receipt                                                            string   `json:",omitempty"`
	Baseline                                                                   int      `json:",omitempty"`
	Status                                                                     string
	Base, Hidden, Source                                                       string
	Files, Visible, WorkerOnly, GoFiles, Modules, Embeds, VendorFiles, Flagged int
	Bytes                                                                      int64
	Gaps                                                                       GoOmissions
	Bundle                                                                     string `json:",omitempty"`
}

type bundle struct {
	Base    string
	Hidden  string
	Visible []string
	Files   files
}

func prepare(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("media-code prepare", flag.ContinueOnError)
	cwd := flags.String("cwd", "", "reviewed Go module root")
	out := flags.String("out", "", "new private staging directory (default: inspect only)")
	sdk := flags.String("go", "", "absolute path of trusted Go compiler")
	proxy := flags.String("proxy", "", "local Go download cache directory, never a URL")
	operator := flags.String("worker", "", "absolute path to trusted endpoint, uploads all staged inputs and runs original tests")
	reviewed := flags.Bool("reviewed", false, "include all reviewed worker inputs, even files outside the model index")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *cwd == "" || flags.NArg() != 0 || (*out == "" && (*reviewed || *sdk != "" || *proxy != "" || *operator != "")) || (*out != "" && (!*reviewed || !filepath.IsAbs(*sdk))) {
		return errors.New("inspect with prepare --cwd DIR, or stage with --reviewed --out NEW_DIR --go ABSOLUTE_GO [--proxy LOCAL_DOWNLOAD_CACHE]")
	}
	dir, err := resolved(*cwd)
	if err != nil {
		return err
	}
	var endpoint workerEndpoint
	if *operator != "" {
		endpoint, err = readEndpoint(*operator, dir)
		if err != nil {
			return err
		}
	}
	result, err := stage(ctx, dir, *out, *sdk, *proxy)
	if err == nil && *operator != "" {
		err = deploy(ctx, dir, *out, endpoint, &result)
	}
	if result.Base != "" {
		if e := json.NewEncoder(os.Stdout).Encode(result); e != nil {
			return e
		}
	}
	return err
}

func resolved(p string) (string, error) {
	a, e := filepath.Abs(p)
	if e != nil {
		return "", e
	}
	return filepath.EvalSymlinks(a)
}

func withinDir(dir, p string) bool {
	rel, e := filepath.Rel(dir, p)
	return e == nil && filepath.IsLocal(rel)
}

// Use the normal index for model access. The worker gets a different,
// byte-exact manifest, including binary assets and filtered test fixtures.
func stage(ctx context.Context, dir, out, sdk, proxy string) (rep prepReport, err error) {
	dir, err = resolved(dir)
	if err != nil {
		return
	}
	m, seeds, _, err := (*manifest)(nil).scan(ctx, dir, &rep.Gaps)
	if err != nil {
		return
	}
	rep.Status = "blocked"
	rep.Base = m.id
	rep.Visible = len(m.names)
	if seeds["go.mod"] == "" {
		return rep, errors.New("select the root of a readable Go module")
	}
	source, err := inventory(ctx, dir, m, &rep, "")
	if err != nil {
		return rep, err
	}
	rep.Source = fingerprint(source)
	rep.Files = len(source)
	rep.WorkerOnly = rep.Files - rep.Visible
	if rep.Flagged > 0 {
		rep.Blockers = append(rep.Blockers, "review potential credentials or environment files locally")
	}
	if rep.Modules != 1 {
		rep.Blockers = append(rep.Blockers, "nested Go modules detected: stage one reviewed module at a time")
	}
	if _, ok := source["go.work"]; ok {
		rep.Blockers = append(rep.Blockers, "select a module without go.work")
	}
	if len(rep.Blockers) > 0 {
		return rep, errors.New(strings.Join(rep.Blockers, ", "))
	}
	if out == "" {
		rep.Status = "inspected"
		return rep, nil
	}
	parent, e := resolved(filepath.Dir(out))
	if e != nil || withinDir(dir, parent) || !component(filepath.Base(out)) {
		return rep, errors.New("use a new output under an existing private parent outside the source")
	}
	out = filepath.Join(parent, filepath.Base(out))
	if _, e = os.Lstat(out); !errors.Is(e, os.ErrNotExist) {
		return rep, errors.New("output exists or is inaccessible")
	}
	sdk, e = resolved(sdk)
	if e != nil || withinDir(dir, sdk) {
		return rep, errScope
	}
	if proxy != "" {
		proxy, e = resolved(proxy)
		if e != nil || withinDir(dir, proxy) || withinDir(proxy, out) {
			return rep, errScope
		}
	}

	tmp, e := os.MkdirTemp(parent, ".prepare-")
	if e != nil {
		return rep, e
	}
	defer os.RemoveAll(tmp)
	result := filepath.Join(tmp, "result")
	root := filepath.Join(result, "upstream")
	if e = os.MkdirAll(root, 0700); e != nil {
		return rep, e
	}
	copied, e := inventory(ctx, dir, m, new(prepReport), root)
	if e != nil || fingerprint(copied) != rep.Source {
		return rep, errors.New("project changed during staging")
	}
	if e = vendorOffline(ctx, tmp, root, sdk, proxy); e != nil {
		return rep, e
	}
	full, e := inventory(ctx, root, nil, new(prepReport), "")
	if e != nil {
		return rep, e
	}
	for n, h := range source {
		if full[n] != h {
			return rep, errors.New("Go changed an input: verify go.mod and go.sum before staging")
		}
	}
	for n := range full {
		if source[n] == "" && !strings.HasPrefix(n, "vendor/") {
			return rep, errors.New("unexpected output outside vendor")
		}
	}
	rep.VendorFiles = len(full) - len(source)
	manifestBytes, e := json.Marshal(bundle{m.id, rep.Hidden, m.names, full})
	if e != nil {
		return rep, e
	}
	rep.Bundle = hash(manifestBytes)
	if e = os.WriteFile(filepath.Join(result, "bundle.json"), manifestBytes, 0600); e != nil {
		return rep, e
	}
	current, e := inventory(ctx, dir, m, new(prepReport), "")
	if e != nil || fingerprint(current) != rep.Source {
		return rep, conflict
	}
	if e = ctx.Err(); e != nil {
		return rep, e
	}
	if _, e = os.Lstat(out); !errors.Is(e, os.ErrNotExist) {
		return rep, errScope
	}
	if e = os.Rename(result, out); e != nil {
		return rep, e
	}
	rep.Status = "staged"
	return rep, nil
}

func inventory(ctx context.Context, dir string, m *manifest, rep *prepReport, to string) (files, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	all, hidden := files{}, files{}
	seen := map[string]bool{}
	count := 0
	err = fs.WalkDir(root.FS(), ".", func(n string, d fs.DirEntry, e error) error {
		if e != nil {
			return errors.New("cannot enumerate worker inputs")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if n == "." {
			return nil
		}
		if n == ".git" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		count++
		if count > indexEntries || len(n) > 512 || !filepath.IsLocal(filepath.FromSlash(n)) || !textOK(n) || strings.ContainsAny(n, "\\:*?\"<>|") || d.Type()&fs.ModeSymlink != 0 {
			return errScope
		}
		lower := strings.ToLower(n)
		if seen[lower] {
			return errors.New("case collision in worker inputs")
		}
		seen[lower] = true
		base := path.Base(lower)
		switch base {
		case ".git", ".hg", ".svn", ".ssh", ".aws", "id_rsa", "id_ed25519", "credentials", "secrets", ".netrc", ".npmrc", ".pypirc", ".git-credentials":
			return errScope
		}
		if strings.Contains(base, ".env") {
			rep.Flagged++
		}
		if strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || strings.HasSuffix(base, ".pfx") {
			return errScope
		}
		if m != nil && lower == "vendor" {
			return errors.New("use a clean module without a pre-existing vendor tree")
		}
		if d.IsDir() {
			return nil
		}
		body, ok, e := readProjectFile(root, n, 16<<20, false)
		if e != nil || !ok {
			return errScope
		}
		rep.Bytes += int64(len(body))
		if rep.Bytes > 256<<20 {
			return errors.New("worker inputs exceed 256 MiB")
		}
		h := hash([]byte(body))
		all[n] = h
		if m != nil && m.hashes[n] == "" {
			if workerSignal(body) {
				rep.Flagged++
			}
			hidden[n] = h
		}
		if base == "go.mod" {
			rep.Modules++
		}
		if strings.HasSuffix(n, ".go") {
			rep.GoFiles++
			rep.Embeds += strings.Count(body, "//go:embed ")
		}
		if to != "" {
			file := filepath.Join(to, filepath.FromSlash(n))
			if e = os.MkdirAll(filepath.Dir(file), 0700); e != nil {
				return e
			}
			if e = os.WriteFile(file, []byte(body), 0600); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if m != nil {
		for n, h := range m.hashes {
			if all[n] != h {
				return nil, conflict
			}
		}
	}
	rep.Hidden = fingerprint(hidden)
	return all, nil
}

func vendorOffline(ctx context.Context, tmp, root, sdk, proxy string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	endpoint := "off"
	if proxy != "" {
		p := filepath.ToSlash(proxy)
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		endpoint = (&url.URL{Scheme: "file", Path: p}).String()
		if strings.ContainsAny(endpoint, ",|") {
			return errScope
		}
	}
	run := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, sdk, args...)
		cmd.Dir = root
		cmd.Env = []string{
			"GOENV=off", "GOTELEMETRY=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOVCS=*:off", "GOFLAGS=-modcacherw",
			"GOSUMDB=off", "GOPROXY=" + endpoint, "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64", "GOMAXPROCS=1", "GOMEMLIMIT=84MiB",
			"GOPATH=" + filepath.Join(tmp, "gp"), "GOCACHE=" + filepath.Join(tmp, "cache"),
			"HOME=" + tmp, "USERPROFILE=" + tmp, "TMP=" + tmp, "TEMP=" + tmp, "TMPDIR=" + tmp, "GOTMPDIR=" + tmp,
		}
		out := capped{limit: 2 << 20}
		cmd.Stdout = &out
		err := cmd.Run()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return out.data.Bytes(), err
	}
	b, e := run("mod", "edit", "-json")
	var mod struct{ Replace []json.RawMessage }
	if e != nil || json.Unmarshal(b, &mod) != nil {
		return errors.New("cannot read go.mod with the selected Go toolchain")
	}
	if len(mod.Replace) > 0 {
		return errors.New("go.mod replace requires separate review")
	}
	if _, e = run("mod", "vendor"); e != nil {
		return fmt.Errorf("offline vendoring failed (%v): check the local download cache, module sums and toolchain", e)
	}
	return nil
}

func checkWorkerInputs(ctx context.Context, dir string, m *manifest, pin string) error {
	if m == nil || !digestRE.MatchString(pin) {
		return errScope
	}
	var rep prepReport
	if _, e := inventory(ctx, dir, m, &rep, ""); e != nil || rep.Hidden != pin || rep.Flagged != 0 || rep.Modules != 1 {
		return errors.New("worker inputs changed: inspect and prepare again")
	}
	return nil
}
func (r *sshRunner) pristine(v files) bool {
	if r.index == nil {
		return false
	}
	for n, b := range v {
		if r.index.hashes[n] != hash([]byte(b)) {
			return false
		}
	}
	return true
}

// Keep the stricter model filter in textOK. Only the reviewed worker copy
// distinguishes key prefixes from words such as "task-list" and "mask".
// Scan again inside each ignored match so it cannot hide a second token.
func workerSignal(body string) bool {
	for offset := 0; offset < len(body); {
		loc := suspect.FindStringIndex(body[offset:])
		if loc == nil {
			return false
		}
		i := offset + loc[0]
		token := body[i : offset+loc[1]]
		if i < 2 || !asciiLetter(body[i-1]) || !asciiLetter(body[i-2]) {
			return true
		}
		switch {
		case strings.HasPrefix(token, "sk-") && len(token) < 35:
		case len(token) == 20 && strings.HasPrefix(token, "akia"):
		default:
			return true
		}
		offset = i + 1
	}
	return false
}
func asciiLetter(b byte) bool { return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' }
