package picore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineModuleSelection(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	stem := "example.org/mod/@v/v1.2.3"
	put := func(n, b string) {
		f := filepath.Join(source, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(f), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(stem+".mod", "module example.org/mod\n")
	put(stem+".zip", "sample")
	put(stem+".info", "unrelated origin")
	put("other.org/module/@v/v1.0.0.zip", "unrelated")
	sum := func(n, v string) string { return n + " " + v + " h1:" + strings.Repeat("A", 43) + "=\r\n" }
	both := func(n string) string { return sum(n, "v1.2.3/go.mod") + sum(n, "v1.2.3") }
	view := files{"go.mod": "module example.org/p\n", "go.sum": both("example.org/mod")}
	check := func(dir string, v files, want bool, fail bool) string {
		t.Helper()
		t.Setenv(moduleSource, dir)
		out := filepath.Join(t.TempDir(), "out")
		ok, err := stageModules(context.Background(), v, out)
		if ok != want || (err != nil) != fail {
			t.Fatalf("staged %v, err %v", ok, err)
		}
		if !want && !fail {
			if _, e := os.Stat(out); !os.IsNotExist(e) {
				t.Fatal("unexpected files")
			}
		}
		return out
	}
	check("", view, false, false)
	check("relative", view, false, true)
	check(source, files{}, false, false)
	for _, s := range []string{"", sum("example.org/mod", "v1.2.3"), sum("example.org/mod", "v1.2.3/go.mod"), both("../escape"), both("example.org/../../escape"), both("missing.org/mod"), both("example.org/mod\\bad"), sum("example.org/mod", "../v1.2.3")} {
		check(source, files{"go.mod": view["go.mod"], "go.sum": s}, false, false)
	}
	view["go.sum"] += both("example.org/mod") + both("absent.org/mod")
	out := check(source, view, true, false)
	expected := map[string]string{".mod": "module example.org/mod\n", ".zip": "sample", ".info": `{"Version":"v1.2.3"}`}
	for ext, want := range expected {
		b, err := os.ReadFile(filepath.Join(out, stem+ext))
		if err != nil || string(b) != want {
			t.Fatalf("%s got %q, err %v", ext, b, err)
		}
	}
	if _, e := os.Stat(filepath.Join(out, "other.org")); !os.IsNotExist(e) {
		t.Fatal("unrequested module staged")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := stageModules(ctx, view, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	put(stem+".mod", strings.Repeat("x", (256<<10)+1))
	check(source, view, false, true)
	put(stem+".mod", "module example.org/mod")
	f, err := os.OpenFile(filepath.Join(source, stem+".zip"), os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxModuleBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	check(source, view, false, true)
}

func TestModuleOutputPreservesTestEvidence(t *testing.T) {
	const id = "example.org/lib v1.2.3"
	const notice = "go: downloading " + id + "\n"
	const events = `{"Action":"start","Package":"p"}
{"Action":"run","Package":"p","Test":"TestChecked"}
{"Action":"pass","Package":"p","Test":"TestChecked"}
{"Action":"pass","Package":"p"}`
	view := files{"go.sum": id + " h1:" + strings.Repeat("A", 43) + "=\n"}
	evaluate := func(s string, enabled, success bool) bool {
		return testReport(moduleOutput([]byte(s), view, enabled), fullTest, success).Pass
	}
	if !evaluate(notice+events, true, true) || evaluate(notice+events, false, true) || evaluate(notice+events, true, false) {
		t.Fatal("mixed output evidence")
	}
	for _, s := range []string{notice, notice + "unexpected text\n" + events, "go: downloading other v0.1.0\n" + events, events + "\n" + notice, notice + "go: checksum mismatch\n" + events} {
		if evaluate(s, true, true) {
			t.Fatal("accepted incomplete or malformed test output")
		}
	}
}

func TestStreamedArchiveBounds(t *testing.T) {
	dir := t.TempDir()
	stem := "v1.2.3"
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	archive := strings.Repeat("abcd", (128<<10)+1)
	for ext, data := range map[string]string{".zip": archive, ".mod": "module example.org/mod"} {
		if err := os.WriteFile(filepath.Join(dir, stem+ext), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	total := int64(len(archive) + len("module example.org/mod"))
	ctx := context.Background()
	name := filepath.Join(t.TempDir(), stem)
	if _, err := stagePair(ctx, root, stem, name, total-1); err != errModules {
		t.Fatal("combined limit", err)
	}
	n, err := stagePair(ctx, root, stem, name, total)
	if n != total || err != nil {
		t.Fatal(n, err)
	}
	if _, err := stagePair(ctx, root, stem, name, total); err != errModules {
		t.Fatal("overwrote existing stage")
	}
	if data, err := os.ReadFile(name + ".zip"); err != nil || string(data) != archive {
		t.Fatal("archive changed", err)
	}
}
