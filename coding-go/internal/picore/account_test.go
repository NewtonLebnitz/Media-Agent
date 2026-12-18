package picore

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
)

type gistMock func(*http.Request) (*http.Response, error)

func (m gistMock) RoundTrip(req *http.Request) (*http.Response, error) { return m(req) }
func TestGistPreviewAndConsent(t *testing.T) {
	w, _, _ := fixture(t)
	fixtureHistory(w)
	var preview sharePreview
	key := []byte("synthetic-value-only")
	called := 0
	run := func(code string) error {
		_, e := w.publishShare(context.Background(), &preview, "confirm "+code, key, gistMock(func(r *http.Request) (*http.Response, error) {
			called++
			b, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || r.URL.String() != "https://api.github.com/gists" || r.GetBody != nil || bytes.Contains(b, key) || bytes.Contains(b, []byte("private-field")) || bytes.Contains(b, []byte(w.dir)) || !bytes.Contains(b, []byte(`"public":false`)) {
				t.Error("bad payload")
			}
			return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"html_url":"https://gist.github.com/example/a12345","public":false}`))}, nil
		}))
		return e
	}
	if run("") == nil {
		t.Fatal()
	}
	if _, e := w.prepareShare(&preview); e != nil {
		t.Fatal(e)
	}
	w.Name = "changed"
	if run(preview.code) == nil || called != 0 {
		t.Fatal("stale approval")
	}
	if _, e := w.prepareShare(&preview); e != nil {
		t.Fatal(e)
	}
	code := preview.code
	if run(code) != nil || called != 1 || run(code) == nil || called != 1 {
		t.Fatal("one shot")
	}
	w.History[0].Content = "sk-" + strings.Repeat("x", 21)
	if _, e := w.prepareShare(&preview); e == nil {
		t.Fatal("sensitive content")
	}
	if _, e := issueLink(w.History[0].Content); e == nil {
		t.Fatal("sensitive issue")
	}
	if link, e := issueLink("a&body=b"); e != nil || !strings.Contains(link, "a%26body%3Db") {
		t.Fatal("unescaped input")
	}
}
func TestLoginControls(t *testing.T) {
	w, _, _ := fixture(t)
	d := desk{}
	var fn Provider
	do := func(cmd string) string {
		s, e := d.action(context.Background(), w, cmd, &fn)
		if e != nil {
			return "error"
		}
		return s
	}
	if do("/login deepseek") != "error" || d.capture != "" {
		t.Fatal("offline login")
	}
	w.online = true
	dummy := "sk-" + strings.Repeat("x", 22)
	if do("/login "+dummy) != "error" || d.capture != "" {
		t.Fatal("inline credential")
	}
	for _, val := range []string{dummy + "\n/bad", strings.Repeat("x", 257), ""} {
		do("/login deepseek")
		d.input(w, input{key: "add", text: val}, &fn)
		d.input(w, input{key: "submit"}, &fn)
		if fn != nil || d.capture != "" {
			t.Fatal("invalid paste")
		}
	}
	do("/login deepseek")
	d.input(w, input{key: "add", text: dummy}, &fn)
	old := d.secret
	d.input(w, input{cancel: true}, &fn)
	if !bytes.Equal(old, make([]byte, len(old))) || fn != nil {
		t.Fatal("cancel")
	}
	do("/login deepseek")
	d.input(w, input{key: "add", text: dummy}, &fn)
	d.input(w, input{key: "submit"}, &fn)
	if fn == nil || do("/logout") == "error" || fn != nil {
		t.Fatal("logout")
	}
	if runtime.GOOS == "windows" {
		do("/login deepseek save")
		d.input(w, input{key: "add", text: dummy}, &fn)
		msg := d.input(w, input{key: "submit"}, &fn)
		data, e := os.ReadFile(w.managedKey())
		if e != nil || bytes.Contains(data, []byte(dummy)) || fn == nil || !d.managed {
			t.Fatal(e, msg)
		}
		if storeKey(w.managedKey(), []byte(dummy)) == nil {
			t.Fatal("overwrote")
		}
		do("/logout")
		if fn == nil || d.logoutCode == "" || do("/logout deepseek invalid") != "error" {
			t.Fatal("no confirmation")
		}
		do("/logout deepseek " + d.logoutCode)
		if _, e = os.Stat(w.managedKey()); !os.IsNotExist(e) || fn != nil {
			t.Fatal("saved login remained")
		}
	}
}
func TestClipboardInterface(t *testing.T) {
	var got string
	text := "你好\ncode"
	if _, e := copyAnswer(text, func(s string) error { got = s; return nil }); got != text || e != nil {
		t.Fatal(e)
	}
	if out, e := copyAnswer(text, func(string) error { return errors.New("clipboard unavailable") }); e != nil || !strings.Contains(out, text) {
		t.Fatal("fallback")
	}
}
