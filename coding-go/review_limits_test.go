//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestReviewRace(t *testing.T) {
	t.Chdir(t.TempDir())
	a, e := createReview(reviewFixture())
	must(t, e)
	var requests atomic.Int32
	var wg sync.WaitGroup
	var ready sync.WaitGroup
	ready.Add(2)
	gate := make(chan struct{})
	open := func() (deepSeek, error) {
		ready.Done()
		<-gate
		return deepSeek{testKey, fakeTransport(func(req *http.Request) (*http.Response, error) {
			requests.Add(1)
			return fakeResponse(200, wireReply("r", "report_insufficient", `{"text":"missing evidence"}`)), nil
		})}, nil
	}
	args := []string{"run", a.ID, reviewGrant(a)}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = runReviewFixture(args, "", open) }()
	}
	ready.Wait()
	close(gate)
	wg.Wait()
	current, e := loadReview(a.ID)
	must(t, e)
	expect(t, requests.Load() == 1 && current.Progress.Status == "report_insufficient" && current.Account.KnownOutput == 43)
}
func TestReviewBudgets(t *testing.T) {
	v := reviewFixture()
	for i := len(v.Source.Files); i < reviewFileLimit; i++ {
		v.Source.Files = append(v.Source.Files, sourceUnit{fmt.Sprintf("z%02d.go", i), "package z\n"})
	}
	expect(t, v.valid())
	tooMany := v
	tooMany.Source.Files = append(tooMany.Source.Files, sourceUnit{"z99.go", "package z\n"})
	expect(t, !tooMany.valid())
	p := reviewProgress{Status: "running"}
	for i := 0; i < 6; i++ {
		p.apply(v, []reviewCall{readRC(i*3 + 1), readRC(i*3 + 2), readRC(i*3 + 3)})
	}
	expect(t, p.Actions == 18 && len(p.Reads) == 18)
	p.apply(v, []reviewCall{readRC(19)})
	expect(t, p.Refused == 1 && p.Actions == 18)
	p.apply(v, []reviewCall{answerRC(citation{1, 2})})
	expect(t, p.Status == "finish")
	for i := range v.Source.Files {
		v.Source.Files[i].Code = strings.Repeat("x", 20000)
	}
	expect(t, !v.valid())
}
func TestReviewContext(t *testing.T) {
	v := reviewFixture()
	v.Source.Files[0].Code = strings.Repeat("x", 3400) + "\n"
	v.Source.Files[1].Code = strings.Repeat("y", 3400) + "\n"
	v.Source.Files[2].Code = strings.Repeat("z", 3400) + "\n"
	a, e := taskFromSeed(reviewSeed{reviewProtocol, strings.Repeat("1", 32), v})
	must(t, e)
	a.decide([]reviewCall{readRC(1), readRC(2), readRC(3)})
	b, e := reviewPacket(a)
	must(t, e)
	expect(t, len(b) <= maxBody && bytes.Contains(b, []byte("xxxx")) && bytes.Contains(b, []byte("yyyy")) && bytes.Contains(b, []byte("zzzz")))
	v.Source.Files[0].Code = strings.Repeat("<", 3200) + "\n"
	a, e = taskFromSeed(reviewSeed{reviewProtocol, strings.Repeat("2", 32), v})
	must(t, e)
	a.decide([]reviewCall{readRC(1)})
	expect(t, len(a.Progress.Reads) == 0 && a.Progress.Refused == 1 && a.Progress.Actions == 1)
	b, e = reviewPacket(a)
	must(t, e)
	expect(t, len(b) <= maxBody && !bytes.Contains(b, []byte(`\u003c`)))
}
func TestReviewNoLeak(t *testing.T) {
	t.Chdir(t.TempDir())
	a, e := createReview(reviewFixture())
	must(t, e)
	b, e := createReview(reviewFixture())
	must(t, e)
	must(t, os.WriteFile("private.go", []byte("LOCAL_ONLY_MARKER"), 0600))
	before := reviewGrant(a)
	var calls int
	cli := func(task, grant string) error {
		return runReviewFixture([]string{"run", task, grant}, "", func() (deepSeek, error) { calls++; return deepSeek{}, errAction })
	}
	expect(t, cli(b.ID, before) != nil && calls == 0)
	packet, e := reviewPacket(a)
	must(t, e)
	for _, bad := range []string{"LOCAL_ONLY_MARKER", a.ID, a.Head, b.ID, b.Head, a.Scope.Commit, "private.go", "Authorization", before} {
		expect(t, !bytes.Contains(packet, []byte(bad)))
	}
	file := entryFile(a.ID, 0)
	raw, e := os.ReadFile(file)
	must(t, e)
	must(t, os.WriteFile(file, bytes.ReplaceAll(raw, []byte("Limit"), []byte("Other")), 0600))
	expect(t, cli(a.ID, before) != nil && calls == 0)
	for _, s := range []string{"token = \"demo-value\"", "password = \"example-password\"", "sk-" + strings.Repeat("x", 24)} {
		expect(t, !cleanReviewText(s, 1024))
	}
}
func TestReviewNoRetry(t *testing.T) {
	t.Chdir(t.TempDir())
	a, e := createReview(reviewFixture())
	must(t, e)
	c := 0
	client := deepSeek{testKey, fakeTransport(func(req *http.Request) (*http.Response, error) {
		c++
		return fakeResponse(200, wireReply(fmt.Sprint(c), "read_file", readRC(c).Arguments)), nil
	})}
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	log := cancelOnReviewReserve{cancel}
	e = runReview(ctx, a, client, log)
	expect(t, e != nil && c == 0)
	a, e = loadReview(a.ID)
	must(t, e)
	expect(t, a.Account.Unknown == 1 && a.Progress.Status == "pending")
	expect(t, runReview(bg, a, client, io.Discard) != nil && c == 0)
}

type cancelOnReviewReserve struct{ cancel context.CancelFunc }

func (c cancelOnReviewReserve) Write(b []byte) (int, error) { c.cancel(); return len(b), nil }

func FuzzReviewInput(f *testing.F) {
	f.Add([]byte(wireReply("test", "read_file", readRC(1).Arguments)), false)
	f.Add([]byte(reportReply(answerRC(citation{1, 2}).Arguments)), true)
	f.Fuzz(func(t *testing.T, raw []byte, final bool) {
		if len(raw) > maxReply {
			return
		}
		calls, u, e := decodeReview(raw, final)
		if e != nil {
			return
		}
		expect(t, len(calls) <= reviewBatch && u.valid())
		p := reviewProgress{Status: "running"}
		p.apply(reviewFixture(), calls)
		expect(t, p.Status != "finish" && p.Actions <= reviewBatch)
		for _, s := range p.Steps {
			expect(t, len(s.Result.Observation) <= 4096)
		}
		_, e = json.Marshal(p)
		must(t, e)
	})
}
func TestReviewFeedback(t *testing.T) {
	view := reviewFixture()
	view.Source.Files[0].Code = "package p\nfunc Check() int {\n return Limit()\n}\n"
	task, e := taskFromSeed(reviewSeed{reviewProtocol, strings.Repeat("5", 32), view})
	must(t, e)
	packet, e := reviewPacket(task)
	must(t, e)
	expect(t, bytes.Contains(packet, []byte(`"maximum":24`)))
	first := rcall("one", "grep", proposal{Query: "Limit"})
	task.decide([]reviewCall{first})
	task.decide([]reviewCall{readRC(1), rcall("bad", "read_file", proposal{File: 2, Start: 1, Count: 108})})
	expect(t, len(task.Progress.Reads) == 0 && strings.Contains(task.Correction, "Call 2: invalid read"))
	task.decide([]reviewCall{readRC(2), first})
	packet, e = reviewPacket(task)
	must(t, e)
	expect(t, bytes.Contains(packet, []byte("Call 2 repeats")) && len(task.Queries) == 1 && len(task.Progress.Reads) == 0)
	task.decide([]reviewCall{readRC(1)})
	task.decide([]reviewCall{answerRC(citation{1, 2}, citation{1, 3})})
	excerpts := citationExcerpts(task)
	expect(t, len(excerpts) == 2 && excerpts[0].DeclarationOnly && !excerpts[1].DeclarationOnly && excerpts[1].Source == "return Limit()")
	old, e := taskFromSeed(reviewSeed{priorReviewProtocol, strings.Repeat("5", 32), view})
	must(t, e)
	_, e = reviewPreview(old)
	expect(t, e != nil && old.ID != task.ID)
}
func TestReviewEnvelopeMutations(t *testing.T) {
	// Exercise each byte position deterministically even on slow fuzz runners.
	for _, final := range []bool{false, true} {
		raw := []byte(wireReply("test", "read_file", readRC(1).Arguments))
		if final {
			raw = []byte(reportReply(answerRC(citation{1, 2}).Arguments))
		}
		for i := range raw {
			for _, replace := range []byte{0, 255, '{', '"', ']'} {
				copyRaw := bytes.Clone(raw)
				copyRaw[i] = replace
				calls, usage, err := decodeReview(copyRaw, final)
				if err == nil {
					expect(t, usage.valid() && len(calls) <= reviewBatch)
					p := reviewProgress{Status: "running"}
					p.apply(reviewFixture(), calls)
					expect(t, p.Status != "finish" && p.Actions <= reviewBatch)
				}
			}
		}
		t.Logf("closing=%t mutations=%d", final, 5*len(raw))
	}
}
