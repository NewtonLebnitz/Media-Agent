//go:build linux

package main

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

const reviewBatch = 3
const reviewTools = 18
const reviewScan = 8 << 20
const reviewPage = 10

type reviewCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}
type reviewStep struct {
	Turn     int
	Name, ID string
	Result   actionResult
}
type reviewProgress struct {
	Status, Plan, Text                     string
	Turns, Actions, Refused, Scanned, Idle int
	Reads                                  []inspectionLine
	References                             []citation
	Steps                                  []reviewStep
	seen                                   map[string]bool
}
type reviewAction struct {
	proposal
	offset int
	scan   int
	key    string
}

func reviewIndex(v investigationView) string {
	var b strings.Builder
	for i, f := range v.Files {
		fmt.Fprintf(&b, "%d %s (%d lines)\n", i+1, f.Name, len(linesOf([]byte(f.Code))))
	}
	return b.String()
}

func parseReviewAction(c reviewCall, s reviewScope) (reviewAction, error) {
	var x reviewAction
	raw := []byte(c.Arguments)
	if !plain(c.ID, 160) || strings.ContainsAny(c.ID, "\r\n\t") || !cleanReviewText(c.Arguments, 4096) || !uniqueObject(raw) {
		return x, errAction
	}
	args := c.Arguments
	if c.Name == "grep" || c.Name == "find_symbol" || c.Name == "glob" {
		var obj map[string]json.RawMessage
		if json.Unmarshal(raw, &obj) != nil {
			return x, errAction
		}
		if m, ok := obj["offset"]; ok {
			if string(m) == "null" || json.Unmarshal(m, &x.offset) != nil || x.offset < 0 || x.offset > reviewByteLimit {
				return x, errAction
			}
			delete(obj, "offset")
			args = encodeAgent(obj)
		}
	}
	a, e := parseForScope(c.Name, args, len(s.Source.Files), s.MinimumFiles)
	if e != nil || keyPattern.MatchString(encodeAgent(a)) {
		return x, errAction
	}
	x.proposal = a
	switch a.Name {
	case "grep", "find_symbol":
		for _, f := range s.Source.Files {
			x.scan += len(f.Code)
		}
	case "read_file":
		f := s.Source.Files[a.File-1]
		x.scan = len(f.Code)
		if a.Start > len(linesOf([]byte(f.Code))) {
			return x, errAction
		}
	case "finish":
		refs := map[citation]bool{}
		for _, ref := range a.Evidence {
			if refs[ref] {
				return x, errAction
			}
			refs[ref] = true
		}
	}
	a.Plan = ""
	x.key = fmt.Sprintf("%s/%d/%s", a.Name, x.offset, encodeAgent(a))
	return x, nil
}

func navigation(v investigationView, x reviewAction) actionResult {
	if x.Name == "list_files" {
		return actionResult{Observation: reviewIndex(v)}
	}
	hits := 0
	var results []string
	hit := func(value string) {
		if hits >= x.offset && len(results) < reviewPage {
			results = append(results, value)
		}
		hits++
	}
	for i, f := range v.Files {
		if hits > x.offset+reviewPage {
			break
		}
		switch x.Name {
		case "glob":
			if ok, _ := path.Match(x.Query, path.Base(f.Name)); ok {
				hit(fmt.Sprintf("%d %s", i+1, f.Name))
			}
		case "grep", "find_symbol":
			lines := linesOf([]byte(f.Code))
			found := func(n int) {
				if hits < x.offset || hits >= x.offset+reviewPage {
					hits++
					return
				}
				line := strings.TrimSpace(lines[n-1])
				if r := []rune(line); len(r) > 120 {
					line = string(r[:120]) + "…"
				}
				hit(fmt.Sprintf("%d:%d %s", i+1, n, line))
			}
			if x.Name == "grep" {
				for j, line := range lines {
					if strings.Contains(line, x.Query) {
						found(j + 1)
					}
					if hits > x.offset+reviewPage {
						break
					}
				}
			} else if symbols([]byte(f.Code), x.Query, found) != nil {
				return correction("Cannot parse every selected file. Try literal grep.")
			}
		}
	}
	if len(results) == 0 {
		return actionResult{Observation: "No matches on this page in the selected snapshot."}
	}
	if hits > x.offset+reviewPage {
		results = append(results, fmt.Sprintf("More matches. Repeat the query with offset %d.", x.offset+reviewPage))
	}
	return actionResult{Observation: strings.Join(results, "\n")}
}

func (p *reviewProgress) refuse(reason string) {
	p.Refused++
	p.Idle++
	p.Steps = append(p.Steps, reviewStep{Turn: p.Turns, Name: "rejected", Result: correction(reason)})
}
func alreadyCovered(x reviewAction, v investigationView, reads []inspectionLine) bool {
	end := min(len(linesOf([]byte(v.Files[x.File-1].Code))), x.Start+x.Count-1)
	for line := x.Start; line <= end; line++ {
		covered := false
		for _, r := range reads {
			if r.File == x.File && line >= r.Start && line <= r.End {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}
func terminalReview(name string) bool {
	return name == "finish" || name == "ask_user" || name == "report_insufficient"
}

// Validate the entire batch first. Then execute serially into a temporary
// result list. Never expose a partial set of citations from a rejected batch.
func (p *reviewProgress) apply(s reviewScope, calls []reviewCall) {
	p.Turns++
	defer func() {
		if p.Status == "running" {
			if p.Turns >= agentTurns {
				p.Status = "turn-limit"
			} else if p.Idle >= 3 {
				p.Status = "no-progress"
			}
		}
	}()
	if len(calls) == 0 || len(calls) > reviewBatch {
		p.refuse("Choose one to three read-only calls, or one final action.")
		return
	}
	if p.seen == nil {
		p.seen = map[string]bool{}
	}
	taken := map[string]bool{}
	var batch []reviewAction
	scan := 0
	for _, c := range calls {
		x, e := parseReviewAction(c, s)
		if e != nil || taken[c.ID] || taken[x.key] || p.seen[x.key] || (!terminalReview(c.Name) && p.Turns == agentTurns) || (c.Name == "ask_user" && p.Turns == agentTurns) ||
			(terminalReview(c.Name) && len(calls) != 1) {
			p.refuse("Invalid, repeated or mixed batch. Nothing adopted. Use valid file IDs and distinct actions.")
			return
		}
		if x.Name == "read_file" && alreadyCovered(x, s.Source, p.Reads) {
			p.refuse("Already read. Use those lines or inspect a different range.")
			return
		}
		if x.Name == "finish" && citeMinimum(s.Source, x.Evidence, p.Reads, s.MinimumFiles) != nil {
			p.refuse("Cite only physical lines from completed reads and meet the required file count.")
			return
		}
		taken[c.ID] = true
		taken[x.key] = true
		scan += x.scan
		batch = append(batch, x)
	}
	if !terminalReview(batch[0].Name) {
		if p.Actions+len(batch) > reviewTools || p.Scanned+scan > reviewScan {
			p.refuse("Tool budget exhausted. Submit a report or explain missing evidence.")
			return
		}
		p.Actions += len(batch)
		p.Scanned += scan
	}
	var staged []reviewStep
	progress := false
	for i, x := range batch {
		var result actionResult
		switch x.Name {
		case "read_file":
			result = readPhysical(s.Source.Files[x.File-1], x.proposal)
		case "finish", "ask_user", "report_insufficient":
			result = actionResult{Stop: x.Name, Observation: x.Text}
		default:
			result = navigation(s.Source, x)
		}
		if result.Rejected || len(result.Observation) > 4096 {
			p.refuse("Batch result unavailable or too large. Narrow the read or query.")
			return
		}
		fresh := true
		for _, prev := range p.Steps {
			if prev.Result.Observation == result.Observation {
				fresh = false
				break
			}
		}
		progress = progress || fresh
		staged = append(staged, reviewStep{p.Turns, x.Name, calls[i].ID, result})
	}
	for i, x := range batch {
		p.seen[x.key] = true
		step := staged[i]
		if x.Plan != "" {
			p.Plan = x.Plan
		}
		if step.Result.Read != nil {
			p.Reads = append(p.Reads, *step.Result.Read)
		}
		if step.Result.Stop != "" {
			p.Status = x.Name
			p.Text = x.Text
			p.References = x.Evidence
		}
		p.Steps = append(p.Steps, step)
	}
	if progress {
		p.Idle = 0
	} else {
		p.Idle++
	}
}
