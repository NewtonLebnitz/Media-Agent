//go:build linux

package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestInvestigationLimits(t *testing.T) {
	for _, count := range []int{1, 8} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			s := env(t)
			var paths []string
			for j := 0; j < count; j++ {
				name := fmt.Sprintf("file%d.go", j)
				must(t, s.root.WriteFile(name, []byte(brokenFrame), 0600))
				paths = append(paths, name)
			}
			v, e := startInvestigation(s, "check", paths, false)
			must(t, e)
			n := min(dispatchLimit, toolLimit/count)
			for j := 0; j < n; j++ {
				a := readAction{Name: "search_text", Query: fmt.Sprint(j)}
				must(t, researchTurn(bg, s, v.ID, v.Head, &a, nil, ""))
				v = current(t, s, v.ID)
			}
			a := readAction{Name: "search_text", Query: "extra"}
			expect(t, researchTurn(bg, s, v.ID, v.Head, &a, nil, "") != nil)
			v = current(t, s, v.ID)
			expect(t, v.Research.Tools == n*count && v.Research.Calls <= dispatchLimit)
			control(t, s, v, "cancel")
		})
	}
}

func TestInvestigationsCannotCross(t *testing.T) {
	s := env(t)
	v, e := startInvestigation(s, trialGoal, nil, true)
	must(t, e)
	w, e := startInvestigation(s, trialGoal, nil, true)
	must(t, e)
	expect(t, v.Head != w.Head)
	_, e = s.currentStudy(w.ID, v.Head)
	expect(t, e != nil)
	v, e = s.append(v.ID, v.Head, event{Kind: "reserve", Research: &investigationEvent{Request: nonce(), Hash: digest(nil)}})
	must(t, e)
	_, e = s.append(w.ID, w.Head, event{Kind: "observation", Research: &investigationEvent{Request: v.Research.Pending, Finding: &finding{Action: readAction{Name: "list_files"}}}})
	expect(t, e != nil)
	_, e = s.append(v.ID, v.Head, event{Kind: "grant", Epoch: 1})
	expect(t, e != nil)
	_, e = s.append(v.ID, v.Head, event{Kind: "observation", Research: &investigationEvent{Request: nonce(), Finding: &finding{Action: readAction{Name: "list_files"}}}})
	expect(t, e != nil)
	expect(t, current(t, s, w.ID).Research.Calls == 0)
	i := w.Research
	i.Goal = "foreign question"
	_, e = packet(s, w, deepSeek{})
	expect(t, e != nil)
	i.Goal = trialGoal
	i.Inputs[0].File = "private.go"
	_, e = packet(s, w, deepSeek{})
	expect(t, e != nil)
}
func TestToolBoundaries(t *testing.T) {
	a := readAction{Name: "read_file", File: 1, Start: 1, Count: 1}
	for _, size := range []int{0, 1, 4092, 4093, 128 << 10} {
		_, e := perform([][]byte{[]byte(strings.Repeat("x", size))}, a)
		expect(t, (e == nil) == (size > 0 && size <= 4092))
	}
	for _, q := range []string{"\u202e", "\x00", "\x1b[2J", strings.Repeat("X", 121)} {
		expect(t, !(readAction{Name: "search_text", Query: q}).valid())
	}
	out, e := perform([][]byte{[]byte(strings.Repeat("// hit\n", 25))}, readAction{Name: "search_text", Query: "hit"})
	must(t, e)
	expect(t, strings.Contains(out, `"truncated":true`) && strings.Count(out, `"line":`) == 24)
	_, e = perform([][]byte{[]byte("package ?")}, readAction{Name: "find_symbol", Query: "x"})
	expect(t, e != nil)
}
