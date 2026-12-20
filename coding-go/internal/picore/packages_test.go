package picore

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalPackage(t *testing.T) {
	w, d, _ := fixture(t)
	add := func(name, body string) {
		t.Helper()
		path := filepath.Join(d, ".pi", name)
		if os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path, []byte(body), 0600) != nil {
			t.Fatal(path)
		}
	}
	add("settings.json", `{"packages":["./kits/color","npm:skip"]}`)
	add("keybindings.json", `{"tui.editor.undo":["alt+z"],"tui.input.submit":"alt+w"}`)
	add("kits/color/themes/sea.json", `{"colors":{"accent":10}}`)
	add("kits/color/prompts/lint.md", "Check $1")
	add("kits/color/skills/grade/SKILL.md", "test")
	add("kits/color/extensions/never.ts", "throw 1")
	add("APPEND_SYSTEM.md", "team rules")
	if _, e := w.configureCommand("/trust", "on", true); e != nil {
		t.Fatal(e)
	}
	if msg, e := w.expand("/lint file"); e != nil || msg != "Check file" {
		t.Fatal(msg, e)
	}
	c := w.resources
	if len(c.Themes) != 1 || len(c.Skills) != 1 || len(c.Packages) != 1 || c.Skipped != 1 || !strings.Contains(c.context(), "team rules") || len(c.Bindings) != 1 || c.Bindings["alt+z"] != "undo" {
		t.Fatal(c)
	}
	w.launch.noExtensions = true
	if e := w.configure(); e != nil || len(w.resources.Packages) != 0 {
		t.Fatal(e)
	}
	add("settings.json", `{"packages":["./../escape"]}`)
	if _, e := discover(d, w.View); e == nil {
		t.Fatal("escaped package directory")
	}
}
func TestEditorJump(t *testing.T) {
	ed := editor{}
	ed.remember("older")
	driveKeys(&ed, "hello界a\x01\x1d界")
	if ed.pos != 5 || string(ed.line) != "hello界a" {
		t.Fatal(ed)
	}
	driveKeys(&ed, "\x1b\x1de")
	if ed.pos != 1 {
		t.Fatal(ed)
	}
	driveKeys(&ed, "\x1b[1;5A")
	if string(ed.line) != "older" {
		t.Fatal(ed)
	}
}
func TestInlineImages(t *testing.T) {
	w, d, _ := fixture(t)
	fixtureImage(t, d)
	src, _ := os.ReadFile(filepath.Join(d, "图 1.png"))
	img := ImageContent{"image", base64.StdEncoding.EncodeToString(src), "image/png"}
	if _, err := w.prepareParts("check", []ImageContent{img}); err == nil {
		t.Fatal("no opt in")
	}
	w.images = true
	invalid := img
	invalid.MimeType = "image/jpeg"
	if _, err := w.prepareParts("check", []ImageContent{img, invalid}); err == nil || w.pendingImage != nil {
		t.Fatal("partial")
	}
	line, _ := json.Marshal(record{"type": "prompt", "message": "identify", "images": []ImageContent{img}})
	var out bytes.Buffer
	requests := 0
	provider := func(ctx context.Context, b []byte, emit func(string)) (answer, error) {
		requests++
		if !bytes.Contains(b, []byte("data:image/png;base64,")) {
			t.Fatal("missing image")
		}
		return answer{Message{Role: "assistant", Content: "ok"}, 23, 5}, nil
	}
	if err := wire(context.Background(), w, provider, Permit{}, "rpc", "", bytes.NewReader(line), &out); err != nil || requests != 1 || strings.Contains(out.String(), "base64") {
		t.Fatal(err, requests, out.String())
	}
}
