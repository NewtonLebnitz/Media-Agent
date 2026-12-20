package picore

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func prepFixture(t *testing.T) (string, string) {
	t.Helper()
	parent := t.TempDir()
	dir := filepath.Join(parent, "source")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for n, s := range map[string]string{"go.mod": "module example.com/stage\n\ngo 1.23\n", "f.go": "package f\n", "f_test.go": "package f\n// a\u200db\n", "icon.png": "\x00\x01"} {
		putInput(t, dir, n, s)
	}
	return dir, filepath.Join(parent, "staged")
}
func putInput(t *testing.T, dir, n, s string) {
	t.Helper()
	if e := os.WriteFile(filepath.Join(dir, n), []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
}
func compilerPath() string {
	name := "go"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(runtime.GOROOT(), "bin", name)
}
func TestPrepareSmall(t *testing.T) {
	dir, out := prepFixture(t)
	ctx := context.Background()
	rep, e := stage(ctx, dir, "", "", "")
	if e != nil || rep.Status != "inspected" || rep.Visible != 2 || rep.Files != 4 || rep.Gaps.TestFiles != 1 || rep.WorkerOnly != 2 {
		t.Fatal(rep, e)
	}
	if _, e = os.Stat(out); !os.IsNotExist(e) {
		t.Fatal("inspector wrote files")
	}
	staged, e := stage(ctx, dir, out, compilerPath(), "")
	if e != nil || staged.Status != "staged" || rep.Source != staged.Source || rep.Hidden != staged.Hidden {
		t.Fatal(staged, e)
	}
	if _, e = stage(ctx, dir, out, compilerPath(), ""); e == nil {
		t.Fatal("clobbered an output")
	}
	putInput(t, out, "unrelated.txt", "unrelated")
	var stream bytes.Buffer
	if e = packWorker(out, staged, []byte("script"), &stream); e != nil {
		t.Fatal(e)
	}
	z, e := gzip.NewReader(&stream)
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	tr := tar.NewReader(z)
	count := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == "unrelated.txt" || h.Typeflag != tar.TypeReg {
			t.Fatal(h.Name)
		}
		count++
	}
	if count != 6 {
		t.Fatal(count)
	}
	putInput(t, filepath.Join(out, "upstream"), "icon.png", "changed")
	if packWorker(out, staged, nil, io.Discard) == nil {
		t.Fatal("sent altered worker asset")
	}
	putInput(t, out, "bundle.json", "{}")
	if packWorker(out, staged, nil, io.Discard) == nil {
		t.Fatal("accepted changed bundle")
	}
}
func TestPrepareRefusals(t *testing.T) {
	for _, n := range []string{".env", "id_rsa", "local.key", "go.work", "vendor", "secrets", "go.mod", "note.bin", "nested", "offline", "inside", "cancel"} {
		t.Run(n, func(t *testing.T) {
			dir, out := prepFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch n {
			case "cancel":
				cancel()
			case "inside":
				out = filepath.Join(dir, "child")
			case "go.mod":
				putInput(t, dir, n, "module example.com/mod\nreplace example.com/out => ../out\n")
			case "offline":
				putInput(t, dir, "go.mod", "module example.com/mod\nrequire example.com/missing v1.0.0\n")
				putInput(t, dir, "f.go", "package f\nimport _ \"example.com/missing\"\n")
			case "nested":
				sub := filepath.Join(dir, "sub")
				if e := os.Mkdir(sub, 0700); e != nil {
					t.Fatal(e)
				}
				putInput(t, sub, "go.mod", "module example.com/nested\n")
			case "note.bin":
				putInput(t, dir, n, "token = \"synthetic-only\"")
			default:
				putInput(t, dir, n, "sensitive")
			}
			r, e := stage(ctx, dir, out, compilerPath(), "")
			if e == nil || r.Status == "staged" {
				t.Fatal(r, e)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatal("partial output published")
			}
		})
	}
}
func TestPreparedProfile(t *testing.T) {
	w, dir, _ := fixture(t)
	w.indexed = true
	putInput(t, dir, "go.mod", "module example.com/stage\n")
	putInput(t, dir, "a_test.go", "package x\n//\u200d")
	if e := w.start("", false); e != nil {
		t.Fatal(e)
	}
	if w.Omissions.TestFiles != 1 {
		t.Fatal(w.Omissions)
	}
	ctx := context.Background()
	rep, e := stage(ctx, dir, "", "", "")
	if e != nil {
		t.Fatal(e)
	}
	profile := sshProfile{Project: w.dir, Base: w.IndexID, Prepared: rep.Hidden, Delta: true, User: "runner", Host: "local", Port: 22, Directory: "/work", Python: "/bin/python3", Digest: hash(nil)}
	home := t.TempDir()
	save := func() { b, _ := json.Marshal(profile); putInput(t, home, "ssh.json", string(b)) }
	name := filepath.Join(home, "ssh.json")
	profile.Prepared = hash(nil)
	save()
	if w.loadSSH(name) == nil || w.Omissions.TestFiles != 1 {
		t.Fatal("mismatched pin")
	}
	profile.Prepared = rep.Hidden
	save()
	if e = w.loadSSH(name); e != nil || w.Omissions.TestFiles != 0 || w.verifyIndex(ctx) != nil {
		t.Fatal(e)
	}
	putInput(t, dir, "a_test.go", "package x\n// changed\u200d")
	if w.verifyIndex(ctx) == nil {
		t.Fatal("worker input drift")
	}
}
func TestPreparedReceipts(t *testing.T) {
	req := []byte("request")
	r := sshRunner{config: sshProfile{Delta: true, Prepared: hash(nil)}}
	prefix := "verified " + hash(req) + "\n"
	pack := func(body string) []byte {
		var b bytes.Buffer
		b.WriteString(prefix)
		z := gzip.NewWriter(&b)
		_, _ = io.WriteString(z, body)
		if e := z.Close(); e != nil {
			t.Fatal(e)
		}
		return b.Bytes()
	}
	start := `{"Action":"start","Package":"p"}` + "\n"
	run := `{"Action":"run","Package":"p","Test":"TestA"}` + "\n" + `{"Action":"pass","Package":"p","Test":"TestA"}` + "\n"
	end := `{"Action":"pass","Package":"p"}` + "\n"
	data := pack(start + run + run + end)
	original, e := r.report(req, 0, data, nil, fullTest, nil, false)
	if e != nil || !original.Pass || original.PassCount != 2 {
		t.Fatal(original, e)
	}
	smaller, e := r.report(req, 0, pack(start+run+end), nil, fullTest, &original, false)
	if e != nil || smaller.Pass {
		t.Fatal("missing repeated event", e)
	}
	for _, bad := range [][]byte{data[1:], data[:len(data)-1], append(bytes.Clone(data), 0), append(bytes.Clone(data), data[len(prefix):]...), []byte(prefix + start + run + end), pack(start + run), pack(start + strings.Replace(run, "pass", "skip", 1) + end)} {
		if test, e := r.report(req, 0, bad, nil, fullTest, nil, false); e == nil && test.Pass {
			t.Fatal("accepted damaged stream")
		}
	}
}

func TestPreparedControls(t *testing.T) {
	dir, _ := prepFixture(t)
	w, _ := resolved(dir)
	tmp := t.TempDir()
	endpoint := workerEndpoint{User: "runner", Host: "example.org", Parent: "/srv/agent", Python: "/usr/bin/python3", Port: 22, UID: 53071}
	file := filepath.Join(tmp, "host.json")
	write := func(p workerEndpoint) { b, _ := json.Marshal(p); putInput(t, tmp, "host.json", string(b)) }
	write(endpoint)
	if _, e := readEndpoint(file, w); e != nil {
		t.Fatal(e)
	}
	if _, e := readEndpoint(file, tmp); e == nil {
		t.Fatal("in-project operator config")
	}
	for _, field := range []string{"user", "host", "parent", "python", "port", "uid"} {
		bad := endpoint
		switch field {
		case "user":
			bad.User = "-v"
		case "host":
			bad.Host = "bad host"
		case "parent":
			bad.Parent = "/dir/../etc"
		case "python":
			bad.Python = "/bin/python;exit"
		case "port":
			bad.Port = 65536
		case "uid":
			bad.UID = 0
		}
		write(bad)
		if _, e := readEndpoint(file, w); e == nil {
			t.Fatal(field)
		}
	}
	if writeProfile(file, []byte("other")) == nil {
		t.Fatal("overwrote profile")
	}
	if prepare(context.Background(), []string{"--cwd", dir, "--worker", file}) == nil {
		t.Fatal("implicit upload")
	}
	if prepare(context.Background(), []string{"--cwd", dir, "--out", filepath.Join(tmp, "x"), "--go", compilerPath()}) == nil {
		t.Fatal("implicit export")
	}
}

func TestPreparedSessionNeedsFreshEvidence(t *testing.T) {
	w, dir, _ := fixture(t)
	w.indexed = true
	putInput(t, dir, "go.mod", "module example.com/project\n")
	putInput(t, dir, "a_test.go", "package x\n// a\u200db")
	if e := w.start("", false); e != nil {
		t.Fatal(e)
	}
	rep, e := stage(context.Background(), dir, "", "", "")
	if e != nil {
		t.Fatal(e)
	}
	w.remote = &sshProfile{Prepared: rep.Hidden, Base: rep.Base, Delta: true}
	w.Tested = w.version(w.View)
	w.Test = fullTest
	if e = w.save(); e != nil {
		t.Fatal(e)
	}
	if w.Tested == "" {
		t.Fatal("active evidence lost")
	}
	var copy Session
	if e = loadState(filepath.Join(w.folder, w.ID+".json"), &copy); e != nil || copy.Tested != "" {
		t.Fatal("durable pass", e)
	}
	if e = w.start(w.ID, false); e != nil || w.Omissions != (GoOmissions{}) || w.Tested != "" {
		t.Fatal(e, w.Omissions)
	}
	putInput(t, dir, "a_test.go", "package x\n// b\u200da")
	if w.start(w.ID, false) == nil {
		t.Fatal("changed hidden fixture")
	}
}

func TestPreparedStreamLimits(t *testing.T) {
	req := []byte("request")
	r := sshRunner{config: sshProfile{Delta: true, Prepared: hash(nil)}}
	var buf bytes.Buffer
	buf.WriteString("verified " + hash(req) + "\n")
	z := gzip.NewWriter(&buf)
	event := `{"Action":"output","Output":"` + strings.Repeat("x", 64000) + "\"}\n"
	for i := 0; i < 400; i++ {
		if _, e := io.WriteString(z, event); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e := r.report(req, 0, buf.Bytes(), nil, fullTest, nil, false); e == nil {
		t.Fatal("accepted oversized gzip")
	}
	if _, e := r.report(req, 0, buf.Bytes(), nil, "go build ./...", nil, false); e == nil {
		t.Fatal("unexpected build payload")
	}
}

func TestPreparedLinks(t *testing.T) {
	dir, _ := prepFixture(t)
	target := filepath.Join(dir, "icon.png")
	alias := filepath.Join(dir, "linked.png")
	if e := os.Symlink(target, alias); e != nil {
		if e = os.Link(target, alias); e != nil {
			t.Skip("filesystem cannot create test links")
		}
	}
	if _, e := stage(context.Background(), dir, "", "", ""); e == nil {
		t.Fatal("linked input accepted")
	}
}

func TestWorkerWordsStayOutOfIndex(t *testing.T) {
	key := "sk-" + strings.Repeat("a", 24)
	for _, word := range []string{"a task-list-item-with-details", "Mask-with-a-very-long-name", "Petropavlovsk-Kamchatski-time", "Kihithpaniakia" + strings.Repeat("x", 16)} {
		if textOK(word) || workerSignal(word) {
			t.Fatalf("classification of %q", word)
		}
		for _, suffix := range []string{"\n" + key, "-" + key, " password = \"do-not-upload\""} {
			if !workerSignal(word + suffix) {
				t.Fatal("second signal lost")
			}
		}
	}
	for _, s := range []string{key, " " + key, "var=" + key, "xx_" + key, "xx1" + key, "prefix" + "sk-" + strings.Repeat("m", 32), "xxAKIA" + strings.Repeat("N", 16), "token=\"example\"", "x" + key, "abc" + "SK-" + strings.Repeat("q", 17)} {
		if !workerSignal(s) {
			t.Fatal("worker missed signal")
		}
	}
	dir, _ := prepFixture(t)
	putInput(t, dir, "notes.md", "a task-list-item-with-details")
	rep, e := stage(context.Background(), dir, "", "", "")
	if e != nil || rep.Visible != 2 || rep.WorkerOnly != 3 || rep.Flagged != 0 {
		t.Fatal(rep, e)
	}
}

func TestOriginalIssue(t *testing.T) {
	for _, ex := range []struct {
		check Check
		want  string
	}{
		{Check{Pass: true}, ""},
		{Check{skipped: true, PassCount: 3}, "original suite skipped tests (3 passed)"},
		{Check{NoTests: true}, "no original tests passed"},
		{Check{}, "original test events incomplete"},
		{Check{Exit: 1, Output: "untrusted log"}, "original build or suite exited 1 (0 passed)"},
		{Check{Exit: 1, FailedTest: "TestBreak/secret-value", failedSeconds: 2.25}, "original test TestBreak failed after 2.250 s (0 passed)"},
		{Check{Exit: 1, FailedTest: "unexpected name"}, "original test (name withheld) failed after 0.000 s (0 passed)"},
	} {
		if got := originalIssue(ex.check); got != ex.want {
			t.Fatalf("issue %q want %q", got, ex.want)
		}
	}
	b := []byte(`{"Action":"start","Package":"p"}
{"Action":"run","Package":"p","Test":"TestTiming"}
{"Action":"fail","Package":"p","Test":"TestTiming","Elapsed":7.85}
{"Action":"fail","Package":"p"}`)
	c := testReport(b, fullTest, false)
	if got := originalIssue(c); got != "original test TestTiming failed after 7.850 s (0 passed)" {
		t.Fatal(got)
	}
}
