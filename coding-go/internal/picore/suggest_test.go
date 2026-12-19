package picore

import (
	"strings"
	"testing"
)

func TestSuggestions(t *testing.T) {
	w, d, _ := fixture(t)
	ed := editor{}
	w.View["src/test file.go"] = "x"
	w.View["src/other.go"] = "y"
	for _, tt := range []struct {
		in   string
		want string
	}{{"/thk", "/thinking "}, {"explain @tfg", "explain @\"src/test file.go\" "}, {"@\"src/test f", "@\"src/test file.go\" "}, {"/model deepseek-f", "/model deepseek-flash "}} {
		ed.set(tt.in)
		if got := ed.complete(w); got != "" || string(ed.line) != tt.want {
			t.Fatal(got, string(ed.line))
		}
	}
	ed.set("edit @x.mdd later")
	ed.pos = 9
	ed.popup = ed.choices(w, false)
	ed.applySuggestion()
	if string(ed.line) != "edit @x.md later" {
		t.Fatal(string(ed.line))
	}
	ed.edit(input{key: "undo"})
	if string(ed.line) != "edit @x.mdd later" {
		t.Fatal("undo")
	}
	fixtureImage(t, d)
	w.images = true
	ed.restore(w)
	ed.set("@图")
	if ed.complete(w) != "" || string(ed.line) != "@\"图 1.png\" " {
		t.Fatal("image")
	}
}
func TestSuggestionControl(t *testing.T) {
	w, _, _ := fixture(t)
	var ed editor
	ed.set("/s")
	ed.popup = ed.choices(w, false)
	if len(ed.hintLines(4)) != 4 || !ed.suggestKey(w, input{key: "down"}) || !ed.suggestKey(w, input{key: "submit"}) || !strings.HasSuffix(string(ed.line), " ") {
		t.Fatal("not inserted")
	}
	ed.set("/quit")
	ed.popup = ed.choices(w, false)
	if ed.suggestKey(w, input{key: "submit"}) {
		t.Fatal("exact command intercepted")
	}
	ed.set("find")
	ed.remember("please find me")
	ed.remember("/apply")
	ed.suggestKey(w, input{key: "recall"})
	ed.suggestKey(w, input{key: "submit"})
	if string(ed.line) != "please find me" {
		t.Fatal(string(ed.line))
	}
	ed.set("/")
	ed.popup = ed.choices(w, false)
	ed.suggestKey(w, input{cancel: true})
	if string(ed.line) != "/" || ed.popup != nil {
		t.Fatal("lost draft")
	}
}
