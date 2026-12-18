package picore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadChangeSearch(t *testing.T) {
	w, _, _ := fixture(t)
	ctx := context.Background()
	action := func(name, args string, permit bool) (string, error) {
		return w.execute(ctx, Call{Function: Function{name, args}}, Permit{Edit: permit})
	}
	edit := "{\"path\":\"x.md\",\"oldText\":\"base\",\"newText\":\"edited\"}"
	if _, e := action("edit", edit, true); e == nil {
		t.Fatal("unread")
	}
	if _, e := action("read", "{\"path\":\"x.md\"}", false); e != nil {
		t.Fatal(e)
	}
	if _, e := action("edit", edit, false); e == nil {
		t.Fatal("read only")
	}
	if _, e := action("edit", edit, true); e != nil {
		t.Fatal(e)
	}
	if s, e := action("bash", "{\"command\":\"grep edited\"}", false); e != nil || !strings.Contains(s, "x.md:1") {
		t.Fatal(e, s)
	}
	if _, e := action("write", "{\"path\":\"lib/file.go\",\"content\":\"package lib\"}", true); e != nil {
		t.Fatal(e)
	}
	for _, args := range []string{"{}", "{\"path\":\"x.md\",\"path\":\"z.md\"}", "{\"PATH\":\"x.md\"}", "{\"path\":null}", "{\"path\":\"x.md\"}[]"} {
		if _, e := action("read", args, true); e == nil {
			t.Fatal(args)
		}
	}
	if _, e := action("bash", "{\"command\":\"go test ./...\"}", false); e == nil {
		t.Fatal("no permission")
	}
	if _, e := action("bash", "{\"command\":\"go test ./... ; echo x\"}", true); e == nil {
		t.Fatal("not fixed")
	}
}
func TestResumeExternalChanges(t *testing.T) {
	w, d, _ := fixture(t)
	if os.WriteFile(filepath.Join(d, "x.md"), []byte("external"), 0600) != nil || w.start(w.ID, false) != nil || w.View["x.md"] != "external" {
		t.Fatal("stale view")
	}
	if os.Remove(filepath.Join(d, "x.md")) != nil || w.start(w.ID, false) != nil || len(w.View) != 0 {
		t.Fatal("stale deleted file")
	}
}

func TestGrepSelectedFiles(t *testing.T) {
	view := files{"clip.go": "Frames one", "cue.go": "Frames two", "preview.go": "Frames three", "frames.go": "Frames hidden"}
	for _, term := range []string{"grep Frames clip.go cue.go preview.go", "grep 'Frames one' clip.go", "grep Frames one"} {
		s, e := shellRead(view, nil, term)
		if e != nil || !strings.Contains(s, "clip.go:1 Frames one") || strings.Contains(s, "hidden") {
			t.Fatal(term, s, e)
		}
	}
	for _, arg := range []string{"grep Frames clip.go unknown.go", "grep Frames ../cue.go", "grep Frames *.go", "grep -x Frames", "grep 'unfinished"} {
		if _, e := shellRead(view, nil, arg); e == nil {
			t.Fatal(arg)
		}
	}
}
