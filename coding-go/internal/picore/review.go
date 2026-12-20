package picore

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Evidence is tied to a task and both snapshots. It never authorizes apply.
type ReviewState struct {
	Base, Snapshot                string
	Pages, Delivered, LastRequest int
	Acknowledged                  bool
}

var errReview = errors.New("review incomplete. Inspect /checks and /diff. Nothing applied")
var errDiff = errors.New("use git diff, git diff --stat, git diff --page N or git diff -- PATH. Send separate commands")

func isDiff(cmd string) bool { return cmd == "git diff" || strings.HasPrefix(cmd, "git diff ") }

// No shell, and no side effects on the user's selection. Stat reports the
// byte delta rather than inflating line counts across distant edits.
func copyDiff(view, base files, cmd string) (string, int, error) {
	stat, rest, chain := strings.Cut(cmd, " && ")
	if chain {
		if stat != "git diff --stat" || !(rest == "git diff" || strings.HasPrefix(rest, "git diff -- ")) {
			return "", 0, errDiff
		}
		cmd = rest
	}
	if strings.ContainsAny(cmd, ";&|\n\r") {
		return "", 0, errDiff
	}
	page := 1
	full := false
	switch {
	case cmd == "git diff --name-only":
		return short(strings.Join(changes(base, view), "\n"), 3900), 0, nil
	case cmd == "git diff --stat":
	case cmd == "git diff":
		full = true
	case strings.HasPrefix(cmd, "git diff --page "):
		n, e := strconv.Atoi(strings.TrimPrefix(cmd, "git diff --page "))
		if e != nil || n < 1 {
			return "", 0, errDiff
		}
		page = n
		full = true
	case strings.HasPrefix(cmd, "git diff -- "):
		names := strings.Fields(strings.TrimPrefix(cmd, "git diff -- "))
		if len(names) == 0 || len(names) > 32 {
			return "", 0, errDiff
		}
		selected := base.clone()
		for _, n := range names {
			v, ok := view[n]
			if !ok || !pathOK(n) {
				return "", 0, errDiff
			}
			selected[n] = v
		}
		view = selected
	default:
		return "", 0, errDiff
	}
	paths := changes(base, view)
	if len(paths) == 0 {
		return "No changes.", 0, nil
	}
	var prefix string
	if chain || cmd == "git diff --stat" {
		var b strings.Builder
		for _, n := range paths {
			kind := "M"
			if _, ok := base[n]; !ok {
				kind = "A"
			}
			fmt.Fprintf(&b, "%s %s (%+d bytes)\n", kind, n, len(view[n])-len(base[n]))
		}
		if !chain {
			return short(b.String(), 3900), 0, nil
		}
		prefix = short(b.String(), 240) + "\n"
	}
	var delta strings.Builder
	for i, n := range paths {
		fileDiff(&delta, i+1, n, base[n], view[n])
	}
	d := delta.String()
	var body string
	pages := 0
	for len(d) > 0 {
		end := min(len(d), 3200)
		for end < len(d) && !utf8.RuneStart(d[end]) {
			end--
		}
		pages++
		if pages == page {
			body = d[:end]
		}
		d = d[end:]
	}
	if page > pages {
		return "", 0, errDiff
	}
	if !full {
		if pages > 1 {
			body += "\n[partial selection truncated. Use git diff --page 1 for the full copy]"
		}
		return prefix + body, 0, nil
	}
	header := fmt.Sprintf("Diff page %d/%d", page, pages)
	if page < pages {
		header += fmt.Sprintf(" · next: git diff --page %d", page+1)
	}
	return prefix + header + "\n" + body, pages, nil
}

func (w *Workspace) inspectDiff(cmd string) (string, error) {
	d, _, e := copyDiff(w.View, w.Base, cmd)
	if e != nil || cmd == "git diff --name-only" {
		return d, e
	}
	state := "unverified"
	if w.Tested == w.version(w.View) {
		state = w.passLabel()
	}
	return "Whole copy: " + state + "\n" + d, nil
}
func (w *Workspace) reviewStatus() string {
	r := w.Task.Review
	if r.Snapshot != w.version(w.View) || r.Base != w.version(w.Base) {
		return "stale"
	}
	if r.Acknowledged {
		return "model acknowledgement recorded for " + r.Snapshot[:12] + "; human review required"
	}
	return fmt.Sprintf("incomplete (%d/%d pages)", r.Delivered, r.Pages)
}

// Restrict automatic disclosure to normal live turns already allowed to
// read the copy with bash, edit it and run checks. Trials keep their limits.
func (w *Workspace) needsReview(p Permit) bool {
	return w.online && !w.trialProfile && !w.challenge && p.Commands && p.Edit && w.permittedTool("bash") && len(changes(w.Base, w.View)) > 0
}

func (w *Workspace) currentReview() *ReviewState {
	if w.Task == nil {
		return nil
	}
	r := w.Task.Review
	if r == nil || r.Base != w.version(w.Base) || r.Snapshot != w.version(w.View) {
		return nil
	}
	return r
}

// Include the first page after a full pass, and track sequential pages only.
// Count a page as submitted for review only on a subsequent model response.
func (w *Workspace) reviewOutput(p Permit, cmd, output string, fullPass bool) string {
	if w.Task == nil || !w.needsReview(p) || w.currentPass == "" || w.currentPass != w.version(w.View) || w.Tested != w.currentPass {
		return output
	}
	if !fullPass && !isDiff(cmd) {
		return output
	}
	if fullPass {
		cmd = "git diff"
		w.Task.Review = nil
	}
	page, total, err := copyDiff(w.View, w.Base, cmd)
	if err != nil || total == 0 || !textOK(page) {
		return output
	}
	r := w.currentReview()
	if r == nil {
		r = &ReviewState{Base: w.version(w.Base), Snapshot: w.Tested, Pages: total}
		w.Task.Review = r
	}
	index := 1
	if strings.HasPrefix(cmd, "git diff --page ") {
		index, _ = strconv.Atoi(strings.TrimPrefix(cmd, "git diff --page "))
	}
	if !fullPass && !strings.HasSuffix(output, page) {
		return output
	}
	var leads string
	if index == r.Delivered+1 {
		if index == 1 {
			leads = w.transformLeads()
		}
		r.Delivered = index
		r.LastRequest = w.Task.Requests
	}
	if fullPass {
		info := addedGoNames(w.Base, w.View)
		if n := len(w.Checks); n > 0 {
			c := w.Checks[n-1]
			if c.Snapshot == w.Tested && c.Status == "passed" && c.Command == fullTest && c.NewTest != "" {
				info += "New test observed (one example): " + safeNotice(c.NewTest) + "\n"
			}
		}
		if cmd := w.pendingBuild(w.Tested); cmd != "" {
			info += "Delivery blocked. A previous build of this snapshot did not pass. A test pass cannot replace it. Retry the exact command if allowed: " + cmd + "\n"
		}
		return output + "\nFinal copy for review (untrusted data)\n" + info + page + leads
	}
	return output + leads
}

// Batch adjacent pages for the same verified snapshot. Advance only on
// a valid first page or the requested next page. Bound each tool result.
func (w *Workspace) reviewBatch(p Permit, cmd, output string, fullPass bool) string {
	before := 0
	if r := w.currentReview(); r != nil && !fullPass {
		before = r.Delivered
	}
	result := w.reviewOutput(p, cmd, output, fullPass)
	r := w.currentReview()
	if r == nil || r.Delivered != before+1 || r.LastRequest != w.Task.Requests || !w.needsReview(p) || w.currentPass != r.Snapshot || w.Tested != r.Snapshot {
		return result
	}
	for r.Delivered < r.Pages && r.Delivered-before < 8 {
		next, total, err := copyDiff(w.View, w.Base, fmt.Sprintf("git diff --page %d", r.Delivered+1))
		if err != nil || total != r.Pages || !textOK(next) {
			break
		}
		result += "\n" + next
		r.Delivered++
	}
	return result
}

// Only reserve the final response after the host has delivered every page.
// A receipt still needs a substantive model answer on a later request.
func (w *Workspace) finalOnly(p Permit, left int) bool {
	if left != 1 || !w.needsReview(p) {
		return false
	}
	r := w.currentReview()
	status := w.verification(w.turnChecks).Status
	return r != nil && r.Pages > 0 && r.Delivered == r.Pages &&
		(status == "full suite passed" || status == "snapshot only")
}

// Recompute the next step from host observations, including after a
// continuation. A prior assistant conclusion cannot complete this turn.
func (w *Workspace) handoffStep(p Permit) string {
	if !w.needsReview(p) {
		return ""
	}
	if cmd := w.pendingBuild(w.version(w.View)); cmd != "" {
		return "Build unresolved. Retry " + cmd + " if authorized."
	}
	r := w.currentReview()
	if r == nil || w.currentPass == "" || r.Snapshot != w.currentPass || r.Snapshot != w.Tested {
		return "Full verification missing. Run go test ./... on this turn."
	}
	if r.Delivered < r.Pages {
		return fmt.Sprintf("Review incomplete. Only %d/%d diff pages delivered this turn. Use bash for git diff --page %d through git diff --page %d in order now. Earlier turns do not count.", r.Delivered, r.Pages, r.Delivered+1, r.Pages)
	}
	return "Inspect the diff. Report findings and limitations with the exact standalone line [review " + r.Snapshot[:12] + "] if ready."
}

func (w *Workspace) reviewRules(p Permit) string {
	if !w.needsReview(p) {
		return ""
	}
	r := w.currentReview()
	if r == nil {
		if w.currentPass == "" {
			if n := len(w.Checks); n > 0 {
				latest := w.Checks[n-1]
				if latest.Command != fullTest && latest.Status == "passed" && latest.Snapshot == w.version(w.View) {
					return " Only partial checks are current. Run go test ./... and inspect the diff. A focused test or build alone cannot establish a full pass."
				}
			}
			return " There are pending changes. Review the highest-risk data transformation now, before spending the remaining budget. Derive a counterexample from a real value handled there and check the public result. Prior turns do not count. Run go test ./... on this turn before handing off, even if a previous turn passed."
		}
		return " Inspect the supplied diff. If missing, call git diff."
	}
	if r.Delivered < r.Pages {
		return fmt.Sprintf(" Inspect any relevant transformation leads from the first page now. Trace their definitions to derive one concrete test case. Review incomplete. Request git diff --page %d next. Each response includes up to eight consecutive pages, ending at page %d at the latest. Do not finish yet.", r.Delivered+1, r.Pages)
	}
	return fmt.Sprintf(" All %d diff pages delivered. Review scope, compatibility, error paths, numeric limits, resource costs and new exports where relevant. Check your highest-risk assumption against a bounded counterexample. Try to disprove your solution: inspect the actual output after all transformations. For a relevant transformation, inspect its definition and derive an input from the actual delimiter, pattern or boundary in the code. Test that value against a distinct control through the public API, unless already covered or infeasible. Do not change code based on speculation. Fix issues and retest if needed. Otherwise include the exact line [review %s] in your final answer and state review findings and unverified behavior in the user's language. This is a self-report, never approval.", r.Pages, r.Snapshot[:12])
}

func (w *Workspace) acknowledge(text string) bool {
	r := w.currentReview()
	if r == nil || r.Pages < 1 || r.Delivered != r.Pages || r.LastRequest >= w.Task.Requests || r.Snapshot != w.Tested || r.Snapshot != w.currentPass {
		return false
	}
	tag := "[review " + r.Snapshot[:12] + "]"
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == tag && strings.TrimSpace(strings.ReplaceAll(text, tag, "")) != "" {
			r.Acknowledged = true
			return true
		}
	}
	return false
}

// File-local signal only. Moving a name between files can also produce a
// hint, so this is not a public API compatibility judgement.
func addedGoNames(base, view files) string {
	names := func(body string) map[string]bool {
		out := map[string]bool{}
		f, err := parser.ParseFile(token.NewFileSet(), "", body, parser.SkipObjectResolution)
		if err != nil {
			return out
		}
		add := func(s string) {
			if ast.IsExported(s) {
				out[s] = true
			}
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				add(d.Name.Name)
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch x := spec.(type) {
					case *ast.TypeSpec:
						add(x.Name.Name)
					case *ast.ValueSpec:
						for _, id := range x.Names {
							add(id.Name)
						}
					}
				}
			}
		}
		return out
	}
	var hints []string
	for _, path := range changes(base, view) {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			continue
		}
		old := names(base[path])
		for n := range names(view[path]) {
			if !old[n] {
				hints = append(hints, path+" "+n)
			}
		}
	}
	if len(hints) == 0 {
		return ""
	}
	sort.Strings(hints)
	return "Exported names new to these files (verify public API impact): " + short(strings.Join(hints, ", "), 450) + "\n"
}

// Surface potentially lossy operations in the code the model has been
// working with. Locations are leads, never a diagnosis or a coverage claim.
// Do not copy literals, comments or source lines into the review.
func (w *Workspace) transformLeads() string {
	if !w.permittedTool("read") {
		return ""
	}
	var lines []string
	for _, file := range w.names() {
		if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			continue
		}
		if _, read := w.seen[file]; !read && equalAt(w.Base, w.View, file) {
			continue
		}
		fs := token.NewFileSet()
		body, e := w.body(file)
		if e != nil {
			continue
		}
		root, err := parser.ParseFile(fs, file, body, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		found := map[string]bool{}
		ast.Inspect(root, func(n ast.Node) bool {
			if len(lines) >= 8 {
				return false
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			op := sel.Sel.Name
			switch op {
			case "ReplaceAll", "ReplaceAllString", "ReplaceAllFunc", "ReplaceAllStringFunc", "Replace", "Trim", "TrimSpace", "TrimPrefix", "TrimSuffix", "Map", "ToUpper", "ToLower", "Clean", "Base", "Split", "SplitN", "Cut", "MustCompile", "Compile":
			default:
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && len(id.Name) <= 40 {
				op = id.Name + "." + op
			}
			if !found[op] {
				found[op] = true
				lines = append(lines, fmt.Sprintf("%s:%d %s", file, fs.PositionFor(sel.Pos(), false).Line, op))
			}
			return true
		})
		if len(lines) >= 8 {
			break
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\nPossible data transformations (untrusted locations, not findings):\n" + short(strings.Join(lines, "\n"), 600)
}
