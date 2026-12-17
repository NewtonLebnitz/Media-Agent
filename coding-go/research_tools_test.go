//go:build linux

package main

import (
	"strings"
	"testing"
)

func TestReadOnlySurface(t *testing.T) {
	files := [][]byte{[]byte("package x\n//line outside.go:400\nfunc End() bool {return false}\n"), []byte("package x\n// End in a comment\n")}
	for _, tc := range []struct{ name, args, contains string }{
		{"list_files", "{}", "lines"},
		{"find_symbol", `{"query":"End"}`, `"line":3`},
		{"search_text", `{"query":"comment"}`, `"file":2`},
		{"read_file", `{"file":1,"start":2,"count":2}`, "return false"},
		{"ask_user", `{"text":"Inclusive end?"}`, "Inclusive"},
	} {
		a, e := decodeTool(tc.name, tc.args)
		must(t, e)
		got, e := perform(files, a)
		must(t, e)
		if !strings.Contains(got, tc.contains) {
			t.Fatalf("%s: %s", tc.name, got)
		}
		if tc.name == "find_symbol" && strings.Contains(got, `"file":2`) {
			t.Fatal("matched a comment")
		}
	}
	for _, tc := range [][2]string{
		{"apply", "{}"}, {"read_file", `{"file":"../x.go","start":1,"count":1}`},
		{"read_file", `{"file":1,"file":2,"start":1,"count":1}`},
		{"read_file", `{"file":1,"File":2,"start":1,"count":1}`},
		{"read_file", `{"file":1,"start":1,"count":1,"path":null}`},
		{"read_file", `{"file":0,"start":1,"count":1}`}, {"read_file", `{"file":1,"start":1,"count":25}`},
		{"ask_user", `{"text":" "}`}, {"search_text", `{"query":""}`}, {"list_files", "{}{}"},
		{"list_files", "null"}, {"finish", `{"file":1,"line":1,"text":"x","url":"x"}`},
	} {
		if _, err := decodeTool(tc[0], tc[1]); err == nil {
			t.Fatal("unexpected tool accepted", tc)
		}
	}
	for _, a := range []readAction{{Name: "read_file", File: 3, Start: 1, Count: 1}, {Name: "read_file", File: 1, Start: 4, Count: 1}} {
		if _, err := perform(files, a); err == nil {
			t.Fatal("read outside range")
		}
	}
}
