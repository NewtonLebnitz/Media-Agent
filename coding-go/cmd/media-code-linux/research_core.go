//go:build linux

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

const trialCalls = 4
const trialGoal = "In these two public Go files (IDs 1 and 2, both under 10 lines), why can a subtitle disappear early? Read both files, cite the cause and propose a check. Do not modify code."

// A separate immutable sample is the only network-eligible source in this alpha.
// Never open files from the workspace to populate a trial request.
func publicSample() [][]byte {
	return [][]byte{[]byte("package subtitles\nfunc Visible(nowMS,endMS int) bool {\n return nowMS < deadline(endMS)\n}\n"),
		[]byte("package subtitles\nfunc deadline(ms int) int {\n return ms / 1000 * 1000\n}\n")}
}
func trialInputs() []input {
	b := publicSample()
	return []input{{"visible.go", digest(b[0])}, {"deadline.go", digest(b[1])}}
}

type investigation struct {
	Goal                                                        string
	Inputs                                                      []input
	PublicTrial                                                 bool
	Calls, Tools, Unknown, InputTokens, OutputTokens, ElapsedMS int
	Pending, PayloadHash                                        string
	History                                                     []finding
}
type finding struct {
	Action   readAction
	Answer   string
	LastLine int
	Usage    receipt
	Millis   int
}

func (i *investigation) limit() int {
	if i.PublicTrial {
		return trialCalls
	}
	return dispatchLimit
}
func (i *investigation) allowedTrial() bool {
	if !i.PublicTrial || i.Goal != trialGoal || len(i.Inputs) != 2 {
		return false
	}
	for n, f := range trialInputs() {
		if i.Inputs[n] != f {
			return false
		}
	}
	for _, h := range i.History {
		if h.Answer != "" && !sampleAnswer(h.Answer) {
			return false
		}
	}
	return true
}
func sampleAnswer(text string) bool {
	return text == "Use milliseconds." || text == "Assume a half-open interval."
}

func (i *investigation) cost(a readAction) int {
	if a.Name == "search_text" || a.Name == "find_symbol" {
		return len(i.Inputs)
	}
	return 1
}

// One host step for live, local, portable and recorded decisions. Callers
// choose the input snapshot and commit only after their own final guards.
func (i *investigation) evaluate(files [][]byte, f *finding) (string, error) {
	a := f.Action
	if a.valid() && a.Name == "read_file" && a.File <= len(files) {
		f.LastLine = min(len(linesOf(files[a.File-1])), a.Start+a.Count-1)
	}
	if !i.accept(*f) {
		return "", errAction
	}
	return perform(files, a)
}

func (i *investigation) accept(f finding) bool {
	a := f.Action
	if !a.valid() || a.File > len(i.Inputs) || i.Tools+i.cost(a) > toolLimit || f.Answer != "" || f.Millis < 0 || f.Millis > 300000 {
		return false
	}
	if i.PublicTrial {
		if !f.Usage.valid() {
			return false
		}
	} else if f.Usage != (receipt{}) {
		return false
	}
	if a.Name == "read_file" {
		if f.LastLine < a.Start || f.LastLine >= a.Start+a.Count {
			return false
		}
	} else if f.LastLine != 0 {
		return false
	}
	seen := map[int]bool{}
	cited := false
	for _, h := range i.History {
		if i.PublicTrial && f.Usage.ResponseHash == h.Usage.ResponseHash {
			return false
		}
		if h.Action.Name == "read_file" {
			seen[h.Action.File] = true
		}
		if h.Action == a {
			return false
		}
		if h.Action.Name == "read_file" && h.Action.File == a.File && a.Line >= h.Action.Start && a.Line <= h.LastLine {
			cited = true
		}
	}
	return a.Name != "finish" || (cited && (!i.PublicTrial || len(seen) == len(i.Inputs)))
}

func (i *investigation) context(files [][]byte) (inquiry, error) {
	in := inquiry{Goal: i.Goal, Remaining: i.limit() - i.Calls}
	for _, h := range i.History {
		result, e := perform(files, h.Action)
		if e != nil {
			return in, e
		}
		if h.Action.Name == "ask_user" {
			result = h.Answer
		}
		in.History = append(in.History, reading{h.Action, result})
	}
	return in, nil
}

const maxBytes = 128 << 10

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func hexID(s string, n int) bool {
	_, err := hex.DecodeString(s)
	return err == nil && len(s) == n && s == strings.ToLower(s)
}

const maxSources = 8
const dispatchLimit = 12
const toolLimit = 30

type input struct{ File, Hash string }
