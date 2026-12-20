package picore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestMultipleReplacements(t *testing.T) {
	for _, v := range []struct {
		source string
		edits  []replacement
		want   string
	}{
		{"one two three", []replacement{{"three", "one"}, {"one", "three"}}, "three two one"},
		{"甲乙丙", []replacement{{"甲", "A"}, {"乙", "B"}, {"丙", "C"}}, "ABC"},
		{"a\r\nb\r\n", []replacement{{"a\n", "x\ny\n"}, {"b", "z"}}, "x\r\ny\r\nz\r\n"},
		{"abc", []replacement{{"ab", "1"}, {"bc", "2"}}, ""},
		{"abc", []replacement{{"a", "d"}, {"d", "f"}}, ""},
		{"aaa", []replacement{{"aa", "b"}}, ""},
		{"abc", []replacement{{"a", "d"}, {"a", "f"}}, ""},
		{"abc", []replacement{{"a", strings.Repeat("x", maxFile)}}, ""},
	} {
		got, e := replaceAllExact(v.source, v.edits)
		if got != v.want || (e != nil) != (v.want == "") {
			t.Fatal(got, e)
		}
	}
}
func TestAtomicEditTool(t *testing.T) {
	w, _, _ := fixture(t)
	w.View["x.md"] = "first second"
	w.seen["x.md"] = hash([]byte("first second"))
	ctx := context.Background()
	exec := func(arg string) error {
		_, e := w.execute(ctx, Call{"1", "function", Function{"edit", arg}}, Permit{Edit: true})
		return e
	}
	for _, a := range []string{
		`{"path":"x.md","edits":[]}`,
		`{"path":"x.md","edits":[{"oldText":"first","newText":"xxx"},{"oldText":"unknown","newText":"yyy"}]}`,
		`{"path":"x.md","edits":[{"oldText":"first","newText":"xxx","newText":"x"}]}`,
		`{"path":"x.md","edits":[{"oldText":"first","newText":null}]}`,
		`{"path":"x.md","edits":[{"oldText":"first","newText":"X","Path":"a"}]}`,
		`{"path":"x.md","edits":[{"oldText":"first"}]}`,
		`{"path":"x.md","edits":[{"oldText":"first","newText":"xxx"}],"oldText":"second","newText":"bad"}`,
	} {
		if e := exec(a); e == nil || w.View["x.md"] != "first second" {
			t.Fatal("partial edit", e)
		}
	}
	if e := exec(`{"path":"x.md","edits":[{"oldText":"first","newText":"new"},{"oldText":"second","newText":"value"}]}`); e != nil || w.View["x.md"] != "new value" {
		t.Fatal(e)
	}
	if e := exec(`{"path":"x.md","oldText":"new","newText":"oops"}`); e == nil {
		t.Fatal("stale read")
	}
	w.seen["x.md"] = hash([]byte("new value"))
	if e := exec(`{"path":"x.md","oldText":"new","newText":"legacy"}`); e != nil {
		t.Fatal("backwards compatibility", e)
	}
	desc, _ := json.Marshal(toolset(Permit{Edit: true}))
	if !strings.Contains(string(desc), `"required":["path","edits"]`) {
		t.Fatal("schema")
	}
}

func TestMixedSeams(t *testing.T) {
	for _, tc := range []struct{ src, next, want string }{
		{"head\nold\rsuffix", "a\nb", "head\na\nb\rsuffix"},
		{"head\rold\nsuffix", "", "head\r\n\nsuffix"},
		{"head\rold\nsuffix", "\nnext", "head\r\n\nnext\nsuffix"},
		{"head\rold\rsuffix", "a\nb", "head\ra\rb\rsuffix"},
		{"head\r\nold\nsuffix", "a\nb", "head\r\na\nb\nsuffix"},
	} {
		got, e := replaceAllExact(tc.src, []replacement{{"old", tc.next}})
		if e != nil || got != tc.want {
			t.Fatalf("%q, got %q want %q", tc.src, got, tc.want)
		}
	}
}
