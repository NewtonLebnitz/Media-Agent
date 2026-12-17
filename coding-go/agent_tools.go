//go:build linux

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
)

// Tool arguments never contain filesystem paths, request credentials or
// permissions. A model selects one operation on an immutable source view.
type sourceUnit struct{ Name, Code string }
type investigationView struct {
	Goal  string
	Files []sourceUnit
}

func (v investigationView) valid() bool {
	if !plain(v.Goal, 1024) || len(v.Files) == 0 || len(v.Files) > maxSources {
		return false
	}
	seen := map[string]bool{}
	for _, f := range v.Files {
		if !plain(f.Name, 128) || !strings.HasSuffix(f.Name, ".go") || strings.ContainsAny(f.Name, "/\\:\n\t") || strings.HasPrefix(f.Name, ".") || seen[f.Name] || !plain(f.Code, maxBytes) {
			return false
		}
		seen[f.Name] = true
	}
	return true
}

func publicInvestigation() investigationView {
	return investigationView{
		Goal: "A caption with an end time of 2.75 seconds is already missing at 2500 milliseconds. Why? Locate the cause across the code, give a numerical boundary check and explain what remains unverified. Do not edit or run the code.",
		Files: []sourceUnit{
			{"style.go", "package captions\nfunc opacity(active bool) int {\n if active { return 100 }\n return 0\n}\n"},
			{"render.go", "package captions\nfunc Visible(c Cue, nowMS int64) bool {\n return c.StartMS <= nowMS && nowMS < cutoff(c.EndSeconds)\n}\n"},
			{"layout.go", "package captions\n// Layout handles only line wrapping.\nfunc maxColumns() int { return 42 }\n"},
			{"clock.go", "package captions\nfunc cutoff(seconds float64) int64 {\n return int64(seconds) * 1000\n}\n"},
			{"cue.go", "package captions\ntype Cue struct {\n StartMS int64\n EndSeconds float64\n}\n"},
		}}
}

type citation struct {
	File int `json:"file"`
	Line int `json:"line"`
}
type proposal struct {
	Name     string     `json:"-"`
	File     int        `json:"file,omitempty"`
	Start    int        `json:"start,omitempty"`
	Count    int        `json:"count,omitempty"`
	Query    string     `json:"query,omitempty"`
	Text     string     `json:"text,omitempty"`
	Evidence []citation `json:"evidence,omitempty"`
	Plan     string     `json:"plan,omitempty"`
}
type functionRule struct {
	name, description string
	required          []string
}

var decisionTools = []functionRule{
	{"list_files", "List the permitted numeric file IDs and base names.", []string{}},
	{"glob", "Match Go base names against one simple pattern.", []string{"query"}},
	{"grep", "Search for one literal. Returns positions, not evidence.", []string{"query"}},
	{"find_symbol", "Find candidate Go declarations by exact name.", []string{"query"}},
	{"read_file", "Read physical lines. Use file ID, start at 1, count 1 to 24. Only these lines are evidence.", []string{"file", "start", "count"}},
	{"ask_user", "Ask one necessary clarification and stop.", []string{"text"}},
	{"report_insufficient", "Stop with the missing evidence and the next useful check.", []string{"text"}},
	{"finish", "Report an inspection only. Cite lines from at least two different files you actually read. Include cause, numerical check and limitations.", []string{"text", "evidence"}},
}

func parseProposal(name, args string) (proposal, error) {
	return parseForScope(name, args, maxSources, 2)
}
func parseForScope(name, args string, files, minimum int) (proposal, error) {
	var a proposal
	raw := []byte(args)
	if len(raw) > 4096 || !uniqueObject(raw) {
		return a, errAction
	}
	var obj map[string]json.RawMessage
	d := json.NewDecoder(strings.NewReader(args))
	d.DisallowUnknownFields()
	if d.Decode(&a) != nil || json.Unmarshal(raw, &obj) != nil {
		return proposal{}, errAction
	}
	for _, spec := range decisionTools {
		if name != spec.name {
			continue
		}
		if _, ok := obj["plan"]; ok {
			if !plain(a.Plan, 240) {
				return proposal{}, errAction
			}
			delete(obj, "plan")
		}
		if len(obj) != len(spec.required) {
			return proposal{}, errAction
		}
		for _, key := range spec.required {
			if _, ok := obj[key]; !ok {
				return proposal{}, errAction
			}
		}
		a.Name = name
		switch name {
		case "read_file":
			if a.File < 1 || a.File > files || a.Start < 1 || a.Start > maxBytes || a.Count < 1 || a.Count > 24 {
				return proposal{}, errAction
			}
		case "glob", "grep", "find_symbol":
			if !plain(a.Query, 120) || strings.ContainsAny(a.Query, "\r\n") {
				return proposal{}, errAction
			}
			if name == "glob" {
				if strings.ContainsAny(a.Query, "/\\:") || strings.Contains(a.Query, "..") {
					return proposal{}, errAction
				}
				if _, err := path.Match(a.Query, ""); err != nil {
					return proposal{}, errAction
				}
			}
		case "finish":
			if len(a.Evidence) < minimum || len(a.Evidence) > 6 || !plain(a.Text, 1800) {
				return proposal{}, errAction
			}
		case "ask_user", "report_insufficient":
			if !plain(a.Text, 720) {
				return proposal{}, errAction
			}
		}
		return a, nil
	}
	return proposal{}, errAction
}
func encodeAgent(x any) string { b, _ := json.Marshal(x); return string(b) }

type inspectionLine struct {
	File       int
	Name, Hash string
	Start, End int
}
type actionResult struct {
	Observation string
	Read        *inspectionLine `json:",omitempty"`
	Stop        string          `json:",omitempty"`
	Rejected    bool            `json:",omitempty"`
}

func correction(reason string) actionResult { return actionResult{Observation: reason, Rejected: true} }
func cite(v investigationView, refs []citation, reads []inspectionLine) error {
	return citeMinimum(v, refs, reads, 2)
}
func citeMinimum(v investigationView, refs []citation, reads []inspectionLine, minimum int) error {
	found := map[int]bool{}
	for _, r := range refs {
		if r.File < 1 || r.File > len(v.Files) || r.Line <= 0 {
			return errAction
		}
		file := v.Files[r.File-1]
		ok := false
		for _, read := range reads {
			if read.File == r.File && read.Name == file.Name && read.Hash == digest([]byte(file.Code)) && read.Start <= r.Line && r.Line <= read.End {
				ok = true
				break
			}
		}
		if !ok {
			return errAction
		}
		found[r.File] = true
	}
	if len(found) < minimum {
		return errAction
	}
	return nil
}
func executeProposal(v investigationView, a proposal, reads []inspectionLine) actionResult {
	switch a.Name {
	case "ask_user", "report_insufficient":
		return actionResult{Stop: a.Name, Observation: a.Text}
	case "finish":
		if cite(v, a.Evidence, reads) != nil {
			return correction("Unverified citations. Only cite physical lines read from at least two distinct files. Read them first or report insufficient evidence.")
		}
		return actionResult{Stop: "finish", Observation: "References checked. No code was executed."}
	case "list_files", "glob":
		var names []string
		for n, f := range v.Files {
			if a.Name == "glob" {
				if match, _ := path.Match(a.Query, f.Name); !match {
					continue
				}
			}
			names = append(names, fmt.Sprintf("%d %s (%d lines)", n+1, f.Name, len(linesOf([]byte(f.Code)))))
		}
		if len(names) == 0 {
			return actionResult{Observation: "No matching names in scope."}
		}
		return actionResult{Observation: strings.Join(names, "\n")}
	}
	var files [][]byte
	for _, f := range v.Files {
		files = append(files, []byte(f.Code))
	}
	name := a.Name
	if name == "grep" {
		name = "search_text"
	}
	old := readAction{Name: name, File: a.File, Start: a.Start, Count: a.Count, Query: a.Query}
	if !old.valid() || old.File > len(files) {
		return correction("Invalid source reference. Use list_files for the permitted file IDs.")
	}
	result, err := perform(files, old)
	if err != nil {
		return correction("Cannot inspect that range or declaration. Check file ID and physical lines or narrow the request.")
	}
	if name != "read_file" {
		return actionResult{Observation: result}
	}
	return readPhysical(v.Files[a.File-1], a)
}
func readPhysical(f sourceUnit, a proposal) actionResult {
	lines := linesOf([]byte(f.Code))
	if a.Start < 1 || a.Start > len(lines) {
		return correction("Check the file length and line range.")
	}
	end := min(len(lines), a.Start+a.Count-1)
	var text strings.Builder
	text.WriteString("File " + strconv.Itoa(a.File) + " " + f.Name + "\n")
	for i := a.Start; i <= end; i++ {
		fmt.Fprintf(&text, "%d %s\n", i, lines[i-1])
	}
	if text.Len() > 4096 {
		return correction("Too many bytes. Ask for fewer lines.")
	}
	return actionResult{Observation: text.String(), Read: &inspectionLine{a.File, f.Name, digest([]byte(f.Code)), a.Start, end}}
}

var errSession = errors.New("agent session unavailable or inconsistent; inspect its existing receipt")
