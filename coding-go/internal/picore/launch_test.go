package picore

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLaunchFilters(t *testing.T) {
	w, d, _ := fixture(t)
	w.launch = launchOptions{models: model, noContext: true, noSkills: true, noTemplates: true, noSession: true, system: "Keep it short"}
	if e := w.launch.validate(); e != nil {
		w.launch.provider = "deepseek"
		if w.launch.validate() != nil {
			t.Fatal(e)
		}
	}
	if e := w.start("", false); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(w.folder, w.ID+".json")); !os.IsNotExist(e) {
		t.Fatal("session persisted")
	}
	if _, e := w.apply(); e == nil {
		t.Fatal("temporary apply")
	}
	if e := w.start(w.ID, false); e == nil {
		t.Fatal("temporary resume")
	}
	if len(w.models()) != 1 || !strings.Contains(w.guidance(), w.launch.system) {
		t.Fatal(d)
	}
	c := w.launch.filter(catalog{Templates: []resource{{}}, Skills: []resource{{}}, Instructions: []resource{{}}, Readable: files{"xx": "content"}})
	if len(c.Templates)+len(c.Skills)+len(c.Instructions)+len(c.Readable) != 0 {
		t.Fatal(c)
	}
}
func TestStdinPrompt(t *testing.T) {
	o := launchOptions{stdin: true}
	for _, s := range []string{"!ls", "/quit", strings.Repeat("界", promptLimit)} {
		if _, e := o.prompt("", strings.NewReader(s)); e == nil {
			t.Fatal("accepted invalid input")
		}
	}
	if got, e := o.prompt("ask", strings.NewReader("body\r\n")); e != nil || got != "body\n\nask" {
		t.Fatal(got, e)
	}
}
func TestNormalizedReplacements(t *testing.T) {
	for _, tc := range []struct{ source, old, next, want string }{
		{"A\r\nB\nC\r\n", "B\nC", "D\nE", "A\r\nD\nE\r\n"},
		{"A\r\nB\nC", "A\nB", "E\nF", "E\r\nF\nC"},
		{"a “你”–b\r\nx", "\"你\"-b", "ok", "a ok\r\nx"},
		{"a\u00a0b\t \r\nz", "a b\nz", "c\nd", "c\r\nd"},
		{"“x” ‘y’\n‘unrelated’", "'y'", "yes", "“x” yes\n‘unrelated’"},
	} {
		got, e := replaceAllExact(tc.source, []replacement{{tc.old, tc.next}})
		if e != nil || got != tc.want {
			t.Fatal(got, e)
		}
	}
	for _, edits := range [][]replacement{{{"'v'", "two"}}, {{"—", "-"}, {"-", "new"}}, {{" ", "x"}}} {
		if _, e := replaceAllExact("‘v’ ‘v’ —", edits); e == nil {
			t.Fatal("ambiguous", edits)
		}
	}
}

func TestExplicitResources(t *testing.T) {
	w, d, _ := fixture(t)
	for name, body := range map[string]string{"inspect.md": "Inspect $1", "sun.json": `{"colors":{"accent":11}}`, "AGENTS.md": "not trusted"} {
		if err := os.WriteFile(filepath.Join(d, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	opts := launchOptions{}
	f := flag.NewFlagSet("test", flag.ContinueOnError)
	opts.flags(f)
	if err := f.Parse([]string{"--no-themes", "--theme", "sun.json", "--use-theme", "sun", "--no-prompt-templates", "--prompt-template", "inspect.md", "--session-id", "012345678901234567890123"}); err != nil {
		t.Fatal(err)
	}
	w.launch = opts
	if e := w.launchSession("", false); e != nil {
		t.Fatal(e)
	}
	if w.ID != opts.sessionID || w.options.Trusted || w.themeName() != "sun" || strings.Contains(w.resources.context(), "not trusted") {
		t.Fatal("overbroad loading")
	}
	if text, e := w.expand("/inspect go"); e != nil || text != "Inspect go" {
		t.Fatal(text, e)
	}
	if e := w.launchSession("", false); e != nil || w.ID != opts.sessionID {
		t.Fatal("resume", e)
	}
	if e := f.Set("theme", "../escape.json"); e == nil {
		t.Fatal("escape")
	}
}
func TestTemporaryUsage(t *testing.T) {
	w, _, _ := fixture(t)
	w.launch.noSession = true
	if e := w.start("", false); e != nil {
		t.Fatal(e)
	}
	w.addPrompt("private input", "")
	w.Pending = true
	w.Requests = 1
	if e := w.save(); e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(filepath.Join(w.folder, "usage-"+w.ID+".json"))
	if e != nil || strings.Contains(string(data), "private input") || !strings.Contains(string(data), "pending") {
		t.Fatal("receipt")
	}
}
