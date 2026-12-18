package picore

import (
	"context"
	"strings"
	"testing"
)

func TestPiSelectors(t *testing.T) {
	w, _, _ := fixture(t)
	fixtureHistory(w)
	if _, e := w.navigate("/name", "中文检索", true); e != nil {
		t.Fatal(e)
	}
	for cmd, query := range map[string]string{"/tree": "second", "/fork": "another", "/resume": "中文检索", "/model": "v4-pro", "/settings": "Color theme", "/thinking": "max", "/scoped-models": "v4-pro", "/login": "GitHub"} {
		m := w.choices(cmd)
		if m == nil {
			t.Fatal(cmd)
		}
		m.input(input{key: "add", text: query})
		if len(m.matches()) == 0 || !strings.Contains(m.render(), "matches") {
			t.Fatal(cmd)
		}
		if s, ok := m.input(input{key: "submit"}); !ok || !strings.HasPrefix(s, "/") || strings.Contains(s, "\n") {
			t.Fatal(s)
		}
		if s, ok := m.input(input{cancel: true}); s != "" || !ok {
			t.Fatal(cmd)
		}
	}
	m := w.choices("/resume")
	m.input(input{key: "add", text: "no matches"})
	if _, ok := m.input(input{key: "submit"}); ok {
		t.Fatal("no matches")
	}
	if w.choices("/tree 1") != nil || w.choices("/apply") != nil {
		t.Fatal("direct command intercepted")
	}
	for _, cmd := range []string{"/scoped-models deepseek-flash", "/steering all", "/follow-up all", "/auto-retry off", "/auto-compact off"} {
		if _, e := w.local(context.Background(), cmd, true); e != nil {
			t.Fatal(e)
		}
	}
	w.scoped = nil
	w.steerAll = false
	if e := w.configure(); e != nil || !w.steerAll || !w.followAll || !w.noRetry || !w.noCompact || len(w.models()) != 1 {
		t.Fatal("settings not restored", e)
	}
}
