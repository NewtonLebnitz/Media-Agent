//go:build linux

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func runReviewFixture(args []string, input string, get getAgentClient) error {
	return reviewCLI(bg, args, strings.NewReader(input), io.Discard, io.Discard, get)
}
func TestReviewSession(t *testing.T) {
	t.Chdir(t.TempDir())
	task, e := createReview(reviewFixture())
	must(t, e)
	old := reviewGrant(task)
	requests, keys := 0, 0
	open := func() (deepSeek, error) {
		keys++
		return deepSeek{testKey, fakeTransport(func(req *http.Request) (*http.Response, error) {
			requests++
			data, e := io.ReadAll(req.Body)
			must(t, e)
			b := string(data)
			current, e := loadReview(task.ID)
			must(t, e)
			expect(t, current.Account.Unknown == 1 && current.Progress.Status == "pending" && current.Account.Requests[requests-1].BodyHash == digest(data))
			expect(t, len(b) <= maxBody && !strings.Contains(b, testKey) && !strings.Contains(b, task.ID) && req.URL.String() == endpoint)
			switch requests {
			case 1:
				expect(t, strings.Contains(b, "pkg/b.go") && !strings.Contains(b, "return Limit()"))
				a := wireReply("one", "read_file", readRC(1).Arguments)
				return fakeResponse(200, strings.Replace(a, `]},"finish_reason"`, `,{"id":"b","type":"function","function":{"name":"read_file","arguments":"{\"file\":2,\"start\":1,\"count\":3}"}}]},"finish_reason"`, 1)), nil
			case 2:
				expect(t, strings.Contains(b, "return Limit()") && strings.Contains(b, "return 3") && !strings.Contains(b, "return 7"))
				return fakeResponse(200, wireReply("two", "ask_user", `{"text":"Which package?"}`)), nil
			case 3:
				expect(t, strings.Contains(b, "package p please") && strings.Contains(b, "Which package?") && strings.Contains(b, "return 3"))
				return fakeResponse(200, wireReply("three", "finish", answerRC(citation{1, 2}, citation{2, 3}).Arguments)), nil
			default:
				t.Fatal("unexpected extra request")
				return nil, errAction
			}
		})}, nil
	}
	cli := func(op, token, input string) error {
		args := []string{op, task.ID}
		if token != "" {
			args = append(args, token)
		}
		return runReviewFixture(args, input, open)
	}
	must(t, cli("preview", "", ""))
	expect(t, cli("run", "wrong", "") != nil && keys == 0)
	must(t, cli("run", old, ""))
	waiting, e := loadReview(task.ID)
	must(t, e)
	expect(t, waiting.Progress.Status == "ask_user" && len(waiting.Progress.Reads) == 2 && requests == 2)
	expect(t, cli("answer", task.Head, "stale") != nil && cli("run", old, "") != nil && keys == 1)
	must(t, cli("answer", waiting.Head, "package p please"))
	next, e := loadReview(task.ID)
	must(t, e)
	expect(t, next.Account.Left().Calls == 6 && cli("run", old, "") != nil && keys == 1)
	must(t, cli("run", reviewGrant(next), ""))
	must(t, cli("replay", "", ""))
	done, e := loadReview(task.ID)
	must(t, e)
	expect(t, done.Progress.Status == "finish" && len(done.Progress.References) == 2 && requests == 3 && keys == 2 && done.Account.KnownOutput == 129)
	expect(t, cli("run", reviewGrant(done), "") != nil && keys == 2)
	for i := 0; i <= done.Sequence; i++ {
		data, e := os.ReadFile(entryFile(done.ID, i))
		must(t, e)
		expect(t, !bytes.Contains(data, []byte(testKey)))
	}
}
func TestReviewRecovery(t *testing.T) {
	t.Chdir(t.TempDir())
	a, e := createReview(reviewFixture())
	must(t, e)
	b, e := createReview(reviewFixture())
	must(t, e)
	expect(t, a.ID != b.ID && reviewGrant(a) != reviewGrant(b))
	old, e := loadReview(a.ID)
	must(t, e)
	must(t, recordReview(a, reviewEvent{Kind: "offline", Calls: []reviewCall{readRC(1)}}))
	expect(t, recordReview(old, reviewEvent{Kind: "cancel"}) != nil)
	_, e = reviewPreview(a)
	expect(t, e != nil)
	buf, e := os.ReadFile(entryFile(a.ID, 1))
	must(t, e)
	must(t, os.WriteFile(entryFile(b.ID, 1), buf, 0600))
	_, e = loadReview(b.ID)
	expect(t, e != nil)
	for _, broken := range [][]byte{buf[:len(buf)-1], bytes.Replace(buf, []byte("offline"), []byte("settle"), 1), nil} {
		must(t, os.WriteFile(entryFile(a.ID, 1), broken, 0600))
		_, e = loadReview(a.ID)
		expect(t, e != nil)
	}
}

type reviewCancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b reviewCancelOnClose) Close() error { b.cancel(); return b.ReadCloser.Close() }
func TestReviewInterrupted(t *testing.T) {
	for _, kind := range []string{"disconnect", "cancel", "late", "after-decode", "echo", "malformed", "redirect", "repeat", "disk", "control"} {
		t.Run(kind, func(t *testing.T) {
			t.Chdir(t.TempDir())
			a, e := createReview(reviewFixture())
			must(t, e)
			ctx, cancel := context.WithCancel(bg)
			defer cancel()
			if kind == "disk" {
				must(t, os.Mkdir(entryFile(a.ID, 1), 0700))
			}
			if kind == "cancel" {
				cancel()
			}
			count := 0
			client := deepSeek{testKey, fakeTransport(func(req *http.Request) (*http.Response, error) {
				count++
				switch kind {
				case "disconnect":
					return nil, io.ErrUnexpectedEOF
				case "late":
					cancel()
				case "after-decode":
					res := fakeResponse(200, wireReply("after", "list_files", "{}"))
					res.Body = reviewCancelOnClose{res.Body, cancel}
					return res, nil
				case "echo":
					return fakeResponse(200, wireReply("x", "ask_user", `{"text":"\u0073ynthetic-key-never-sent"}`)), nil
				case "redirect":
					return fakeResponse(302, "ignored"), nil
				case "malformed":
					return fakeResponse(200, "invalid"), nil
				case "control":
					current, e := loadReview(a.ID)
					must(t, e)
					must(t, recordReview(current, reviewEvent{Kind: "cancel"}))
				}
				return fakeResponse(200, wireReply("same", "list_files", "{}")), nil
			})}
			e = runReview(ctx, a, client, io.Discard)
			expect(t, e != nil)
			if kind == "disk" || kind == "cancel" {
				expect(t, count == 0)
				return
			}
			after, e := loadReview(a.ID)
			must(t, e)
			_, e = reviewPreview(after)
			expect(t, e != nil)
			switch kind {
			case "late":
				expect(t, after.Progress.Status == "pending" && after.Account.Unknown == 1 && after.Account.KnownOutput == 0 && len(after.Progress.Steps) == 0)
			case "after-decode", "echo":
				expect(t, after.Progress.Status == "not-adopted" && after.Account.KnownOutput == 43)
			case "control":
				expect(t, after.Progress.Status == "cancelled" && after.Account.Unknown == 1)
			case "repeat":
				expect(t, count == 2 && after.Account.Unknown == 1)
			default:
				expect(t, count == 1 && after.Account.Unknown == 1)
			}
		})
	}
}
func TestReviewFinal(t *testing.T) {
	a, e := taskFromSeed(reviewSeed{reviewProtocol, strings.Repeat("a", 32), reviewFixture()})
	must(t, e)
	a.decide([]reviewCall{readRC(1)})
	a.Progress.Turns = 7
	b, e := reviewPacket(a)
	must(t, e)
	expect(t, strings.Contains(string(b), "json_object") && !strings.Contains(string(b), "tool_choice") && !strings.Contains(string(b), "pkg/c.go"))
	calls, used, e := decodeReview([]byte(reportReply(answerRC(citation{1, 2}).Arguments)), true)
	must(t, e)
	expect(t, used.valid() && len(calls) == 1)
	a.decide(calls)
	expect(t, a.Progress.Status == "finish")
	for i := 1; i <= 3; i++ {
		_, _, e = decodeReview([]byte(wireReply(fmt.Sprint(i), "list_files", "{}")), true)
		expect(t, e != nil)
	}
}
