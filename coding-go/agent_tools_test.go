//go:build linux

package main

import "testing"

func TestAgentFirstGate(t *testing.T) {
	v := publicInvestigation()
	expect(t, v.valid())
	read := func(id int) inspectionLine {
		a, e := parseProposal("read_file", encodeAgent(proposal{File: id, Start: 2, Count: 2}))
		must(t, e)
		r := executeProposal(v, a, nil)
		expect(t, r.Read != nil)
		return *r.Read
	}
	refs := []citation{{2, 3}, {4, 3}}
	a, e := parseProposal("finish", encodeAgent(proposal{Text: "inspection only", Evidence: refs}))
	must(t, e)
	expect(t, executeProposal(v, a, nil).Rejected)
	reads := []inspectionLine{read(2)}
	expect(t, executeProposal(v, a, reads).Rejected)
	reads = append(reads, read(4))
	expect(t, executeProposal(v, a, reads).Stop == "finish")
	for _, bad := range [][]citation{{{2, 3}, {2, 2}}, {{2, 3}, {4, 1}}, {{2, 3}, {9, 2}}} {
		expect(t, cite(v, bad, reads) != nil)
	}
	v.Files[3].Code += "\n"
	expect(t, cite(v, refs, reads) != nil)
}
func TestAgentArgumentGate(t *testing.T) {
	for _, p := range [][2]string{{"exec", "{}"}, {"grep", `{"query":"x","query":"y"}`}, {"glob", `{"query":"../a.go"}`}, {"read_file", `{"file":1,"start":1,"count":25}`}, {"finish", `{"text":"pass","evidence":[]}`}, {"list_files", `{"unused":null}`}, {"list_files", `{}{}`}, {"ask_user", `{"text":" "}`}} {
		_, e := parseProposal(p[0], p[1])
		expect(t, e != nil)
	}
}
