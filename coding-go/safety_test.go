//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
)

type wrongTask struct{}

func (wrongTask) Propose(ctx context.Context, q Request) (Proposal, error) {
	return Proposal{q.Project, nonce(), q.Hash, "t <= end", "t < end"}, nil
}
func TestProposalBoundToTask(t *testing.T) {
	s := env(t)
	_, e := prepare(bg, s.root, s.project, "", clip, wrongTask{})
	expect(t, e != nil && strings.Contains(e.Error(), "misrouted"))
	n, e := s.audit()
	must(t, e)
	expect(t, n == 0)
}
func TestStoredEvidenceRequired(t *testing.T) {
	for _, fault := range []string{"plan", "grant", "intent", "synced", "verified", "order", "malformed", "head", "truncated", "project"} {
		t.Run(fault, func(t *testing.T) {
			s := env(t)
			v := demo(t, s, clip)
			must(t, newRunner(s).run(bg, v.ID, v.Head, false))
			cases := map[string]string{
				"order":     "UPDATE events SET seq=16 WHERE seq=2",
				"malformed": "UPDATE events SET body='{}' WHERE seq=4",
				"head":      "DELETE FROM heads",
				"truncated": "UPDATE events SET body=substr(body,1,8) WHERE seq=1",
				"project":   "UPDATE heads SET hash='bad'",
			}
			q, ok := cases[fault]
			if !ok {
				seq := map[string]int{"plan": 1, "grant": 2, "intent": 3, "synced": 4, "verified": 5}
				q = fmt.Sprintf("DELETE FROM events WHERE seq=%d", seq[fault])
			}
			_, e := s.db.Exec(q)
			must(t, e)
			var check string
			must(t, s.db.QueryRow("pragma integrity_check").Scan(&check))
			expect(t, check == "ok")
			_, e = s.audit()
			expect(t, e != nil)
			_, e = s.get(v.ID)
			expect(t, e != nil)
			expect(t, newRunner(s).run(bg, v.ID, "", true) != nil)
		})
	}
}
func TestOlderSnapshotCannotAutoWrite(t *testing.T) {
	for _, kind := range []string{"cancel", "pause"} {
		t.Run(kind, func(t *testing.T) {
			s := env(t)
			v := demo(t, s, clip)
			old, e := s.append(v.ID, v.Head, event{Kind: "grant", Epoch: 1})
			must(t, e)
			control(t, s, v, kind)
			// Restore a self-consistent old prefix, including its old head.
			_, e = s.db.Exec("DELETE FROM events WHERE seq>2")
			must(t, e)
			_, e = s.db.Exec("UPDATE heads SET seq=2,hash=?", old.Head)
			must(t, e)
			_, e = s.audit()
			must(t, e)
			expect(t, newRunner(s).run(bg, v.ID, "", true) != nil)
			_, e = s.root.Stat(output(v.ID))
			expect(t, errors.Is(e, os.ErrNotExist))
		})
	}
}
func TestVerifierRejectsBadEvidence(t *testing.T) {
	f, _ := example(clip)
	before, e := evaluate(clip, []byte(f.source))
	must(t, e)
	before.Checks[3] = 8
	expect(t, !before.valid(clip, before.Digest, true))
	for _, raw := range []string{`{"Tool":"t","Digest":"d","Checks":[false]}`, `{"Checks":[null]}`, `{"Tool":"","Digest":"","Checks":[],"extra":1}`, `{"Tool":"a","Tool":"a","Digest":"","Checks":[]}`, `{`} {
		var v Evidence
		expect(t, strict([]byte(raw), &v) != nil)
	}
}
func TestRejectedPathsAndEdits(t *testing.T) {
	for _, name := range []string{"../x.go", "./a.go", "/x.go", ".git/config.go", "hidden/.app.go", "sub/../x.go", "A.GO", "x.txt", "C:/t.go", "d\\a.go", "d//a.go"} {
		expect(t, !validPath(name))
	}
	for _, old := range []string{"", "x", "aa", "a", strings.Repeat("z", maxEdit+1)} {
		_, e := edit([]byte("aaa"), old, "y")
		expect(t, e != nil)
	}
}
func TestUserSource(t *testing.T) {
	for _, mode := range []string{"basic", "changed", "taken", "invalid", "after-test", "moved", "cancel-pending", "pause-before-create", "case"} {
		t.Run(mode, func(t *testing.T) {
			s := env(t)
			name := "例 子.go"
			original := "package demo\r\nfunc Value() int { return 11 }\r\n"
			must(t, s.root.WriteFile(name, []byte(original), 0600))
			patch := "return 12"
			if mode == "invalid" {
				patch = "return ("
			}
			p, e := prepare(bg, s.root, s.project, name, syntax, exact{"return 11", patch})
			if mode == "invalid" {
				expect(t, e != nil)
				return
			}
			must(t, e)
			v, e := s.append(p.Run, "", event{Kind: "plan", Plan: &p})
			must(t, e)
			dest := output(v.ID)
			run := newRunner(s)
			switch mode {
			case "changed":
				original += "// saved by user\n"
				must(t, s.root.WriteFile(name, []byte(original), 0600))
			case "taken":
				must(t, s.root.WriteFile(dest, []byte("human"), 0600))
			case "case":
				alias := strings.TrimSuffix(dest, ".go") + ".GO"
				must(t, s.root.WriteFile(alias, []byte("human"), 0600))
				if _, e = s.root.Stat(dest); errors.Is(e, os.ErrNotExist) {
					// On a case-sensitive filesystem both names must survive.
					must(t, run.run(bg, v.ID, v.Head, false))
					for path, want := range map[string]string{
						name:  original,
						alias: "human",
						dest:  strings.Replace(original, "11", "12", 1),
					} {
						got, err := s.root.ReadFile(path)
						must(t, err)
						expect(t, string(got) == want)
					}
					return
				}
			case "after-test":
				run.hook = func(p string) {
					if p == "after-check" {
						must(t, s.root.WriteFile(dest, []byte("human"), 0600))
					}
				}
			case "moved":
				run.hook = func(p string) {
					if p == "after-close" {
						must(t, s.root.Rename(dest, dest+".moved"))
					}
				}
			case "cancel-pending":
				run.hook = func(p string) {
					if p == "after-close" {
						control(t, s, v, "cancel")
					}
				}
			case "pause-before-create":
				run.hook = func(p string) {
					if p == "before-create" {
						control(t, s, v, "pause")
					}
				}
			}
			e = run.run(bg, v.ID, v.Head, false)
			if mode == "basic" {
				must(t, e)
			} else {
				expect(t, e != nil)
			}
			b, er := s.root.ReadFile(name)
			must(t, er)
			expect(t, string(b) == original)
			b, er = s.root.ReadFile(dest)
			switch mode {
			case "basic":
				must(t, er)
				expect(t, string(b) == strings.Replace(original, "11", "12", 1))
				status, e := observe(s.root, current(t, s, v.ID))
				must(t, e)
				expect(t, strings.HasPrefix(status.Verification, "syntax only"))
			case "taken", "case", "after-test":
				must(t, er)
				expect(t, string(b) == "human")
			case "cancel-pending":
				must(t, er)
				status, e := observe(s.root, current(t, s, v.ID))
				must(t, e)
				expect(t, status.Task.Cancelled && status.Task.Proof == nil && status.Candidate == "matches")
			default:
				expect(t, errors.Is(er, os.ErrNotExist))
				expect(t, run.run(bg, v.ID, "", true) != nil)
				_, e := s.root.Stat(dest)
				expect(t, errors.Is(e, os.ErrNotExist))
			}
		})
	}
}
func TestGrantLimitStillAllowsCancel(t *testing.T) {
	s := env(t)
	v := demo(t, s, clip)
	for i := 1; i <= maxGrants; i++ {
		next, err := s.append(v.ID, v.Head, event{Kind: "grant", Epoch: i})
		must(t, err)
		v = next
		v = control(t, s, v, "pause")
	}
	expect(t, newRunner(s).run(bg, v.ID, v.Head, false) != nil)
	obs, e := observe(s.root, v)
	must(t, e)
	expect(t, strings.Contains(obs.Next, "limit"))
	expect(t, control(t, s, v, "cancel").Cancelled)
}

func TestDirectorySyncFailure(t *testing.T) {
	s := env(t)
	v := demo(t, s, clip)
	r := newRunner(s)
	r.syncFile = func(f *os.File) error {
		st, e := f.Stat()
		if e != nil {
			return e
		}
		if st.IsDir() {
			return syscall.EIO
		}
		return f.Sync()
	}
	expect(t, errors.Is(r.run(bg, v.ID, v.Head, false), syscall.EIO))
	w := current(t, s, v.ID)
	obs, e := observe(s.root, w)
	must(t, e)
	expect(t, w.HadSyncFailure && w.Proof == nil && w.Phase == "pending" && strings.Contains(obs.Verification, "unconfirmed"))
	must(t, newRunner(s).run(bg, v.ID, "", true))
	w = current(t, s, v.ID)
	expect(t, w.Phase == "complete" && w.HadSyncFailure && w.Proof != nil)
}

func TestDatabaseIdentity(t *testing.T) {
	for _, stmt := range []string{"UPDATE meta SET version=99", "UPDATE meta SET root='wrong'", "UPDATE meta SET project='invalid'", "INSERT INTO meta SELECT * FROM meta"} {
		t.Run(stmt, func(t *testing.T) {
			s := env(t)
			_, e := s.db.Exec(stmt)
			must(t, e)
			s.close()
			for _, write := range []bool{false, true} {
				_, e = openStore(s.root, write)
				expect(t, e != nil)
			}
		})
	}
}

func TestInputLimits(t *testing.T) {
	s := env(t)
	for _, content := range []string{"package x\n//\x00", "package x\n//\xff", "package x\n//" + strings.Repeat("a", maxBytes)} {
		must(t, s.root.WriteFile("limit.go", []byte(content), 0600))
		_, e := source(s.root, Plan{File: "limit.go", Check: syntax})
		expect(t, e != nil)
	}
	_, e := edit([]byte("x"+strings.Repeat("a", maxBytes-1)), "x", "zz")
	expect(t, e != nil)
}

func TestBadCheckCannotComplete(t *testing.T) {
	for _, mode := range []string{"timeout", "wrong digest", "bad assertion"} {
		t.Run(mode, func(t *testing.T) {
			s := env(t)
			v := demo(t, s, clip)
			r := newRunner(s)
			r.check = func(_ context.Context, k string, b []byte) (Evidence, error) {
				result, e := evaluate(k, b)
				switch mode {
				case "timeout":
					e = context.DeadlineExceeded
				case "wrong digest":
					result.Digest = v.Plan.Before
				case "bad assertion":
					result.Checks[2] = 17
				}
				return result, e
			}
			expect(t, r.run(bg, v.ID, v.Head, false) != nil)
			w := current(t, s, v.ID)
			expect(t, w.Phase == "synced" && w.Proof == nil)
			must(t, newRunner(s).run(bg, v.ID, "", true))
		})
	}
}
func TestSessionIsolation(t *testing.T) {
	s := env(t)
	a := demo(t, s, clip)
	b := demo(t, s, clip)
	expect(t, newRunner(s).run(bg, a.ID, b.Head, false) != nil)
	control(t, s, a, "cancel")
	must(t, newRunner(s).run(bg, b.ID, b.Head, false))
	rows, e := s.list()
	must(t, e)
	expect(t, len(rows) == 2)
	expect(t, current(t, s, a.ID).Cancelled && current(t, s, b.ID).Phase == "complete")
}
